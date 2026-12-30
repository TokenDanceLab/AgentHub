package lifecycle

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
	"github.com/TokenDanceLab/AgentHub/pkg/safego"
)

// startInProcessAdapter returns a startedProcess sentinel after the normal
// pre-start audit and status transition, skipping child-process creation.
func (e *ProcessExecutor) startInProcessAdapter(
	ctx context.Context,
	run store.Run,
	workDir string,
	adapterLabel string,
	recordStart bool,
	runStartTime *time.Time,
) (*startedProcess, error) {
	info, statErr := os.Stat(workDir)
	if err := validateConfiguredWorkDir(workDir, info, statErr); err != nil {
		e.publishFailed(run, err)
		return nil, err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		e.publishCancelled(run)
		return nil, ctxErr
	}

	e.recordRunStarted(run, workDir, adapterLabel, recordStart, runStartTime)
	return &startedProcess{
		subprocessStart: time.Now(),
		workDir:         workDir,
		hasAdapter:      true,
	}, nil
}

// recordRunStarted is the shared started transition for process-backed and
// in-process adapters.
func (e *ProcessExecutor) recordRunStarted(
	run store.Run,
	workDir string,
	adapterLabel string,
	recordStart bool,
	runStartTime *time.Time,
) {
	if recordStart {
		e.metrics.RecordRunStart(adapterLabel)
		*runStartTime = time.Now()
	}
	if workDir != "" {
		if _, ok := e.store.SetRunWorkDir(run.ID, workDir); !ok {
			slog.Warn("executor.run.workdir_record_failed", "runId", run.ID, "workDir", workDir)
		}
	}
	started, ok := e.store.SetRunStatusIf(run.ID, "started", "queued")
	if ok {
		e.bus.Publish("run.started", runScope(started), RunResponse(started))
		e.fireHubAck(run.ID)
	}
	e.checkPersistError(run.ID)
}

// collectInProcessOutput runs the existing structured-output pipeline without
// subprocess stdout, stderr, stdin, or wait handling.
func (e *ProcessExecutor) collectInProcessOutput(
	ctx context.Context,
	run store.Run,
	runCtx RunProcessContext,
	adapter adapters.AgentAdapter,
) error {
	parserCtx := withParserContextValues(ctx, runCtx)
	var wg sync.WaitGroup
	var parseErr error
	wg.Add(1)
	safego.SafeGo("publishStructuredOutput", func() {
		e.publishStructuredOutput(&wg, run, bytes.NewReader(nil), io.Discard, adapter, parserCtx, &parseErr)
	})
	wg.Wait()
	return parseErr
}
