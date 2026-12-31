package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func snapshot(t *testing.T, s domain.Store, id string) domain.EngineSnapshot {
	t.Helper()
	got, err := s.ReadSnapshot(t.Context(), id)
	must(t, err)
	if id == "" {
		equal(t, got.Selected, nil)
	} else if got.Selected == nil || got.Selected.Thread.ThreadID != id {
		t.Fatalf("missing or wrong selection for %q: %+v", id, got.Selected)
	}
	return got
}

func snapshotPeer(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "engine.db"))
	must(t, err)
	t.Cleanup(func() { must(t, db.Close()) })
	return db
}

func TestReadSnapshotSelection(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	empty := snapshot(t, s, "")
	equal(t, empty.Seq, int64(0))
	equal(t, len(empty.Projects), 0)
	equal(t, len(empty.Threads), 0)
	equal(t, len(empty.ThreadSummaries), 0)

	w := thread(t, s, project(t, s))
	other := thread(t, s, project(t, s))
	first := candidate(t, s, w)
	begin(t, s, first)
	must(t, s.FinishDelivery(ctx, first.DeliveryID, domain.DeliveryObservation{
		Outcome: domain.ObservationOutcomeApplied, ReceiptJSON: "{}",
	}, 12))
	latest := candidate(t, s, w)
	latest.CreatedAt = 13
	plan(t, s, latest)

	before := seq(t, s)
	projects, err := s.ListProjects(ctx)
	must(t, err)
	threads, err := s.ListThreads(ctx, "")
	must(t, err)
	got := snapshot(t, s, "")
	equal(t, got.Seq, before)
	if !reflect.DeepEqual(got.Projects, projects) {
		t.Fatalf("projects mismatch: %+v vs %+v", got.Projects, projects)
	}
	if !reflect.DeepEqual(got.Threads, threads) {
		t.Fatalf("threads mismatch: %+v vs %+v", got.Threads, threads)
	}
	equal(t, len(got.ThreadSummaries), 2)
	equal(t, got.ThreadSummaries[other.ThreadID], domain.ThreadSummary{Badge: "active"})
	equal(t, got.ThreadSummaries[w.ThreadID], domain.ThreadSummary{Badge: "verified"})

	d := snapshot(t, s, w.ThreadID).Selected
	equal(t, d.Thread, threads[0])
	equal(t, len(d.Revisions), 2)
	equal(t, d.Revisions[0].State, domain.RevisionStateDelivered)
	equal(t, d.Revisions[1].State, domain.RevisionStateApproved)
	equal(t, len(d.Checks), 1)
	equal(t, d.Checks[0].RevisionID, latest.RevisionID)
	equal(t, len(d.Decisions), 1)
	equal(t, d.Decisions[0].DecisionID, *latest.DecisionID)
	equal(t, len(d.Deliveries), 2)
	equal(t, d.Deliveries[0].DeliveryID, first.DeliveryID)
	equal(t, d.Deliveries[1].DeliveryID, latest.DeliveryID)
	equal(t, seq(t, s), before)

	_, err = s.CaptureRevision(ctx, revision(w, digestB))
	must(t, err)
	draft := snapshot(t, s, w.ThreadID)
	equal(t, draft.ThreadSummaries[w.ThreadID].Badge, "draft")
	equal(t, len(draft.Selected.Checks), 0)
	equal(t, len(draft.Selected.Decisions), 0)
}

func TestReadSnapshotBadgePriority(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	w, other := thread(t, s, p), thread(t, s, p)
	waiting := run(other, domain.RunKindAgent)
	waiting.State = domain.RunStateWaitingInteraction
	_, err := s.CreateRun(ctx, waiting)
	must(t, err)

	for _, harness := range []string{"old", "latest"} {
		r := run(w, domain.RunKindAgent)
		r.HarnessID = harness
		r.State, r.ResourceState, r.FinishedAt = domain.RunStateCompleted, domain.ResourceStateQuiescent, new(int64(5))
		_, err := s.CreateRun(ctx, r)
		must(t, err)
	}
	c, err := s.CreateRun(ctx, run(w, domain.RunKindCheck))
	must(t, err)
	i := interaction(c, domain.PermissionTierT1)
	must(t, s.CreateInteraction(ctx, i))
	del := candidate(t, s, w)
	begin(t, s, del)
	must(t, s.FinishDelivery(ctx, del.DeliveryID, domain.DeliveryObservation{Outcome: domain.ObservationOutcomeUnknown}, 12))
	got := snapshot(t, s, w.ThreadID)
	equal(t, got.ThreadSummaries[other.ThreadID].Badge, "waiting_interaction")
	equal(t, got.ThreadSummaries[w.ThreadID], domain.ThreadSummary{Badge: "uncertain", HarnessID: "latest"})
	equal(t, len(got.Selected.Runs), 3)
	equal(t, got.Selected.Runs[2].RunID, c.RunID)
	equal(t, len(got.Selected.Interactions), 1)
	equal(t, got.Selected.Interactions[0], i)

	must(t, s.FinishDelivery(ctx, del.DeliveryID, domain.DeliveryObservation{Outcome: domain.ObservationOutcomeNotApplied}, 13))
	equal(t, snapshot(t, s, "").ThreadSummaries[w.ThreadID].Badge, "waiting_interaction")
	must(t, s.DecideInteraction(ctx, i.InteractionID, c.RunID, domain.InteractionStateRejected, "{}", 14))
	c.State, c.ResourceState, c.FinishedAt = domain.RunStateCompleted, domain.ResourceStateDraining, new(int64(15))
	must(t, s.TransitionRun(ctx, c.RunID, domain.RunStateRunning, c))
	got = snapshot(t, s, w.ThreadID)
	equal(t, len(got.Selected.Interactions), 0)
	equal(t, got.ThreadSummaries[w.ThreadID].Badge, "running")
	_, err = s.MarkRunQuiescent(ctx, c.RunID, "boot", "{}", 16)
	must(t, err)
	equal(t, snapshot(t, s, "").ThreadSummaries[w.ThreadID], domain.ThreadSummary{Badge: "verified", HarnessID: "latest"})
}

func TestReadSnapshotErrors(t *testing.T) {
	db := open(t, t.TempDir())
	thread(t, db, project(t, db))
	var s domain.Store = db
	got, err := s.ReadSnapshot(t.Context(), "missing")
	code(t, err, domain.ErrCodeNotFound)
	equal(t, got.Seq, int64(0))
	equal(t, len(got.Threads), 0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = s.ReadSnapshot(ctx, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read: %v", err)
	}

	for _, tc := range []struct{ name, fault string }{
		{"summaries", "ALTER TABLE deliveries RENAME TO unavailable"},
		{"checks", "ALTER TABLE checks RENAME TO unavailable"},
		{"decisions", "ALTER TABLE decisions RENAME TO unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			db := open(t, dir)
			w := thread(t, db, project(t, db))
			candidate(t, db, w)
			var s domain.Store = db
			_, err := snapshotPeer(t, dir).Exec(tc.fault)
			must(t, err)
			id := ""
			if tc.name == "decisions" {
				snapshot(t, s, "")
				id = w.ThreadID
			}
			got, err := s.ReadSnapshot(t.Context(), id)
			if err == nil || domain.HasCode(err, domain.ErrCodeNotFound) || got.Seq != 0 || got.Selected != nil {
				t.Fatalf("broken %s returned %+v, %v", tc.name, got, err)
			}
		})
	}
}

func TestReadSnapshotDuringUncommittedWrite(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	w := thread(t, s, project(t, s))
	before := seq(t, s)
	tx, err := snapshotPeer(t, dir).BeginTx(t.Context(), nil)
	must(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(t.Context(), "UPDATE threads SET state='archived' WHERE thread_id=?", w.ThreadID)
	must(t, err)

	got := snapshot(t, s, w.ThreadID)
	equal(t, got.Seq, before)
	equal(t, got.Threads[0], w)
	equal(t, got.Selected.Thread, w)
	equal(t, got.ThreadSummaries[w.ThreadID].Badge, "active")
}

func TestReadSnapshotConcurrentChanges(t *testing.T) {
	ctx := t.Context()
	db := open(t, t.TempDir())
	w := thread(t, db, project(t, db))
	var s domain.Store = db
	r, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	base, err := db.LatestEventSeq(ctx)
	must(t, err)

	for n := range 32 {
		i := interaction(r, domain.PermissionTierT1)
		done := make(chan error, 1)
		go func() { done <- s.CreateInteraction(ctx, i) }()
		got := snapshot(t, s, w.ThreadID)
		must(t, <-done)
		equal(t, len(got.Selected.Runs), 1)
		switch got.Seq - base - int64(2*n) {
		case 0:
			equal(t, got.ThreadSummaries[w.ThreadID].Badge, "running")
			equal(t, got.Selected.Runs[0].State, domain.RunStateRunning)
			equal(t, len(got.Selected.Interactions), 0)
		case 1:
			equal(t, got.ThreadSummaries[w.ThreadID].Badge, "waiting_interaction")
			equal(t, got.Selected.Runs[0].State, domain.RunStateWaitingInteraction)
			equal(t, len(got.Selected.Interactions), 1)
			equal(t, got.Selected.Interactions[0].InteractionID, i.InteractionID)
		default:
			t.Fatalf("cursor %d outside write %d", got.Seq, n)
		}
		must(t, s.DecideInteraction(ctx, i.InteractionID, r.RunID, domain.InteractionStateRejected, "{}", 6))
	}
}

func TestSnapshotDoesNotAdvertiseInterruptedOrFailedApprovalAsVerified(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := thread(t, s, project(t, s))
	d := candidate(t, s, w)
	r, err := s.GetActiveRevision(ctx, d.ThreadID)
	must(t, err)
	lint := check(r)
	lint.CheckName = "lint"
	must(t, s.CreateCheck(ctx, lint))
	_, err = s.FailInflightOnBoot(ctx, "boot", 20)
	must(t, err)
	for _, selected := range []string{"", w.ThreadID} {
		equal(t, snapshot(t, s, selected).ThreadSummaries[w.ThreadID].Badge, "rerun_required")
	}
	lint = check(r)
	lint.CheckName = "lint"
	must(t, s.CreateCheck(ctx, lint))
	must(t, s.CompleteCheck(ctx, lint.CheckID, domain.CheckStatusPassed, new(0), "{}", false, 22))
	equal(t, snapshot(t, s, "").ThreadSummaries[w.ThreadID].Badge, "verified")
	test := check(r)
	must(t, s.CreateCheck(ctx, test))
	must(t, s.CompleteCheck(ctx, test.CheckID, domain.CheckStatusFailed, new(1), "{}", false, 24))
	equal(t, snapshot(t, s, "").ThreadSummaries[w.ThreadID].Badge, "check_failed")
}

func TestSnapshotShowsLatestAgentOutcomeUntilNewWork(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	other := thread(t, s, p)
	for _, tc := range []struct {
		state      domain.RunState
		code, want string
	}{
		{domain.RunStateFailed, "HARNESS_UNAVAILABLE", "failed"},
		{domain.RunStateFailed, "REVISION_CAPTURE_FAILED", "capture_failed"},
		{domain.RunStateCancelled, "", "cancelled"},
		{domain.RunStateInterrupted, "ENGINE_RESTARTED", "interrupted"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			w := thread(t, s, p)
			candidate(t, s, w)
			a := run(w, domain.RunKindAgent)
			a.HarnessID = "second"
			a.State, a.ResourceState, a.FinishedAt = tc.state, domain.ResourceStateQuiescent, new(int64(11))
			if tc.code != "" {
				a.ErrorCode = &tc.code
			}
			_, err := s.CreateRun(ctx, a)
			must(t, err)
			for _, id := range []string{"", other.ThreadID, w.ThreadID} {
				equal(t, snapshot(t, s, id).ThreadSummaries[w.ThreadID], domain.ThreadSummary{Badge: tc.want, HarnessID: a.HarnessID})
			}
			r := revision(w, digestB)
			r.CreatedAt = *a.FinishedAt
			_, err = s.CaptureRevision(ctx, r)
			must(t, err)
			equal(t, snapshot(t, s, "").ThreadSummaries[w.ThreadID].Badge, "draft")
			_, err = s.CreateRun(ctx, run(w, domain.RunKindCheck))
			must(t, err)
			equal(t, snapshot(t, s, other.ThreadID).ThreadSummaries[w.ThreadID], domain.ThreadSummary{Badge: "checking", HarnessID: a.HarnessID})
		})
	}
}
