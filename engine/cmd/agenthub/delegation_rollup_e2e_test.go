package main

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type rollupE2EDriver struct {
	mu    sync.Mutex
	reqs  []string
	gates map[string]chan struct{}
}

func (*rollupE2EDriver) Protocol() string { return "rollup-e2e" }
func (*rollupE2EDriver) Probe(_ context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{HarnessID: p.ID, Protocol: "rollup-e2e", Available: true}, nil
}
func (*rollupE2EDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }
func (d *rollupE2EDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	d.mu.Lock()
	d.reqs = append(d.reqs, req.Instruction)
	var gate chan struct{}
	for prefix, candidate := range d.gates {
		if strings.HasPrefix(req.Instruction, prefix) {
			gate = candidate
			break
		}
	}
	d.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return domain.TurnResult{Quiescent: true}, ctx.Err()
		}
	}
	_ = sink.Emit(ctx, domain.TurnEvent{
		Kind: "tool_call", CallID: "c1", ToolKind: domain.ToolKindEdit,
		Summary: "edit", Paths: []string{"e2e/a.go"}, Status: domain.ToolStatusCompleted,
	})
	_ = sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "finished: " + req.Instruction})
	return domain.TurnResult{Quiescent: true}, nil
}

func (d *rollupE2EDriver) requestCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.reqs)
}

func waitRuns(t *testing.T, svc *engineService, threadID string, want int, terminal bool) []domain.Run {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	var runs []domain.Run
	for time.Now().Before(deadline) {
		detail, err := svc.GetThreadDetail(t.Context(), threadID)
		if err == nil {
			runs = detail.Runs
			if len(runs) >= want {
				done := true
				if terminal {
					for _, run := range runs {
						if !run.State.IsTerminal() {
							done = false
							break
						}
					}
				}
				if done {
					return runs
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d runs on %s: %+v", want, threadID, runs)
	return nil
}

func TestDelegationRollupAndAutoWakeupE2E(t *testing.T) {
	repoDir := initTempGitRepo(t)
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"))
	requireOK(t, err)
	t.Cleanup(func() { _ = st.Close() })
	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    []string{repoDir},
		SnapshotRoot: filepath.Join(dir, "snap"),
	})
	gate1, gate2 := make(chan struct{}), make(chan struct{})
	drv := &rollupE2EDriver{gates: map[string]chan struct{}{"child-1": gate1, "child-2": gate2}}
	profile := domain.HarnessProfile{ID: "rollup", DisplayName: "Rollup", Protocol: "rollup-e2e", Executable: "rollup"}
	svc, err := newEngineService(engineServiceOptions{
		Store:        st,
		Adapter:      adapter,
		Profiles:     []domain.HarnessProfile{profile},
		ExtraDrivers: []domain.HarnessDriver{drv},
		ScratchRoot:  filepath.Join(dir, "workspace"),
	})
	requireOK(t, err)
	t.Cleanup(svc.Shutdown)

	srv, err := server.New(svc, server.Options{Addr: "127.0.0.1:0"})
	requireOK(t, err)
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	ctx := t.Context()
	status, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/projects", domain.RegisterProjectInput{WorkspaceRoot: repoDir})
	if status != http.StatusCreated {
		t.Fatalf("register project HTTP %d: %s", status, raw)
	}
	var repo domain.Project
	requireOK(t, json.Unmarshal(raw, &repo))
	parent, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{
		ProjectID: repo.ProjectID, Title: "Rollup E2E parent", EnvMode: domain.EnvModeLocal,
	})
	requireOK(t, err)

	delegate := func(task, title string) domain.DelegateTaskResult {
		t.Helper()
		status, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads/"+parent.ThreadID+"/delegate", domain.DelegateTaskInput{
			Task: task, Title: title, HarnessID: "rollup", Isolation: "worktree", AutoWakeup: true,
		})
		if status != http.StatusCreated {
			t.Fatalf("delegate %s: HTTP %d: %s", title, status, raw)
		}
		var out domain.DelegateTaskResult
		requireOK(t, json.Unmarshal(raw, &out))
		return out
	}
	child1 := delegate("child-1 work", "Child 1")
	child2 := delegate("child-2 work", "Child 2")

	// First child settles; parent must not wake before the other child converges.
	close(gate1)
	waitRuns(t, svc, child1.Thread.ThreadID, 1, true)
	time.Sleep(150 * time.Millisecond)
	if runs := waitRuns(t, svc, parent.ThreadID, 0, false); len(runs) != 0 {
		t.Fatalf("parent woke before convergence: %+v", runs)
	}

	// Second child settles; parent wakes exactly once with the bounded rollup.
	close(gate2)
	waitRuns(t, svc, child2.Thread.ThreadID, 1, true)
	parentRuns := waitRuns(t, svc, parent.ThreadID, 1, true)
	if len(parentRuns) != 1 {
		t.Fatalf("parent runs = %d, want 1", len(parentRuns))
	}
	instruction := parentRuns[0].Instruction
	if !strings.Contains(instruction, "Delegated tasks rollup") ||
		!strings.Contains(instruction, "finished: child-1 work") || !strings.Contains(instruction, "finished: child-2 work") {
		t.Fatalf("auto rollup instruction = %q", instruction)
	}
	time.Sleep(200 * time.Millisecond)
	if runs := waitRuns(t, svc, parent.ThreadID, 0, false); len(runs) != 1 {
		t.Fatalf("parent auto-woke more than once: %d runs", len(runs))
	}
	// child-1, child-2, then one parent rollup (parent has no other runs).
	if got := drv.requestCount(); got != 3 {
		t.Fatalf("driver turns = %d, want 3", got)
	}

	// Manual rollup endpoint returns a bounded summary with context refs and no delivery.
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads/"+parent.ThreadID+"/children/rollup", nil)
	if status != http.StatusOK {
		t.Fatalf("rollup HTTP %d: %s", status, raw)
	}
	var rolled domain.RollupDelegationsResult
	requireOK(t, json.Unmarshal(raw, &rolled))
	if rolled.ParentThreadID != parent.ThreadID || rolled.IncludedCount != 2 || rolled.PendingCount != 0 {
		t.Fatalf("rollup result = %+v", rolled)
	}
	if n := utf8.RuneCountInString(rolled.Summary); n == 0 || n > 4000 {
		t.Fatalf("rollup summary runes = %d", n)
	}
	if !strings.Contains(rolled.Summary, "Child 1") || !strings.Contains(rolled.Summary, "Child 2") || !strings.Contains(rolled.Summary, "e2e/a.go") {
		t.Fatalf("rollup summary = %q", rolled.Summary)
	}
	if len(rolled.ContextRefs) != 2 || rolled.ContextRefs[0].Kind != "turn" ||
		rolled.ContextRefs[0].ThreadID != child1.Thread.ThreadID || rolled.ContextRefs[0].RunID != child1.Run.RunID {
		t.Fatalf("rollup context refs = %+v", rolled.ContextRefs)
	}
	if rolled.Delivery != "" || rolled.Run != nil || rolled.Queued != nil {
		t.Fatalf("manual rollup unexpectedly delivered: %+v", rolled)
	}

	// Queue delivery via the endpoint enqueues a rollup turn on the parent.
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads/"+parent.ThreadID+"/children/rollup", map[string]any{
		"child_thread_ids": []string{child1.Thread.ThreadID, child2.Thread.ThreadID},
		"auto_deliver":     "queue",
	})
	if status != http.StatusOK {
		t.Fatalf("queued rollup HTTP %d: %s", status, raw)
	}
	var queued domain.RollupDelegationsResult
	requireOK(t, json.Unmarshal(raw, &queued))
	if queued.Delivery != domain.DeliveryQueued || queued.Queued == nil || len(queued.ContextRefs) != 2 {
		t.Fatalf("queued rollup result = %+v", queued)
	}
	detail, err := svc.GetThreadDetail(ctx, parent.ThreadID)
	requireOK(t, err)
	if len(detail.Queue) != 1 || !strings.Contains(detail.Queue[0].Instruction, "Delegated tasks rollup") {
		t.Fatalf("parent queue = %+v", detail.Queue)
	}
}
