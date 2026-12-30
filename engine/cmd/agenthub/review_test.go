package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type afterCommitAdapter struct {
	domain.DomainAdapter
	afterWrite func()
	writes     int
}

func (a *afterCommitAdapter) ExecuteDelivery(ctx context.Context, in domain.DeliveryIntent) (domain.DeliveryObservation, error) {
	a.writes++
	obs, err := a.DomainAdapter.ExecuteDelivery(ctx, in)
	if a.afterWrite != nil {
		a.afterWrite()
	}
	return obs, err
}

type reviewFixture struct {
	svc     *engineService
	st      *store.Store
	adapter *afterCommitAdapter
	work    domain.Work
	rev     domain.Revision
}

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setupReview(t *testing.T) reviewFixture {
	t.Helper()
	ctx := t.Context()
	root, data := initTempGitRepo(t), t.TempDir()
	st, err := store.Open(data)
	requireOK(t, err)
	t.Cleanup(func() { _ = st.Close() })
	adapter := &afterCommitAdapter{DomainAdapter: gitadapter.New(gitadapter.AdapterConfig{Allowlist: []string{root}, SnapshotRoot: filepath.Join(data, "snapshots")})}
	svc, err := newEngineService(engineServiceOptions{Store: st, Adapter: adapter})
	requireOK(t, err)
	t.Cleanup(svc.Shutdown)
	repo, err := svc.RegisterRepo(ctx, domain.RegisterRepoInput{RootPath: root})
	requireOK(t, err)
	w, _, err := svc.CreateWork(ctx, domain.CreateWorkInput{RepoID: repo.RepoID, Title: "Review first change"})
	requireOK(t, err)
	requireOK(t, os.WriteFile(filepath.Join(w.WorktreePath, "hello.txt"), []byte("updated\n"), 0600))
	rev, err := svc.CaptureRevision(ctx, w.WorkID)
	requireOK(t, err)
	return reviewFixture{svc, st, adapter, w, rev}
}

func (f reviewFixture) check(t *testing.T, name string, finish bool) {
	t.Helper()
	id := domain.NewUUIDv7()
	requireOK(t, f.st.CreateCheck(t.Context(), domain.Check{CheckID: id, RevisionID: f.rev.RevisionID, ContentDigest: f.rev.ContentDigest, CheckName: name, CommandDigest: strings.Repeat("b", 64), Status: domain.CheckStatusRunning, EvidenceJSON: "{}", StartedAt: new(domain.NowMillis())}))
	if finish {
		requireOK(t, f.st.CompleteCheck(t.Context(), id, domain.CheckStatusPassed, new(0), "{}", false, domain.NowMillis()))
	}
}

func (f reviewFixture) decision(mode domain.DeliveryMode) domain.RecordDecisionInput {
	return domain.RecordDecisionInput{WorkID: f.work.WorkID, RevisionID: f.rev.RevisionID, ExpectedRevisionDigest: f.rev.ContentDigest, Mode: mode, Verdict: domain.DecisionVerdictAccept}
}

func (f reviewFixture) approve(t *testing.T, mode domain.DeliveryMode) domain.DeliverInput {
	t.Helper()
	f.check(t, "go-test", true)
	d, err := f.svc.RecordDecision(t.Context(), f.decision(mode))
	requireOK(t, err)
	return domain.DeliverInput{WorkID: f.work.WorkID, RevisionID: f.rev.RevisionID, ExpectedRevisionDigest: f.rev.ContentDigest, DecisionID: d.DecisionID, Mode: mode, IdempotencyKey: domain.NewUUIDv7()}
}

func (f reviewFixture) selected(t *testing.T) *domain.WorkDetail {
	t.Helper()
	s, err := f.svc.GetSnapshot(t.Context(), f.work.WorkID)
	requireOK(t, err)
	if s.Selected == nil {
		t.Fatal("missing selected work")
	}
	return s.Selected
}

func TestReviewAfterInterruptedCheck(t *testing.T) {
	f := setupReview(t)
	in := f.approve(t, domain.DeliveryModeLocalApply)
	f.check(t, "go-vet", false)
	for range 2 {
		_, err := f.st.FailInflightOnBoot(t.Context(), domain.NewUUIDv7(), domain.NowMillis())
		requireOK(t, err)
		d := f.selected(t)
		if slices.Contains(d.AllowedActions, "deliver") || d.Review == nil || d.Review.ChecksPassed ||
			!slices.Equal(d.Review.RerunChecks, []string{"go-vet"}) || d.Review.ApprovedMode != domain.DeliveryModeLocalApply {
			t.Fatalf("offered delivery with interrupted checks: %v", d.AllowedActions)
		}
	}
	f.check(t, "go-test", true)
	if _, err := f.svc.Deliver(t.Context(), in); !domain.HasCode(err, domain.ErrCodeChecksRequired) {
		t.Fatalf("unrelated check cleared interruption: %v", err)
	}
	f.check(t, "go-vet", true)
	if d := f.selected(t); !slices.Contains(d.AllowedActions, "deliver") || !d.Review.ChecksPassed || len(d.Review.RerunChecks) > 0 {
		t.Fatal("same check did not restore delivery")
	}
}

func TestReviewRejectsPrematureApproval(t *testing.T) {
	f := setupReview(t)
	if _, err := f.svc.RecordDecision(t.Context(), f.decision(domain.DeliveryModeBranch)); !domain.HasCode(err, domain.ErrCodeChecksRequired) {
		t.Fatalf("unchecked approval: %v", err)
	}
}

func TestReviewSettlesAfterDisconnect(t *testing.T) {
	f := setupReview(t)
	in := f.approve(t, domain.DeliveryModeBranch)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.adapter.afterWrite = cancel
	got, err := f.svc.Deliver(ctx, in)
	requireOK(t, err)
	replay, err := f.svc.Deliver(t.Context(), in)
	requireOK(t, err)
	if ctx.Err() == nil || got.State != domain.DeliveryStateCommitted || replay.DeliveryID != got.DeliveryID || f.adapter.writes != 1 {
		t.Fatalf("got %+v replay %+v writes %d", got, replay, f.adapter.writes)
	}
}

func TestReviewBusyWriterBlocksOnlyItsOwnWork(t *testing.T) {
	f := setupReview(t)
	ctx := t.Context()
	other, _, err := f.svc.CreateWork(ctx, domain.CreateWorkInput{RepoID: f.work.RepoID, Title: "Independent"})
	requireOK(t, err)
	run, err := f.st.CreateRun(ctx, domain.Run{RunID: domain.NewUUIDv7(), WorkID: f.work.WorkID, Kind: domain.RunKindAgent, HarnessID: "cli", State: domain.RunStateRunning, ResourceState: domain.ResourceStateActive, CreatedAt: domain.NowMillis(), StartedAt: new(domain.NowMillis())})
	requireOK(t, err)
	checkBusy := func() {
		t.Helper()
		if _, err := f.svc.CaptureRevision(ctx, f.work.WorkID); !domain.HasCode(err, domain.ErrCodeWorkBusy) {
			t.Errorf("capture: %v", err)
		}
		if _, err := f.svc.StartCheck(ctx, domain.StartCheckInput{WorkID: f.work.WorkID, RevisionID: f.rev.RevisionID, ExpectedRevisionDigest: f.rev.ContentDigest, CheckName: "go-test"}); !domain.HasCode(err, domain.ErrCodeWorkBusy) {
			t.Errorf("check: %v", err)
		}
		if _, err := f.svc.Deliver(ctx, domain.DeliverInput{WorkID: f.work.WorkID, RevisionID: f.rev.RevisionID, ExpectedRevisionDigest: f.rev.ContentDigest}); !domain.HasCode(err, domain.ErrCodeWorkBusy) {
			t.Errorf("deliver: %v", err)
		}
		if _, err := f.svc.SyncBase(ctx, f.work.WorkID); !domain.HasCode(err, domain.ErrCodeWorkBusy) {
			t.Errorf("sync: %v", err)
		}
		if _, err := f.svc.RecordDecision(ctx, f.decision(domain.DeliveryModeBranch)); !domain.HasCode(err, domain.ErrCodeWorkBusy) {
			t.Errorf("approve: %v", err)
		}
	}
	checkBusy()
	_, err = f.svc.CaptureRevision(ctx, other.WorkID)
	requireOK(t, err)
	requireOK(t, f.st.TransitionRun(ctx, run.RunID, run.State, domain.Run{State: domain.RunStateCancelled, ResourceState: domain.ResourceStateDraining, FinishedAt: new(domain.NowMillis())}))
	checkBusy()
	_, err = f.st.MarkRunQuiescent(ctx, run.RunID, "boot", "{}", domain.NowMillis())
	requireOK(t, err)
	_, err = f.svc.CaptureRevision(ctx, f.work.WorkID)
	requireOK(t, err)
}

func TestReviewBindsModeBeforePlanning(t *testing.T) {
	f := setupReview(t)
	ctx := t.Context()
	f.check(t, "go-vet", true)
	req := f.decision(domain.DeliveryModeLocalApply)
	req.TargetDigest = gitadapter.TargetDigest(domain.DeliveryModeBranch, f.work.RepoID, "refs/heads/"+f.work.TargetBranch, f.work.BaseCommit)
	if _, err := f.svc.RecordDecision(ctx, req); !domain.HasCode(err, domain.ErrCodeInvalidTarget) {
		t.Fatalf("inconsistent decision: %v", err)
	}
	req.Mode = "" // Digest-only callers remain supported.
	d, err := f.svc.RecordDecision(ctx, req)
	requireOK(t, err)
	if review := f.selected(t).Review; review == nil || review.ApprovedMode != domain.DeliveryModeBranch {
		t.Fatalf("lost approved mode: %+v", review)
	}
	_, err = f.svc.Deliver(ctx, domain.DeliverInput{WorkID: f.work.WorkID, RevisionID: f.rev.RevisionID, ExpectedRevisionDigest: f.rev.ContentDigest, Mode: domain.DeliveryModeLocalApply, DecisionID: d.DecisionID})
	if !domain.HasCode(err, domain.ErrCodeApprovalRequired) || f.adapter.writes != 0 || len(f.selected(t).Deliveries) != 0 {
		t.Fatalf("mismatched intent: %v", err)
	}
}

type failSettlement struct{ domain.Store }

func (failSettlement) FinishDelivery(context.Context, string, domain.DeliveryObservation, int64) error {
	return domain.NewError(domain.ErrCodeStoreBusy, "cannot persist receipt")
}

func TestReviewProbeAfterReceiptWriteFailure(t *testing.T) {
	f := setupReview(t)
	in := f.approve(t, domain.DeliveryModeBranch)
	ctx := t.Context()
	svc, err := newEngineService(engineServiceOptions{Store: failSettlement{f.st}, Adapter: f.adapter})
	requireOK(t, err)
	defer svc.Shutdown()
	if _, err = svc.Deliver(ctx, in); !domain.HasCode(err, domain.ErrCodeStoreBusy) {
		t.Fatalf("settlement failure: %v", err)
	}
	snap := f.selected(t)
	if len(snap.Deliveries) != 1 || snap.Deliveries[0].State != domain.DeliveryStateCommitting || !slices.Contains(snap.AllowedActions, "probe_delivery") || slices.Contains(snap.AllowedActions, "deliver") {
		t.Fatalf("delivery actions %v", snap.AllowedActions)
	}
	settled, err := f.svc.Deliver(ctx, domain.DeliverInput{Op: "probe", DeliveryID: snap.Deliveries[0].DeliveryID})
	requireOK(t, err)
	if settled.State != domain.DeliveryStateCommitted || f.adapter.writes != 1 {
		t.Fatalf("probe returned %+v after %d writes", settled, f.adapter.writes)
	}
}

type unreadableAfterCheck struct {
	domain.DomainAdapter
	reads int
}

func (a *unreadableAfterCheck) ComputeRevision(ctx context.Context, ref domain.WorktreeRef) (domain.Snapshot, error) {
	a.reads++
	if a.reads == 2 {
		return domain.Snapshot{}, domain.NewError(domain.ErrCodePathDenied, "unreadable worktree")
	}
	return a.DomainAdapter.ComputeRevision(ctx, ref)
}

func TestReviewCheckNeedsFinalFingerprint(t *testing.T) {
	f := setupReview(t)
	svc, err := newEngineService(engineServiceOptions{
		Store: f.st, Adapter: &unreadableAfterCheck{DomainAdapter: f.adapter},
		Checks: map[string]checkTemplate{"status": {Name: "status", Executable: "git", Args: []string{"status", "--porcelain"}}},
	})
	requireOK(t, err)
	defer svc.Shutdown()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	events, err := svc.SubscribeEvents(ctx)
	requireOK(t, err)
	c, err := svc.StartCheck(ctx, domain.StartCheckInput{WorkID: f.work.WorkID, RevisionID: f.rev.RevisionID, ExpectedRevisionDigest: f.rev.ContentDigest, CheckName: "status"})
	requireOK(t, err)
	for {
		select {
		case <-ctx.Done():
			t.Fatal("check did not finish")
		case event := <-events:
			if event.RunID != *c.RunID || !strings.HasPrefix(event.EventType, "check.") {
				continue
			}
			d := f.selected(t)
			if d.Review.ChecksPassed || slices.Contains(d.AllowedActions, "record_decision") || len(d.Checks) != 1 || d.Checks[0].Status != domain.CheckStatusFailed {
				t.Fatalf("check missing final fingerprint counted as pass: %+v", d.Checks)
			}
			return
		}
	}
}
