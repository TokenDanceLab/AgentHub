package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/reconcile"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type stubProbe struct {
	results map[string]domain.DeliveryObservation
}

func (p stubProbe) ProbeDelivery(_ context.Context, intent domain.DeliveryIntent) (domain.DeliveryObservation, error) {
	if obs, ok := p.results[intent.DeliveryID]; ok {
		return obs, nil
	}
	return domain.DeliveryObservation{
		Outcome:   domain.ObservationOutcomeUnknown,
		ErrorCode: domain.ErrCodeDeliveryUncertain,
		Reason:    "unmatched",
	}, nil
}

type stubInspector struct {
	emptyByScope map[string]bool
}

func (i stubInspector) InspectAndDrain(_ context.Context, scope string) (domain.DrainProof, error) {
	if i.emptyByScope[scope] {
		return domain.DrainProof{Empty: true, EvidenceJSON: `{"status":"empty"}`}, nil
	}
	return domain.DrainProof{
		Empty:        false,
		ReasonCode:   domain.ErrCodeProcessTreeUnconfirmed,
		EvidenceJSON: `{"status":"still_alive"}`,
	}, nil
}

func TestEndToEndRecoverAndReentry(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := int64(1700000000000)
	repoID := domain.NewUUIDv7()
	if err := st.CreateProject(ctx, domain.Project{
		ProjectID: repoID, Name: "demo", WorkspaceRoot: "/repo/demo", State: domain.ProjectStateActive, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create project: %v", err)
	}

	work1 := domain.NewUUIDv7()
	work2 := domain.NewUUIDv7()
	if err := st.CreateThread(ctx, domain.Thread{
		ThreadID: work1, ProjectID: repoID, Title: "Work 1", Goal: "fix", EnvMode: domain.EnvModeWorktree,
		WorkspacePath: "/repo/demo/.wt/1", BranchName: "ah/1", BaseCommit: "base1", TargetBranch: "main",
		RuntimeMode: domain.RuntimeModeAutoEdit, State: domain.ThreadStateActive, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create thread1: %v", err)
	}
	if err := st.CreateThread(ctx, domain.Thread{
		ThreadID: work2, ProjectID: repoID, Title: "Work 2", Goal: "ship", EnvMode: domain.EnvModeWorktree,
		WorkspacePath: "/repo/demo/.wt/2", BranchName: "ah/2", BaseCommit: "base1", TargetBranch: "main",
		RuntimeMode: domain.RuntimeModeAutoEdit, State: domain.ThreadStateActive, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create thread2: %v", err)
	}

	// Active run without process scope (becomes interrupted + quiescent) and pending interaction.
	started := now + 10
	run1, err := st.CreateRun(ctx, domain.Run{
		RunID: domain.NewUUIDv7(), ThreadID: work1, WorkspacePath: "/repo/demo/.wt/1", Kind: domain.RunKindAgent, HarnessID: "codex-acp",
		Instruction: "fix bug", State: domain.RunStateRunning, ResourceState: domain.ResourceStateActive,
		CreatedAt: now, StartedAt: &started,
	})
	if err != nil {
		t.Fatalf("create run1: %v", err)
	}
	if err := st.CreateInteraction(ctx, domain.Interaction{
		InteractionID: domain.NewUUIDv7(), RunID: run1.RunID, RequestID: "req-1",
		Kind: domain.InteractionKindPermission, Tier: domain.PermissionTierT2,
		ActionSummary: "git push", PayloadJSON: `{"cmd":"git push"}`,
		State: domain.InteractionStatePending, CreatedAt: now + 20,
	}); err != nil {
		t.Fatalf("create interaction: %v", err)
	}

	// Active run with persisted process scope that stays blocked during drain.
	scope := `{"platform":"windows","pid":4242}`
	run2, err := st.CreateRun(ctx, domain.Run{
		RunID: domain.NewUUIDv7(), ThreadID: work2, WorkspacePath: "/repo/demo/.wt/2", Kind: domain.RunKindAgent, HarnessID: "claude-acp",
		Instruction: "run tests", ProcessScopeJSON: &scope, State: domain.RunStateRunning, ResourceState: domain.ResourceStateActive,
		CreatedAt: now, StartedAt: &started,
	})
	if err != nil {
		t.Fatalf("create run2: %v", err)
	}

	// Capture revision, pass check, record accept decision, and push delivery into committing.
	digest1 := strings.Repeat("a", 64)
	cmdDigest := strings.Repeat("b", 64)
	targetDigest := strings.Repeat("c", 64)
	rev1, err := st.CaptureRevision(ctx, domain.Revision{
		RevisionID: domain.NewUUIDv7(), ThreadID: work1, Source: domain.RevisionSourceSubmit,
		BaseCommit: "base1", HeadCommit: "head1", ContentDigest: digest1,
		DiffSummaryJSON: `{"files":1}`, State: domain.RevisionStateDraft, CreatedAt: now + 30,
	})
	if err != nil {
		t.Fatalf("capture rev1: %v", err)
	}
	chkID := domain.NewUUIDv7()
	if err := st.CreateCheck(ctx, domain.Check{
		CheckID: chkID, RevisionID: rev1.RevisionID, ContentDigest: digest1,
		CheckName: "go-test", CommandDigest: cmdDigest, Status: domain.CheckStatusRunning,
		EvidenceJSON: `{}`, StartedAt: &started,
	}); err != nil {
		t.Fatalf("create check: %v", err)
	}
	exit0 := 0
	if err := st.CompleteCheck(ctx, chkID, domain.CheckStatusPassed, &exit0, `{"ok":true}`, false, now+40); err != nil {
		t.Fatalf("complete check: %v", err)
	}
	decID := domain.NewUUIDv7()
	if err := st.RecordDecision(ctx, domain.Decision{
		DecisionID: decID, RevisionID: rev1.RevisionID, ContentDigest: digest1,
		TargetDigest: targetDigest, Verdict: domain.DecisionVerdictAccept, Comment: "ship it", DecidedAt: now + 50,
	}); err != nil {
		t.Fatalf("record decision: %v", err)
	}
	del1ID := domain.NewUUIDv7()
	if _, _, err := st.PlanDelivery(ctx, domain.Delivery{
		DeliveryID: del1ID, ThreadID: work1, RevisionID: rev1.RevisionID, ContentDigest: digest1,
		DecisionID: &decID, Mode: domain.DeliveryModeBranch, TargetDigest: targetDigest,
		TargetKey: "git:repo1:refs/heads/agenthub/work1", TargetSpecJSON: `{"mode":"branch"}`,
		IdempotencyKey: "idem-commit-1", State: domain.DeliveryStatePlanned, CreatedAt: now + 60, UpdatedAt: now + 60,
	}); err != nil {
		t.Fatalf("plan delivery: %v", err)
	}
	if err := st.BeginDeliveryCommit(ctx, del1ID, digest1, `{"commit":"deadbeef"}`, now+70); err != nil {
		t.Fatalf("begin commit: %v", err)
	}

	// Capture a separate draft revision on work2 with an unfinished running check to verify Phase 1 interruption.
	digest2 := strings.Repeat("d", 64)
	rev2, err := st.CaptureRevision(ctx, domain.Revision{
		RevisionID: domain.NewUUIDv7(), ThreadID: work2, Source: domain.RevisionSourceSubmit,
		BaseCommit: "base1", HeadCommit: "head2", ContentDigest: digest2,
		DiffSummaryJSON: `{"files":1}`, State: domain.RevisionStateDraft, CreatedAt: now + 75,
	})
	if err != nil {
		t.Fatalf("capture rev2: %v", err)
	}
	if err := st.CreateCheck(ctx, domain.Check{
		CheckID: domain.NewUUIDv7(), RevisionID: rev2.RevisionID, ContentDigest: digest2,
		CheckName: "lint", CommandDigest: cmdDigest, Status: domain.CheckStatusRunning,
		EvidenceJSON: `{}`, StartedAt: &started,
	}); err != nil {
		t.Fatalf("create lint check: %v", err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("close initial store: %v", err)
	}

	// Boot #1: reconcile with real SQLite file.
	opts := reconcile.Options{
		Inspector: stubInspector{emptyByScope: map[string]bool{}},
		Probe: stubProbe{results: map[string]domain.DeliveryObservation{
			del1ID: {Outcome: domain.ObservationOutcomeApplied, ReceiptJSON: `{"commit":"deadbeef"}`},
		}},
	}
	rep1, err := recoverDir(ctx, dataDir, opts)
	if err != nil {
		t.Fatalf("boot #1 recover: %v", err)
	}
	if rep1.RejectedInteractions != 1 || rep1.InterruptedRuns != 2 || rep1.InterruptedChecks != 1 {
		t.Fatalf("unexpected boot #1 phase-1 counts: %+v", rep1)
	}
	if rep1.QuiescentRuns != 1 || rep1.BlockedDrains != 1 || rep1.CommittedDeliveries != 1 {
		t.Fatalf("unexpected boot #1 phase-2/3 counts: %+v", rep1)
	}

	// Verify persisted end states & capture event watermark.
	st, err = store.Open(dataDir)
	if err != nil {
		t.Fatalf("reopen store after boot #1: %v", err)
	}
	gotRev, err := st.GetRevision(ctx, rev1.RevisionID)
	if err != nil {
		t.Fatalf("get rev1: %v", err)
	}
	if gotRev.State != domain.RevisionStateDelivered {
		t.Fatalf("expected rev1 delivered, got %s", gotRev.State)
	}
	gotRun2, err := st.GetRun(ctx, run2.RunID)
	if err != nil {
		t.Fatalf("get run2: %v", err)
	}
	if gotRun2.ResourceState != domain.ResourceStateDraining {
		t.Fatalf("expected blocked run2 to remain draining, got %s", gotRun2.ResourceState)
	}
	seqAfterBoot1, err := st.LatestEventSeq(ctx)
	if err != nil {
		t.Fatalf("latest event seq: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store after inspection: %v", err)
	}

	// Boot #2: re-entry with same blocked scope must produce zero new transitions and zero duplicate events.
	rep2, err := recoverDir(ctx, dataDir, opts)
	if err != nil {
		t.Fatalf("boot #2 recover: %v", err)
	}
	if rep2.RejectedInteractions != 0 || rep2.InterruptedRuns != 0 || rep2.BlockedDrains != 0 || rep2.CommittedDeliveries != 0 {
		t.Fatalf("expected idempotent zero-delta boot #2, got %+v", rep2)
	}
	st, err = store.Open(dataDir)
	if err != nil {
		t.Fatalf("reopen store after boot #2: %v", err)
	}
	seqAfterBoot2, err := st.LatestEventSeq(ctx)
	if err != nil {
		t.Fatalf("latest event seq #2: %v", err)
	}
	if seqAfterBoot2 != seqAfterBoot1 {
		t.Fatalf("expected no duplicate events on re-entry: boot1=%d boot2=%d", seqAfterBoot1, seqAfterBoot2)
	}

	// While st holds the exclusive lock, CLI recover must fail with ENGINE_LOCKED.
	var outBuf, errBuf bytes.Buffer
	if code := run(ctx, []string{"recover", "--data-dir", dataDir}, &outBuf, &errBuf); code == 0 {
		t.Fatalf("expected CLI recover to fail while lock held; stdout=%s", outBuf.String())
	} else if !strings.Contains(errBuf.String(), string(domain.ErrCodeEngineLocked)) {
		t.Fatalf("expected ENGINE_LOCKED in stderr, got: %s", errBuf.String())
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close holder store: %v", err)
	}

	// Once lock is released, CLI recover succeeds and emits valid JSON report.
	outBuf.Reset()
	errBuf.Reset()
	if code := run(ctx, []string{"recover", "--data-dir", dataDir}, &outBuf, &errBuf); code != 0 {
		t.Fatalf("expected CLI recover exit 0, got %d; stderr=%s", code, errBuf.String())
	}
	var cliReport domain.ReconcileReport
	if err := json.Unmarshal(outBuf.Bytes(), &cliReport); err != nil {
		t.Fatalf("decode CLI JSON report: %v\nraw=%s", err, outBuf.String())
	}
	if !domain.IsValidUUIDv7(cliReport.BootID) {
		t.Fatalf("expected valid UUIDv7 boot_id, got %q", cliReport.BootID)
	}
}
