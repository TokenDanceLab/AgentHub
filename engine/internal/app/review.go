package app

import (
	"cmp"
	"context"
	"maps"
	"slices"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func (s *Service) acquireReview(ctx context.Context, id string) (domain.Work, func(), error) {
	unlock := s.lockWork(id)
	work, err := s.store.GetIdleWork(ctx, id)
	if err != nil {
		unlock()
		return domain.Work{}, nil, err
	}
	return work, unlock, nil
}

func targetFor(w domain.Work, r domain.Revision, mode domain.DeliveryMode) string {
	return gitadapter.TargetDigest(mode, w.RepoID, "refs/heads/"+w.TargetBranch, r.BaseCommit)
}

// AHT1 already binds the mode, target and base. Recover that choice without
// trusting a browser preference or adding a second persisted source of truth.
func modeFor(w domain.Work, r domain.Revision, digest string) domain.DeliveryMode {
	if digest == "" || w.BaseCommit != r.BaseCommit {
		return ""
	}
	for _, mode := range []domain.DeliveryMode{domain.DeliveryModeBranch, domain.DeliveryModeLocalApply} {
		if targetFor(w, r, mode) == digest {
			return mode
		}
	}
	return ""
}

func approvedMode(w domain.Work, r domain.Revision, d domain.Decision) domain.DeliveryMode {
	if d.Stale || d.Verdict != domain.DecisionVerdictAccept || d.RevisionID != r.RevisionID || d.ContentDigest != r.ContentDigest {
		return ""
	}
	return modeFor(w, r, d.TargetDigest)
}

func decisionTarget(w domain.Work, r domain.Revision, in domain.RecordDecisionInput) (string, error) {
	digest := in.TargetDigest
	if digest == "" {
		digest = targetFor(w, r, cmp.Or(in.Mode, domain.DeliveryModeBranch))
	}
	mode := modeFor(w, r, digest)
	if mode == "" || (in.Mode != "" && mode != in.Mode) {
		return "", domain.NewError(domain.ErrCodeInvalidTarget, "approval must match this revision's branch, base and delivery mode")
	}
	return digest, nil
}

func (s *Service) GetSnapshot(ctx context.Context, selectedWorkID string) (domain.EngineSnapshot, error) {
	snap, err := s.store.ReadSnapshot(ctx, selectedWorkID)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	snap.Harnesses = s.harnesses.List()
	snap.CheckTemplates = slices.Sorted(maps.Keys(s.checks))
	if snap.Selected != nil {
		for i := range snap.Selected.Runs {
			r := &snap.Selected.Runs[i]
			if r.State.IsTerminal() {
				continue
			}
			if pending := s.activeRun(r.RunID).pending; pending != nil {
				r.ErrorCode = pending.run.ErrorCode
				r.ErrorMessage = new("The agent stopped but storage is unavailable. Restore storage and click Stop run to finish.")
				if pending.check != nil {
					r.ErrorMessage = new("The check stopped but storage is unavailable. Restore storage and click Stop next to the check to finish.")
				}
			}
		}
		projectReview(snap.Selected)
	}
	return snap, nil
}

func projectReview(d *domain.WorkDetail) {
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
	switch {
	case writer:
		d.AllowedActions = append(d.AllowedActions, "cancel_run")
		d.Blockers = append(d.Blockers, "agent run in progress")
	case draining:
		d.Blockers = append(d.Blockers, "waiting for check processes to exit")
	case !checking:
		d.AllowedActions = append(d.AllowedActions, "start_run", "capture_revision", "sync_base")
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
	if len(d.Revisions) == 0 {
		return
	}
	r := d.Revisions[len(d.Revisions)-1]
	review := domain.ReviewChecks(r, d.Checks)
	d.Review = &review
	if r.State == domain.RevisionStateApproved && len(d.Decisions) == 1 {
		review.ApprovedMode = approvedMode(d.Work, r, d.Decisions[0])
	}
	if r.State == domain.RevisionStateDelivered || r.State == domain.RevisionStateStale || len(d.Blockers) > 0 {
		return
	}
	d.AllowedActions = append(d.AllowedActions, "start_check")
	if checking || !review.ChecksPassed {
		return
	}
	switch r.State {
	case domain.RevisionStateVerified:
		d.AllowedActions = append(d.AllowedActions, "record_decision")
	case domain.RevisionStateApproved:
		if review.ApprovedMode != "" {
			d.AllowedActions = append(d.AllowedActions, "deliver")
		} else {
			d.Blockers = append(d.Blockers, "approval does not match the current target")
		}
	}
}
