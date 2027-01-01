package app

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

func (s *Service) acquireReview(ctx context.Context, id string) (domain.Thread, func(), error) {
	unlock := s.lockThread(id)
	thread, err := s.store.GetIdleThread(ctx, id)
	if err != nil {
		unlock()
		return domain.Thread{}, nil, err
	}
	return thread, unlock, nil
}

func targetFor(t domain.Thread, r domain.Revision, mode domain.DeliveryMode) string {
	return domain.TargetDigest(mode, t.ProjectID, "refs/heads/"+t.TargetBranch, r.BaseCommit)
}

func modeFor(t domain.Thread, r domain.Revision, digest string) domain.DeliveryMode {
	if digest == "" || t.BaseCommit != r.BaseCommit {
		return ""
	}
	for _, mode := range []domain.DeliveryMode{domain.DeliveryModeBranch, domain.DeliveryModeLocalApply} {
		if targetFor(t, r, mode) == digest {
			return mode
		}
	}
	return ""
}

func approvedMode(t domain.Thread, r domain.Revision, d domain.Decision) domain.DeliveryMode {
	if d.Stale || d.Verdict != domain.DecisionVerdictAccept || d.RevisionID != r.RevisionID || d.ContentDigest != r.ContentDigest {
		return ""
	}
	return modeFor(t, r, d.TargetDigest)
}

func decisionTarget(t domain.Thread, r domain.Revision, in domain.RecordDecisionInput) (string, error) {
	digest := in.TargetDigest
	if digest == "" {
		digest = targetFor(t, r, cmp.Or(in.Mode, domain.DeliveryModeBranch))
	}
	mode := modeFor(t, r, digest)
	if mode == "" || (in.Mode != "" && mode != in.Mode) {
		return "", domain.NewError(domain.ErrCodeInvalidTarget, "approval must match this revision's branch, base and delivery mode")
	}
	return digest, nil
}

func (s *Service) GetHealth(ctx context.Context) (domain.HealthStatus, error) {
	snap, err := s.store.ReadSnapshot(ctx, "")
	if err != nil {
		return domain.HealthStatus{}, err
	}
	return domain.HealthStatus{
		OK:            true,
		EnvironmentID: snap.Environment.EnvironmentID,
		Epoch:         snap.Environment.Epoch,
		Seq:           snap.Seq,
	}, nil
}

func (s *Service) GetSnapshot(ctx context.Context, selectedThreadID string) (domain.EngineSnapshot, error) {
	snap, err := s.store.ReadSnapshot(ctx, selectedThreadID)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	for i := range snap.Projects {
		snap.Projects[i] = s.hydrateProject(ctx, snap.Projects[i])
	}
	snap.Harnesses = s.harnesses.List()
	installed := make(map[string]bool, len(snap.Harnesses))
	for _, p := range snap.Harnesses {
		if p.Protocol == "demo" {
			installed[p.ID] = true
			continue
		}
		_, _, resolveErr := harness.ResolveCommand(p.Executable, p.Args)
		installed[p.ID] = resolveErr == nil
	}
	snap.HarnessInstalled = installed
	snap.HarnessStatus = s.cachedProbeStatus()
	snap.HarnessCommands = s.harnessCommandsSnapshot()
	snap.CheckTemplates = slices.Sorted(maps.Keys(s.checks))
	if snap.Selected != nil {
		for i := range snap.Selected.Runs {
			r := &snap.Selected.Runs[i]
			if r.State.IsTerminal() {
				continue
			}
			if pending := s.activeRun(r.RunID).pending; pending != nil {
				r.ErrorCode = pending.run.ErrorCode
				r.ErrorMessage = new("The agent stopped but storage is unavailable. Restore storage and click Stop to finish.")
				if pending.check != nil {
					r.ErrorMessage = new("The check stopped but storage is unavailable. Restore storage and click Stop next to the check to finish.")
				}
			}
		}
		projectReview(snap.Selected)
	}
	return snap, nil
}

func projectReview(d *domain.ThreadDetail) {
	var writer, checking, draining bool
	for _, run := range d.Runs {
		if run.ResourceState == domain.ResourceStateQuiescent {
			continue
		}
		if run.Kind == domain.RunKindAgent {
			writer = true
		} else {
			checking = true
			draining = draining || run.ResourceState == domain.ResourceStateDraining
		}
	}
	isWorktree := d.Thread.EnvMode == domain.EnvModeWorktree
	switch {
	case writer:
		d.AllowedActions = append(d.AllowedActions, "cancel_run")
		d.Blockers = append(d.Blockers, "agent run in progress")
	case draining:
		d.Blockers = append(d.Blockers, "waiting for check processes to exit")
	case !checking:
		d.AllowedActions = append(d.AllowedActions, "start_run")
		if isWorktree {
			d.AllowedActions = append(d.AllowedActions, "capture_revision", "sync_base")
		}
	}
	if len(d.Interactions) > 0 {
		d.AllowedActions = append(d.AllowedActions, "decide_interaction")
		d.Blockers = append(d.Blockers, "pending interaction requires decision")
	}
	for _, delivery := range d.Deliveries {
		if delivery.State == domain.DeliveryStateUncertain || delivery.State == domain.DeliveryStateCommitting {
			d.AllowedActions = append(d.AllowedActions, "probe_delivery")
			d.Blockers = append(d.Blockers, "verify the pending delivery before continuing")
			break
		}
		if delivery.State == domain.DeliveryStatePlanned {
			d.Blockers = append(d.Blockers, "delivery in progress")
		}
	}
	if len(d.Blockers) == 0 && !draining {
		d.AllowedActions = append(d.AllowedActions, "start_check")
	}
	if !isWorktree {
		return
	}
	if len(d.Blockers) == 0 && !checking {
		d.AllowedActions = append(d.AllowedActions, "deliver")
	}
	if len(d.Revisions) == 0 {
		return
	}
	r := d.Revisions[len(d.Revisions)-1]
	review := domain.ReviewChecks(r, d.Checks)
	d.Review = &review
	if r.State == domain.RevisionStateApproved && len(d.Decisions) == 1 {
		review.ApprovedMode = approvedMode(d.Thread, r, d.Decisions[0])
	}
	if r.State == domain.RevisionStateDelivered || r.State == domain.RevisionStateStale || len(d.Blockers) > 0 {
		return
	}
	if !checking {
		d.AllowedActions = append(d.AllowedActions, "record_decision")
	}
}
