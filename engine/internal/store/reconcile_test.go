package store

import (
	"encoding/json"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestStoreReconcilePrimitives(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s := open(t, dir)
	repository := project(t, s)
	w := thread(t, s, repository)
	a, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	must(t, s.UpdateRunScope(ctx, a.RunID, `{"pid":10}`))
	grant := interaction(a, domain.PermissionTierT1)
	must(t, s.CreateInteraction(ctx, grant))
	must(t, s.DecideInteraction(ctx, grant.InteractionID, a.RunID, domain.InteractionStateApprovedForRun, "{}", 8))
	pending := interaction(a, domain.PermissionTierT2)
	must(t, s.CreateInteraction(ctx, pending))
	cRun, err := s.CreateRun(ctx, run(w, domain.RunKindCheck))
	must(t, err)
	rev, err := s.CaptureRevision(ctx, revision(w, digestA))
	must(t, err)
	c := check(rev)
	c.RunID = &cRun.RunID
	must(t, s.CreateCheck(ctx, c))
	planned := candidate(t, s, thread(t, s, repository))
	plan(t, s, planned)
	type scenario struct {
		outcome domain.ObservationOutcome
		state   domain.DeliveryState
		code    domain.ErrorCode
		d       domain.Delivery
	}
	cases := []scenario{
		{domain.ObservationOutcomeApplied, domain.DeliveryStateCommitted, "", candidate(t, s, thread(t, s, repository))},
		{domain.ObservationOutcomeNotApplied, domain.DeliveryStateFailed, domain.ErrCodeDeliveryNotApplied, candidate(t, s, thread(t, s, repository))},
		{domain.ObservationOutcomeUnknown, domain.DeliveryStateUncertain, domain.ErrCodeDeliveryUncertain, candidate(t, s, thread(t, s, repository))},
	}
	for _, tc := range cases {
		begin(t, s, tc.d)
	}
	before := seq(t, s)
	must(t, s.Close())
	s = open(t, dir)
	summary, err := s.FailInflightOnBoot(ctx, "boot1", 20)
	must(t, err)
	equal(t, summary, domain.BootFailSummary{RejectedInteractions: 1, InterruptedRuns: 2, InterruptedChecks: 1, FailedPlannedDeliveries: 1})
	equal(t, seq(t, s), before+5)
	equal(t, scalar[string](t, s, "SELECT state FROM interactions WHERE interaction_id=?", pending.InteractionID), "rejected_on_recovery")
	granted, err := s.HasRunGrant(ctx, a.RunID, grant.ScopeKey)
	must(t, err)
	equal(t, granted, false)
	draining, err := s.ListDrainingRuns(ctx)
	must(t, err)
	equal(t, len(draining), 2)
	equal(t, draining[0].RunID, a.RunID)
	equal(t, *draining[0].ProcessScopeJSON, `{"pid":10}`)
	equal(t, draining[1].RunID, cRun.RunID)
	for _, r := range draining {
		equal(t, r.State, domain.RunStateInterrupted)
		equal(t, *r.FinishedAt, int64(20))
	}
	cs, err := s.ListChecksByRevision(ctx, rev.RevisionID)
	must(t, err)
	equal(t, cs[0].Status, domain.CheckStatusInterrupted)
	equal(t, cs[0].Stale, true)
	failed, err := s.GetDeliveryByIdempotencyKey(ctx, planned.IdempotencyKey)
	must(t, err)
	equal(t, failed.State, domain.DeliveryStateFailed)
	equal(t, *failed.ErrorCode, string(domain.ErrCodeDeliveryNotStarted))
	for idx, reason := range []domain.ErrorCode{"DENIED", "BUSY", "DENIED"} {
		changed, err := s.RecordDrainBlocked(ctx, a.RunID, "boot1", reason, "{}", 21)
		must(t, err)
		equal(t, changed, idx < 2)
	}
	_, err = s.CreateRun(ctx, run(w, domain.RunKindAgent))
	code(t, err, domain.ErrCodeThreadBusy)
	changed, err := s.MarkRunQuiescent(ctx, cRun.RunID, "boot1", "{}", 22)
	must(t, err)
	equal(t, changed, true)
	intents, err := s.ListCommittingDeliveries(ctx)
	must(t, err)
	equal(t, len(intents), 3)
	for i, tc := range cases {
		intent := intents[i]
		equal(t, intent.DeliveryID, tc.d.DeliveryID)
		equal(t, len(intent.PhaseEvents), 2)
		equal(t, intent.PhaseEvents[0].EventType, "delivery.planned")
		equal(t, intent.PhaseEvents[1].EventType, "delivery.committing")
		if intent.PhaseEvents[0].Seq >= intent.PhaseEvents[1].Seq {
			t.Fatal("unordered phases")
		}
		var fields map[string]string
		must(t, json.Unmarshal([]byte(intent.PhaseEvents[1].PayloadJSON), &fields))
		equal(t, fields["tree"], "expected")
		equal(t, fields["delivery_id"], tc.d.DeliveryID)
		obs := domain.DeliveryObservation{Outcome: tc.outcome, ReceiptJSON: `{"head":"actual"}`}
		for n := range 2 {
			changed, err := s.SettleCommittingDelivery(ctx, tc.d.DeliveryID, "boot1", obs, 23)
			must(t, err)
			equal(t, changed, n == 0)
		}
		d, err := s.GetDelivery(ctx, tc.d.DeliveryID)
		must(t, err)
		equal(t, d.State, tc.state)
		equal(t, *d.ReceiptJSON, obs.ReceiptJSON)
		rev, err := s.GetRevision(ctx, d.RevisionID)
		must(t, err)
		if tc.outcome == domain.ObservationOutcomeApplied {
			equal(t, rev.State, domain.RevisionStateDelivered)
			w, err := s.GetThread(ctx, d.ThreadID)
			must(t, err)
			equal(t, w.UpdatedAt, int64(23))
		} else {
			equal(t, *d.ErrorCode, string(tc.code))
			equal(t, rev.State, domain.RevisionStateApproved)
		}
	}
	equal(t, seq(t, s), before+11)
	before = seq(t, s)
	must(t, s.Close())
	s = open(t, dir)
	summary, err = s.FailInflightOnBoot(ctx, "boot2", 30)
	must(t, err)
	equal(t, summary, domain.BootFailSummary{})
	changed, err = s.RecordDrainBlocked(ctx, a.RunID, "boot2", "DENIED", `{"new":1}`, 30)
	must(t, err)
	equal(t, changed, false)
	changed, err = s.MarkRunQuiescent(ctx, cRun.RunID, "boot2", "{}", 30)
	must(t, err)
	equal(t, changed, false)
	intents, err = s.ListCommittingDeliveries(ctx)
	must(t, err)
	equal(t, len(intents), 0)
	equal(t, seq(t, s), before)
	draining, err = s.ListDrainingRuns(ctx)
	must(t, err)
	equal(t, len(draining), 1)
	changed, err = s.MarkRunQuiescent(ctx, a.RunID, "boot2", "{}", 31)
	must(t, err)
	equal(t, changed, true)
	_, err = s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	events, err := s.ListEventsSince(ctx, w.ThreadID, before, 1)
	must(t, err)
	equal(t, len(events), 1)
	equal(t, events[0].EventType, "run.quiescent")
	other := candidate(t, s, thread(t, s, repository))
	other.TargetKey = cases[2].d.TargetKey
	_, _, err = s.PlanDelivery(ctx, other)
	code(t, err, domain.ErrCodeTargetBusy)
}

func TestInterruptedSessionRetainsBindingWithoutRestoringPermissions(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s := open(t, dir)
	repository := project(t, s)
	w := thread(t, s, repository)
	other := thread(t, s, repository)
	a, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	code(t, s.BindRunSession(ctx, other.ThreadID, a.RunID, "s1"), domain.ErrCodeThreadBusy)
	must(t, s.BindRunSession(ctx, w.ThreadID, a.RunID, "s1"))
	code(t, s.BindRunSession(ctx, w.ThreadID, a.RunID, "replacement"), domain.ErrCodeThreadBusy)
	grant := interaction(a, domain.PermissionTierT1)
	must(t, s.CreateInteraction(ctx, grant))
	must(t, s.DecideInteraction(ctx, grant.InteractionID, a.RunID, domain.InteractionStateApprovedForRun, "{}", 6))
	pending := interaction(a, domain.PermissionTierT2)
	must(t, s.CreateInteraction(ctx, pending))
	must(t, s.Close())
	s = open(t, dir)
	recovered, err := s.FailInflightOnBoot(ctx, "restart", 7)
	must(t, err)
	equal(t, recovered.RejectedInteractions, 1)
	equal(t, recovered.InterruptedRuns, 1)
	_, err = s.MarkRunQuiescent(ctx, a.RunID, "restart", "{}", 8)
	must(t, err)
	code(t, s.BindRunSession(ctx, w.ThreadID, a.RunID, "stale"), domain.ErrCodeThreadBusy)
	for _, input := range []domain.Run{run(other, domain.RunKindAgent), run(w, domain.RunKindCheck)} {
		_, err = s.CreateResumedRun(ctx, input)
		code(t, err, domain.ErrCodeInvalidRequest)
	}
	wrong := run(w, domain.RunKindAgent)
	wrong.HarnessID = "other"
	_, err = s.CreateResumedRun(ctx, wrong)
	code(t, err, domain.ErrCodeInvalidRequest)
	resumed, err := s.CreateResumedRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	equal(t, *resumed.HarnessSessionRef, "s1")
	equal(t, resumed.Attempt, 2)
	for _, id := range []string{a.RunID, resumed.RunID} {
		granted, err := s.HasRunGrant(ctx, id, grant.ScopeKey)
		must(t, err)
		equal(t, granted, false)
	}
	equal(t, len(snapshot(t, s, w.ThreadID).Selected.Interactions), 0)
	// Another interruption even before initialize must not erase an explicit
	// continuation. A fresh run, however, must never inherit the old session.
	_, err = s.FailInflightOnBoot(ctx, "again", 9)
	must(t, err)
	_, err = s.MarkRunQuiescent(ctx, resumed.RunID, "again", "{}", 10)
	must(t, err)
	retry, err := s.CreateResumedRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	equal(t, *retry.HarnessSessionRef, "s1")
	must(t, s.BindRunSession(ctx, w.ThreadID, retry.RunID, "s1"))
	done := domain.Run{State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent, FinishedAt: new(int64(11))}
	must(t, s.TransitionRun(ctx, retry.RunID, domain.RunStateRunning, done))
	_, err = s.CreateResumedRun(ctx, run(w, domain.RunKindAgent))
	code(t, err, domain.ErrCodeInvalidRequest)
}
