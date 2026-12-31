package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type inspectorFunc func(context.Context, string) (domain.DrainProof, error)

func (f inspectorFunc) InspectAndDrain(ctx context.Context, scope string) (domain.DrainProof, error) {
	return f(ctx, scope)
}

type probeFunc func(context.Context, domain.DeliveryIntent) (domain.DeliveryObservation, error)

func (f probeFunc) ProbeDelivery(ctx context.Context, intent domain.DeliveryIntent) (domain.DeliveryObservation, error) {
	return f(ctx, intent)
}

var errStore = errors.New("store failure")

type blockKey struct {
	runID string
	code  domain.ErrorCode
}

// Only the store survives a simulated crash. Calls include failed attempts,
// whereas evidence and observations are recorded only on successful writes.
type fakeStore struct {
	t                   *testing.T
	failAt              string
	calls               []string
	bootID              string
	now                 int64
	pending, unfinished int
	runs                map[string]domain.Run
	quiescent           map[string]string
	blocked             map[blockKey]string
	deliveries          map[string]domain.DeliveryState
	observations        map[string]domain.DeliveryObservation
}

func newStore(t *testing.T) *fakeStore {
	return &fakeStore{
		t:            t,
		runs:         make(map[string]domain.Run),
		quiescent:    make(map[string]string),
		blocked:      make(map[blockKey]string),
		deliveries:   make(map[string]domain.DeliveryState),
		observations: make(map[string]domain.DeliveryObservation),
	}
}

func (s *fakeStore) call(ctx context.Context, op string) error {
	s.calls = append(s.calls, op)
	if op == s.failAt {
		return errStore
	}
	return ctx.Err()
}

func (s *fakeStore) write(ctx context.Context, op, bootID string, now int64) error {
	s.t.Helper()
	if bootID != s.bootID || now < s.now {
		s.t.Fatalf("unexpected boot metadata %q at %d", bootID, now)
	}
	return s.call(ctx, op)
}

func (s *fakeStore) FailInflightOnBoot(ctx context.Context, bootID string, now int64) (domain.BootFailSummary, error) {
	if !domain.IsValidUUIDv7(bootID) || bootID == s.bootID {
		s.t.Fatalf("invalid or reused boot ID %q", bootID)
	}
	s.bootID, s.now = bootID, now
	if err := s.call(ctx, "boot"); err != nil {
		return domain.BootFailSummary{}, err
	}
	summary := domain.BootFailSummary{RejectedInteractions: s.pending, InterruptedChecks: s.unfinished}
	s.pending, s.unfinished = 0, 0
	for id, run := range s.runs {
		if run.ResourceState == domain.ResourceStateActive {
			run.State, run.ResourceState = domain.RunStateInterrupted, domain.ResourceStateDraining
			s.runs[id] = run
			summary.InterruptedRuns++
		}
	}
	for id, state := range s.deliveries {
		if state == domain.DeliveryStatePlanned {
			s.deliveries[id] = domain.DeliveryStateFailed
			summary.FailedPlannedDeliveries++
		}
	}
	return summary, nil
}

func (s *fakeStore) ListDrainingRuns(ctx context.Context) ([]domain.Run, error) {
	var runs []domain.Run
	for _, id := range slices.Sorted(maps.Keys(s.runs)) {
		if run := s.runs[id]; run.ResourceState == domain.ResourceStateDraining {
			runs = append(runs, run)
		}
	}
	return runs, s.call(ctx, "runs")
}

func (s *fakeStore) MarkRunQuiescent(ctx context.Context, id, boot, evidence string, now int64) (bool, error) {
	run := s.runs[id]
	if err := s.write(ctx, "release "+id, boot, now); err != nil || run.ResourceState != domain.ResourceStateDraining {
		return false, err
	}
	run.ResourceState = domain.ResourceStateQuiescent
	s.runs[id], s.quiescent[id] = run, evidence
	return true, nil
}

func (s *fakeStore) RecordDrainBlocked(ctx context.Context, id, boot string, code domain.ErrorCode, evidence string, now int64) (bool, error) {
	key := blockKey{id, code}
	_, recorded := s.blocked[key]
	if err := s.write(ctx, "block "+id, boot, now); err != nil || recorded {
		return false, err
	}
	s.blocked[key] = evidence
	return true, nil
}

func (s *fakeStore) ListCommittingDeliveries(ctx context.Context) ([]domain.DeliveryIntent, error) {
	var intents []domain.DeliveryIntent
	for _, id := range slices.Sorted(maps.Keys(s.deliveries)) {
		if s.deliveries[id] == domain.DeliveryStateCommitting {
			intents = append(intents, domain.DeliveryIntent{
				DeliveryID: id, TargetKey: "target-" + id, PhaseEvents: []domain.Event{{Seq: 42}},
			})
		}
	}
	return intents, s.call(ctx, "deliveries")
}

func (s *fakeStore) SettleCommittingDelivery(ctx context.Context, id, boot string, obs domain.DeliveryObservation, now int64) (bool, error) {
	if err := s.write(ctx, "settle "+id, boot, now); err != nil || s.deliveries[id] != domain.DeliveryStateCommitting {
		return false, err
	}
	state := map[domain.ObservationOutcome]domain.DeliveryState{
		domain.ObservationOutcomeApplied:    domain.DeliveryStateCommitted,
		domain.ObservationOutcomeNotApplied: domain.DeliveryStateFailed,
		domain.ObservationOutcomeUnknown:    domain.DeliveryStateUncertain,
	}[obs.Outcome]
	if state == "" {
		s.t.Fatalf("invalid observation %+v", obs)
	}
	s.deliveries[id], s.observations[id] = state, obs
	return true, nil
}

func (s *fakeStore) boot(opts Options, want domain.ReconcileReport, wantErr error) {
	s.t.Helper()
	r, err := New(s, opts)
	if err != nil {
		s.t.Fatal(err)
	}
	got, err := r.Run(s.t.Context())
	want.BootID = s.bootID
	if !errors.Is(err, wantErr) || got != want {
		s.t.Fatalf("Run = %+v, %v, want %+v, %v", got, err, want, wantErr)
	}
}

func TestNewRequiresStore(t *testing.T) {
	if r, err := New(nil, Options{}); r != nil || err == nil {
		t.Fatalf("New(nil) = %v, %v", r, err)
	}
}

func TestBootAndDrain(t *testing.T) {
	s := newStore(t)
	s.pending, s.unfinished = 2, 3
	s.deliveries["planned"] = domain.DeliveryStatePlanned
	s.runs["a"] = domain.Run{RunID: "a", State: domain.RunStateQueued, ResourceState: domain.ResourceStateActive}
	scope := `{"pgid":12}`
	s.runs["b"] = domain.Run{RunID: "b", State: domain.RunStateInterrupted, ResourceState: domain.ResourceStateDraining, ProcessScopeJSON: &scope}
	opts := Options{Clock: func() int64 { return 123 }, Inspector: inspectorFunc(func(ctx context.Context, got string) (domain.DrainProof, error) {
		deadline, ok := ctx.Deadline()
		if got != scope || !ok || time.Until(deadline) > 5*time.Second {
			t.Fatalf("unexpected inspection %q, deadline %v", got, deadline)
		}
		return domain.DrainProof{Empty: true, EvidenceJSON: `{"remaining":0}`}, nil
	})}
	s.boot(opts, domain.ReconcileReport{RejectedInteractions: 2, InterruptedRuns: 1, InterruptedChecks: 3, FailedPlannedDeliveries: 1, QuiescentRuns: 2}, nil)
	if s.now != 123 || s.runs["a"].State != domain.RunStateInterrupted || s.deliveries["planned"] != domain.DeliveryStateFailed ||
		s.quiescent["a"] != `{"reason":"no_process_scope"}` || s.quiescent["b"] != `{"remaining":0}` {
		t.Fatalf("unexpected boot state %+v", s)
	}
	s.boot(opts, domain.ReconcileReport{}, nil)
	if !slices.Equal(s.calls, []string{"boot", "runs", "release a", "release b", "deliveries", "boot", "runs", "deliveries"}) {
		t.Fatal(s.calls)
	}
}

func TestBlockedDrainsRetainLock(t *testing.T) {
	const unconfirmed = domain.ErrCodeProcessTreeUnconfirmed
	for _, tc := range []struct {
		name     string
		proof    domain.DrainProof
		err      error
		code     domain.ErrorCode
		evidence string
	}{
		{"unavailable", domain.DrainProof{}, nil, unconfirmed, `{"reason":"inspector_unavailable"}`},
		{"alive", domain.DrainProof{ReasonCode: domain.ErrCodeThreadBusy, EvidenceJSON: `{"remaining":2}`}, nil, domain.ErrCodeThreadBusy, `{"remaining":2}`},
		{"malformed", domain.DrainProof{EvidenceJSON: "secret"}, nil, unconfirmed, ""},
		{"error", domain.DrainProof{Empty: true}, errors.New("secret"), unconfirmed, ""},
		{"timeout", domain.DrainProof{Empty: true}, nil, unconfirmed, `{"reason":"inspect_timeout"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newStore(t)
				scope := `{"pid":1}`
				s.runs["r"] = domain.Run{RunID: "r", ResourceState: domain.ResourceStateDraining, ProcessScopeJSON: &scope}
				opts := Options{InspectTimeout: time.Second}
				if tc.name != "unavailable" {
					opts.Inspector = inspectorFunc(func(ctx context.Context, _ string) (domain.DrainProof, error) {
						if tc.name == "timeout" {
							checkTimeout(t, ctx)
						}
						return tc.proof, tc.err
					})
				}
				s.boot(opts, domain.ReconcileReport{BlockedDrains: 1}, nil)
				s.boot(opts, domain.ReconcileReport{}, nil)
				got := s.blocked[blockKey{"r", tc.code}]
				if len(s.blocked) != 1 || !json.Valid([]byte(got)) || strings.Contains(got, "secret") || (tc.evidence != "" && got != tc.evidence) ||
					s.runs["r"].ResourceState != domain.ResourceStateDraining || !slices.Equal(s.calls, []string{"boot", "runs", "block r", "deliveries", "boot", "runs", "block r", "deliveries"}) {
					t.Fatalf("blocked state %+v", s)
				}
				opts.Inspector = inspectorFunc(func(context.Context, string) (domain.DrainProof, error) { return domain.DrainProof{Empty: true}, nil })
				s.boot(opts, domain.ReconcileReport{QuiescentRuns: 1}, nil)
				if !json.Valid([]byte(s.quiescent["r"])) {
					t.Fatalf("missing quiescence evidence: %v", s.quiescent)
				}
			})
		})
	}
}

func checkTimeout(t *testing.T, ctx context.Context) {
	t.Helper()
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) != time.Second {
		t.Fatalf("expected one-second deadline, got %v", deadline)
	}
	<-ctx.Done()
}

func TestDeliveryObservations(t *testing.T) {
	const (
		applied       = domain.ObservationOutcomeApplied
		notApplied    = domain.ObservationOutcomeNotApplied
		unknown       = domain.ObservationOutcomeUnknown
		uncertainCode = domain.ErrCodeDeliveryUncertain
		receipt       = " \n" + `{"commit":"abc"}`
	)
	for _, tc := range []struct {
		name     string
		outcome  domain.ObservationOutcome
		receipt  string
		code     domain.ErrorCode
		want     domain.ObservationOutcome
		wantCode domain.ErrorCode
	}{
		{"applied", applied, receipt, uncertainCode, applied, ""},
		{"missing", applied, "", "", unknown, uncertainCode},
		{"malformed", applied, `{"ref":`, "", unknown, uncertainCode},
		{"multiple", applied, `{}{}`, "", unknown, uncertainCode},
		{"array", applied, `[]`, "", unknown, uncertainCode},
		{"null", applied, `null`, "", unknown, uncertainCode},
		{"scalar", applied, `"ok"`, "", unknown, uncertainCode},
		{"invalid_utf8", applied, "{\"id\":\"\xff\"}", "", unknown, uncertainCode},
		{"not_applied", notApplied, "", "", notApplied, domain.ErrCodeDeliveryNotApplied},
		{"moved", notApplied, "[]", domain.ErrCodeTargetMoved, notApplied, domain.ErrCodeTargetMoved},
		{"unknown", unknown, "", domain.ErrCodeTargetMoved, unknown, uncertainCode},
		{"empty", "", "", "", unknown, uncertainCode},
		{"unexpected", "maybe", "", "", unknown, uncertainCode},
		{"error", applied, receipt, "", unknown, uncertainCode},
		{"timeout", applied, receipt, "", unknown, uncertainCode},
		{"unavailable", "", "", "", unknown, uncertainCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newStore(t)
				s.deliveries["d"] = domain.DeliveryStateCommitting
				var opts Options
				if tc.name == "timeout" {
					opts.ProbeTimeout = time.Second
				}
				if tc.name != "unavailable" {
					opts.Probe = probeFunc(func(ctx context.Context, intent domain.DeliveryIntent) (domain.DeliveryObservation, error) {
						if intent.TargetKey != "target-d" || len(intent.PhaseEvents) != 1 || intent.PhaseEvents[0].Seq != 42 {
							t.Fatalf("incomplete intent %+v", intent)
						}
						obs := domain.DeliveryObservation{Outcome: tc.outcome, ReceiptJSON: tc.receipt, ErrorCode: tc.code}
						if tc.name == "timeout" {
							checkTimeout(t, ctx)
						} else if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != 10*time.Second {
							t.Fatalf("unexpected default deadline %v", deadline)
						}
						if tc.name == "error" {
							obs.Reason = "secret"
							return obs, errors.New("secret")
						}
						return obs, nil
					})
				}
				want := domain.ReconcileReport{UncertainDeliveries: 1}
				wantReceipt := ""
				if tc.want == applied {
					want = domain.ReconcileReport{CommittedDeliveries: 1}
					wantReceipt = receipt
				} else if tc.want == notApplied {
					want = domain.ReconcileReport{FailedDeliveries: 1}
				}
				s.boot(opts, want, nil)
				s.boot(opts, domain.ReconcileReport{}, nil)
				got := s.observations["d"]
				if got.Outcome != tc.want || got.ErrorCode != tc.wantCode || got.ReceiptJSON != wantReceipt || strings.Contains(got.Reason, "secret") {
					t.Fatalf("unexpected observation %+v", got)
				}
				if (tc.name == "error" || tc.name == "timeout" || tc.name == "unavailable") && got.Reason == "" {
					t.Fatal("missing failure reason")
				}
			})
		})
	}
}

func TestStoreFailuresStopScan(t *testing.T) {
	calls := []string{"boot", "runs", "release a", "block b", "deliveries", "settle c", "settle d"}
	for i, op := range calls {
		t.Run(op, func(t *testing.T) {
			s := newStore(t)
			s.failAt = op
			scope := `{"pid":2}`
			s.runs["a"] = domain.Run{RunID: "a", ResourceState: domain.ResourceStateActive}
			s.runs["b"] = domain.Run{RunID: "b", ResourceState: domain.ResourceStateDraining, ProcessScopeJSON: &scope}
			s.deliveries["c"], s.deliveries["d"] = domain.DeliveryStateCommitting, domain.DeliveryStateCommitting
			r, err := New(s, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = r.Run(t.Context()); !errors.Is(err, errStore) || !slices.Equal(s.calls, calls[:i+1]) {
				t.Fatalf("calls %v, error %v", s.calls, err)
			}
		})
	}
}

func TestCrashAndReentry(t *testing.T) {
	s := newStore(t)
	s.pending = 1
	s.runs["r"] = domain.Run{RunID: "r", ResourceState: domain.ResourceStateActive}
	for _, id := range []string{"c", "b", "a"} {
		s.deliveries[id] = domain.DeliveryStateCommitting
	}
	var probes []string
	opts := Options{Probe: probeFunc(func(_ context.Context, intent domain.DeliveryIntent) (domain.DeliveryObservation, error) {
		probes = append(probes, intent.DeliveryID)
		return domain.DeliveryObservation{Outcome: domain.ObservationOutcomeApplied, ReceiptJSON: `{"ref":"v1"}`}, nil
	})}
	s.failAt = "settle b"
	s.boot(opts, domain.ReconcileReport{RejectedInteractions: 1, InterruptedRuns: 1, QuiescentRuns: 1, CommittedDeliveries: 1}, errStore)
	if s.deliveries["a"] != domain.DeliveryStateCommitted || s.deliveries["b"] != domain.DeliveryStateCommitting || s.deliveries["c"] != domain.DeliveryStateCommitting {
		t.Fatal(s.deliveries)
	}
	s.failAt = ""
	s.boot(opts, domain.ReconcileReport{CommittedDeliveries: 2}, nil)
	s.boot(opts, domain.ReconcileReport{}, nil)
	if !slices.Equal(probes, []string{"a", "b", "b", "c"}) || len(s.observations) != 3 || !slices.Equal(s.calls, []string{
		"boot", "runs", "release r", "deliveries", "settle a", "settle b",
		"boot", "runs", "deliveries", "settle b", "settle c",
		"boot", "runs", "deliveries",
	}) {
		t.Fatalf("probes %v, calls %v", probes, s.calls)
	}
}

func TestCancelledBootLeavesIntentUnsettled(t *testing.T) {
	s := newStore(t)
	s.deliveries["d"] = domain.DeliveryStateCommitting
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := New(s, Options{Probe: probeFunc(func(context.Context, domain.DeliveryIntent) (domain.DeliveryObservation, error) {
		cancel()
		return domain.DeliveryObservation{}, context.Canceled
	})})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Run(ctx); !errors.Is(err, context.Canceled) || !slices.Equal(s.calls, []string{"boot", "runs", "deliveries"}) {
		t.Fatalf("calls %v, error %v", s.calls, err)
	}
	s.boot(Options{}, domain.ReconcileReport{UncertainDeliveries: 1}, nil)
}

func TestCancelledDrainKeepsLock(t *testing.T) {
	s := newStore(t)
	scope := `{"pid":3}`
	s.runs["r"] = domain.Run{RunID: "r", ResourceState: domain.ResourceStateDraining, ProcessScopeJSON: &scope}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := New(s, Options{Inspector: inspectorFunc(func(context.Context, string) (domain.DrainProof, error) {
		cancel()
		return domain.DrainProof{Empty: true}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Run(ctx); !errors.Is(err, context.Canceled) || !slices.Equal(s.calls, []string{"boot", "runs"}) {
		t.Fatalf("calls %v, error %v", s.calls, err)
	}
	s.boot(Options{}, domain.ReconcileReport{BlockedDrains: 1}, nil)
}

func TestNoCountWhenRowsAlreadyTransitioned(t *testing.T) {
	s := newStore(t)
	scope := `{"pid":4}`
	s.runs["r"] = domain.Run{RunID: "r", ResourceState: domain.ResourceStateDraining, ProcessScopeJSON: &scope}
	s.deliveries["d"] = domain.DeliveryStateCommitting
	// Simulate losing both conditional updates after the lists were read.
	s.boot(Options{
		Inspector: inspectorFunc(func(context.Context, string) (domain.DrainProof, error) {
			s.runs["r"] = domain.Run{RunID: "r", ResourceState: domain.ResourceStateQuiescent}
			return domain.DrainProof{Empty: true}, nil
		}),
		Probe: probeFunc(func(context.Context, domain.DeliveryIntent) (domain.DeliveryObservation, error) {
			s.deliveries["d"] = domain.DeliveryStateCommitted
			return domain.DeliveryObservation{Outcome: domain.ObservationOutcomeNotApplied}, nil
		}),
	}, domain.ReconcileReport{}, nil)
	if len(s.quiescent) != 0 || len(s.observations) != 0 || s.deliveries["d"] != domain.DeliveryStateCommitted {
		t.Fatalf("overwrote settled rows: %+v", s)
	}
}
