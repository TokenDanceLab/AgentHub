// Package reconcile recovers interrupted work under the engine lock, before
// accepting new commands. Recovery can observe deliveries but cannot replay them.
package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// Options configures per-item recovery. Inspectors and probes must honor
// context cancellation. Missing adapters leave the corresponding locks held.
type Options struct {
	Inspector      domain.ProcessInspector
	Probe          domain.DeliveryProbe
	Clock          func() int64  // UTC milliseconds, defaults to domain.NowMillis
	InspectTimeout time.Duration // defaults to 5s
	ProbeTimeout   time.Duration // defaults to 10s
}

type Reconciler struct {
	store domain.ReconcileStore
	opts  Options
}

func New(store domain.ReconcileStore, opts Options) (*Reconciler, error) {
	if store == nil {
		return nil, errors.New("reconcile: store is required")
	}
	if opts.Clock == nil {
		opts.Clock = domain.NowMillis
	}
	if opts.InspectTimeout <= 0 {
		opts.InspectTimeout = 5 * time.Second
	}
	if opts.ProbeTimeout <= 0 {
		opts.ProbeTimeout = 10 * time.Second
	}
	return &Reconciler{store: store, opts: opts}, nil
}

// Run stops at the first storage failure. The partial report counts only
// confirmed transitions and newly recorded block events for this boot.
func (r *Reconciler) Run(ctx context.Context) (domain.ReconcileReport, error) {
	report := domain.ReconcileReport{BootID: domain.NewUUIDv7()}
	summary, err := r.store.FailInflightOnBoot(ctx, report.BootID, r.opts.Clock())
	if err != nil {
		return report, fmt.Errorf("reconcile: fail inflight work: %w", err)
	}
	report.RejectedInteractions = summary.RejectedInteractions
	report.InterruptedRuns = summary.InterruptedRuns
	report.InterruptedChecks = summary.InterruptedChecks
	report.FailedPlannedDeliveries = summary.FailedPlannedDeliveries

	// Both lists are in ascending ID order. Finish each item before inspecting
	// the next so a subsequent boot can resume from the persisted rows alone.
	runs, err := r.store.ListDrainingRuns(ctx)
	if err != nil {
		return report, fmt.Errorf("reconcile: list draining runs: %w", err)
	}
	for _, run := range runs {
		if err := r.drain(ctx, run, &report); err != nil {
			return report, fmt.Errorf("reconcile: drain run %s: %w", run.RunID, err)
		}
	}

	intents, err := r.store.ListCommittingDeliveries(ctx)
	if err != nil {
		return report, fmt.Errorf("reconcile: list committing deliveries: %w", err)
	}
	for _, intent := range intents {
		if err := r.settle(ctx, intent, &report); err != nil {
			return report, fmt.Errorf("reconcile: settle delivery %s: %w", intent.DeliveryID, err)
		}
	}
	return report, nil
}

func (r *Reconciler) drain(ctx context.Context, run domain.Run, report *domain.ReconcileReport) error {
	proof := r.inspect(ctx, run.ProcessScopeJSON)
	if err := ctx.Err(); err != nil {
		return err
	}
	if proof.Empty {
		changed, err := r.store.MarkRunQuiescent(ctx, run.RunID, report.BootID, proof.EvidenceJSON, r.opts.Clock())
		if err == nil && changed {
			report.QuiescentRuns++
		}
		return err
	}

	if strings.TrimSpace(string(proof.ReasonCode)) == "" {
		proof.ReasonCode = domain.ErrCodeProcessTreeUnconfirmed
	}
	recorded, err := r.store.RecordDrainBlocked(ctx, run.RunID, report.BootID, proof.ReasonCode, proof.EvidenceJSON, r.opts.Clock())
	if err == nil && recorded {
		report.BlockedDrains++
	}
	return err
}

func (r *Reconciler) inspect(ctx context.Context, scope *string) domain.DrainProof {
	if scope == nil {
		return domain.DrainProof{Empty: true, EvidenceJSON: `{"reason":"no_process_scope"}`}
	}
	if r.opts.Inspector == nil {
		return domain.DrainProof{EvidenceJSON: `{"reason":"inspector_unavailable"}`}
	}

	inspectCtx, cancel := context.WithTimeout(ctx, r.opts.InspectTimeout)
	defer cancel()
	proof, err := r.opts.Inspector.InspectAndDrain(inspectCtx, *scope)
	switch {
	case inspectCtx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return domain.DrainProof{EvidenceJSON: `{"reason":"inspect_timeout"}`}
	case err != nil:
		// Neither an accompanying Empty flag nor raw adapter errors are safe
		// evidence of quiescence.
		return domain.DrainProof{ReasonCode: proof.ReasonCode, EvidenceJSON: `{"reason":"inspect_failed"}`}
	case !jsonObject(proof.EvidenceJSON):
		if proof.Empty {
			proof.EvidenceJSON = `{"reason":"process_tree_empty"}`
		} else {
			proof.EvidenceJSON = `{"reason":"process_tree_unconfirmed"}`
		}
	}
	return proof
}

func (r *Reconciler) settle(ctx context.Context, intent domain.DeliveryIntent, report *domain.ReconcileReport) error {
	obs := r.observe(ctx, intent)
	// A cancelled boot must leave the intent available to the next boot.
	// Only a per-probe timeout should settle it as uncertain.
	if err := ctx.Err(); err != nil {
		return err
	}
	changed, err := r.store.SettleCommittingDelivery(ctx, intent.DeliveryID, report.BootID, obs, r.opts.Clock())
	if err != nil || !changed {
		return err
	}
	switch obs.Outcome {
	case domain.ObservationOutcomeApplied:
		report.CommittedDeliveries++
	case domain.ObservationOutcomeNotApplied:
		report.FailedDeliveries++
	default:
		report.UncertainDeliveries++
	}
	return nil
}

func (r *Reconciler) observe(ctx context.Context, intent domain.DeliveryIntent) domain.DeliveryObservation {
	if r.opts.Probe == nil {
		return uncertain("probe_unavailable")
	}
	probeCtx, cancel := context.WithTimeout(ctx, r.opts.ProbeTimeout)
	defer cancel()
	obs, err := r.opts.Probe.ProbeDelivery(probeCtx, intent)
	if probeCtx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return uncertain("probe_timeout")
	}
	if err != nil {
		return uncertain("probe_failed")
	}

	// The store accepts optional receipts only as JSON objects. A positive
	// observation additionally requires that receipt to exist.
	if !jsonObject(obs.ReceiptJSON) {
		obs.ReceiptJSON = ""
	}
	switch obs.Outcome {
	case domain.ObservationOutcomeApplied:
		if obs.ReceiptJSON == "" {
			return uncertain("invalid_receipt")
		}
		obs.ErrorCode = ""
	case domain.ObservationOutcomeNotApplied:
		if strings.TrimSpace(string(obs.ErrorCode)) == "" {
			obs.ErrorCode = domain.ErrCodeDeliveryNotApplied
		}
	case domain.ObservationOutcomeUnknown:
		obs.ErrorCode = domain.ErrCodeDeliveryUncertain
	default:
		return uncertain("invalid_outcome")
	}
	return obs
}

func uncertain(reason string) domain.DeliveryObservation {
	return domain.DeliveryObservation{
		Outcome:   domain.ObservationOutcomeUnknown,
		ErrorCode: domain.ErrCodeDeliveryUncertain,
		Reason:    reason,
	}
}

func jsonObject(raw string) bool {
	return strings.HasPrefix(strings.TrimLeft(raw, " \t\r\n"), "{") &&
		utf8.ValidString(raw) && json.Valid([]byte(raw))
}
