package app

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

func (s *Service) GetLiveDiff(ctx context.Context, threadID, repoRelPath, cursor string) (domain.LiveDiffResult, error) {
	thread, err := s.store.GetThread(ctx, threadID)
	if err != nil {
		return domain.LiveDiffResult{}, err
	}
	baseCommit := ""
	if thread.EnvMode == domain.EnvModeWorktree && repoRelPath == "" {
		baseCommit = thread.BaseCommit
	}
	return s.adapter.LiveDiff(ctx, domain.LiveDiffRequest{
		ThreadID:      thread.ThreadID,
		WorkspacePath: thread.WorkspacePath,
		RepoRelPath:   repoRelPath,
		BaseCommit:    baseCommit,
		Cursor:        cursor,
	})
}

func (s *Service) CaptureRevision(ctx context.Context, threadID string) (domain.Revision, error) {
	thread, unlock, err := s.acquireReview(ctx, threadID)
	if err != nil {
		return domain.Revision{}, err
	}
	defer unlock()
	return s.captureRevisionInternal(ctx, thread, domain.RevisionSourceSubmit)
}

func (s *Service) prepareRevision(ctx context.Context, thread domain.Thread, source domain.RevisionSource, sourceRunID *string) (domain.Revision, bool, error) {
	ref, _, err := s.threadRef(ctx, thread)
	if err != nil {
		return domain.Revision{}, false, err
	}
	snap, err := s.adapter.ComputeRevision(ctx, ref)
	if err != nil {
		return domain.Revision{}, false, err
	}
	active, err := s.store.GetActiveRevision(ctx, thread.ThreadID)
	switch {
	case domain.HasCode(err, domain.ErrCodeNotFound):
		if source == domain.RevisionSourceRun && snap.Summary.FilesChanged == 0 {
			return domain.Revision{}, false, nil
		}
	case err != nil:
		return domain.Revision{}, false, err
	case active.ContentDigest == snap.ContentDigest:
		return active, false, nil
	}
	return domain.Revision{
		RevisionID:      domain.NewUUIDv7(),
		ThreadID:        thread.ThreadID,
		Source:          source,
		SourceRunID:     sourceRunID,
		BaseCommit:      snap.BaseCommit,
		HeadCommit:      snap.HeadCommit,
		ContentDigest:   snap.ContentDigest,
		DiffSummaryJSON: cmp.Or(snap.DiffSummaryJSON, "{}"),
		State:           domain.RevisionStateDraft,
		CreatedAt:       domain.NowMillis(),
	}, true, nil
}

func (s *Service) captureRevisionInternal(ctx context.Context, thread domain.Thread, source domain.RevisionSource) (domain.Revision, error) {
	rev, changed, err := s.prepareRevision(ctx, thread, source, nil)
	if err != nil {
		return domain.Revision{}, err
	}
	if !changed {
		if err := s.store.ConfirmRevision(ctx, rev.RevisionID, rev.ContentDigest); err != nil {
			return domain.Revision{}, err
		}
		s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.confirmed", ThreadID: thread.ThreadID})
		return rev, nil
	}
	rev, err = s.store.CaptureRevision(ctx, rev)
	if err != nil {
		return domain.Revision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.captured", ThreadID: thread.ThreadID})
	return rev, nil
}

func (s *Service) inspectRevision(ctx context.Context, thread domain.Thread, revID, expectedDigest string) (domain.Revision, *domain.Revision, error) {
	if !domain.IsValidDigest(expectedDigest) {
		return domain.Revision{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "invalid expected_revision_digest")
	}
	ref, _, err := s.threadRef(ctx, thread)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	snap, err := s.adapter.ComputeRevision(ctx, ref)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	active, err := s.store.GetActiveRevision(ctx, thread.ThreadID)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	if snap.ContentDigest != active.ContentDigest {
		return active, &domain.Revision{
			RevisionID:      domain.NewUUIDv7(),
			ThreadID:        thread.ThreadID,
			Source:          domain.RevisionSourceSubmit,
			BaseCommit:      snap.BaseCommit,
			HeadCommit:      snap.HeadCommit,
			ContentDigest:   snap.ContentDigest,
			DiffSummaryJSON: cmp.Or(snap.DiffSummaryJSON, "{}"),
			State:           domain.RevisionStateDraft,
			CreatedAt:       domain.NowMillis(),
		}, nil
	}
	if active.RevisionID != revID || active.ContentDigest != expectedDigest {
		return domain.Revision{}, nil, &domain.Error{
			Code:    domain.ErrCodeStaleRevision,
			Message: "request targets a superseded revision",
			Details: map[string]any{
				"revision_id":         revID,
				"current_revision_id": active.RevisionID,
				"expected_digest":     expectedDigest,
				"actual_digest":       active.ContentDigest,
			},
		}
	}
	return active, nil, nil
}

func (s *Service) verifyFresh(ctx context.Context, thread domain.Thread, revID, expectedDigest string) (domain.Revision, error) {
	active, drift, err := s.inspectRevision(ctx, thread, revID, expectedDigest)
	if err != nil || drift == nil {
		return active, err
	}
	nextRev, err := s.store.CaptureRevision(ctx, *drift)
	if err != nil {
		return domain.Revision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.stale", ThreadID: thread.ThreadID})
	return domain.Revision{}, &domain.Error{
		Code:    domain.ErrCodeStaleRevision,
		Message: "worktree modified since revision was captured",
		Details: map[string]any{
			"revision_id":         revID,
			"current_revision_id": nextRev.RevisionID,
			"expected_digest":     expectedDigest,
			"actual_digest":       nextRev.ContentDigest,
		},
	}
}

func (s *Service) SyncBase(ctx context.Context, threadID string) (domain.Revision, error) {
	thread, unlock, err := s.acquireReview(ctx, threadID)
	if err != nil {
		return domain.Revision{}, err
	}
	defer unlock()
	ref, _, err := s.threadRef(ctx, thread)
	if err != nil {
		return domain.Revision{}, err
	}
	newBase, err := s.adapter.SyncBase(ctx, ref, thread.TargetBranch)
	if err != nil {
		return domain.Revision{}, err
	}
	if err := s.store.UpdateThreadBaseCommit(ctx, thread.ThreadID, newBase, domain.NowMillis()); err != nil {
		return domain.Revision{}, err
	}
	thread.BaseCommit = newBase
	return s.captureRevisionInternal(ctx, thread, domain.RevisionSourceSyncBase)
}

func (s *Service) GetRevisionDiff(ctx context.Context, req domain.DiffRequest) (domain.RevisionDiff, error) {
	rev, err := s.store.GetRevision(ctx, req.RevisionID)
	if err != nil {
		return domain.RevisionDiff{}, err
	}
	if req.ContentDigest != "" && req.ContentDigest != rev.ContentDigest {
		return domain.RevisionDiff{}, domain.NewError(domain.ErrCodeStaleRevision, "revision digest mismatch")
	}
	req.ThreadID = rev.ThreadID
	req.ContentDigest = rev.ContentDigest
	return s.adapter.DiffRevision(ctx, req)
}

func (s *Service) DecideInteraction(ctx context.Context, in domain.DecideInteractionInput) error {
	comment := ""
	if in.Decision == domain.InteractionStateRejected {
		comment = strings.TrimSpace(in.Comment)
	}
	decision := map[string]any{}
	switch in.Decision {
	case domain.InteractionStateApprovedOnce, domain.InteractionStateApprovedForRun:
		decision["allow"] = true
		if in.RememberForProject {
			decision["remember_for_project"] = true
		}
	case domain.InteractionStateAnswered:
		decision["answer"] = in.Answer
	default:
		decision["allow"] = false
		if comment != "" {
			decision["comment"] = comment
		}
	}
	raw, err := json.Marshal(decision)
	if err != nil {
		return domain.NewError(domain.ErrCodeInvalidRequest, "invalid interaction decision")
	}
	var queued *domain.QueuedTurn
	if comment != "" {
		run, err := s.store.GetRun(ctx, in.RunID)
		if err != nil {
			return err
		}
		unlock := s.lockThread(run.ThreadID)
		defer unlock()
		thread, err := s.store.GetThread(ctx, run.ThreadID)
		if err != nil {
			return err
		}
		item, err := s.enqueueRejectionFeedbackLocked(ctx, thread, run, comment)
		if err != nil {
			return err
		}
		queued = &item
		s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: run.ThreadID})
	}
	if err := s.broker.Decide(ctx, in.InteractionID, in.RunID, in.Decision, string(raw), harness.WithRememberForProject(in.RememberForProject)); err != nil {
		if queued != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = s.store.DeleteQueuedTurn(cleanup, queued.ThreadID, queued.QueueID)
			cancel()
			s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: queued.ThreadID})
		}
		return err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "interaction.decided", RunID: in.RunID})
	return nil
}

func (s *Service) enqueueRejectionFeedbackLocked(ctx context.Context, thread domain.Thread, run domain.Run, comment string) (domain.QueuedTurn, error) {
	runtimeMode := thread.RuntimeMode
	if runtimeMode != domain.RuntimeModeSupervised && runtimeMode != domain.RuntimeModeAutoEdit && runtimeMode != domain.RuntimeModeFullAccess {
		runtimeMode = domain.RuntimeModeAutoEdit
	}
	resume := false
	if run.HarnessSessionRef != nil && *run.HarnessSessionRef != "" {
		if profile, ok := s.harnesses.Get(run.HarnessID); ok && profile.Capabilities.SessionResume {
			resume = true
		}
	}
	item, err := s.store.EnqueueTurn(ctx, domain.QueuedTurn{
		QueueID:         domain.NewUUIDv7(),
		ThreadID:        thread.ThreadID,
		HarnessID:       run.HarnessID,
		Model:           run.Model,
		ReasoningEffort: run.ReasoningEffort,
		RuntimeMode:     runtimeMode,
		ResumeSession:   resume,
		Instruction:     comment,
		CreatedAt:       domain.NowMillis(),
	})
	if err != nil {
		return domain.QueuedTurn{}, err
	}
	return item, nil
}

func (s *Service) resolveCheckTemplate(ctx context.Context, project domain.Project, name string) (CheckTemplate, error) {
	if project.Config != nil {
		for _, cfg := range project.Config.Checks {
			if cfg.Name != name {
				continue
			}
			if !cfg.Approved {
				return CheckTemplate{}, domain.NewError(domain.ErrCodeCommandApprovalRequired, "approve project check command before running it")
			}
			timeout := 5 * time.Minute
			if cfg.TimeoutSeconds > 0 {
				timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
			}
			return CheckTemplate{
				Name:       cfg.Name,
				Executable: cfg.Command[0],
				Args:       cfg.Command[1:],
				Timeout:    timeout,
			}, nil
		}
	}
	if tmpl, ok := s.checks[name]; ok {
		return tmpl, nil
	}
	return CheckTemplate{}, domain.NewError(domain.ErrCodeInvalidRequest, "unknown check template "+name)
}

func (s *Service) StartCheck(ctx context.Context, in domain.StartCheckInput) (domain.Check, error) {
	unlock := s.lockThread(in.ThreadID)
	defer unlock()
	thread, err := s.store.GetThreadForCheck(ctx, in.ThreadID)
	if err != nil {
		return domain.Check{}, err
	}
	project, err := s.store.GetProject(ctx, thread.ProjectID)
	if err != nil {
		return domain.Check{}, err
	}
	project = s.hydrateProject(ctx, project)
	tmpl, err := s.resolveCheckTemplate(ctx, project, in.CheckName)
	if err != nil {
		return domain.Check{}, err
	}

	var rev domain.Revision
	if in.RevisionID == "" {
		rev, err = s.captureRevisionInternal(ctx, thread, domain.RevisionSourceSubmit)
		if err != nil {
			return domain.Check{}, err
		}
	} else {
		rev, err = s.verifyFresh(ctx, thread, in.RevisionID, in.ExpectedRevisionDigest)
		if err != nil {
			return domain.Check{}, err
		}
	}
	now := domain.NowMillis()
	startedAt := now
	checkRun := domain.Run{
		RunID:         domain.NewUUIDv7(),
		ThreadID:      thread.ThreadID,
		WorkspacePath: thread.WorkspacePath,
		Kind:          domain.RunKindCheck,
		HarnessID:     "check:" + tmpl.Name,
		Instruction:   tmpl.Name,
		State:         domain.RunStateRunning,
		ResourceState: domain.ResourceStateActive,
		CreatedAt:     now,
		StartedAt:     &startedAt,
	}
	chk := domain.Check{
		CheckID:       domain.NewUUIDv7(),
		RevisionID:    rev.RevisionID,
		ContentDigest: rev.ContentDigest,
		RunID:         &checkRun.RunID,
		CheckName:     tmpl.Name,
		CommandDigest: tmpl.digest(),
		Status:        domain.CheckStatusRunning,
		EvidenceJSON:  `{}`,
		StartedAt:     &startedAt,
	}
	if err := s.store.CreateCheckRun(ctx, checkRun, chk); err != nil {
		return domain.Check{}, err
	}

	timeout := cmp.Or(tmpl.Timeout, 5*time.Minute)
	checkCtx, cancel := context.WithTimeout(context.Background(), timeout)
	s.runsMu.Lock()
	s.runs[checkRun.RunID] = activeRun{cancel: cancel}
	s.runsMu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.releaseRun(checkRun.RunID, cancel)
		s.executeCheck(checkCtx, thread.WorkspacePath, checkRun, chk, tmpl)
	}()
	return chk, nil
}

func (s *Service) executeCheck(ctx context.Context, workspace string, checkRun domain.Run, chk domain.Check, tmpl CheckTemplate) {
	env, err := proc.SanitizeEnv(os.Environ(), nil, nil)
	if err == nil && tmpl.Executable == "go" {
		if _, statErr := os.Lstat(filepath.Join(workspace, "go.work")); os.IsNotExist(statErr) {
			env = append(env, "GOWORK=off")
		}
	}
	sup := s.supervisors()
	defer func() { _ = sup.Close() }()

	status := domain.CheckStatusFailed
	resourceState := domain.ResourceStateQuiescent
	var exitCode int
	var summary string

	if err == nil {
		var streams domain.ProcStreams
		streams, err = sup.Start(ctx, domain.ProcSpec{
			ScopeID:    checkRun.RunID,
			Executable: tmpl.Executable,
			Args:       tmpl.Args,
			Dir:        workspace,
			Env:        env,
		})
		if err == nil {
			resourceState = domain.ResourceStateDraining
			_ = streams.Stdin.Close()
			var closePipesOnce sync.Once
			closePipes := func() {
				closePipesOnce.Do(func() {
					if streams.Stdout != nil {
						_ = streams.Stdout.Close()
					}
					if streams.Stderr != nil {
						_ = streams.Stderr.Close()
					}
				})
			}
			defer closePipes()

			stopped := make(chan struct{})
			stop := context.AfterFunc(ctx, func() {
				defer close(stopped)
				cleanup, done := context.WithTimeout(context.Background(), 3*time.Second)
				defer done()
				if cErr := sup.Cancel(cleanup); cErr != nil {
					_ = sup.ForceKill()
				}
				closePipes()
			})

			stderrDone := make(chan struct{})
			go func() {
				defer close(stderrDone)
				if streams.Stderr != nil {
					_, _ = io.Copy(io.Discard, streams.Stderr)
				}
			}()
			outBytes, _ := io.ReadAll(io.LimitReader(streams.Stdout, 16<<10))
			_, _ = io.Copy(io.Discard, streams.Stdout)
			<-stderrDone
			closePipes()

			drainCtx, drainCancel := context.WithTimeout(context.Background(), 7*time.Second)
			defer drainCancel()
			exit, wErr := sup.WaitQuiescent(drainCtx)
			if !stop() {
				<-stopped
			}
			exitCode = exit.Code
			summary = strings.TrimSpace(string(outBytes) + "\n" + exit.StderrTail)
			if wErr == nil {
				resourceState = domain.ResourceStateQuiescent
				if ctx.Err() != nil {
					status = domain.CheckStatusCancelled
					summary = cmp.Or(summary, ctx.Err().Error())
				} else if exit.Code == 0 && !exit.Forced && exit.Signal == "" {
					status = domain.CheckStatusPassed
				}
			} else {
				_ = sup.ForceKill()
				if ctx.Err() != nil {
					status = domain.CheckStatusCancelled
				}
				summary = wErr.Error()
			}
		} else {
			if domain.HasCode(err, domain.ErrCodeProcessTreeUnconfirmed) {
				resourceState = domain.ResourceStateDraining
			}
			if ctx.Err() != nil {
				status = domain.CheckStatusCancelled
			}
			summary = err.Error()
		}
	} else {
		summary = err.Error()
	}

	chk.Status, chk.ExitCode = status, &exitCode
	checkRun.ResourceState = resourceState
	s.finishCheck(checkRun, chk, summary)
}

func checkEvidence(summary string, stale bool) string {
	data, _ := json.Marshal(map[string]any{"summary": summary, "stale": stale})
	return string(data)
}

func (s *Service) finishCheck(checkRun domain.Run, chk domain.Check, summary string) {
	unlock := s.lockThread(checkRun.ThreadID)
	defer unlock()
	finalCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
	defer done()
	var drift *domain.Revision
	current, verifyErr := s.store.GetThreadForCheck(finalCtx, checkRun.ThreadID)
	if verifyErr == nil && checkRun.ResourceState == domain.ResourceStateQuiescent {
		_, drift, verifyErr = s.inspectRevision(finalCtx, current, chk.RevisionID, chk.ContentDigest)
	}
	chk.Stale = drift != nil || domain.HasCode(verifyErr, domain.ErrCodeStaleRevision)
	if verifyErr != nil && !chk.Stale && chk.Status == domain.CheckStatusPassed {
		chk.Status = domain.CheckStatusFailed
		summary = strings.TrimSpace(summary + "\nCould not verify the worktree after this check. Run it again.")
	}
	chk.FinishedAt = new(domain.NowMillis())
	next := domain.Run{RunID: checkRun.RunID, ResourceState: checkRun.ResourceState}
	saveCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	save := func() error {
		chk.EvidenceJSON = checkEvidence(summary, chk.Stale)
		return s.store.FinishCheck(saveCtx, chk, next, drift)
	}
	err := save()
	if drift != nil && domain.HasCode(err, domain.ErrCodeThreadBusy) {
		drift, chk.Stale = nil, false
		if chk.Status == domain.CheckStatusPassed {
			chk.Status = domain.CheckStatusFailed
		}
		summary = strings.TrimSpace(summary + "\nThe workspace changed. Retry after the other checks finish.")
		err = save()
	}
	if err != nil {
		next.ErrorCode = new("CHECK_RESULT_UNAVAILABLE")
		next.ErrorMessage = new("Could not save the check result. Run the check again.")
		chk.Status, chk.ExitCode, chk.Stale = domain.CheckStatusFailed, nil, false
		chk.EvidenceJSON = checkEvidence(*next.ErrorMessage, false)
		s.saveFailure(saveCtx, checkRun, pendingFailure{run: next, check: &chk})
		return
	}
	if drift != nil {
		s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.stale", ThreadID: checkRun.ThreadID})
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "check." + string(chk.Status), ThreadID: checkRun.ThreadID, RunID: checkRun.RunID})
}

func (s *Service) RecordDecision(ctx context.Context, in domain.RecordDecisionInput) (domain.Decision, error) {
	thread, unlock, err := s.acquireReview(ctx, in.ThreadID)
	if err != nil {
		return domain.Decision{}, err
	}
	defer unlock()
	rev, err := s.verifyFresh(ctx, thread, in.RevisionID, in.ExpectedRevisionDigest)
	if err != nil {
		return domain.Decision{}, err
	}
	targetDigest, err := decisionTarget(thread, rev, in)
	if err != nil {
		return domain.Decision{}, err
	}
	dec := domain.Decision{
		DecisionID:    domain.NewUUIDv7(),
		RevisionID:    rev.RevisionID,
		ContentDigest: rev.ContentDigest,
		TargetDigest:  targetDigest,
		Verdict:       in.Verdict,
		Comment:       in.Comment,
		DecidedAt:     domain.NowMillis(),
	}
	if err := s.store.RecordDecision(ctx, dec); err != nil {
		return domain.Decision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "decision.recorded", ThreadID: thread.ThreadID})
	return dec, nil
}
