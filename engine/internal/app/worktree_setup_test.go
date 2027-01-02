package app

import (
	"context"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

type setupStore struct {
	domain.Store
	project   domain.Project
	runs      []domain.Run
	approvals map[string]map[string]bool
}

func (*setupStore) GetEnvironment(context.Context) (domain.EnvironmentMeta, error) {
	return domain.EnvironmentMeta{}, nil
}

func (*setupStore) LatestEventSeq(context.Context) (int64, error) {
	return 0, nil
}

func (s *setupStore) GetProject(_ context.Context, id string) (domain.Project, error) {
	if s.project.ProjectID != id {
		return domain.Project{}, domain.NewError(domain.ErrCodeNotFound, "project not found")
	}
	return s.project, nil
}

func (s *setupStore) ListProjectCommandApprovals(_ context.Context, projectID string) (map[string]bool, error) {
	return s.approvals[projectID], nil
}

func (s *setupStore) ApproveProjectCommand(_ context.Context, projectID, hash, _ string, _ int64) error {
	if s.approvals == nil {
		s.approvals = make(map[string]map[string]bool)
	}
	if s.approvals[projectID] == nil {
		s.approvals[projectID] = make(map[string]bool)
	}
	s.approvals[projectID][hash] = true
	return nil
}

func (s *setupStore) ListRunsByThread(_ context.Context, threadID string) ([]domain.Run, error) {
	var out []domain.Run
	for _, run := range s.runs {
		if run.ThreadID == threadID {
			out = append(out, run)
		}
	}
	return out, nil
}

type recordingSupervisor struct {
	mu      sync.Mutex
	specs   []domain.ProcSpec
	exit    domain.ProcExit
	waitErr error
	stdout  string
}

func (s *recordingSupervisor) Start(_ context.Context, spec domain.ProcSpec) (domain.ProcStreams, error) {
	s.mu.Lock()
	s.specs = append(s.specs, spec)
	s.mu.Unlock()
	return domain.ProcStreams{
		Stdin:  nopWriteCloser{io.Discard},
		Stdout: io.NopCloser(strings.NewReader(s.stdout)),
	}, nil
}
func (*recordingSupervisor) Cancel(context.Context) error { return nil }
func (*recordingSupervisor) ForceKill() error             { return nil }
func (s *recordingSupervisor) WaitQuiescent(context.Context) (domain.ProcExit, error) {
	return s.exit, s.waitErr
}
func (*recordingSupervisor) Close() error { return nil }

func (s *recordingSupervisor) captured() []domain.ProcSpec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.ProcSpec(nil), s.specs...)
}

func newSetupService(t *testing.T, st domain.Store, cfg *domain.ProjectConfig, sup domain.ProcessSupervisor) *Service {
	t.Helper()
	svc, err := NewService(ServiceOptions{
		Store:       st,
		Adapter:     &fakeVcsAdapter{config: cfg},
		Harnesses:   harness.NewRegistry([]domain.HarnessProfile{{ID: "demo", Protocol: "demo"}}),
		Supervisors: func() domain.ProcessSupervisor { return sup },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	return svc
}

func TestSplitSetupArgv(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{"pnpm install", []string{"pnpm", "install"}},
		{`tool --path "C:\Program Files\node" --empty ""`, []string{"tool", "--path", `C:\Program Files\node`, "--empty", ""}},
		{"tool 'single quoted' --flag=value", []string{"tool", "single quoted", "--flag=value"}},
	} {
		got, err := splitSetupArgv(tc.raw)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("splitSetupArgv(%q) = %v, %v; want %v", tc.raw, got, err, tc.want)
		}
	}
	for _, raw := range []string{
		"", "   ", `tool 'unterminated`, "tool && rm -rf", "tool | cat", "tool ; echo hi",
		"tool $(whoami)", "tool `id`", "tool > out", "tool\nrm", "tool\rm",
	} {
		if got, err := splitSetupArgv(raw); err == nil {
			t.Errorf("splitSetupArgv(%q) = %v, want error", raw, got)
		}
	}
	if args, err := splitSetupArgv(strings.Repeat("a ", 1+worktreeSetupArgvLimit)); err == nil {
		t.Errorf("oversized argv accepted: %d args", len(args))
	}
}

func worktreeSetupFixture(t *testing.T, setup string, approved bool, sup *recordingSupervisor) (domain.Thread, domain.Run, *Service) {
	t.Helper()
	root := t.TempDir()
	wt := filepath.Join(root, "wt")
	cfg := &domain.ProjectConfig{WorktreeSetup: setup, WorktreeSetupHash: domain.CommandHash(setup)}
	st := &setupStore{project: domain.Project{ProjectID: "p1", WorkspaceRoot: root, State: domain.ProjectStateActive}}
	if approved {
		st.approvals = map[string]map[string]bool{"p1": {cfg.WorktreeSetupHash: true}}
	}
	run := domain.Run{RunID: "r1", ThreadID: "t1", Kind: domain.RunKindAgent, State: domain.RunStateRunning}
	st.runs = []domain.Run{run}
	thread := domain.Thread{ThreadID: "t1", ProjectID: "p1", EnvMode: domain.EnvModeWorktree, WorkspacePath: wt}
	return thread, run, newSetupService(t, st, cfg, sup)
}

func TestMaybeRunWorktreeSetupRunsApprovedArgvOnce(t *testing.T) {
	sup := &recordingSupervisor{}
	setup := `setup-tool --flag "two words" 'single quoted'`
	thread, run, svc := worktreeSetupFixture(t, setup, true, sup)
	sink := &runSink{svc: svc, threadID: "t1", runID: "r1"}
	if err := svc.maybeRunWorktreeSetup(t.Context(), thread, run, sink); err != nil {
		t.Fatal(err)
	}
	specs := sup.captured()
	if len(specs) != 1 {
		t.Fatalf("setup started %d times, want 1", len(specs))
	}
	spec := specs[0]
	if spec.Executable != "setup-tool" || !reflect.DeepEqual(spec.Args, []string{"--flag", "two words", "single quoted"}) || spec.Dir != thread.WorkspacePath {
		t.Fatalf("setup process spec = %+v", spec)
	}
	page := sink.finish(false)
	var notices []string
	for _, item := range page.Items {
		if item.Kind == domain.RunItemKindNotice {
			notices = append(notices, item.Text)
		}
	}
	if len(notices) != 2 || !strings.Contains(notices[0], "Running worktree setup") || !strings.Contains(notices[1], "Worktree setup completed") {
		t.Fatalf("setup notices = %v, items = %+v", notices, page.Items)
	}
	// The same thread does not run setup again.
	if err := svc.maybeRunWorktreeSetup(t.Context(), thread, run, sink); err != nil {
		t.Fatal(err)
	}
	if got := len(sup.captured()); got != 1 {
		t.Fatalf("setup re-ran %d times", got)
	}
}

func TestMaybeRunWorktreeSetupRequiresExactApprovedHash(t *testing.T) {
	t.Run("unapproved", func(t *testing.T) {
		sup := &recordingSupervisor{}
		thread, run, svc := worktreeSetupFixture(t, "setup-tool install", false, sup)
		sink := &runSink{svc: svc, threadID: "t1", runID: "r1"}
		if err := svc.maybeRunWorktreeSetup(t.Context(), thread, run, sink); err != nil {
			t.Fatal(err)
		}
		if len(sup.captured()) != 0 {
			t.Fatal("unapproved worktree_setup executed")
		}
		if page := sink.finish(false); len(page.Items) != 0 || page.Content != "" {
			t.Fatalf("unapproved setup produced output: %+v", page)
		}
	})

	t.Run("changed text invalidates approval", func(t *testing.T) {
		sup := &recordingSupervisor{}
		oldHash := domain.CommandHash("setup-tool install")
		changed := "setup-tool install --prod"
		changedHash := domain.CommandHash(changed)
		if oldHash == changedHash {
			t.Fatal("changing worktree_setup did not change its hash")
		}
		root := t.TempDir()
		st := &setupStore{
			project:   domain.Project{ProjectID: "p1", WorkspaceRoot: root, State: domain.ProjectStateActive},
			approvals: map[string]map[string]bool{"p1": {oldHash: true}},
			runs:      []domain.Run{{RunID: "r1", ThreadID: "t1", Kind: domain.RunKindAgent, State: domain.RunStateRunning}},
		}
		cfg := &domain.ProjectConfig{WorktreeSetup: changed, WorktreeSetupHash: changedHash}
		svc := newSetupService(t, st, cfg, sup)
		thread := domain.Thread{ThreadID: "t1", ProjectID: "p1", EnvMode: domain.EnvModeWorktree, WorkspacePath: filepath.Join(root, "wt")}
		sink := &runSink{svc: svc, threadID: "t1", runID: "r1"}
		if err := svc.maybeRunWorktreeSetup(t.Context(), thread, st.runs[0], sink); err != nil {
			t.Fatal(err)
		}
		if len(sup.captured()) != 0 {
			t.Fatal("changed worktree_setup executed under a stale approval")
		}
	})
}

func TestMaybeRunWorktreeSetupFailureIsActionableAndRetryable(t *testing.T) {
	sup := &recordingSupervisor{exit: domain.ProcExit{Code: 2, StderrTail: "boom stderr"}, stdout: "boom out"}
	thread, run, svc := worktreeSetupFixture(t, "setup-tool install", true, sup)
	sink := &runSink{svc: svc, threadID: "t1", runID: "r1"}
	err := svc.maybeRunWorktreeSetup(t.Context(), thread, run, sink)
	if !domain.HasCode(err, domain.ErrCodeWorktreeSetupFailed) {
		t.Fatalf("err = %v, want WORKTREE_SETUP_FAILED", err)
	}
	for _, want := range []string{"exited with code 2", "The agent was not started", "boom out", "boom stderr"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err.Error(), want)
		}
	}
	page := sink.finish(true)
	found := false
	for _, item := range page.Items {
		if item.Kind == domain.RunItemKindNotice && strings.Contains(item.Text, "Worktree setup failed") {
			found = true
		}
	}
	if !found || !strings.Contains(page.Content, "[notice] Worktree setup failed") {
		t.Fatalf("failure notice missing: items=%+v content=%q", page.Items, page.Content)
	}
	// Failed setup is retryable on the next run.
	sink2 := &runSink{svc: svc, threadID: "t1", runID: "r1"}
	if err := svc.maybeRunWorktreeSetup(t.Context(), thread, run, sink2); !domain.HasCode(err, domain.ErrCodeWorktreeSetupFailed) {
		t.Fatalf("retry err = %v", err)
	}
	if got := len(sup.captured()); got != 2 {
		t.Fatalf("failed setup attempts = %d, want 2", got)
	}
}

func TestMaybeRunWorktreeSetupRetriesAfterCancelledOrInterruptedRun(t *testing.T) {
	interruptedCode := string(domain.ErrCodeEngineRestarted)
	otherCode := string(domain.ErrCodeHarnessUnavailable)
	for _, tc := range []struct {
		name    string
		prior   domain.Run
		wantRun int
	}{
		{
			name:    "cancelled before setup finished",
			prior:   domain.Run{RunID: "r1", ThreadID: "t1", Kind: domain.RunKindAgent, State: domain.RunStateCancelled},
			wantRun: 1,
		},
		{
			name:    "interrupted before setup finished",
			prior:   domain.Run{RunID: "r1", ThreadID: "t1", Kind: domain.RunKindAgent, State: domain.RunStateInterrupted, ErrorCode: &interruptedCode},
			wantRun: 1,
		},
		{
			name:    "completed run suppresses setup",
			prior:   domain.Run{RunID: "r1", ThreadID: "t1", Kind: domain.RunKindAgent, State: domain.RunStateCompleted},
			wantRun: 0,
		},
		{
			name:    "failed run past setup suppresses setup",
			prior:   domain.Run{RunID: "r1", ThreadID: "t1", Kind: domain.RunKindAgent, State: domain.RunStateFailed, ErrorCode: &otherCode},
			wantRun: 0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sup := &recordingSupervisor{}
			thread, _, svc := worktreeSetupFixture(t, "setup-tool install", true, sup)
			next := domain.Run{RunID: "r2", ThreadID: "t1", Kind: domain.RunKindAgent, State: domain.RunStateRunning}
			st := svc.store.(*setupStore)
			st.runs = []domain.Run{tc.prior, next}
			sink := &runSink{svc: svc, threadID: "t1", runID: "r2"}
			if err := svc.maybeRunWorktreeSetup(t.Context(), thread, next, sink); err != nil {
				t.Fatal(err)
			}
			if got := len(sup.captured()); got != tc.wantRun {
				t.Fatalf("setup started %d times, want %d", got, tc.wantRun)
			}
		})
	}
}

func TestMaybeRunWorktreeSetupRejectsShellOperators(t *testing.T) {
	raw := "setup-tool --flag && echo hi"
	sup := &recordingSupervisor{}
	thread, run, svc := worktreeSetupFixture(t, raw, true, sup)
	sink := &runSink{svc: svc, threadID: "t1", runID: "r1"}
	err := svc.maybeRunWorktreeSetup(t.Context(), thread, run, sink)
	if !domain.HasCode(err, domain.ErrCodeWorktreeSetupFailed) || !strings.Contains(err.Error(), "shell operators") {
		t.Fatalf("err = %v", err)
	}
	if len(sup.captured()) != 0 {
		t.Fatal("shell string was executed")
	}
	_ = sink.finish(true)
}

type runFlowStore struct {
	setupStore
	mu       sync.Mutex
	thread   domain.Thread
	final    domain.Run
	output   domain.RunOutputPage
	done     chan struct{}
	doneOnce sync.Once
}

func (s *runFlowStore) GetIdleThread(context.Context, string) (domain.Thread, error) {
	return s.thread, nil
}

func (s *runFlowStore) ListRunsByThread(ctx context.Context, threadID string) ([]domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setupStore.ListRunsByThread(ctx, threadID)
}

func (s *runFlowStore) CreateRun(_ context.Context, r domain.Run) (domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.Attempt = len(s.setupStore.runs) + 1
	s.setupStore.runs = append(s.setupStore.runs, r)
	return r, nil
}

func (s *runFlowStore) TransitionRunWithOutput(_ context.Context, runID string, _ domain.RunState, next domain.Run, output domain.RunOutputPage, _ *domain.Revision) error {
	s.mu.Lock()
	next.RunID = runID
	s.final = next
	s.output = output
	s.mu.Unlock()
	if s.done != nil {
		s.doneOnce.Do(func() { close(s.done) })
	}
	return nil
}

func (s *runFlowStore) UpdateThread(context.Context, domain.Thread) error { return nil }

type countingDriver struct{ calls atomic.Int32 }

func (*countingDriver) Protocol() string { return "demo" }
func (*countingDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (d *countingDriver) RunTurn(context.Context, domain.HarnessProfile, domain.TurnRequest, domain.TurnSink) (domain.TurnResult, error) {
	d.calls.Add(1)
	return domain.TurnResult{Quiescent: true}, nil
}
func (*countingDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func TestStartRunSkipsAgentWhenWorktreeSetupFails(t *testing.T) {
	root := t.TempDir()
	wt := filepath.Join(root, "wt")
	setup := "setup-tool install"
	cfg := &domain.ProjectConfig{WorktreeSetup: setup, WorktreeSetupHash: domain.CommandHash(setup)}
	sup := &recordingSupervisor{exit: domain.ProcExit{Code: 1}}
	st := &runFlowStore{
		setupStore: setupStore{
			project:   domain.Project{ProjectID: "p1", WorkspaceRoot: root, State: domain.ProjectStateActive},
			approvals: map[string]map[string]bool{"p1": {cfg.WorktreeSetupHash: true}},
		},
		thread: domain.Thread{ThreadID: "t1", ProjectID: "p1", EnvMode: domain.EnvModeWorktree, WorkspacePath: wt, RuntimeMode: domain.RuntimeModeAutoEdit},
		done:   make(chan struct{}),
	}
	driver := &countingDriver{}
	svc, err := NewService(ServiceOptions{
		Store:       st,
		Adapter:     &fakeVcsAdapter{config: cfg},
		Harnesses:   harness.NewRegistry([]domain.HarnessProfile{{ID: "demo-agent", Protocol: "demo", Executable: "demo"}}, driver),
		Supervisors: func() domain.ProcessSupervisor { return sup },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	if _, err := svc.StartRun(t.Context(), domain.StartRunInput{ThreadID: "t1", HarnessID: "demo-agent", Instruction: "do work"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-st.done:
	case <-time.After(3 * time.Second):
		t.Fatal("run did not settle")
	}
	if got := driver.calls.Load(); got != 0 {
		t.Fatalf("agent ran on a broken worktree (%d turns)", got)
	}
	specs := sup.captured()
	if len(specs) != 1 || specs[0].Dir != wt || specs[0].Executable != "setup-tool" || !reflect.DeepEqual(specs[0].Args, []string{"install"}) {
		t.Fatalf("setup spec = %+v", specs)
	}
	st.mu.Lock()
	final, output := st.final, st.output
	st.mu.Unlock()
	if final.State != domain.RunStateFailed || final.ErrorCode == nil || *final.ErrorCode != string(domain.ErrCodeWorktreeSetupFailed) ||
		final.ErrorMessage == nil || !strings.Contains(*final.ErrorMessage, "Worktree setup failed") {
		t.Fatalf("final run = %+v", final)
	}
	notice := false
	for _, item := range output.Items {
		if item.Kind == domain.RunItemKindNotice && strings.Contains(item.Text, "Worktree setup failed") {
			notice = true
		}
	}
	if !notice {
		t.Fatalf("run output missing failure notice: %+v", output.Items)
	}
}
