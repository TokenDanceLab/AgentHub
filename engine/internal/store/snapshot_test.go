package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func snapshot(t *testing.T, s domain.Store, id string) domain.EngineSnapshot {
	t.Helper()
	got, err := s.ReadSnapshot(t.Context(), id)
	must(t, err)
	if id == "" {
		equal(t, got.Selected, nil)
	} else if got.Selected == nil || got.Selected.Work.WorkID != id {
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
	equal(t, len(empty.Repos), 0)
	equal(t, len(empty.Works), 0)
	equal(t, len(empty.WorkSummaries), 0)

	w := work(t, s, repo(t, s))
	other := work(t, s, repo(t, s))
	// A delivered revision keeps its checks and decision, even when a newer
	// revision with the same digest becomes the selection's review target.
	first := candidate(t, s, w)
	begin(t, s, first)
	must(t, s.FinishDelivery(ctx, first.DeliveryID, domain.DeliveryObservation{
		Outcome: domain.ObservationOutcomeApplied, ReceiptJSON: "{}",
	}, 12))
	latest := candidate(t, s, w)
	latest.CreatedAt = 13
	plan(t, s, latest)

	before := seq(t, s)
	repos, err := s.ListRepos(ctx)
	must(t, err)
	works, err := s.ListWorks(ctx, "")
	must(t, err)
	got := snapshot(t, s, "")
	equal(t, got.Seq, before)
	equal(t, slices.Equal(got.Repos, repos), true)
	equal(t, slices.Equal(got.Works, works), true)
	equal(t, len(got.WorkSummaries), 2)
	equal(t, got.WorkSummaries[other.WorkID], domain.WorkSummary{Badge: "open"})
	equal(t, got.WorkSummaries[w.WorkID], domain.WorkSummary{Badge: "verified"})

	d := snapshot(t, s, w.WorkID).Selected
	equal(t, d.Work, works[0])
	equal(t, len(d.Revisions), 2)
	equal(t, d.Revisions[0].State, domain.RevisionStateDelivered)
	equal(t, d.Revisions[1].State, domain.RevisionStateApproved)
	equal(t, len(d.Checks), 1)
	equal(t, d.Checks[0].RevisionID, latest.RevisionID)
	equal(t, len(d.Decisions), 1)
	equal(t, d.Decisions[0].DecisionID, latest.DecisionID)
	equal(t, len(d.Deliveries), 2)
	equal(t, d.Deliveries[0].DeliveryID, first.DeliveryID)
	equal(t, d.Deliveries[1].DeliveryID, latest.DeliveryID)
	equal(t, seq(t, s), before)

	_, err = s.CaptureRevision(ctx, revision(w, digestB))
	must(t, err)
	draft := snapshot(t, s, w.WorkID)
	equal(t, draft.WorkSummaries[w.WorkID].Badge, "draft")
	equal(t, len(draft.Selected.Checks), 0)
	equal(t, len(draft.Selected.Decisions), 0)
}

func TestReadSnapshotBadgePriority(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	repository := repo(t, s)
	w, other := work(t, s, repository), work(t, s, repository)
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
	// A pending interaction counts even without a waiting agent. A later
	// check run must not replace the last agent's harness.
	c, err := s.CreateRun(ctx, run(w, domain.RunKindCheck))
	must(t, err)
	i := interaction(c, domain.PermissionTierT1)
	must(t, s.CreateInteraction(ctx, i))
	del := candidate(t, s, w)
	begin(t, s, del)
	must(t, s.FinishDelivery(ctx, del.DeliveryID, domain.DeliveryObservation{Outcome: domain.ObservationOutcomeUnknown}, 12))
	got := snapshot(t, s, w.WorkID)
	equal(t, got.WorkSummaries[other.WorkID].Badge, "waiting_interaction")
	equal(t, got.WorkSummaries[w.WorkID], domain.WorkSummary{Badge: "uncertain", HarnessID: "latest"})
	equal(t, len(got.Selected.Runs), 3)
	equal(t, got.Selected.Runs[2].RunID, c.RunID)
	equal(t, len(got.Selected.Interactions), 1)
	equal(t, got.Selected.Interactions[0], i)

	must(t, s.FinishDelivery(ctx, del.DeliveryID, domain.DeliveryObservation{Outcome: domain.ObservationOutcomeNotApplied}, 13))
	equal(t, snapshot(t, s, "").WorkSummaries[w.WorkID].Badge, "waiting_interaction")
	must(t, s.DecideInteraction(ctx, i.InteractionID, c.RunID, domain.InteractionStateRejected, "{}", 14))
	c.State, c.ResourceState, c.FinishedAt = domain.RunStateCompleted, domain.ResourceStateDraining, new(int64(15))
	must(t, s.TransitionRun(ctx, c.RunID, domain.RunStateRunning, c))
	got = snapshot(t, s, w.WorkID)
	equal(t, len(got.Selected.Interactions), 0)
	equal(t, got.WorkSummaries[w.WorkID].Badge, "running")
	_, err = s.MarkRunQuiescent(ctx, c.RunID, "boot", "{}", 16)
	must(t, err)
	equal(t, snapshot(t, s, "").WorkSummaries[w.WorkID], domain.WorkSummary{Badge: "verified", HarnessID: "latest"})
}

func TestReadSnapshotErrors(t *testing.T) {
	db := open(t, t.TempDir())
	work(t, db, repo(t, db))
	var s domain.Store = db
	got, err := s.ReadSnapshot(t.Context(), "missing")
	code(t, err, domain.ErrCodeNotFound)
	equal(t, got.Seq, int64(0))
	equal(t, len(got.Works), 0)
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
			w := work(t, db, repo(t, db))
			candidate(t, db, w)
			var s domain.Store = db
			_, err := snapshotPeer(t, dir).Exec(tc.fault)
			must(t, err)
			id := ""
			if tc.name == "decisions" {
				snapshot(t, s, "") // A list-only read needs no decision payloads.
				id = w.WorkID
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
	w := work(t, s, repo(t, s))
	before := seq(t, s)
	tx, err := snapshotPeer(t, dir).BeginTx(t.Context(), nil)
	must(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(t.Context(), "UPDATE works SET state='archived' WHERE work_id=?", w.WorkID)
	must(t, err)

	// WAL readers can proceed while another connection holds the write lock.
	got := snapshot(t, s, w.WorkID)
	equal(t, got.Seq, before)
	equal(t, got.Works[0], w)
	equal(t, got.Selected.Work, w)
	equal(t, got.WorkSummaries[w.WorkID].Badge, "open")
}

func TestReadSnapshotConcurrentChanges(t *testing.T) {
	ctx := t.Context()
	db := open(t, t.TempDir())
	w := work(t, db, repo(t, db))
	var s domain.Store = db
	r, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	base, err := db.LatestEventSeq(ctx)
	must(t, err)

	// Each request and decision advances the cursor exactly once, changing
	// the run, pending queue and badge together. Either side of a write is valid.
	for n := range 32 {
		i := interaction(r, domain.PermissionTierT1)
		done := make(chan error, 1)
		go func() { done <- s.CreateInteraction(ctx, i) }()
		got := snapshot(t, s, w.WorkID)
		must(t, <-done)
		equal(t, len(got.Selected.Runs), 1)
		switch got.Seq - base - int64(2*n) {
		case 0:
			equal(t, got.WorkSummaries[w.WorkID].Badge, "running")
			equal(t, got.Selected.Runs[0].State, domain.RunStateRunning)
			equal(t, len(got.Selected.Interactions), 0)
		case 1:
			equal(t, got.WorkSummaries[w.WorkID].Badge, "waiting_interaction")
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
	w := work(t, s, repo(t, s))
	d := candidate(t, s, w)
	r, err := s.GetActiveRevision(ctx, d.WorkID)
	must(t, err)
	lint := check(r)
	lint.CheckName = "lint"
	must(t, s.CreateCheck(ctx, lint))
	_, err = s.FailInflightOnBoot(ctx, "boot", 20)
	must(t, err)
	for _, selected := range []string{"", w.WorkID} {
		equal(t, snapshot(t, s, selected).WorkSummaries[w.WorkID].Badge, "rerun_required")
	}
	lint = check(r)
	lint.CheckName = "lint"
	must(t, s.CreateCheck(ctx, lint))
	must(t, s.CompleteCheck(ctx, lint.CheckID, domain.CheckStatusPassed, new(0), "{}", false, 22))
	equal(t, snapshot(t, s, "").WorkSummaries[w.WorkID].Badge, "verified")
	test := check(r)
	must(t, s.CreateCheck(ctx, test))
	must(t, s.CompleteCheck(ctx, test.CheckID, domain.CheckStatusFailed, new(1), "{}", false, 24))
	equal(t, snapshot(t, s, "").WorkSummaries[w.WorkID].Badge, "check_failed")
}

func TestSnapshotShowsLatestAgentOutcomeUntilNewWork(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	registry := repo(t, s)
	other := work(t, s, registry)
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
			w := work(t, s, registry)
			candidate(t, s, w)
			a := run(w, domain.RunKindAgent)
			a.HarnessID = "second"
			a.State, a.ResourceState, a.FinishedAt = tc.state, domain.ResourceStateQuiescent, new(int64(11))
			if tc.code != "" {
				a.ErrorCode = &tc.code
			}
			_, err := s.CreateRun(ctx, a)
			must(t, err)
			for _, id := range []string{"", other.WorkID, w.WorkID} {
				equal(t, snapshot(t, s, id).WorkSummaries[w.WorkID], domain.WorkSummary{Badge: tc.want, HarnessID: a.HarnessID})
			}
			// A manual capture supersedes the failed attempt even with equal timestamps.
			r := revision(w, digestB)
			r.CreatedAt = *a.FinishedAt
			_, err = s.CaptureRevision(ctx, r)
			must(t, err)
			equal(t, snapshot(t, s, "").WorkSummaries[w.WorkID].Badge, "draft")
			_, err = s.CreateRun(ctx, run(w, domain.RunKindCheck))
			must(t, err)
			equal(t, snapshot(t, s, other.WorkID).WorkSummaries[w.WorkID], domain.WorkSummary{Badge: "checking", HarnessID: a.HarnessID})
		})
	}
}
