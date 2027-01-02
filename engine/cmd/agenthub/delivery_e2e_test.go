package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
	"github.com/TokenDanceLab/AgentHub/engine/internal/reconcile"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

func TestDeliveryHelperProcess(t *testing.T) {
	switch os.Getenv("AH_TEST_ROLE") {
	case "cli-edit":
		// Drain stdin before exiting so PromptMode="stdin" never hits EPIPE/broken pipe.
		_, _ = io.ReadAll(os.Stdin)
		// Deterministic CLI harness helper: writes text to hello.txt in isolated worktree cwd.
		if err := os.WriteFile("hello.txt", []byte("from-cli-v1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(os.Stdout, "edited hello.txt\n"+os.Getenv("AH_TEST_ROLE")+"\n")
		os.Exit(0)
	}
}

var (
	checkVerifierFlag        = flag.Bool("ah-check", false, "run as check verifier subprocess")
	checkVerifierVerboseFlag = flag.Bool("ah-verbose", false, "emit >128KiB stdout during check")
)

func TestDeliveryCheckVerifier(t *testing.T) {
	if !*checkVerifierFlag {
		return
	}
	if os.Getenv("OPENAI_API_KEY") != "" {
		t.Fatal("model API key leaked into check subprocess")
	}
	raw, err := os.ReadFile("hello.txt")
	if err != nil || len(raw) == 0 {
		t.Fatalf("expected worktree hello.txt in check cwd, err=%v", err)
	}
	if *checkVerifierVerboseFlag {
		// Emit 192 KiB (> OS pipe buffer) to verify stdout is fully drained without deadlock.
		chunk := strings.Repeat("check-output-line-0123456789abcdef\n", 5600)
		_, _ = io.WriteString(os.Stdout, chunk)
	}
	_, _ = io.WriteString(os.Stdout, "check verified\n")
}

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgSign=false"}, args...)
		cmd := exec.Command("git", full...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("initial-000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "hello.txt")
	runGit("commit", "-m", "initial")
	return dir
}

func apiJSON(t *testing.T, addr, token, method, path string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, "http://"+addr+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func TestDeliveryE2E_StaleRejectionAndBranchDelivery(t *testing.T) {
	repoDir := initTempGitRepo(t)
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    []string{repoDir},
		SnapshotRoot: filepath.Join(dataDir, "snapshots"),
	})
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	profiles := []domain.HarnessProfile{
		{
			ID:           "test-cli",
			DisplayName:  "Test CLI Harness",
			Protocol:     "cli",
			Executable:   testBin,
			Args:         []string{"-test.run=^TestDeliveryHelperProcess$"},
			PromptMode:   "stdin",
			OutputFormat: "text",
			AuthEnvKeys:  []string{"AH_TEST_ROLE"},
		},
	}
	t.Setenv("OPENAI_API_KEY", "dummy-provider-token-for-strip-test")
	envBuilder := func(authKeys []string) ([]string, error) {
		base := append(os.Environ(), "AH_TEST_ROLE=cli-edit")
		return proc.SanitizeEnv(base, authKeys, nil)
	}
	svc, err := newEngineService(engineServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Profiles:    profiles,
		EnvBuilder:  envBuilder,
		Supervisors: proc.NewSupervisor,
		Checks: map[string]checkTemplate{
			"smoke": {Name: "smoke", Executable: testBin, Args: []string{"-test.run=^TestDeliveryCheckVerifier$", "-ah-check", "-ah-verbose"}, Timeout: 15 * time.Second},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)

	srv, err := server.New(svc, server.Options{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	// 1. Register repo and create work via REST API.
	status, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/projects", domain.RegisterProjectInput{
		WorkspaceRoot: repoDir,
	})
	if status != http.StatusCreated {
		t.Fatalf("register project HTTP %d: %s", status, raw)
	}
	var repo domain.Project
	if err := json.Unmarshal(raw, &repo); err != nil {
		t.Fatal(err)
	}

	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads", domain.CreateThreadInput{
		ProjectID: repo.ProjectID, Title: "Ship hello", Goal: "update hello.txt", EnvMode: domain.EnvModeWorktree, StartRun: true, HarnessID: "test-cli",
	})
	if status != http.StatusCreated {
		t.Fatalf("create thread HTTP %d: %s", status, raw)
	}
	var created struct {
		Work domain.Thread `json:"thread"`
		Run  *domain.Run   `json:"run"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}

	// 2. Wait until CLI harness run completes and captures V1.
	var rev1 domain.Revision
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		_, snapRaw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodGet, "/api/v1/snapshot?thread_id="+created.Work.ThreadID, nil)
		var snap domain.EngineSnapshot
		if json.Unmarshal(snapRaw, &snap) == nil && snap.Selected != nil {
			if len(snap.Selected.Revisions) == 1 {
				rev1 = snap.Selected.Revisions[0]
				break
			}
			for _, r := range snap.Selected.Runs {
				if r.State == domain.RunStateFailed || r.State == domain.RunStateCancelled {
					var code, msg string
					if r.ErrorCode != nil {
						code = *r.ErrorCode
					}
					if r.ErrorMessage != nil {
						msg = *r.ErrorMessage
					}
					t.Fatalf("CLI harness run ended in %s (code=%q msg=%q)", r.State, code, msg)
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if rev1.RevisionID == "" {
		t.Fatal("timed out waiting for V1 capture from CLI harness")
	}

	// Verify run persisted OS process_scope_json in SQLite AND frozen diff reads cleanly.
	runs, err := st.ListRunsByThread(context.Background(), created.Work.ThreadID)
	if err != nil || len(runs) != 1 || runs[0].ProcessScopeJSON == nil || *runs[0].ProcessScopeJSON == "" {
		t.Fatalf("expected persisted process_scope_json on agent run, got %+v err=%v", runs, err)
	}
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodGet, "/api/v1/runs/"+runs[0].RunID+"/output", nil)
	var output domain.RunOutputPage
	if status != http.StatusOK || json.Unmarshal(raw, &output) != nil || output.Content != "edited hello.txt\n[REDACTED]\n" {
		t.Fatalf("unexpected output HTTP %d: %s", status, raw)
	}
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodGet, "/api/v1/revisions/"+rev1.RevisionID+"/diff?content_digest="+rev1.ContentDigest, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), "from-cli-v1") {
		t.Fatalf("revision diff HTTP %d: %s", status, raw)
	}

	// 3. Run check on V1 and wait for pass.
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/checks", domain.StartCheckInput{
		ThreadID: created.Work.ThreadID, RevisionID: rev1.RevisionID, ExpectedRevisionDigest: rev1.ContentDigest, CheckName: "smoke",
	})
	if status != http.StatusAccepted {
		t.Fatalf("start check HTTP %d: %s", status, raw)
	}
	deadline = time.Now().Add(10 * time.Second)
	verified := false
	for time.Now().Before(deadline) {
		_, snapRaw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodGet, "/api/v1/snapshot?thread_id="+created.Work.ThreadID, nil)
		var snap domain.EngineSnapshot
		if json.Unmarshal(snapRaw, &snap) == nil && snap.Selected != nil && len(snap.Selected.Revisions) == 1 && snap.Selected.Revisions[0].State == domain.RevisionStateVerified {
			verified = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !verified {
		t.Fatal("timed out waiting for V1 check to pass")
	}

	// 4. Approve V1 for branch delivery.
	deliveryRef := "refs/heads/agenthub/" + created.Work.ThreadID
	targetDigest := gitadapter.TargetDigest(domain.DeliveryModeBranch, repo.ProjectID, "refs/heads/main", created.Work.BaseCommit)
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/decisions", domain.RecordDecisionInput{
		ThreadID: created.Work.ThreadID, RevisionID: rev1.RevisionID, ExpectedRevisionDigest: rev1.ContentDigest,
		TargetDigest: targetDigest, Verdict: domain.DecisionVerdictAccept, Comment: "looks good",
	})
	if status != http.StatusCreated {
		t.Fatalf("record decision HTTP %d: %s", status, raw)
	}
	var dec1 domain.Decision
	if err := json.Unmarshal(raw, &dec1); err != nil {
		t.Fatal(err)
	}

	// 5. Modify 1 byte in hello.txt keeping same length AND restoring original mtime!
	targetFile := filepath.Join(created.Work.WorkspacePath, "hello.txt")
	info, err := os.Stat(targetFile)
	if err != nil {
		t.Fatal(err)
	}
	origMod := info.ModTime()
	if err := os.WriteFile(targetFile, []byte("from-cli-v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(targetFile, origMod, origMod); err != nil {
		t.Fatal(err)
	}

	// Attempting to deliver V1 MUST fail with HTTP 409 STALE_REVISION!
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/deliveries", domain.DeliverInput{
		Op: "deliver", Mode: domain.DeliveryModeBranch, ThreadID: created.Work.ThreadID,
		RevisionID: rev1.RevisionID, ExpectedRevisionDigest: rev1.ContentDigest, DecisionID: dec1.DecisionID,
		IdempotencyKey: "idem-v1-stale",
	})
	if status != http.StatusConflict || !strings.Contains(string(raw), string(domain.ErrCodeStaleRevision)) {
		t.Fatalf("stale revision expected 409 STALE_REVISION, got HTTP %d: %s", status, raw)
	}

	// 6. Verify V2 was created and V1 is stale, then check + approve + deliver V2 in branch mode!
	_, snapRaw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodGet, "/api/v1/snapshot?thread_id="+created.Work.ThreadID, nil)
	var snap domain.EngineSnapshot
	if err := json.Unmarshal(snapRaw, &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Selected.Revisions) != 2 || snap.Selected.Revisions[0].State != domain.RevisionStateStale {
		t.Fatalf("expected V1 stale and V2 draft, got %+v", snap.Selected.Revisions)
	}
	rev2 := snap.Selected.Revisions[1]

	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/checks", domain.StartCheckInput{
		ThreadID: created.Work.ThreadID, RevisionID: rev2.RevisionID, ExpectedRevisionDigest: rev2.ContentDigest, CheckName: "smoke",
	})
	if status != http.StatusAccepted {
		t.Fatalf("start check V2 HTTP %d: %s", status, raw)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, snapRaw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodGet, "/api/v1/snapshot?thread_id="+created.Work.ThreadID, nil)
		if json.Unmarshal(snapRaw, &snap) == nil && snap.Selected.Revisions[1].State == domain.RevisionStateVerified {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/decisions", domain.RecordDecisionInput{
		ThreadID: created.Work.ThreadID, RevisionID: rev2.RevisionID, ExpectedRevisionDigest: rev2.ContentDigest,
		TargetDigest: targetDigest, Verdict: domain.DecisionVerdictAccept, Comment: "verified v2",
	})
	if status != http.StatusCreated {
		t.Fatalf("approve V2 HTTP %d: %s", status, raw)
	}
	var dec2 domain.Decision
	if err := json.Unmarshal(raw, &dec2); err != nil {
		t.Fatal(err)
	}

	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/deliveries", domain.DeliverInput{
		Op: "deliver", Mode: domain.DeliveryModeBranch, ThreadID: created.Work.ThreadID,
		RevisionID: rev2.RevisionID, ExpectedRevisionDigest: rev2.ContentDigest, DecisionID: dec2.DecisionID,
		IdempotencyKey: "idem-v2-ship",
	})
	if status != http.StatusAccepted {
		t.Fatalf("deliver V2 HTTP %d: %s", status, raw)
	}
	var del domain.Delivery
	if err := json.Unmarshal(raw, &del); err != nil {
		t.Fatal(err)
	}
	if del.State != domain.DeliveryStateCommitted || del.ReceiptJSON == nil {
		t.Fatalf("expected committed delivery with receipt, got %+v", del)
	}

	// Independently read back the delivered Git branch content!
	out, err := exec.Command("git", "-C", repoDir, "show", deliveryRef+":hello.txt").CombinedOutput()
	if err != nil {
		t.Fatalf("git show delivered branch: %v\n%s", err, out)
	}
	if string(out) != "from-cli-v2\n" {
		t.Fatalf("delivered file content = %q, want %q", string(out), "from-cli-v2\n")
	}

	// Idempotent retry with same IdempotencyKey MUST replay the committed delivery cleanly;
	// reusing the key with different bindings MUST return 409 IDEMPOTENCY_KEY_CONFLICT!
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/deliveries", domain.DeliverInput{
		Op: "deliver", Mode: domain.DeliveryModeBranch, ThreadID: created.Work.ThreadID,
		RevisionID: rev2.RevisionID, ExpectedRevisionDigest: rev2.ContentDigest, DecisionID: dec2.DecisionID,
		IdempotencyKey: "idem-v2-ship",
	})
	if status != http.StatusAccepted {
		t.Fatalf("idempotent replay HTTP %d: %s", status, raw)
	}
	var replayed domain.Delivery
	if err := json.Unmarshal(raw, &replayed); err != nil || replayed.DeliveryID != del.DeliveryID || replayed.State != domain.DeliveryStateCommitted {
		t.Fatalf("expected exact replayed delivery %s, got %+v err=%v", del.DeliveryID, replayed, err)
	}
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/deliveries", domain.DeliverInput{
		Op: "deliver", Mode: domain.DeliveryModeBranch, ThreadID: created.Work.ThreadID,
		RevisionID: rev1.RevisionID, ExpectedRevisionDigest: rev1.ContentDigest, DecisionID: dec1.DecisionID,
		IdempotencyKey: "idem-v2-ship",
	})
	if status != http.StatusConflict || !strings.Contains(string(raw), string(domain.ErrCodeIdempotencyConflict)) {
		t.Fatalf("expected 409 IDEMPOTENCY_KEY_CONFLICT, got HTTP %d: %s", status, raw)
	}
}

func TestDeliveryE2E_ExternalSubmitLocalApplyAndReconcile(t *testing.T) {
	repoDir := initTempGitRepo(t)
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    []string{repoDir},
		SnapshotRoot: filepath.Join(dataDir, "snapshots"),
	})
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "dummy-provider-token-for-strip-test")
	svc, err := newEngineService(engineServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Supervisors: proc.NewSupervisor,
		Checks: map[string]checkTemplate{
			"smoke": {Name: "smoke", Executable: testBin, Args: []string{"-test.run=^TestDeliveryCheckVerifier$", "-ah-check", "-ah-verbose"}, Timeout: 15 * time.Second},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(svc, server.Options{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()

	// Create repo & work, perform an external edit (simulating IDE/T3/Claude Code), then submit!
	_, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/projects", domain.RegisterProjectInput{WorkspaceRoot: repoDir})
	var repo domain.Project
	_ = json.Unmarshal(raw, &repo)
	_, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads", domain.CreateThreadInput{ProjectID: repo.ProjectID, Title: "External edit", Goal: "submit test", EnvMode: domain.EnvModeWorktree})
	var created struct {
		Work domain.Thread `json:"thread"`
	}
	_ = json.Unmarshal(raw, &created)

	if err := os.WriteFile(filepath.Join(created.Work.WorkspacePath, "hello.txt"), []byte("external-submit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads/"+created.Work.ThreadID+"/revisions", map[string]any{})
	if status != http.StatusCreated {
		t.Fatalf("submit HTTP %d: %s", status, raw)
	}
	var rev domain.Revision
	_ = json.Unmarshal(raw, &rev)

	_, _ = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/checks", domain.StartCheckInput{
		ThreadID: created.Work.ThreadID, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, CheckName: "smoke",
	})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, sRaw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodGet, "/api/v1/snapshot?thread_id="+created.Work.ThreadID, nil)
		var snap domain.EngineSnapshot
		if json.Unmarshal(sRaw, &snap) == nil && snap.Selected.Revisions[0].State == domain.RevisionStateVerified {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	targetDigest := gitadapter.TargetDigest(domain.DeliveryModeLocalApply, repo.ProjectID, "refs/heads/main", created.Work.BaseCommit)
	_, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/decisions", domain.RecordDecisionInput{
		ThreadID: created.Work.ThreadID, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest,
		TargetDigest: targetDigest, Verdict: domain.DecisionVerdictAccept, Comment: "apply local",
	})
	var dec domain.Decision
	_ = json.Unmarshal(raw, &dec)

	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/deliveries", domain.DeliverInput{
		Op: "deliver", Mode: domain.DeliveryModeLocalApply, ThreadID: created.Work.ThreadID,
		RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, DecisionID: dec.DecisionID,
		IdempotencyKey: "idem-local-apply",
	})
	if status != http.StatusAccepted {
		t.Fatalf("local_apply HTTP %d: %s", status, raw)
	}
	gotMain, err := os.ReadFile(filepath.Join(repoDir, "hello.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotMain) != "external-submit\n" {
		t.Fatalf("main checkout hello.txt = %q, want %q", string(gotMain), "external-submit\n")
	}

	// Persist a pending permission interaction on a live run, simulate restart, verify fail-closed + 409 INTERACTION_CLOSED!
	now := domain.NowMillis()
	started := now
	r, err := st.CreateRun(context.Background(), domain.Run{
		RunID: domain.NewUUIDv7(), ThreadID: created.Work.ThreadID, WorkspacePath: created.Work.WorkspacePath, Kind: domain.RunKindAgent, HarnessID: "codex-acp",
		Instruction: "test reconcile", State: domain.RunStateRunning, ResourceState: domain.ResourceStateActive, CreatedAt: now, StartedAt: &started,
	})
	if err != nil {
		t.Fatal(err)
	}
	interID := domain.NewUUIDv7()
	if err := st.CreateInteraction(context.Background(), domain.Interaction{
		InteractionID: interID, RunID: r.RunID, RequestID: "req-reconcile", Kind: domain.InteractionKindPermission,
		Tier: domain.PermissionTierT2, ActionSummary: "danger", PayloadJSON: `{}`, State: domain.InteractionStatePending, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	_ = srv.Shutdown(context.Background())
	svc.Shutdown()
	_ = st.Close()

	// Reopen and reconcile (boot after crash).
	st2, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	rec, err := reconcile.New(st2, reconcile.Options{Inspector: proc.NewInspector(), Probe: adapter})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := rec.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.RejectedInteractions != 1 || rep.InterruptedRuns != 1 {
		t.Fatalf("reconcile expected 1 rejected interaction + 1 interrupted run, got %+v", rep)
	}
	svc2, err := newEngineService(engineServiceOptions{Store: st2, Adapter: adapter, Supervisors: proc.NewSupervisor})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc2.Shutdown)
	srv2, err := server.New(svc2, server.Options{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv2.Serve() }()
	t.Cleanup(func() { _ = srv2.Shutdown(context.Background()) })

	// Late decide on restarted engine MUST fail with 409 INTERACTION_CLOSED!
	status, raw = apiJSON(t, srv2.Addr(), srv2.BearerToken(), http.MethodPost, "/api/v1/interactions/"+interID+"/decide", domain.DecideInteractionInput{
		RunID: r.RunID, Decision: domain.InteractionStateApprovedOnce,
	})
	if status != http.StatusConflict || !strings.Contains(string(raw), string(domain.ErrCodeInteractionClosed)) {
		t.Fatalf("late decide expected 409 INTERACTION_CLOSED, got HTTP %d: %s", status, raw)
	}

	// Runs interrupted before a checkpoint are distinguishable from empty output.
	status, raw = apiJSON(t, srv2.Addr(), srv2.BearerToken(), http.MethodGet, "/api/v1/runs/"+r.RunID+"/output", nil)
	var page domain.RunOutputPage
	if status != http.StatusOK || json.Unmarshal(raw, &page) != nil || !page.Unavailable {
		t.Fatalf("interrupted output HTTP %d: %s", status, raw)
	}

	// Verify the built-in harnesses are listed via GET /api/v1/harnesses.
	status, raw = apiJSON(t, srv2.Addr(), srv2.BearerToken(), http.MethodGet, "/api/v1/harnesses", nil)
	if status != http.StatusOK {
		t.Fatalf("list harnesses HTTP %d: %s", status, raw)
	}
	var hResp struct {
		Harnesses []domain.HarnessProfile `json:"harnesses"`
	}
	if err := json.Unmarshal(raw, &hResp); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, p := range hResp.Harnesses {
		seen[p.ID] = true
	}
	for _, id := range []string{"codex-acp", "claude-acp", "opencode-acp", "agy", "pi", "tokendance-code", "tdagent-acp"} {
		if !seen[id] {
			t.Errorf("missing built-in harness %q", id)
		}
	}
}
