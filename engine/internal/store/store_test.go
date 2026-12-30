package store

import (
	"reflect"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

var digestA = strings.Repeat("a", 64)
var digestB = strings.Repeat("b", 64)

func repo(t *testing.T, s *Store) domain.Repo {
	t.Helper()
	id := domain.NewUUIDv7()
	r := domain.Repo{RepoID: id, RootPath: "repo-" + id, DefaultBranch: "main", State: domain.RepoStateActive, CreatedAt: 1}
	must(t, s.CreateRepo(t.Context(), r))
	return r
}

func work(t *testing.T, s *Store, r domain.Repo) domain.Work {
	t.Helper()
	id := domain.NewUUIDv7()
	w := domain.Work{WorkID: id, RepoID: r.RepoID, Title: "test", AdapterKind: domain.AdapterKindGit, WorktreePath: "tree-" + id,
		BranchName: "test-" + id, BaseCommit: "base", TargetBranch: "main", State: domain.WorkStateOpen, CreatedAt: 2, UpdatedAt: 2}
	must(t, s.CreateWork(t.Context(), w))
	return w
}

func run(w domain.Work, kind domain.RunKind) domain.Run {
	return domain.Run{RunID: domain.NewUUIDv7(), WorkID: w.WorkID, Kind: kind, HarnessID: "test", State: domain.RunStateRunning,
		ResourceState: domain.ResourceStateActive, CreatedAt: 3, StartedAt: new(int64(4))}
}

func interaction(r domain.Run, tier domain.PermissionTier) domain.Interaction {
	return domain.Interaction{InteractionID: domain.NewUUIDv7(), RunID: r.RunID, RequestID: domain.NewUUIDv7(), Kind: domain.InteractionKindPermission,
		Tier: tier, ScopeKey: "test", ActionSummary: "test", PayloadJSON: "{}", State: domain.InteractionStatePending, CreatedAt: 5}
}

func revision(w domain.Work, digest string) domain.Revision {
	return domain.Revision{RevisionID: domain.NewUUIDv7(), WorkID: w.WorkID, Source: domain.RevisionSourceSubmit,
		BaseCommit: "base", HeadCommit: "head", ContentDigest: digest, DiffSummaryJSON: "{}", CreatedAt: 6}
}

func check(r domain.Revision) domain.Check {
	return domain.Check{CheckID: domain.NewUUIDv7(), RevisionID: r.RevisionID, ContentDigest: r.ContentDigest,
		CheckName: "unit", CommandDigest: digestB, Status: domain.CheckStatusRunning, EvidenceJSON: "{}", StartedAt: new(int64(7))}
}

func candidate(t *testing.T, s *Store, w domain.Work) domain.Delivery {
	t.Helper()
	ctx := t.Context()
	r, err := s.CaptureRevision(ctx, revision(w, digestA))
	must(t, err)
	c := check(r)
	must(t, s.CreateCheck(ctx, c))
	must(t, s.CompleteCheck(ctx, c.CheckID, domain.CheckStatusPassed, new(int(0)), "{}", false, 8))
	d := domain.Decision{DecisionID: domain.NewUUIDv7(), RevisionID: r.RevisionID, ContentDigest: r.ContentDigest,
		TargetDigest: digestB, Verdict: domain.DecisionVerdictAccept, DecidedAt: 9}
	must(t, s.RecordDecision(ctx, d))
	return domain.Delivery{DeliveryID: domain.NewUUIDv7(), WorkID: w.WorkID, RevisionID: r.RevisionID, ContentDigest: r.ContentDigest,
		DecisionID: d.DecisionID, Mode: domain.DeliveryModeBranch, TargetDigest: d.TargetDigest, TargetKey: w.BranchName,
		TargetSpecJSON: "{}", IdempotencyKey: domain.NewUUIDv7(), CreatedAt: 10}
}

func plan(t *testing.T, s *Store, d domain.Delivery) {
	t.Helper()
	_, replayed, err := s.PlanDelivery(t.Context(), d)
	must(t, err)
	equal(t, replayed, false)
}

func begin(t *testing.T, s *Store, d domain.Delivery) {
	t.Helper()
	plan(t, s, d)
	must(t, s.BeginDeliveryCommit(t.Context(), d.DeliveryID, d.ContentDigest, `{"tree":"expected"}`, 11))
}

func TestSchemaIntegrity(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	r := repo(t, s)
	w1, w2 := work(t, s, r), work(t, s, r)
	ws, err := s.ListWorks(ctx, r.RepoID)
	must(t, err)
	equal(t, len(ws), 2)
	a, err := s.CreateRun(ctx, run(w1, domain.RunKindAgent))
	must(t, err)
	_, err = s.CreateRun(ctx, run(w2, domain.RunKindAgent))
	must(t, err)
	before := seq(t, s)
	_, err = s.CreateRun(ctx, run(w1, domain.RunKindAgent))
	code(t, err, domain.ErrCodeWorkBusy)
	_, err = s.CreateRun(ctx, run(w1, "invalid"))
	code(t, err, domain.ErrCodeInvalidRequest)
	equal(t, seq(t, s), before)
	for n := 2; n <= 3; n++ {
		c, err := s.CreateRun(ctx, run(w1, domain.RunKindCheck))
		must(t, err)
		equal(t, c.Attempt, n)
	}
	all, err := s.ListRunsByWork(ctx, w1.WorkID)
	must(t, err)
	equal(t, len(all), 3)
	must(t, s.UpdateRunScope(ctx, a.RunID, `{"pid":42}`))
	t2 := interaction(a, domain.PermissionTierT2)
	must(t, s.CreateInteraction(ctx, t2))
	before = seq(t, s)
	code(t, s.DecideInteraction(ctx, t2.InteractionID, a.RunID, domain.InteractionStateApprovedForRun, "{}", 6), domain.ErrCodeInvalidRequest)
	equal(t, seq(t, s), before)
	waiting, err := s.GetRun(ctx, a.RunID)
	must(t, err)
	equal(t, waiting.State, domain.RunStateWaitingInteraction)
	pending, err := s.ListPendingInteractions(ctx, w1.WorkID)
	must(t, err)
	equal(t, len(pending), 1)
	must(t, s.DecideInteraction(ctx, t2.InteractionID, a.RunID, domain.InteractionStateApprovedOnce, "{}", 6))
	code(t, s.DecideInteraction(ctx, t2.InteractionID, a.RunID, domain.InteractionStateRejected, "{}", 6), domain.ErrCodeInteractionClosed)
	t1 := interaction(a, domain.PermissionTierT1)
	must(t, s.CreateInteraction(ctx, t1))
	must(t, s.DecideInteraction(ctx, t1.InteractionID, a.RunID, domain.InteractionStateApprovedForRun, "{}", 7))
	granted, err := s.HasRunGrant(ctx, a.RunID, t1.ScopeKey)
	must(t, err)
	equal(t, granted, true)
	a.State, a.ResourceState, a.FinishedAt = domain.RunStateCompleted, domain.ResourceStateDraining, new(int64(9))
	code(t, s.TransitionRun(ctx, a.RunID, domain.RunStateQueued, a), domain.ErrCodeWorkBusy)
	must(t, s.TransitionRun(ctx, a.RunID, domain.RunStateRunning, a))
	granted, err = s.HasRunGrant(ctx, a.RunID, t1.ScopeKey)
	must(t, err)
	equal(t, granted, false)
	_, err = s.CreateRun(ctx, run(w1, domain.RunKindAgent))
	code(t, err, domain.ErrCodeWorkBusy)
	d := candidate(t, s, w1)
	plan(t, s, d)
	for _, tc := range []struct{ q, reason string }{
		{"UPDATE revisions SET head_commit='new'", "IMMUTABLE_REVISION"},
		{"DELETE FROM revisions", "IMMUTABLE_REVISION"},
		{"UPDATE events SET created_at=0", "APPEND_ONLY"},
		{"DELETE FROM events", "APPEND_ONLY"},
		{"UPDATE deliveries SET target_key='other'", "IMMUTABLE_DELIVERY"},
		{"UPDATE checks SET content_digest=printf('%064d',0)", "FOREIGN KEY"},
		{"UPDATE decisions SET content_digest=printf('%064d',0)", "FOREIGN KEY"},
	} {
		_, err := s.db.Exec(tc.q)
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: got %v, want %s", tc.q, err, tc.reason)
		}
	}
}

func TestDeliveredRevisionPreserved(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := work(t, s, repo(t, s))
	d := candidate(t, s, w)
	begin(t, s, d)
	must(t, s.FinishDelivery(ctx, d.DeliveryID, domain.DeliveryObservation{Outcome: domain.ObservationOutcomeApplied, ReceiptJSON: "{}"}, 12))
	next, err := s.CaptureRevision(ctx, revision(w, digestB))
	must(t, err)
	equal(t, next.Seq, 2)
	equal(t, *next.ParentRevisionID, d.RevisionID)
	prev, err := s.GetRevision(ctx, d.RevisionID)
	must(t, err)
	equal(t, prev.State, domain.RevisionStateDelivered)
	checks, err := s.ListChecksByRevision(ctx, d.RevisionID)
	must(t, err)
	equal(t, len(checks), 1)
	equal(t, checks[0].Stale, false)
	dec, err := s.GetActiveDecision(ctx, d.RevisionID)
	must(t, err)
	equal(t, dec.DecisionID, d.DecisionID)
	equal(t, dec.Stale, false)
	code(t, s.CreateCheck(ctx, check(prev)), domain.ErrCodeStaleRevision)
	existing, replayed, err := s.PlanDelivery(ctx, d)
	must(t, err)
	equal(t, replayed, true)
	equal(t, existing.State, domain.DeliveryStateCommitted)
}

func TestCaptureStalesEvidenceAtomically(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := work(t, s, repo(t, s))
	d := candidate(t, s, w)
	before := seq(t, s)
	_, err := s.CaptureRevision(ctx, revision(w, "bad"))
	code(t, err, domain.ErrCodeInvalidRequest)
	equal(t, seq(t, s), before)
	_, err = s.GetActiveDecision(ctx, d.RevisionID)
	must(t, err)
	_, err = s.CaptureRevision(ctx, revision(w, digestB))
	must(t, err)
	back, err := s.CaptureRevision(ctx, revision(w, digestA))
	must(t, err)
	equal(t, back.Seq, 3)
	old, err := s.GetRevision(ctx, d.RevisionID)
	must(t, err)
	equal(t, old.State, domain.RevisionStateStale)
	_, err = s.GetActiveDecision(ctx, d.RevisionID)
	code(t, err, domain.ErrCodeNotFound)
	cs, err := s.ListChecksByRevision(ctx, d.RevisionID)
	must(t, err)
	equal(t, cs[0].Stale, true)
	_, _, err = s.PlanDelivery(ctx, d)
	code(t, err, domain.ErrCodeStaleRevision)
}

func TestCheckDriftRollbackPreservesOwnerAndApproval(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := work(t, s, repo(t, s))
	approved := candidate(t, s, w)
	rev, err := s.GetActiveRevision(ctx, w.WorkID)
	must(t, err)
	r, err := s.CreateRun(ctx, run(w, domain.RunKindCheck))
	must(t, err)
	c := check(rev)
	c.RunID = &r.RunID
	must(t, s.CreateCheck(ctx, c))
	before := snapshot(t, s, w.WorkID)
	c.Status, c.ExitCode, c.FinishedAt, c.Stale = domain.CheckStatusPassed, new(0), new(int64(20)), true
	r.ResourceState = domain.ResourceStateQuiescent
	next := revision(w, digestB)
	next.DiffSummaryJSON = "invalid"
	code(t, s.FinishCheck(ctx, c, r, &next), domain.ErrCodeInvalidRequest)
	if !reflect.DeepEqual(before, snapshot(t, s, w.WorkID)) {
		t.Fatal("failed replacement changed the run, check, approval or event cursor")
	}
	_, _, err = s.PlanDelivery(ctx, approved)
	code(t, err, domain.ErrCodeChecksRequired)
	next.DiffSummaryJSON = "{}"
	must(t, s.FinishCheck(ctx, c, r, &next))
	after := snapshot(t, s, w.WorkID).Selected
	equal(t, after.Runs[0].State, domain.RunStateCompleted)
	equal(t, after.Revisions[0].State, domain.RevisionStateStale)
	equal(t, after.Revisions[1].RevisionID, next.RevisionID)
	equal(t, len(after.Decisions), 0)
}

func TestDeliveryIdempotency(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	r := repo(t, s)
	d := candidate(t, s, work(t, s, r))
	plan(t, s, d)
	retry := d
	retry.DeliveryID = domain.NewUUIDv7()
	before := seq(t, s)
	got, replayed, err := s.PlanDelivery(ctx, retry)
	must(t, err)
	equal(t, replayed, true)
	equal(t, got.DeliveryID, d.DeliveryID)
	retry.TargetSpecJSON = `{"ref":"other"}`
	_, _, err = s.PlanDelivery(ctx, retry)
	code(t, err, domain.ErrCodeIdempotencyConflict)
	equal(t, seq(t, s), before)
	other := candidate(t, s, work(t, s, r))
	other.TargetKey = d.TargetKey
	_, _, err = s.PlanDelivery(ctx, other)
	code(t, err, domain.ErrCodeTargetBusy)
	code(t, s.BeginDeliveryCommit(ctx, d.DeliveryID, digestB, "{}", 11), domain.ErrCodeStaleRevision)
	must(t, s.BeginDeliveryCommit(ctx, d.DeliveryID, digestA, "{}", 11))
	code(t, s.BeginDeliveryCommit(ctx, d.DeliveryID, digestA, "{}", 11), domain.ErrCodeTargetBusy)
}

func TestCheckAndDeliveryGate(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	repository := repo(t, s)
	w := work(t, s, repository)
	r, err := s.CaptureRevision(ctx, revision(w, digestA))
	must(t, err)
	c := check(r)
	other, err := s.CreateRun(ctx, run(work(t, s, repository), domain.RunKindCheck))
	must(t, err)
	c.RunID = &other.RunID
	code(t, s.CreateCheck(ctx, c), domain.ErrCodeNotFound)
	c.RunID = nil
	must(t, s.CreateCheck(ctx, c))
	must(t, s.CompleteCheck(ctx, c.CheckID, domain.CheckStatusPassed, new(int(0)), "{}", false, 8))
	r, err = s.GetActiveRevision(ctx, w.WorkID)
	must(t, err)
	equal(t, r.State, domain.RevisionStateVerified)
	d := domain.Delivery{DeliveryID: domain.NewUUIDv7(), DecisionID: domain.NewUUIDv7(), WorkID: w.WorkID, RevisionID: r.RevisionID,
		ContentDigest: r.ContentDigest, Mode: domain.DeliveryModeBranch, TargetDigest: digestB, TargetKey: "test",
		TargetSpecJSON: "{}", IdempotencyKey: "test", CreatedAt: 10}
	_, _, err = s.PlanDelivery(ctx, d)
	code(t, err, domain.ErrCodeApprovalRequired)
	must(t, s.RecordDecision(ctx, domain.Decision{DecisionID: d.DecisionID, RevisionID: r.RevisionID, ContentDigest: r.ContentDigest,
		TargetDigest: d.TargetDigest, Verdict: domain.DecisionVerdictAccept, DecidedAt: 9}))
	plan(t, s, d)
	lint := check(r)
	lint.CheckName = "lint"
	must(t, s.CreateCheck(ctx, lint))
	code(t, s.BeginDeliveryCommit(ctx, d.DeliveryID, digestA, "{}", 11), domain.ErrCodeChecksRequired)
	must(t, s.CompleteCheck(ctx, lint.CheckID, domain.CheckStatusPassed, new(int(0)), "{}", false, 12))
	results := make(chan error, 2)
	before := seq(t, s)
	for range 2 {
		go func() { results <- s.BeginDeliveryCommit(ctx, d.DeliveryID, digestA, "{}", 13) }()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	must(t, first)
	code(t, second, domain.ErrCodeTargetBusy)
	equal(t, seq(t, s), before+1)
	_, err = s.CaptureRevision(ctx, revision(w, digestB))
	code(t, err, domain.ErrCodeWorkBusy)
}

func TestInterruptedCheckBlocksDeliveryUntilRerunPasses(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := work(t, s, repo(t, s))
	d := candidate(t, s, w)
	rev, err := s.GetRevision(ctx, d.RevisionID)
	must(t, err)

	lint := check(rev)
	lint.CheckName = "lint"
	must(t, s.CreateCheck(ctx, lint))
	_, _, err = s.PlanDelivery(ctx, d)
	code(t, err, domain.ErrCodeChecksRequired)

	// Boot recovery marks the unfinished lint check interrupted + stale=1; delivery must remain blocked.
	summary, err := s.FailInflightOnBoot(ctx, domain.NewUUIDv7(), 20)
	must(t, err)
	equal(t, summary.InterruptedChecks, 1)
	_, _, err = s.PlanDelivery(ctx, d)
	code(t, err, domain.ErrCodeChecksRequired)

	// Re-running lint and passing unblocks PlanDelivery and BeginDeliveryCommit.
	rerun := check(rev)
	rerun.CheckName = "lint"
	must(t, s.CreateCheck(ctx, rerun))
	_, _, err = s.PlanDelivery(ctx, d)
	code(t, err, domain.ErrCodeChecksRequired)
	must(t, s.CompleteCheck(ctx, rerun.CheckID, domain.CheckStatusPassed, new(int(0)), `{"ok":true}`, false, 25))
	plan(t, s, d)
	must(t, s.BeginDeliveryCommit(ctx, d.DeliveryID, d.ContentDigest, `{"commit":"abc"}`, 26))
}

func TestTransitionRunCancelsPendingInteractions(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := work(t, s, repo(t, s))
	r, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	interID := domain.NewUUIDv7()
	must(t, s.CreateInteraction(ctx, domain.Interaction{
		InteractionID: interID, RunID: r.RunID, RequestID: "req-cancel-1",
		Kind: domain.InteractionKindPermission, Tier: domain.PermissionTierT2,
		ActionSummary: "git push", PayloadJSON: `{}`, State: domain.InteractionStatePending, CreatedAt: 10,
	}))
	pending, err := s.ListPendingInteractions(ctx, w.WorkID)
	must(t, err)
	equal(t, len(pending), 1)

	finished := int64(20)
	must(t, s.TransitionRun(ctx, r.RunID, domain.RunStateWaitingInteraction, domain.Run{
		State: domain.RunStateCancelled, ResourceState: domain.ResourceStateDraining, FinishedAt: &finished,
	}))
	pending, err = s.ListPendingInteractions(ctx, w.WorkID)
	must(t, err)
	equal(t, len(pending), 0)
	code(t, s.DecideInteraction(ctx, interID, r.RunID, domain.InteractionStateApprovedOnce, `{"allow":true}`, 21), domain.ErrCodeInteractionClosed)
}

func TestCreateCheckReplacesTerminalAndRejectsInflight(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := work(t, s, repo(t, s))
	rev, err := s.CaptureRevision(ctx, revision(w, digestA))
	must(t, err)

	c1 := check(rev)
	must(t, s.CreateCheck(ctx, c1))
	// Duplicate while still running must fail with WORK_BUSY.
	code(t, s.CreateCheck(ctx, check(rev)), domain.ErrCodeWorkBusy)

	// After c1 fails, retrying the same check name atomically marks c1 stale and inserts c2.
	must(t, s.CompleteCheck(ctx, c1.CheckID, domain.CheckStatusFailed, new(int(1)), `{"err":"flake"}`, false, 10))
	c2 := check(rev)
	must(t, s.CreateCheck(ctx, c2))
	must(t, s.CompleteCheck(ctx, c2.CheckID, domain.CheckStatusPassed, new(int(0)), `{"ok":true}`, false, 20))
	gotRev, err := s.GetRevision(ctx, rev.RevisionID)
	must(t, err)
	equal(t, gotRev.State, domain.RevisionStateVerified)
}

func TestFailPlannedDeliveryAndUncertainSettleOnSupersededRevision(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := work(t, s, repo(t, s))
	d1 := candidate(t, s, w)
	plan(t, s, d1)
	must(t, s.FailPlannedDelivery(ctx, d1.DeliveryID, domain.ErrCodeStaleRevision, 15))
	got, err := s.GetDelivery(ctx, d1.DeliveryID)
	must(t, err)
	equal(t, got.State, domain.DeliveryStateFailed)

	// Target lock is released, so a new delivery for the same target succeeds.
	d2 := d1
	d2.DeliveryID = domain.NewUUIDv7()
	d2.IdempotencyKey = domain.NewUUIDv7()
	begin(t, s, d2)
	_, err = s.SettleCommittingDelivery(ctx, d2.DeliveryID, "boot1", domain.DeliveryObservation{
		Outcome: domain.ObservationOutcomeUnknown, ErrorCode: domain.ErrCodeDeliveryUncertain,
	}, 20)
	must(t, err)

	// A new revision supersedes the old revision while d2 is uncertain.
	_, err = s.CaptureRevision(ctx, revision(w, digestB))
	must(t, err)
	oldRev, err := s.GetRevision(ctx, d2.RevisionID)
	must(t, err)
	equal(t, oldRev.State, domain.RevisionStateStale)

	// Manual probe confirming Git applied must still settle uncertain -> committed.
	changed, err := s.SettleCommittingDelivery(ctx, d2.DeliveryID, "", domain.DeliveryObservation{
		Outcome: domain.ObservationOutcomeApplied, ReceiptJSON: `{"commit":"ok"}`,
	}, 30)
	must(t, err)
	equal(t, changed, true)
	settled, err := s.GetDelivery(ctx, d2.DeliveryID)
	must(t, err)
	equal(t, settled.State, domain.DeliveryStateCommitted)
	oldRev, err = s.GetRevision(ctx, d2.RevisionID)
	must(t, err)
	equal(t, oldRev.State, domain.RevisionStateDelivered)
}
