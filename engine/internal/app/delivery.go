package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func (s *Service) Deliver(ctx context.Context, in domain.DeliverInput) (domain.Delivery, error) {
	op := cmp.Or(strings.TrimSpace(in.Op), "deliver")
	if op == "probe" {
		return s.probeExistingDelivery(ctx, in.DeliveryID)
	}
	if op != "deliver" {
		return domain.Delivery{}, domain.NewError(domain.ErrCodeInvalidRequest, "unknown delivery op "+op)
	}
	unlock := s.lockThread(in.ThreadID)
	defer unlock()

	mode := cmp.Or(in.Mode, domain.DeliveryModeBranch)
	rawKey := strings.TrimSpace(in.IdempotencyKey)
	if rawKey != "" {
		existing, err := s.store.GetDeliveryByIdempotencyKey(ctx, rawKey)
		if err == nil {
			if !deliveryMatchesInput(existing, in.ThreadID, in, mode) {
				return domain.Delivery{}, domain.NewError(domain.ErrCodeIdempotencyConflict, "idempotency key bound to different delivery request")
			}
			return existing, nil
		}
		if !domain.HasCode(err, domain.ErrCodeNotFound) {
			return domain.Delivery{}, err
		}
	}

	thread, err := s.store.GetIdleThread(ctx, in.ThreadID)
	if err != nil {
		return domain.Delivery{}, err
	}
	if thread.EnvMode != domain.EnvModeWorktree {
		return domain.Delivery{}, domain.NewError(domain.ErrCodeGitRequired, "branch delivery is available for isolated worktree threads")
	}

	// Lightweight delivery: if caller omitted RevisionID, automatically capture the
	// current immutable AHG1 snapshot; if supplied, enforce exact digest freshness.
	var rev domain.Revision
	if in.RevisionID == "" {
		rev, err = s.captureRevisionInternal(ctx, thread, domain.RevisionSourceSubmit)
		if err != nil {
			return domain.Delivery{}, err
		}
	} else {
		rev, err = s.verifyFresh(ctx, thread, in.RevisionID, in.ExpectedRevisionDigest)
		if err != nil {
			return domain.Delivery{}, err
		}
	}

	var decisionPtr *string
	if strings.TrimSpace(in.DecisionID) != "" {
		decision, err := s.store.GetActiveDecision(ctx, rev.RevisionID)
		if err != nil && !domain.HasCode(err, domain.ErrCodeNotFound) {
			return domain.Delivery{}, err
		}
		if decision.DecisionID != in.DecisionID || approvedMode(thread, rev, decision) != mode {
			return domain.Delivery{}, domain.NewError(domain.ErrCodeApprovalRequired, "delivery does not match the approved target")
		}
		id := in.DecisionID
		decisionPtr = &id
	}

	project, err := s.store.GetProject(ctx, thread.ProjectID)
	if err != nil {
		return domain.Delivery{}, err
	}
	env, _ := s.store.GetEnvironment(ctx)
	prefix := cmp.Or(strings.TrimSpace(project.Settings.BranchPrefix), strings.TrimSpace(env.Settings.BranchPrefix), "agenthub/")
	idemKey := cmp.Or(rawKey, domain.NewUUIDv7())
	delID := domain.NewUUIDv7()

	plan, err := s.adapter.PlanDelivery(ctx, domain.DeliveryRequest{
		DeliveryID:     delID,
		ThreadID:       thread.ThreadID,
		RevisionID:     rev.RevisionID,
		ContentDigest:  rev.ContentDigest,
		Mode:           mode,
		ProjectID:      project.ProjectID,
		RepoRoot:       project.WorkspaceRoot,
		TargetBranch:   thread.TargetBranch,
		DeliveryBranch: in.DeliveryBranch,
		BranchPrefix:   prefix,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		return domain.Delivery{}, err
	}

	now := domain.NowMillis()
	del, replayed, err := s.store.PlanDelivery(ctx, domain.Delivery{
		DeliveryID:     delID,
		ThreadID:       thread.ThreadID,
		RevisionID:     rev.RevisionID,
		ContentDigest:  rev.ContentDigest,
		DecisionID:     decisionPtr,
		Mode:           mode,
		TargetDigest:   plan.TargetDigest,
		TargetKey:      plan.TargetKey,
		TargetSpecJSON: plan.TargetSpecJSON,
		IdempotencyKey: idemKey,
		State:          domain.DeliveryStatePlanned,
		CreatedAt:      now,
		UpdatedAt:      now,
	})
	if err != nil {
		return domain.Delivery{}, err
	}
	if replayed {
		return del, nil
	}

	if _, err := s.verifyFresh(ctx, thread, rev.RevisionID, rev.ContentDigest); err != nil {
		return domain.Delivery{}, s.failPlannedDelivery(del.DeliveryID, err)
	}
	phaseJSON, _ := json.Marshal(map[string]string{
		"commit_oid":    plan.CommitOID,
		"expected_tree": plan.ExpectedTree,
	})
	if err := s.store.BeginDeliveryCommit(ctx, del.DeliveryID, rev.ContentDigest, string(phaseJSON), domain.NowMillis()); err != nil {
		return domain.Delivery{}, s.failPlannedDelivery(del.DeliveryID, err)
	}

	obs, execErr := s.adapter.ExecuteDelivery(ctx, domain.DeliveryIntent{
		DeliveryID:     del.DeliveryID,
		ThreadID:       del.ThreadID,
		RevisionID:     del.RevisionID,
		ContentDigest:  del.ContentDigest,
		Mode:           del.Mode,
		TargetKey:      del.TargetKey,
		TargetDigest:   del.TargetDigest,
		TargetSpecJSON: del.TargetSpecJSON,
		IdempotencyKey: del.IdempotencyKey,
	})
	if execErr != nil && obs.Outcome == "" {
		obs = domain.DeliveryObservation{
			Outcome:   domain.ObservationOutcomeUnknown,
			ErrorCode: cmp.Or(domain.CodeOf(execErr), domain.ErrCodeDeliveryUncertain),
			Reason:    execErr.Error(),
		}
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.store.FinishDelivery(settleCtx, del.DeliveryID, obs, domain.NowMillis()); err != nil {
		return domain.Delivery{}, err
	}
	settled, err := s.store.GetDelivery(settleCtx, del.DeliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "delivery." + string(settled.State), ThreadID: thread.ThreadID})
	return settled, nil
}

func deliveryMatchesInput(existing domain.Delivery, threadID string, in domain.DeliverInput, mode domain.DeliveryMode) bool {
	if existing.ThreadID != threadID || existing.Mode != mode {
		return false
	}
	if in.RevisionID != "" && existing.RevisionID != in.RevisionID {
		return false
	}
	if in.ExpectedRevisionDigest != "" && existing.ContentDigest != in.ExpectedRevisionDigest {
		return false
	}
	existingDecision := ""
	if existing.DecisionID != nil {
		existingDecision = *existing.DecisionID
	}
	if existingDecision != in.DecisionID {
		return false
	}
	if mode == domain.DeliveryModeBranch && strings.TrimSpace(in.DeliveryBranch) != "" {
		var spec struct {
			DeliveryBranch string `json:"delivery_branch"`
		}
		if json.Unmarshal([]byte(existing.TargetSpecJSON), &spec) != nil {
			return false
		}
		wantBranch := strings.TrimPrefix(strings.TrimSpace(in.DeliveryBranch), "refs/heads/")
		if spec.DeliveryBranch != "refs/heads/"+wantBranch {
			return false
		}
	}
	return true
}

func (s *Service) failPlannedDelivery(deliveryID string, cause error) error {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code := cmp.Or(domain.CodeOf(cause), domain.ErrCodeDeliveryNotApplied)
	if err := s.store.FailPlannedDelivery(cleanupCtx, deliveryID, code, domain.NowMillis()); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func (s *Service) probeExistingDelivery(ctx context.Context, deliveryID string) (domain.Delivery, error) {
	del, err := s.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	unlock := s.lockThread(del.ThreadID)
	defer unlock()
	del, err = s.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	if del.State != domain.DeliveryStateCommitting && del.State != domain.DeliveryStateUncertain {
		return del, nil
	}
	phases, err := s.store.DeliveryPhases(ctx, del.ThreadID, del.DeliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	obs, err := s.adapter.ProbeDelivery(ctx, domain.DeliveryIntent{
		DeliveryID:     del.DeliveryID,
		ThreadID:       del.ThreadID,
		RevisionID:     del.RevisionID,
		ContentDigest:  del.ContentDigest,
		Mode:           del.Mode,
		TargetKey:      del.TargetKey,
		TargetDigest:   del.TargetDigest,
		TargetSpecJSON: del.TargetSpecJSON,
		IdempotencyKey: del.IdempotencyKey,
		PhaseEvents:    phases,
	})
	if err != nil && obs.Outcome == "" {
		obs = domain.DeliveryObservation{
			Outcome:   domain.ObservationOutcomeUnknown,
			ErrorCode: domain.ErrCodeDeliveryUncertain,
			Reason:    err.Error(),
		}
	}
	changed, sErr := s.store.SettleCommittingDelivery(ctx, del.DeliveryID, "", obs, domain.NowMillis())
	if sErr != nil {
		return domain.Delivery{}, sErr
	}
	del, err = s.store.GetDelivery(ctx, del.DeliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	if changed {
		s.publish(domain.LiveEvent{Kind: "change", EventType: "delivery." + string(del.State), ThreadID: del.ThreadID})
	}
	return del, nil
}
