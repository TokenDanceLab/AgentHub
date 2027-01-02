package app

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func (s *Service) StartRun(ctx context.Context, in domain.StartRunInput) (domain.Run, error) {
	if strings.TrimSpace(in.ThreadID) == "" {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id and harness_id are required")
	}
	unlock := s.lockThread(in.ThreadID)
	defer unlock()
	return s.startRunLocked(ctx, in)
}

func (s *Service) startRunLocked(ctx context.Context, in domain.StartRunInput) (domain.Run, error) {
	if strings.TrimSpace(in.HarnessID) == "" {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id and harness_id are required")
	}
	profile, ok := s.harnesses.Get(in.HarnessID)
	if !ok {
		return domain.Run{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness "+in.HarnessID)
	}
	thread, err := s.store.GetIdleThread(ctx, in.ThreadID)
	if err != nil {
		return domain.Run{}, err
	}
	willNativeResume, err := s.willNativeResume(ctx, thread.ThreadID, in.HarnessID, profile, in.ResumeSession)
	if err != nil {
		return domain.Run{}, err
	}
	preamble, err := s.resolveContextRefs(ctx, thread, in.ContextRefs)
	if err != nil {
		return domain.Run{}, err
	}
	if in.ResumeSession && !willNativeResume {
		handoff, handoffErr := s.buildHandoffContext(ctx, thread, defaultTransferMaxRunes)
		if handoffErr != nil {
			return domain.Run{}, handoffErr
		}
		switch {
		case handoff != "":
			preamble = joinPreambles(handoff, preamble)
		case thread.OriginKind == "fork" && strings.TrimSpace(thread.ParentThreadID) != "":
			forked, forkErr := s.buildForkPrefixContext(ctx, thread.ParentThreadID, thread.ForkAfterRunID, defaultTransferMaxRunes)
			if forkErr != nil {
				return domain.Run{}, forkErr
			}
			preamble = joinPreambles(forked, preamble)
		default:
			if !profile.Capabilities.SessionResume {
				return domain.Run{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "Session continuation is disabled for this runner. Start a new session.")
			}
			return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "no resumable session for this thread and runner; start a new session")
		}
	}
	runtimeMode := cmp.Or(in.RuntimeMode, thread.RuntimeMode, domain.RuntimeModeAutoEdit)
	model := cmp.Or(strings.TrimSpace(in.Model), thread.Model)
	effort := cmp.Or(strings.TrimSpace(in.ReasoningEffort), thread.ReasoningEffort)
	if (in.RuntimeMode != "" && in.RuntimeMode != thread.RuntimeMode) ||
		(strings.TrimSpace(in.Model) != "" && model != thread.Model) ||
		(strings.TrimSpace(in.ReasoningEffort) != "" && effort != thread.ReasoningEffort) {
		thread.RuntimeMode = runtimeMode
		thread.Model = model
		thread.ReasoningEffort = effort
		thread.UpdatedAt = domain.NowMillis()
		_ = s.store.UpdateThread(ctx, thread)
	}
	create := s.store.CreateRun
	if willNativeResume {
		create = s.store.CreateResumedRun
	}
	now := domain.NowMillis()
	startedAt := now
	run, err := create(ctx, domain.Run{
		RunID:           domain.NewUUIDv7(),
		ThreadID:        thread.ThreadID,
		WorkspacePath:   thread.WorkspacePath,
		Kind:            domain.RunKindAgent,
		HarnessID:       in.HarnessID,
		Model:           model,
		ReasoningEffort: effort,
		Instruction:     in.Instruction,
		State:           domain.RunStateRunning,
		ResourceState:   domain.ResourceStateActive,
		CreatedAt:       now,
		StartedAt:       &startedAt,
	})
	if err != nil {
		return domain.Run{}, err
	}

	runCtx, cancel := context.WithCancel(context.Background())
	sink := &runSink{svc: s, threadID: thread.ThreadID, runID: run.RunID, harnessID: run.HarnessID, canResume: profile.Capabilities.SessionResume, discardUnfinishedTurn: in.DiscardUnfinishedTurn}
	s.runsMu.Lock()
	s.runs[run.RunID] = activeRun{cancel: cancel, harness: run.HarnessID, output: sink}
	s.runsMu.Unlock()

	s.publish(domain.LiveEvent{Kind: "change", EventType: "run.started", ThreadID: thread.ThreadID, RunID: run.RunID})

	prompt := composeRunPrompt(preamble, run.Instruction)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.releaseRun(run.RunID, cancel)
		s.executeAgentRun(runCtx, thread, runtimeMode, run, prompt, sink)
	}()
	return run, nil
}

// willNativeResume reports whether a resume request can reuse a session from
// the same harness. Session refs are never carried across different harnesses.
func (s *Service) willNativeResume(ctx context.Context, threadID, harnessID string, profile domain.HarnessProfile, resume bool) (bool, error) {
	if !resume || !profile.Capabilities.SessionResume {
		return false, nil
	}
	runs, err := s.store.ListRunsByThread(ctx, threadID)
	if err != nil {
		return false, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Kind != domain.RunKindAgent || run.HarnessID != harnessID {
			continue
		}
		return run.HarnessSessionRef != nil && strings.TrimSpace(*run.HarnessSessionRef) != "", nil
	}
	return false, nil
}

func (s *Service) executeAgentRun(ctx context.Context, thread domain.Thread, runtimeMode domain.RuntimeMode, run domain.Run, prompt string, sink *runSink) {
	var resumeID string
	if run.HarnessSessionRef != nil {
		resumeID = *run.HarnessSessionRef
	}
	profile, _ := s.harnesses.Get(run.HarnessID)
	req := domain.TurnRequest{
		Owner:                 domain.RunIdentity{ThreadID: thread.ThreadID, RunID: run.RunID, Attempt: run.Attempt},
		ProjectID:             thread.ProjectID,
		WorkspacePath:         thread.WorkspacePath,
		ReadOnlyRoots:         s.attachmentReadRoots(thread.ThreadID, thread.ProjectID),
		Instruction:           prompt,
		ResumeSessionID:       resumeID,
		SessionDir:            s.harnessSessionDir(run.HarnessID),
		RuntimeMode:           runtimeMode,
		Model:                 run.Model,
		ReasoningEffort:       run.ReasoningEffort,
		DiscardUnfinishedTurn: sink.discardUnfinishedTurn,
	}
	var res domain.TurnResult
	var err error
	spec, specErr := s.buildSessionSpec(ctx, thread, profile, runtimeMode, run.Instruction, sink)
	if specErr != nil {
		err = specErr
		res = domain.TurnResult{Quiescent: true}
	} else if setupErr := s.maybeRunWorktreeSetup(ctx, thread, run, sink); setupErr != nil {
		err = setupErr
		res = domain.TurnResult{Quiescent: true}
	} else {
		req.Session = spec
		res, err = s.harnesses.RunTurn(ctx, run.HarnessID, req, sink)
	}
	output := sink.finish(err != nil || ctx.Err() != nil)

	finished := domain.NowMillis()
	next := domain.Run{
		State:         domain.RunStateCompleted,
		ResourceState: domain.ResourceStateQuiescent,
		FinishedAt:    &finished,
	}
	if sink.canResume && res.SessionResume && res.SessionID != "" && sink.Redact(res.SessionID) == res.SessionID {
		sid := res.SessionID
		next.HarnessSessionRef = &sid
	} else if err != nil && res.SessionID == "" && resumeID != "" && sink.Redact(resumeID) == resumeID {
		next.HarnessSessionRef = &resumeID
	}
	if !res.Quiescent {
		next.ResourceState = domain.ResourceStateDraining
		if err == nil {
			err = domain.NewError(domain.ErrCodeProcessTreeUnconfirmed, "could not confirm the agent process exited")
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			next.State = domain.RunStateCancelled
		} else {
			next.State = domain.RunStateFailed
			code := string(cmp.Or(domain.CodeOf(err), domain.ErrCodeHarnessUnavailable))
			msg := sink.Redact(err.Error())
			next.ErrorCode = &code
			next.ErrorMessage = &msg
		}
	}

	unlock := s.lockThread(thread.ThreadID)
	var capture *domain.Revision
	if next.State == domain.RunStateCompleted && thread.EnvMode == domain.EnvModeWorktree {
		captureCtx, stop := context.WithTimeout(ctx, 30*time.Second)
		rev, changed, captureErr := s.prepareRevision(captureCtx, thread, domain.RevisionSourceRun, &run.RunID)
		stop()
		switch {
		case ctx.Err() != nil:
			next.State = domain.RunStateCancelled
		case captureErr != nil:
			failCapture(&next, captureErr)
		case changed:
			capture = &rev
		}
	}
	transCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	saved := s.saveAgentResult(transCtx, run, next, output, capture)
	unlock()
	if saved && next.State == domain.RunStateCompleted && next.ResourceState == domain.ResourceStateQuiescent {
		s.dispatchNextQueued(thread.ThreadID)
	}
	if saved && next.State.IsTerminal() {
		settleCtx, settleCancel := context.WithTimeout(context.Background(), wakeupCheckTimeout)
		s.onDelegatedChildSettled(settleCtx, thread, run)
		settleCancel()
	}
}

func failCapture(next *domain.Run, cause error) {
	action := "Check the worktree and available storage"
	switch domain.CodeOf(cause) {
	case domain.ErrCodeSnapshotTooLarge:
		action = "Exclude oversized files from the change"
	case domain.ErrCodeThreadBusy:
		action = "Wait for workspace edits to finish"
	case domain.ErrCodeUnsupportedSnapshot, domain.ErrCodePathDenied:
		action = "Check file paths, links and the Git index"
	}
	next.State = domain.RunStateFailed
	next.ErrorCode = new("REVISION_CAPTURE_FAILED")
	next.ErrorMessage = new("The agent finished, but no snapshot was saved. " + action + ".")
}

func (s *Service) CancelRun(ctx context.Context, runID string) error {
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	active := s.activeRun(runID)
	if active.pending != nil {
		unlock := s.lockThread(run.ThreadID)
		defer unlock()
		return s.recordFailure(ctx, runID, *active.pending)
	}
	if active.harness != "" {
		_ = s.harnesses.Cancel(ctx, active.harness, domain.RunIdentity{ThreadID: run.ThreadID, RunID: run.RunID, Attempt: run.Attempt})
	}
	if active.cancel != nil {
		active.cancel()
	}
	return nil
}
