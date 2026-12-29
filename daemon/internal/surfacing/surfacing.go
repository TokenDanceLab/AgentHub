// Package surfacing — auto-surface detection for agent run outputs.
//
// When an agent run completes, the Surfacer scans the workdir for new or
// modified files and emits typed events (surfaced artifact, preview, diff,
// deploy) so the frontend can render them inline in the chat transcript.
package surfacing

import (
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
)

// Surfaced event types — emitted after run completion for auto-detected outputs.
const (
	BusEventSurfacedArtifact = "run.agent.surfaced_artifact"
	BusEventSurfacedPreview  = "run.agent.surfaced_preview"
	BusEventSurfacedDiff     = "run.agent.surfaced_diff"
	BusEventSurfacedDeploy   = "run.agent.surfaced_deploy"
)

// Size limits for surfacing.
const (
	// maxSurfacedFileBytes is the shared per-file digest budget for pre- and
	// post-run scans and the cap on current content captured for a changed
	// file. Files up to this size are hashed in full; larger files hash the
	// first and last halves of the budget.
	maxSurfacedFileBytes = 256 * 1024
	// maxSnapshotFileBytes caps the complete text content retained per file in
	// the pre-run snapshot used by run checkpoints and diffs.
	maxSnapshotFileBytes = 128 * 1024
	// maxSnapshotTotalFiles caps the checkpoint inventory and its retained
	// content independently from the wider change-detection scan.
	maxSnapshotTotalFiles   = 500
	maxSurfacedArtifactSize = 512 * 1024 // 512 KB max artifact content emitted
	maxWalkFiles            = 2000       // shared pre/post scan budget (prevents memory/IO blowup on large repos)
	maxWalkDepth            = 24         // max directory depth to descend
)

// ── Workdir snapshot ────────────────────────────────────────────────────

// fileRecord captures pre-run file state for change detection.
type fileRecord struct {
	Size            int64
	ModTime         time.Time
	Hash            string // SHA-256 hex digest within the maxSurfacedFileBytes budget
	Content         string // captured text content when ContentCaptured is true
	ContentCaptured bool   // Content holds the complete file text (may legitimately be empty)
}

// contentKnown reports whether Content is a complete baseline rather than an
// unreadable or only-partially-captured large file.
func (r fileRecord) contentKnown() bool {
	return r.ContentCaptured || r.Content != ""
}

// WorkdirSnapshot holds the pre-run file state for a workdir.
type WorkdirSnapshot struct {
	Dir   string
	Files map[string]fileRecord // relative path → record

	// walk records the pre-run scan boundary and any entries it could not read.
	walk walkOutcome
	// checkpointPaths selects the bounded checkpoint inventory. A nil set
	// (snapshots assembled directly by callers) includes every file. Records
	// outside the set still carry digest metadata for change detection.
	checkpointPaths map[string]struct{}
}

// CheckpointFiles projects the pre-run snapshot into store checkpoint
// records (#1968), sorted by path for deterministic timelines. Returns the
// file list and the summed pre-run byte size.
func (s *WorkdirSnapshot) CheckpointFiles() ([]store.CheckpointFile, int64) {
	if s == nil {
		return nil, 0
	}
	files := make([]store.CheckpointFile, 0, len(s.Files))
	var totalBytes int64
	for path, rec := range s.Files {
		if s.checkpointPaths != nil {
			if _, ok := s.checkpointPaths[path]; !ok {
				continue
			}
		}
		totalBytes += rec.Size
		files = append(files, store.CheckpointFile{
			Path:    path,
			Size:    rec.Size,
			Hash:    rec.Hash,
			Content: rec.Content,
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, totalBytes
}

// TakeWorkdirSnapshot walks the workdir and captures file state.
// Returns nil if workDir is empty or not accessible.
func TakeWorkdirSnapshot(workDir string) *WorkdirSnapshot {
	if workDir == "" {
		return nil
	}
	info, err := os.Stat(workDir)
	if err != nil || !info.IsDir() {
		return nil
	}

	s := &WorkdirSnapshot{
		Dir:             workDir,
		Files:           make(map[string]fileRecord),
		checkpointPaths: make(map[string]struct{}),
	}

	outcome := scanWorkdir(workDir, func(relPath, absPath string, fi os.FileInfo) error {
		inCheckpoint := len(s.checkpointPaths) < maxSnapshotTotalFiles
		contentLimit := int64(0)
		if inCheckpoint {
			contentLimit = maxSnapshotFileBytes
		}
		rec, err := captureFileRecord(absPath, relPath, fi, contentLimit)
		if err != nil {
			return err
		}
		if inCheckpoint {
			s.checkpointPaths[relPath] = struct{}{}
		}
		s.Files[relPath] = rec
		return nil
	})
	s.walk = outcome

	return s
}

// ── Surface detection ───────────────────────────────────────────────────

// SurfacedFile describes a single auto-detected file output.
type SurfacedFile struct {
	RelPath string
	AbsPath string
	Action  string // "created" or "modified"
	Kind    surfacingKind
	Size    int64
	Content string // current content (text files, capped)
	OldHash string // empty for new files
	NewHash string
	ModTime time.Time
}

// DetectSurfacedFiles scans the workdir and returns files that were created
// or modified since the snapshot was taken.
func DetectSurfacedFiles(snapshot *WorkdirSnapshot) []SurfacedFile {
	if snapshot == nil {
		return nil
	}

	after := walkCurrentState(snapshot.Dir)
	var results []SurfacedFile

	for relPath, afterRec := range after {
		before, existed := snapshot.Files[relPath]

		var action string
		switch {
		case !existed:
			if snapshot.walk.unknownBaseline(relPath) {
				continue
			}
			action = "created"
		case before.Size != afterRec.Size || before.Hash != afterRec.Hash:
			action = "modified"
		default:
			continue // unchanged
		}

		absPath := filepath.Join(snapshot.Dir, filepath.FromSlash(relPath))
		// Load content only for files that actually surface.
		if isTextFilePath(relPath) && afterRec.Size <= maxSurfacedFileBytes {
			if content, err := readFileBounded(absPath, maxSurfacedFileBytes); err == nil {
				afterRec.Content = string(content)
				afterRec.ContentCaptured = true
			}
		}

		results = append(results, SurfacedFile{
			RelPath: relPath,
			AbsPath: absPath,
			Action:  action,
			Kind:    classifySurfacedFile(relPath),
			Size:    afterRec.Size,
			Content: afterRec.Content,
			OldHash: before.Hash,
			NewHash: afterRec.Hash,
			ModTime: afterRec.ModTime,
		})
	}

	// Sort by path for deterministic output.
	sort.Slice(results, func(i, j int) bool {
		return results[i].RelPath < results[j].RelPath
	})

	return results
}

// ── Event emission ──────────────────────────────────────────────────────

// SurfaceAndEmit detects file changes and emits surfaced events through the
// bus and persists artifacts/previews to the store. It is called from the
// ProcessExecutor's finish() after a successful run.
func SurfaceAndEmit(bus *events.Bus, writer store.Writer, snapshot *WorkdirSnapshot, run store.Run, recorder ArtifactSurfacedRecorder) {
	if snapshot == nil || bus == nil {
		return
	}

	surfaced := DetectSurfacedFiles(snapshot)
	if len(surfaced) == 0 {
		return
	}

	slog.Debug("surfacing: auto-detected file outputs",
		"runId", run.ID,
		"count", len(surfaced),
		"workDir", snapshot.Dir,
	)

	scope := map[string]any{
		"projectId": run.ProjectID,
		"threadId":  run.ThreadID,
		"runId":     run.ID,
	}

	for _, sf := range surfaced {
		switch sf.Kind {
		case surfacingKindPreview:
			emitSurfacedPreview(bus, writer, scope, run, sf, snapshot)
		case surfacingKindImage:
			emitSurfacedImage(bus, writer, scope, run, sf)
		case surfacingKindDeploy:
			emitSurfacedDeploy(bus, writer, scope, run, sf, snapshot)
		case surfacingKindArtifact:
			emitSurfacedArtifact(bus, writer, scope, run, sf, snapshot)
		}
		// Observability: log + counter per surfaced artifact.
		slog.Info("surfacing: artifact surfaced",
			"run_id", run.ID, "artifact_kind", string(sf.Kind), "path", sf.RelPath)
		if recorder != nil {
			recorder.RecordArtifactSurfaced(string(sf.Kind))
		}
	}
}
