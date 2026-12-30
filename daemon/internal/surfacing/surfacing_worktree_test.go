package surfacing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/worktree"
)

func writeSurfacingFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestMainRepoSurfacingExcludesManagedWorktrees(t *testing.T) {
	repo := t.TempDir()
	writeSurfacingFixture(t, filepath.Join(repo, "README.md"), "# repo\n")
	managedDir := filepath.Join(repo, worktree.WorktreesDirName, "threadB")
	writeSurfacingFixture(t, filepath.Join(managedDir, "index.txt"), "before\n")

	snap := TakeWorkdirSnapshot(repo)
	if snap == nil {
		t.Fatal("snapshot is nil")
	}
	managedIndex := worktree.WorktreesDirName + "/threadB/index.txt"
	if _, ok := snap.Files[managedIndex]; ok {
		t.Fatalf("snapshot included managed worktree file %q", managedIndex)
	}
	checkpoint, _ := snap.CheckpointFiles()
	if len(checkpoint) != 1 || checkpoint[0].Path != "README.md" {
		t.Fatalf("checkpoint = %+v, want only README.md", checkpoint)
	}

	writeSurfacingFixture(t, filepath.Join(managedDir, "index.txt"), "after\n")
	writeSurfacingFixture(t, filepath.Join(managedDir, "preview.html"), "<html></html>")
	writeSurfacingFixture(t, filepath.Join(repo, "report.md"), "# report\n")
	writeSurfacingFixture(t, filepath.Join(repo, "worktrees", "threadC", "index.txt"), "normal\n")

	surfaced := DetectSurfacedFiles(snap)
	gotPaths := make([]string, 0, len(surfaced))
	for _, sf := range surfaced {
		gotPaths = append(gotPaths, sf.RelPath)
		if strings.HasPrefix(sf.RelPath, worktree.WorktreesDirName+"/") {
			t.Errorf("surfaced file from managed worktree: %q", sf.RelPath)
		}
	}
	wantPaths := []string{"report.md", "worktrees/threadC/index.txt"}
	if strings.Join(gotPaths, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("surfaced paths = %v, want %v", gotPaths, wantPaths)
	}

	bus := events.NewBus(16)
	defer bus.Close()
	repoStore := store.New()
	defer repoStore.Close()
	if _, err := repoStore.CreateProject("proj-1", "test", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := repoStore.CreateThread("thread-1", "proj-1", "test", "", "", ""); err != nil {
		t.Fatal(err)
	}
	run, err := repoStore.CreateRun("run-1", "proj-1", "thread-1")
	if err != nil {
		t.Fatal(err)
	}
	SurfaceAndEmit(bus, repoStore, snap, run, nil)

	artifacts := repoStore.ListArtifacts(run.ID)
	artifactPaths := make([]string, 0, len(artifacts))
	for _, artifact := range artifacts {
		artifactPaths = append(artifactPaths, artifact.Path)
		if strings.HasPrefix(artifact.Path, worktree.WorktreesDirName+"/") {
			t.Errorf("persisted artifact from managed worktree: %q", artifact.Path)
		}
	}
	if strings.Join(artifactPaths, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("artifact paths = %v, want %v", artifactPaths, wantPaths)
	}
	if previews := repoStore.ListPreviews(run.ID); len(previews) != 0 {
		t.Fatalf("previews = %+v, want none from managed worktree", previews)
	}
}

func TestSurfacingDirectlyInIsolatedWorktreeCapturesChanges(t *testing.T) {
	repo := t.TempDir()
	checkout := filepath.Join(repo, worktree.WorktreesDirName, "threadB")
	writeSurfacingFixture(t, filepath.Join(checkout, "index.txt"), "before\n")

	snap := TakeWorkdirSnapshot(checkout)
	if snap == nil {
		t.Fatal("snapshot is nil")
	}
	if _, ok := snap.Files["index.txt"]; !ok {
		t.Fatal("snapshot omitted index.txt from isolated checkout")
	}

	writeSurfacingFixture(t, filepath.Join(checkout, "index.txt"), "after\n")
	writeSurfacingFixture(t, filepath.Join(checkout, "notes", "report.md"), "# report\n")

	surfaced := DetectSurfacedFiles(snap)
	gotPaths := make([]string, 0, len(surfaced))
	for _, sf := range surfaced {
		gotPaths = append(gotPaths, sf.RelPath)
	}
	wantPaths := []string{"index.txt", "notes/report.md"}
	if strings.Join(gotPaths, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("surfaced paths = %v, want %v", gotPaths, wantPaths)
	}
}
