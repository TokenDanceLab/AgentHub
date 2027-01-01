package store

import (
	"reflect"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

var digestA = strings.Repeat("a", 64)
var digestB = strings.Repeat("b", 64)

func project(t *testing.T, s *Store) domain.Project {
	t.Helper()
	id := domain.NewUUIDv7()
	p := domain.Project{
		ProjectID:     id,
		Name:          "proj-" + id,
		WorkspaceRoot: "proj-" + id,
		State:         domain.ProjectStateActive,
		CreatedAt:     1,
		UpdatedAt:     1,
	}
	must(t, s.CreateProject(t.Context(), p))
	return p
}

func thread(t *testing.T, s *Store, p domain.Project) domain.Thread {
	t.Helper()
	id := domain.NewUUIDv7()
	thr := domain.Thread{
		ThreadID:      id,
		ProjectID:     p.ProjectID,
		Title:         "test",
		EnvMode:       domain.EnvModeWorktree,
		WorkspacePath: "tree-" + id,
		BranchName:    "test-" + id,
		BaseCommit:    "base",
		TargetBranch:  "main",
		RuntimeMode:   domain.RuntimeModeAutoEdit,
		State:         domain.ThreadStateActive,
		CreatedAt:     2,
		UpdatedAt:     2,
	}
	must(t, s.CreateThread(t.Context(), thr))
	return thr
}

func localThread(t *testing.T, s *Store, p domain.Project) domain.Thread {
	t.Helper()
	id := domain.NewUUIDv7()
	thr := domain.Thread{
		ThreadID:      id,
		ProjectID:     p.ProjectID,
		Title:         "local-test",
		EnvMode:       domain.EnvModeLocal,
		WorkspacePath: p.WorkspaceRoot,
		RuntimeMode:   domain.RuntimeModeAutoEdit,
		State:         domain.ThreadStateActive,
		CreatedAt:     2,
		UpdatedAt:     2,
	}
	must(t, s.CreateThread(t.Context(), thr))
	return thr
}

func run(thr domain.Thread, kind domain.RunKind) domain.Run {
	return domain.Run{
		RunID:         domain.NewUUIDv7(),
		ThreadID:      thr.ThreadID,
		WorkspacePath: thr.WorkspacePath,
		Kind:          kind,
		HarnessID:     "test",
		State:         domain.RunStateRunning,
		ResourceState: domain.ResourceStateActive,
		CreatedAt:     3,
		StartedAt:     new(int64(4)),
	}
}

func interaction(r domain.Run, tier domain.PermissionTier) domain.Interaction {
	return domain.Interaction{
		InteractionID: domain.NewUUIDv7(),
		RunID:         r.RunID,
		RequestID:     domain.NewUUIDv7(),
		Kind:          domain.InteractionKindPermission,
		Tier:          tier,
		ScopeKey:      "test",
		ActionSummary: "test",
		PayloadJSON:   "{}",
		State:         domain.InteractionStatePending,
		CreatedAt:     5,
	}
}

func revision(thr domain.Thread, digest string) domain.Revision {
	return domain.Revision{
		RevisionID:      domain.NewUUIDv7(),
		ThreadID:        thr.ThreadID,
		Source:          domain.RevisionSourceSubmit,
		BaseCommit:      "base",
		HeadCommit:      "head",
		ContentDigest:   digest,
		DiffSummaryJSON: "{}",
		CreatedAt:       6,
	}
}

func check(r domain.Revision) domain.Check {
	return domain.Check{
		CheckID:       domain.NewUUIDv7(),
		RevisionID:    r.RevisionID,
		ContentDigest: r.ContentDigest,
		CheckName:     "unit",
		CommandDigest: digestB,
		Status:        domain.CheckStatusRunning,
		EvidenceJSON:  "{}",
		StartedAt:     new(int64(7)),
	}
}

func candidate(t *testing.T, s *Store, thr domain.Thread) domain.Delivery {
	t.Helper()
	ctx := t.Context()
	r, err := s.CaptureRevision(ctx, revision(thr, digestA))
	must(t, err)
	c := check(r)
	must(t, s.CreateCheck(ctx, c))
	must(t, s.CompleteCheck(ctx, c.CheckID, domain.CheckStatusPassed, new(int(0)), "{}", false, 8))
	d := domain.Decision{
		DecisionID:    domain.NewUUIDv7(),
		RevisionID:    r.RevisionID,
		ContentDigest: r.ContentDigest,
		TargetDigest:  digestB,
		Verdict:       domain.DecisionVerdictAccept,
		DecidedAt:     9,
	}
	must(t, s.RecordDecision(ctx, d))
	return domain.Delivery{
		DeliveryID:     domain.NewUUIDv7(),
		ThreadID:       thr.ThreadID,
		RevisionID:     r.RevisionID,
		ContentDigest:  r.ContentDigest,
		DecisionID:     &d.DecisionID,
		Mode:           domain.DeliveryModeBranch,
		TargetDigest:   d.TargetDigest,
		TargetKey:      thr.BranchName,
		TargetSpecJSON: "{}",
		IdempotencyKey: domain.NewUUIDv7(),
		CreatedAt:      10,
	}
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

func TestPhysicalWorkspaceWriterLock(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)

	// Two local threads share the same physical WorkspacePath: second concurrent agent run must be blocked.
	l1, l2 := localThread(t, s, p), localThread(t, s, p)
	r1, err := s.CreateRun(ctx, run(l1, domain.RunKindAgent))
	must(t, err)
	_, err = s.CreateRun(ctx, run(l2, domain.RunKindAgent))
	code(t, err, domain.ErrCodeThreadBusy)

	// Two worktree threads in the same project have distinct WorkspacePaths and run concurrently.
	w1, w2 := thread(t, s, p), thread(t, s, p)
	_, err = s.CreateRun(ctx, run(w1, domain.RunKindAgent))
	must(t, err)
	_, err = s.CreateRun(ctx, run(w2, domain.RunKindAgent))
	must(t, err)

	// Once l1's run reaches quiescent, l2 can acquire the physical directory lock.
	r1.State, r1.ResourceState, r1.FinishedAt = domain.RunStateCompleted, domain.ResourceStateQuiescent, new(int64(10))
	must(t, s.TransitionRun(ctx, r1.RunID, domain.RunStateRunning, r1))
	_, err = s.CreateRun(ctx, run(l2, domain.RunKindAgent))
	must(t, err)
}

func TestSchemaIntegrity(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	t1, t2 := thread(t, s, p), thread(t, s, p)
	ts, err := s.ListThreads(ctx, p.ProjectID)
	must(t, err)
	equal(t, len(ts), 2)
	a, err := s.CreateRun(ctx, run(t1, domain.RunKindAgent))
	must(t, err)
	_, err = s.CreateRun(ctx, run(t2, domain.RunKindAgent))
	must(t, err)
	before := seq(t, s)
	_, err = s.CreateRun(ctx, run(t1, domain.RunKindAgent))
	code(t, err, domain.ErrCodeThreadBusy)
	_, err = s.CreateRun(ctx, run(t1, "invalid"))
	code(t, err, domain.ErrCodeInvalidRequest)
	equal(t, seq(t, s), before)
	for n := 2; n <= 3; n++ {
		c, err := s.CreateRun(ctx, run(t1, domain.RunKindCheck))
		must(t, err)
		equal(t, c.Attempt, n)
	}
	all, err := s.ListRunsByThread(ctx, t1.ThreadID)
	must(t, err)
	equal(t, len(all), 3)
	must(t, s.UpdateRunScope(ctx, a.RunID, `{"pid":42}`))
	i2 := interaction(a, domain.PermissionTierT2)
	must(t, s.CreateInteraction(ctx, i2))
	before = seq(t, s)
	code(t, s.DecideInteraction(ctx, i2.InteractionID, a.RunID, domain.InteractionStateApprovedForRun, "{}", 6), domain.ErrCodeInvalidRequest)
	equal(t, seq(t, s), before)
	waiting, err := s.GetRun(ctx, a.RunID)
	must(t, err)
	equal(t, waiting.State, domain.RunStateWaitingInteraction)
	pending, err := s.ListPendingInteractions(ctx, t1.ThreadID)
	must(t, err)
	equal(t, len(pending), 1)
	must(t, s.DecideInteraction(ctx, i2.InteractionID, a.RunID, domain.InteractionStateApprovedOnce, "{}", 6))
	code(t, s.DecideInteraction(ctx, i2.InteractionID, a.RunID, domain.InteractionStateRejected, "{}", 6), domain.ErrCodeInteractionClosed)
	i1 := interaction(a, domain.PermissionTierT1)
	must(t, s.CreateInteraction(ctx, i1))
	must(t, s.DecideInteraction(ctx, i1.InteractionID, a.RunID, domain.InteractionStateApprovedForRun, "{}", 7))
	granted, err := s.HasRunGrant(ctx, a.RunID, i1.ScopeKey)
	must(t, err)
	equal(t, granted, true)
	a.State, a.ResourceState, a.FinishedAt = domain.RunStateCompleted, domain.ResourceStateDraining, new(int64(9))
	code(t, s.TransitionRun(ctx, a.RunID, domain.RunStateQueued, a), domain.ErrCodeThreadBusy)
	must(t, s.TransitionRun(ctx, a.RunID, domain.RunStateRunning, a))
	granted, err = s.HasRunGrant(ctx, a.RunID, i1.ScopeKey)
	must(t, err)
	equal(t, granted, false)
	_, err = s.CreateRun(ctx, run(t1, domain.RunKindAgent))
	code(t, err, domain.ErrCodeThreadBusy)
	d := candidate(t, s, t1)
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
	w := thread(t, s, project(t, s))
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
	equal(t, dec.DecisionID, *d.DecisionID)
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
	w := thread(t, s, project(t, s))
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
	w := thread(t, s, project(t, s))
	_ = candidate(t, s, w)
	rev, err := s.GetActiveRevision(ctx, w.ThreadID)
	must(t, err)
	r, err := s.CreateRun(ctx, run(w, domain.RunKindCheck))
	must(t, err)
	c := check(rev)
	c.RunID = &r.RunID
	must(t, s.CreateCheck(ctx, c))
	before := snapshot(t, s, w.ThreadID)
	c.Status, c.ExitCode, c.FinishedAt, c.Stale = domain.CheckStatusPassed, new(0), new(int64(20)), true
	r.ResourceState = domain.ResourceStateQuiescent
	next := revision(w, digestB)
	next.DiffSummaryJSON = "invalid"
	code(t, s.FinishCheck(ctx, c, r, &next), domain.ErrCodeInvalidRequest)
	if !reflect.DeepEqual(before, snapshot(t, s, w.ThreadID)) {
		t.Fatal("failed replacement changed the run, check, approval or event cursor")
	}
	next.DiffSummaryJSON = "{}"
	must(t, s.FinishCheck(ctx, c, r, &next))
	after := snapshot(t, s, w.ThreadID).Selected
	equal(t, after.Runs[0].State, domain.RunStateCompleted)
	equal(t, after.Revisions[0].State, domain.RevisionStateStale)
	equal(t, after.Revisions[1].RevisionID, next.RevisionID)
	equal(t, len(after.Decisions), 0)
}

func TestDeliveryIdempotency(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	d := candidate(t, s, thread(t, s, p))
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
	other := candidate(t, s, thread(t, s, p))
	other.TargetKey = d.TargetKey
	_, _, err = s.PlanDelivery(ctx, other)
	code(t, err, domain.ErrCodeTargetBusy)
	code(t, s.BeginDeliveryCommit(ctx, d.DeliveryID, digestB, "{}", 11), domain.ErrCodeStaleRevision)
	must(t, s.BeginDeliveryCommit(ctx, d.DeliveryID, digestA, "{}", 11))
	code(t, s.BeginDeliveryCommit(ctx, d.DeliveryID, digestA, "{}", 11), domain.ErrCodeTargetBusy)
}

func TestLightweightDeliveryWithoutMandatoryDecision(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	w := thread(t, s, p)
	r, err := s.CaptureRevision(ctx, revision(w, digestA))
	must(t, err)

	// DecisionID=nil succeeds directly (lightweight 1-click delivery).
	direct := domain.Delivery{
		DeliveryID:     domain.NewUUIDv7(),
		ThreadID:       w.ThreadID,
		RevisionID:     r.RevisionID,
		ContentDigest:  r.ContentDigest,
		Mode:           domain.DeliveryModeBranch,
		TargetDigest:   digestB,
		TargetKey:      "agenthub/direct",
		TargetSpecJSON: "{}",
		IdempotencyKey: domain.NewUUIDv7(),
		CreatedAt:      10,
	}
	plan(t, s, direct)
	results := make(chan error, 2)
	before := seq(t, s)
	for range 2 {
		go func() { results <- s.BeginDeliveryCommit(ctx, direct.DeliveryID, digestA, "{}", 13) }()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	must(t, first)
	code(t, second, domain.ErrCodeTargetBusy)
	equal(t, seq(t, s), before+1)
	_, err = s.CaptureRevision(ctx, revision(w, digestB))
	code(t, err, domain.ErrCodeThreadBusy)

	// When a DecisionID is explicitly provided, it must match an active accept decision.
	w2 := thread(t, s, p)
	r2, err := s.CaptureRevision(ctx, revision(w2, digestA))
	must(t, err)
	bogus := domain.NewUUIDv7()
	withDecision := domain.Delivery{
		DeliveryID:     domain.NewUUIDv7(),
		DecisionID:     &bogus,
		ThreadID:       w2.ThreadID,
		RevisionID:     r2.RevisionID,
		ContentDigest:  r2.ContentDigest,
		Mode:           domain.DeliveryModeBranch,
		TargetDigest:   digestB,
		TargetKey:      "agenthub/decided",
		TargetSpecJSON: "{}",
		IdempotencyKey: domain.NewUUIDv7(),
		CreatedAt:      14,
	}
	_, _, err = s.PlanDelivery(ctx, withDecision)
	code(t, err, domain.ErrCodeApprovalRequired)
}

func TestTransitionRunCancelsPendingInteractions(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := thread(t, s, project(t, s))
	r, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	interID := domain.NewUUIDv7()
	must(t, s.CreateInteraction(ctx, domain.Interaction{
		InteractionID: interID, RunID: r.RunID, RequestID: "req-cancel-1",
		Kind: domain.InteractionKindPermission, Tier: domain.PermissionTierT2,
		ActionSummary: "git push", PayloadJSON: `{}`, State: domain.InteractionStatePending, CreatedAt: 10,
	}))
	pending, err := s.ListPendingInteractions(ctx, w.ThreadID)
	must(t, err)
	equal(t, len(pending), 1)

	finished := int64(20)
	must(t, s.TransitionRun(ctx, r.RunID, domain.RunStateWaitingInteraction, domain.Run{
		State: domain.RunStateCancelled, ResourceState: domain.ResourceStateDraining, FinishedAt: &finished,
	}))
	pending, err = s.ListPendingInteractions(ctx, w.ThreadID)
	must(t, err)
	equal(t, len(pending), 0)
	code(t, s.DecideInteraction(ctx, interID, r.RunID, domain.InteractionStateApprovedOnce, `{"allow":true}`, 21), domain.ErrCodeInteractionClosed)
}

func TestCreateCheckReplacesTerminalAndRejectsInflight(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	w := thread(t, s, project(t, s))
	rev, err := s.CaptureRevision(ctx, revision(w, digestA))
	must(t, err)

	c1 := check(rev)
	must(t, s.CreateCheck(ctx, c1))
	code(t, s.CreateCheck(ctx, check(rev)), domain.ErrCodeThreadBusy)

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
	w := thread(t, s, project(t, s))
	d1 := candidate(t, s, w)
	plan(t, s, d1)
	must(t, s.FailPlannedDelivery(ctx, d1.DeliveryID, domain.ErrCodeStaleRevision, 15))
	got, err := s.GetDelivery(ctx, d1.DeliveryID)
	must(t, err)
	equal(t, got.State, domain.DeliveryStateFailed)

	d2 := d1
	d2.DeliveryID = domain.NewUUIDv7()
	d2.IdempotencyKey = domain.NewUUIDv7()
	begin(t, s, d2)
	_, err = s.SettleCommittingDelivery(ctx, d2.DeliveryID, "boot1", domain.DeliveryObservation{
		Outcome: domain.ObservationOutcomeUnknown, ErrorCode: domain.ErrCodeDeliveryUncertain,
	}, 20)
	must(t, err)

	_, err = s.CaptureRevision(ctx, revision(w, digestB))
	must(t, err)
	oldRev, err := s.GetRevision(ctx, d2.RevisionID)
	must(t, err)
	equal(t, oldRev.State, domain.RevisionStateStale)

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

func TestCorruptSettingsJSONReturnsStoreCorrupt(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())

	_, err := s.UpdateEnvironmentSettings(ctx, domain.DefaultEnvironmentSettings(), 1)
	must(t, err)
	_, err = s.db.ExecContext(ctx, `UPDATE environment_meta SET settings_json='{"disabled_skills":"broken"}' WHERE id=1`)
	must(t, err)
	_, err = s.GetEnvironment(ctx)
	code(t, err, domain.ErrCodeStoreCorrupt)

	p := project(t, s)
	_, err = s.db.ExecContext(ctx, `UPDATE projects SET settings_json='{"disabled_skills":"broken"}' WHERE project_id=?`, p.ProjectID)
	must(t, err)
	_, err = s.GetProject(ctx, p.ProjectID)
	code(t, err, domain.ErrCodeStoreCorrupt)
	_, err = s.ListProjects(ctx)
	code(t, err, domain.ErrCodeStoreCorrupt)
}
