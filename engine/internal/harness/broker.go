package harness

import (
	"cmp"
	"context"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type InteractionBroker struct {
	store       domain.Store
	onRequested func(domain.Interaction)
	waiters     sync.Map // interaction ID -> *waiter
}

type waiter struct {
	req      domain.PermissionRequest
	ctx      context.Context
	decision chan domain.InteractionState
}

var _ domain.InteractionBroker = (*InteractionBroker)(nil)

func NewInteractionBroker(store domain.Store, onRequested func(domain.Interaction)) *InteractionBroker {
	return &InteractionBroker{store: store, onRequested: onRequested}
}

func (b *InteractionBroker) RequestPermission(ctx context.Context, req domain.PermissionRequest) (domain.InteractionOutcome, error) {
	if err := ctx.Err(); err != nil {
		return domain.InteractionOutcome{State: domain.InteractionStateCancelled}, err
	}
	switch req.Tier {
	case domain.PermissionTierT0:
		if expired(req) {
			return domain.InteractionOutcome{State: domain.InteractionStateExpired}, nil
		}
		return domain.InteractionOutcome{Allow: true, State: domain.InteractionStateApprovedOnce}, nil
	case domain.PermissionTierT1:
		if req.RuntimeMode == domain.RuntimeModeAutoEdit || req.RuntimeMode == domain.RuntimeModeFullAccess {
			if expired(req) {
				return domain.InteractionOutcome{State: domain.InteractionStateExpired}, nil
			}
			return domain.InteractionOutcome{Allow: true, State: domain.InteractionStateApprovedOnce}, nil
		}
		if req.ScopeKey == "" {
			return domain.InteractionOutcome{}, domain.NewError(domain.ErrCodeInvalidRequest, "T1 requires a scope")
		}
		if projectCommand(req) {
			approvals, err := b.store.ListProjectCommandApprovals(ctx, req.ProjectID)
			if err != nil {
				return domain.InteractionOutcome{}, err
			}
			if approvals[req.CommandHash] && ctx.Err() == nil && !expired(req) {
				return domain.InteractionOutcome{Allow: true, State: domain.InteractionStateApprovedOnce}, nil
			}
		}
		granted, err := b.store.HasRunGrant(ctx, req.Owner.RunID, req.ScopeKey)
		if err != nil {
			return domain.InteractionOutcome{}, err
		}
		if granted && ctx.Err() == nil && !expired(req) {
			return domain.InteractionOutcome{Allow: true, State: domain.InteractionStateApprovedForRun}, nil
		}
	case domain.PermissionTierT2:
		if req.RuntimeMode == domain.RuntimeModeFullAccess {
			if expired(req) {
				return domain.InteractionOutcome{State: domain.InteractionStateExpired}, nil
			}
			return domain.InteractionOutcome{Allow: true, State: domain.InteractionStateApprovedOnce}, nil
		}
	default:
		return domain.InteractionOutcome{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid permission tier")
	}
	id := domain.NewUUIDv7()
	i := domain.Interaction{InteractionID: id, RunID: req.Owner.RunID, RequestID: cmp.Or(req.RequestID, id),
		Kind: domain.InteractionKindPermission, Tier: req.Tier, ScopeKey: req.ScopeKey, ActionSummary: cmp.Or(req.ActionSummary, "Permission requested"),
		PayloadJSON: cmp.Or(req.PayloadJSON, "{}"), State: domain.InteractionStatePending, CreatedAt: time.Now().UnixMilli()}
	// Register before the pending row becomes visible to snapshot readers.
	w := &waiter{req: req, ctx: ctx, decision: make(chan domain.InteractionState, 1)}
	b.waiters.Store(id, w)
	defer b.waiters.Delete(id)
	if err := b.store.CreateInteraction(ctx, i); err != nil {
		return domain.InteractionOutcome{}, err
	}
	var timeout <-chan time.Time
	if !req.ExpiresAt.IsZero() {
		timer := time.NewTimer(time.Until(req.ExpiresAt))
		defer timer.Stop()
		timeout = timer.C
	}
	if b.onRequested != nil {
		b.onRequested(i)
	}
	var state domain.InteractionState
	select {
	case state = <-w.decision:
		allow := state == domain.InteractionStateApprovedOnce || (req.Tier == domain.PermissionTierT1 && state == domain.InteractionStateApprovedForRun)
		return domain.InteractionOutcome{Allow: allow && ctx.Err() == nil && !expired(req), State: state}, nil
	case <-ctx.Done():
		state = domain.InteractionStateCancelled
	case <-timeout:
		state = domain.InteractionStateExpired
	}
	// A cancelled turn context must not prevent the durable terminal transition.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := b.store.DecideInteraction(cleanup, id, i.RunID, state, "{}", time.Now().UnixMilli())
	return domain.InteractionOutcome{State: state}, err
}

func expired(req domain.PermissionRequest) bool {
	return !req.ExpiresAt.IsZero() && !time.Now().Before(req.ExpiresAt)
}

// projectCommand reports whether a request identifies one exact T1 command
// approval eligible for project-level reuse.
func projectCommand(req domain.PermissionRequest) bool {
	return req.Tier == domain.PermissionTierT1 && strings.HasPrefix(req.ScopeKey, "command:") &&
		req.ProjectID != "" && req.CommandHash != ""
}

type decideOptions struct {
	rememberForProject bool
}

// DecideOption configures a permission decision.
type DecideOption func(*decideOptions)

// WithRememberForProject persists an exact T1 command approval for the project.
func WithRememberForProject(remember bool) DecideOption {
	return func(o *decideOptions) { o.rememberForProject = remember }
}

// Decide only publishes terminal decisions after the store's pending-state CAS commits.
func (b *InteractionBroker) Decide(ctx context.Context, id, runID string, state domain.InteractionState, decisionJSON string, opts ...DecideOption) error {
	value, ok := b.waiters.Load(id)
	if !ok {
		return domain.NewError(domain.ErrCodeInteractionClosed, "no live permission request")
	}
	w := value.(*waiter)
	if w.req.Owner.RunID != runID || w.ctx.Err() != nil || expired(w.req) {
		return domain.NewError(domain.ErrCodeInteractionClosed, "permission request closed")
	}
	switch state {
	case domain.InteractionStateApprovedOnce, domain.InteractionStateRejected:
	case domain.InteractionStateApprovedForRun:
		if w.req.Tier != domain.PermissionTierT1 {
			return domain.NewError(domain.ErrCodeInvalidRequest, "only T1 permits run grants")
		}
	default:
		return domain.NewError(domain.ErrCodeInvalidRequest, "invalid permission decision")
	}
	var o decideOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	remember := o.rememberForProject
	if remember {
		approved := state == domain.InteractionStateApprovedOnce || state == domain.InteractionStateApprovedForRun
		if !approved || !projectCommand(w.req) || strings.TrimSpace(w.req.CommandText) == "" {
			return domain.NewError(domain.ErrCodeInvalidRequest, "remember_for_project requires an approved T1 command request")
		}
	}
	if err := b.store.DecideInteraction(ctx, id, runID, state, cmp.Or(decisionJSON, "{}"), time.Now().UnixMilli()); err != nil {
		return err
	}
	var rememberErr error
	if remember {
		if err := b.store.ApproveProjectCommand(ctx, w.req.ProjectID, w.req.CommandHash, w.req.CommandText, time.Now().UnixMilli()); err != nil {
			rememberErr = domain.WrapError(domain.ErrCodeStoreBusy, "permission decided, but the project approval could not be saved", err)
		}
	}
	w.decision <- state
	return rememberErr
}
