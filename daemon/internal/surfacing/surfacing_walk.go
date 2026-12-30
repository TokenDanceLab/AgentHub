package surfacing

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var errReadLimitExceeded = errors.New("surfacing: file exceeds read limit")

var copyBufferPool = sync.Pool{
	New: func() any {
		buf := make([]byte, 32*1024)
		return &buf
	},
}

type failedEntry struct {
	path string
	dir  bool
}

type walkOutcome struct {
	truncatedAt string
	failed      []failedEntry
	failedAll   bool
}

// scanWorkdir is the bounded walk shared by pre-run snapshots and post-run
// detection. Keeping directory filters, depth, binary skips and the file
// budget in one place ensures both scans observe the same boundary.
func scanWorkdir(dir string, visit func(relPath, absPath string, info os.FileInfo) error) walkOutcome {
	var outcome walkOutcome
	visited := 0
	recordFailure := func(path string, isDir bool) {
		rel, relErr := filepath.Rel(dir, path)
		if relErr != nil || rel == "" || rel == "." {
			outcome.failedAll = true
			return
		}
		outcome.failed = append(outcome.failed, failedEntry{path: filepath.ToSlash(rel), dir: isDir})
	}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Skip inaccessible entries; do not abort the walk.
			if d != nil && d.IsDir() {
				recordFailure(path, true)
				return filepath.SkipDir
			}
			recordFailure(path, false)
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			// Guard against excessive depth.
			if rel, relErr := filepath.Rel(dir, path); relErr == nil {
				depth := strings.Count(rel, string(filepath.Separator)) + 1
				if depth > maxWalkDepth {
					return filepath.SkipDir
				}
			}
			return nil
		}

		relPath, err := filepath.Rel(dir, path)
		if err != nil || relPath == "" || relPath == "." {
			outcome.failedAll = true
			return nil
		}
		relPath = filepath.ToSlash(relPath)

		// Skip binary artifacts (executables, DBs, archives, backups).
		if isBinaryArtifact(relPath) {
			return nil
		}

		fi, err := d.Info()
		if err != nil {
			recordFailure(path, false)
			return nil
		}
		if !fi.Mode().IsRegular() {
			return nil
		}

		// Guard against excessive file count.
		if visited >= maxWalkFiles {
			outcome.truncatedAt = relPath
			return filepath.SkipAll
		}

		visited++
		if err := visit(relPath, path, fi); err != nil {
			recordFailure(path, false)
		}
		return nil
	})
	return outcome
}

// unknownBaseline reports whether a post-run path absent from the snapshot
// could have existed before the run. Truncation only makes paths at or after
// the recorded walk boundary unknown, so genuinely new files ordered before
// the boundary still surface. Read failures only cover the affected path or
// directory prefix.
func (o walkOutcome) unknownBaseline(relPath string) bool {
	if o.failedAll {
		return true
	}
	for _, f := range o.failed {
		if f.dir && strings.HasPrefix(relPath, f.path+"/") {
			return true
		}
		if !f.dir && relPath == f.path {
			return true
		}
	}
	return o.truncatedAt != "" && !walkOrderLess(relPath, o.truncatedAt)
}

// walkOrderLess compares two slash-separated relative paths using
// filepath.WalkDir's traversal order: depth-first over lexically sorted
// directory entries. That order equals lexicographic comparison of path
// component sequences.
func walkOrderLess(a, b string) bool {
	ac := strings.Split(a, "/")
	bc := strings.Split(b, "/")
	for i := 0; i < len(ac) && i < len(bc); i++ {
		if ac[i] != bc[i] {
			return ac[i] < bc[i]
		}
	}
	return len(ac) < len(bc)
}

func walkCurrentState(dir string) map[string]fileRecord {
	result := make(map[string]fileRecord)
	_ = scanWorkdir(dir, func(relPath, absPath string, fi os.FileInfo) error {
		rec, err := captureFileRecord(absPath, relPath, fi, 0)
		if err != nil {
			return err
		}
		result[relPath] = rec
		return nil
	})
	return result
}

// copyBounded streams src into dst through a pooled buffer, reading at most
// limit bytes.
func copyBounded(dst io.Writer, src io.Reader, limit int64) error {
	buf := copyBufferPool.Get().(*[]byte)
	defer copyBufferPool.Put(buf)
	_, err := io.CopyBuffer(dst, io.LimitReader(src, limit), *buf)
	return err
}

// captureFileRecord reads one file with bounded I/O. Both pre- and post-run
// scans use the same digest: files up to maxSurfacedFileBytes are hashed in
// full; larger files hash the first and last half of that budget so tail
// edits stay observable without growing per-file IO. When contentMaxBytes > 0
// and the file is complete text within that limit, the content is retained
// alongside the digest (used for checkpoints and diffs).
func captureFileRecord(absPath, relPath string, fi os.FileInfo, contentMaxBytes int64) (fileRecord, error) {
	rec := fileRecord{
		Size:    fi.Size(),
		ModTime: fi.ModTime(),
	}

	// #nosec G304 -- path comes from walking the user's own run workdir
	f, err := os.Open(absPath)
	if err != nil {
		return rec, err
	}
	defer f.Close()

	if contentMaxBytes > 0 && isTextFilePath(relPath) && fi.Size() <= contentMaxBytes {
		data, err := io.ReadAll(io.LimitReader(f, contentMaxBytes+1))
		if err != nil {
			return rec, err
		}
		if int64(len(data)) <= contentMaxBytes {
			sum := sha256.Sum256(data)
			rec.Hash = hex.EncodeToString(sum[:])
			rec.Content = string(data)
			rec.ContentCaptured = true
			return rec, nil
		}
		// The file grew while being read; rewind and stream the digest.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return rec, err
		}
	}

	h := sha256.New()
	if rec.Size <= maxSurfacedFileBytes {
		if err := copyBounded(h, f, maxSurfacedFileBytes); err != nil {
			return rec, err
		}
		rec.Hash = hex.EncodeToString(h.Sum(nil))
		return rec, nil
	}

	const halfWindow = maxSurfacedFileBytes / 2
	if err := copyBounded(h, f, halfWindow); err != nil {
		return rec, err
	}
	if rec.Size > halfWindow {
		if _, err := f.Seek(rec.Size-halfWindow, io.SeekStart); err != nil {
			return rec, err
		}
		if err := copyBounded(h, f, halfWindow); err != nil {
			return rec, err
		}
	}
	rec.Hash = hex.EncodeToString(h.Sum(nil))
	return rec, nil
}

// readFileBounded reads a complete file up to limit bytes and fails rather
// than returning silently truncated content.
func readFileBounded(absPath string, limit int64) ([]byte, error) {
	// #nosec G304 -- path comes from walking the user's own run workdir
	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errReadLimitExceeded
	}
	return data, nil
}
