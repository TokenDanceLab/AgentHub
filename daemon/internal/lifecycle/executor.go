package lifecycle

import "github.com/TokenDanceLab/AgentHub/daemon/internal/store"

// RunExecutor owns state transitions after a run has been queued by the API.
type RunExecutor interface {
	Start(run store.Run, ctx RunProcessContext) error

	// Cancel initiates graceful shutdown of a run.
	Cancel(runID string) CancelResult
}

type CancelResult struct {
	Run    store.Run
	Found  bool
	Status string
}
