package surfacing

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
	"github.com/stretchr/testify/require"
)

func writeLimitFile(t *testing.T, dir, rel string, data []byte) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, data, 0o600))
}

func TestUnchangedFilesBeyondCheckpointCapDoNotSurface(t *testing.T) {
	dir := t.TempDir()
	const total = 520
	for i := 0; i < total; i++ {
		writeLimitFile(t, dir, fmt.Sprintf("file-%04d.txt", i), []byte("unchanged"))
	}

	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)
	require.Len(t, snap.Files, total)
	require.Empty(t, snap.walk.truncatedAt)
	require.Empty(t, DetectSurfacedFiles(snap))

	checkpoint, _ := snap.CheckpointFiles()
	require.Len(t, checkpoint, maxSnapshotTotalFiles)
	for _, f := range checkpoint {
		require.LessOrEqual(t, len(f.Content), maxSnapshotFileBytes)
	}
}

func TestUnchangedFilesAcrossDigestBoundariesDoNotSurface(t *testing.T) {
	dir := t.TempDir()
	for _, size := range []int{
		maxSnapshotFileBytes + 1,
		192 * 1024,
		maxSurfacedFileBytes,
		maxSurfacedFileBytes + 1,
	} {
		name := fmt.Sprintf("sized-%d.txt", size)
		writeLimitFile(t, dir, name, bytes.Repeat([]byte("a"), size))
	}

	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)
	for path, rec := range snap.Files {
		require.LessOrEqual(t, len(rec.Content), maxSnapshotFileBytes, path)
	}
	require.Empty(t, DetectSurfacedFiles(snap))
}

func TestWalkOrderLessMatchesWalkDirTraversal(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"a/b/c.txt", "a/z.txt", "a.txt", "a-2/x.txt", "b.txt"} {
		writeLimitFile(t, dir, rel, []byte("x"))
	}
	var order []string
	scanWorkdir(dir, func(relPath, _ string, _ os.FileInfo) error {
		order = append(order, relPath)
		return nil
	})
	require.Equal(t, []string{"a/b/c.txt", "a/z.txt", "a-2/x.txt", "a.txt", "b.txt"}, order)
	for i := 0; i < len(order); i++ {
		for j := 0; j < len(order); j++ {
			require.Equal(t, i < j, walkOrderLess(order[i], order[j]), "%s vs %s", order[i], order[j])
		}
	}
}

func TestDetectsLaterFileEditAndRealCreationWithSameFileBudget(t *testing.T) {
	dir := t.TempDir()
	const total = 550
	for i := 0; i < total; i++ {
		writeLimitFile(t, dir, fmt.Sprintf("file-%04d.txt", i), []byte("original"))
	}
	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)

	later := "file-0540.txt"
	writeLimitFile(t, dir, later, []byte("changed"))
	require.NoError(t, os.Remove(filepath.Join(dir, "file-0001.txt")))
	writeLimitFile(t, dir, "zz-created.txt", []byte("new"))

	got := DetectSurfacedFiles(snap)
	require.Len(t, got, 2)
	byPath := make(map[string]SurfacedFile, len(got))
	for _, f := range got {
		byPath[f.RelPath] = f
	}
	require.Equal(t, "modified", byPath[later].Action)
	require.NotEmpty(t, byPath[later].OldHash)
	require.NotEqual(t, byPath[later].OldHash, byPath[later].NewHash)
	require.Equal(t, "created", byPath["zz-created.txt"].Action)
	require.Empty(t, byPath["zz-created.txt"].OldHash)
}

func TestDetectsModificationInTailOfDigestBudget(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte("a"), 192*1024)
	writeLimitFile(t, dir, "tail.txt", content)
	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)
	require.False(t, snap.Files["tail.txt"].ContentCaptured)

	mutated := append([]byte(nil), content...)
	mutated[150*1024] = 'b'
	writeLimitFile(t, dir, "tail.txt", mutated)

	got := DetectSurfacedFiles(snap)
	require.Len(t, got, 1)
	require.Equal(t, "tail.txt", got[0].RelPath)
	require.Equal(t, "modified", got[0].Action)
	require.Equal(t, string(mutated), got[0].Content)
}

func TestDetectsLargeFileTailEditAndAppendSize(t *testing.T) {
	dir := t.TempDir()
	large := bytes.Repeat([]byte("a"), 300*1024)
	writeLimitFile(t, dir, "bigtail.txt", large)
	writeLimitFile(t, dir, "bigappend.txt", large)
	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)
	require.Empty(t, DetectSurfacedFiles(snap))

	mutated := append([]byte(nil), large...)
	mutated[280*1024] = 'b'
	writeLimitFile(t, dir, "bigtail.txt", mutated)
	// The repeated tail bytes keep the digest identical; the size change is
	// what must expose the append.
	writeLimitFile(t, dir, "bigappend.txt", append(append([]byte(nil), large...), 'a'))

	got := DetectSurfacedFiles(snap)
	require.Len(t, got, 2)
	for _, f := range got {
		require.Equal(t, "modified", f.Action, f.RelPath)
	}
}

func TestTruncatedBaselineDoesNotHideEarlyNewFileOrBlameShiftedFile(t *testing.T) {
	dir := t.TempDir()
	total := maxWalkFiles + 10
	for i := 0; i < total; i++ {
		writeLimitFile(t, dir, fmt.Sprintf("f-%04d.txt", i), []byte("x"))
	}
	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)
	require.Len(t, snap.Files, maxWalkFiles)
	require.Equal(t, "f-2000.txt", snap.walk.truncatedAt)
	require.Empty(t, DetectSurfacedFiles(snap))

	// Removing an early file lets the first unscanned file shift into the
	// post-run budget. It existed before the run and must not surface.
	require.NoError(t, os.Remove(filepath.Join(dir, "f-0000.txt")))
	require.Empty(t, DetectSurfacedFiles(snap))

	// A new file ordered before the boundary could not have existed unseen in
	// the pre-run scan, so it must still surface.
	writeLimitFile(t, dir, "aaa-new.txt", []byte("new"))
	got := DetectSurfacedFiles(snap)
	require.Len(t, got, 1)
	require.Equal(t, "aaa-new.txt", got[0].RelPath)
	require.Equal(t, "created", got[0].Action)
}

func TestUnreadableEntryDoesNotHideOtherNewFiles(t *testing.T) {
	dir := t.TempDir()
	writeLimitFile(t, dir, "unreadable.txt", []byte("before"))
	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)

	// Simulate a pre-run read failure for one entry only.
	delete(snap.Files, "unreadable.txt")
	snap.walk.failed = []failedEntry{{path: "unreadable.txt"}}
	writeLimitFile(t, dir, "fresh.txt", []byte("new"))

	got := DetectSurfacedFiles(snap)
	require.Len(t, got, 1)
	require.Equal(t, "fresh.txt", got[0].RelPath)
	require.Equal(t, "created", got[0].Action)
}

func newSurfacingTestRun(t *testing.T) (*events.Bus, *store.Store, store.Run) {
	t.Helper()
	bus := events.NewBus(32)
	t.Cleanup(func() { _ = bus.Close() })
	repo := store.New()
	t.Cleanup(repo.Close)
	_, err := repo.CreateProject("proj-1", "test", "")
	require.NoError(t, err)
	_, err = repo.CreateThread("thread-1", "proj-1", "test", "", "", "")
	require.NoError(t, err)
	run, err := repo.CreateRun("run-1", "proj-1", "thread-1")
	require.NoError(t, err)
	return bus, repo, run
}

func TestModifiedLargeTextFileSkipsDiffWithoutBaselineContent(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte("a\n"), 96*1024) // 192 KiB
	writeLimitFile(t, dir, "large.txt", content)
	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)
	require.False(t, snap.Files["large.txt"].ContentCaptured)

	mutated := append([]byte(nil), content...)
	mutated[150*1024] = 'b'
	writeLimitFile(t, dir, "large.txt", mutated)

	bus, repo, run := newSurfacingTestRun(t)
	SurfaceAndEmit(bus, repo, snap, run, nil)
	frames, err := bus.RunEvents(run.ID)
	require.NoError(t, err)
	require.Len(t, frames, 1)
	require.Equal(t, BusEventSurfacedArtifact, frames[0].Type)
	payload, ok := frames[0].Payload.(map[string]any)
	require.True(t, ok)
	require.Equal(t, "modified", payload["action"])
}

func TestModifiedSmallTextFileStillEmitsDiff(t *testing.T) {
	dir := t.TempDir()
	writeLimitFile(t, dir, "note.txt", []byte("line1\nline2\nline3\n"))
	snap := TakeWorkdirSnapshot(dir)
	require.NotNil(t, snap)
	require.True(t, snap.Files["note.txt"].ContentCaptured)

	writeLimitFile(t, dir, "note.txt", []byte("line1\nchanged\nline3\n"))
	bus, repo, run := newSurfacingTestRun(t)
	SurfaceAndEmit(bus, repo, snap, run, nil)
	frames, err := bus.RunEvents(run.ID)
	require.NoError(t, err)

	var diff string
	for _, frame := range frames {
		if frame.Type != BusEventSurfacedDiff {
			continue
		}
		payload, ok := frame.Payload.(map[string]any)
		require.True(t, ok)
		diff, _ = payload["diff"].(string)
	}
	require.Contains(t, diff, "-line2")
	require.Contains(t, diff, "+changed")
}
