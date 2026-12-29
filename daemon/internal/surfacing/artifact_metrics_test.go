package surfacing

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
	"github.com/stretchr/testify/require"
)

type stubArtifactRecorder struct {
	kinds []string
}

func (s *stubArtifactRecorder) RecordArtifactSurfaced(k string) {
	s.kinds = append(s.kinds, k)
}

func TestSurfaceAndEmitRecordsWithRunRecorder(t *testing.T) {
	dir := t.TempDir()
	snap := TakeWorkdirSnapshot(dir)
	for _, name := range []string{"index.html", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	bus := events.NewBus(16)
	defer bus.Close()
	repo := store.New()
	defer repo.Close()
	_, err := repo.CreateProject("proj-1", "test", "")
	require.NoError(t, err)
	_, err = repo.CreateThread("thread-1", "proj-1", "test", "", "", "")
	require.NoError(t, err)
	run, err := repo.CreateRun("run-1", "proj-1", "thread-1")
	require.NoError(t, err)
	stub := &stubArtifactRecorder{}
	SurfaceAndEmit(bus, repo, snap, run, stub)
	require.ElementsMatch(t, []string{"preview", "artifact"}, stub.kinds)
}

func TestNewArtifactSurfacedRecorderNilSafe(t *testing.T) {
	r := NewArtifactSurfacedRecorder(nil)
	if r != nil {
		t.Fatal("expected nil for nil metrics")
	}
}
