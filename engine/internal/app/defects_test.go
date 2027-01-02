package app

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

type fakeStore struct {
	domain.Store

	project   domain.Project
	updated   *domain.Project
	thread    domain.Thread
	active    domain.Revision
	approvals map[string]map[string]bool
	created   *domain.Check
	finished  *domain.Check

	queued     *domain.QueuedTurn
	requeued   bool
	requeueCtx error
}

func (*fakeStore) GetEnvironment(context.Context) (domain.EnvironmentMeta, error) {
	return domain.EnvironmentMeta{}, nil
}

func (*fakeStore) LatestEventSeq(context.Context) (int64, error) {
	return 0, nil
}

func (s *fakeStore) GetProject(_ context.Context, id string) (domain.Project, error) {
	if s.project.ProjectID != id {
		return domain.Project{}, domain.NewError(domain.ErrCodeNotFound, "project not found")
	}
	return s.project, nil
}

func (s *fakeStore) UpdateProject(_ context.Context, p domain.Project) error {
	s.updated = &p
	s.project = p
	return nil
}

func (s *fakeStore) ApproveProjectCommand(_ context.Context, projectID, hash, _ string, _ int64) error {
	if s.approvals == nil {
		s.approvals = make(map[string]map[string]bool)
	}
	if s.approvals[projectID] == nil {
		s.approvals[projectID] = make(map[string]bool)
	}
	s.approvals[projectID][hash] = true
	return nil
}

func (s *fakeStore) ListProjectCommandApprovals(_ context.Context, projectID string) (map[string]bool, error) {
	return s.approvals[projectID], nil
}

func (s *fakeStore) GetThreadForCheck(_ context.Context, _ string) (domain.Thread, error) {
	return s.thread, nil
}

func (s *fakeStore) GetActiveRevision(_ context.Context, _ string) (domain.Revision, error) {
	return s.active, nil
}

func (s *fakeStore) CreateCheckRun(_ context.Context, _ domain.Run, chk domain.Check) error {
	s.created = &chk
	return nil
}

func (s *fakeStore) FinishCheck(_ context.Context, chk domain.Check, _ domain.Run, _ *domain.Revision) error {
	c := chk
	s.finished = &c
	return nil
}

func (s *fakeStore) GetIdleThread(ctx context.Context, _ string) (domain.Thread, error) {
	<-ctx.Done()
	return domain.Thread{}, ctx.Err()
}

func (s *fakeStore) PopNextQueuedTurn(ctx context.Context, threadID string) (domain.QueuedTurn, bool, error) {
	return s.PopQueuedTurn(ctx, threadID, "")
}

func (s *fakeStore) PopQueuedTurn(_ context.Context, threadID, queueID string) (domain.QueuedTurn, bool, error) {
	if s.queued == nil || s.queued.ThreadID != threadID || (queueID != "" && s.queued.QueueID != queueID) {
		return domain.QueuedTurn{}, false, nil
	}
	item := *s.queued
	s.queued = nil
	return item, true, nil
}

func (s *fakeStore) EnqueueTurn(ctx context.Context, item domain.QueuedTurn) (domain.QueuedTurn, error) {
	s.requeueCtx = ctx.Err()
	if err := ctx.Err(); err != nil {
		return domain.QueuedTurn{}, err
	}
	s.requeued = true
	s.queued = &item
	return item, nil
}

type fakeVcsAdapter struct {
	domain.VcsAdapter
	config *domain.ProjectConfig
	snap   domain.Snapshot
}

func (*fakeVcsAdapter) AuthorizeDirectory(_ context.Context, path string) (string, error) {
	return path, nil
}

func (a *fakeVcsAdapter) ReadProjectConfig(string) (*domain.ProjectConfig, error) {
	return a.config, nil
}

func (*fakeVcsAdapter) InspectProject(context.Context, string, []string) (domain.ProjectVcs, error) {
	return domain.ProjectVcs{Kind: domain.VcsKindGit}, nil
}

func (a *fakeVcsAdapter) ComputeRevision(context.Context, domain.WorktreeRef) (domain.Snapshot, error) {
	return a.snap, nil
}

type fakeSupervisor struct{}

func (fakeSupervisor) Start(context.Context, domain.ProcSpec) (domain.ProcStreams, error) {
	return domain.ProcStreams{
		Stdin:  nopWriteCloser{Writer: io.Discard},
		Stdout: io.NopCloser(strings.NewReader("")),
	}, nil
}
func (fakeSupervisor) Cancel(context.Context) error { return nil }
func (fakeSupervisor) ForceKill() error             { return nil }
func (fakeSupervisor) WaitQuiescent(context.Context) (domain.ProcExit, error) {
	return domain.ProcExit{}, nil
}
func (fakeSupervisor) Close() error { return nil }

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func TestApproveCommandPartsAllowsMultiArgCheck(t *testing.T) {
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	parts := []string{"pnpm", "test"}
	st := &fakeStore{
		project: domain.Project{ProjectID: "p1", WorkspaceRoot: "/repo", State: domain.ProjectStateActive},
		thread:  domain.Thread{ThreadID: "t1", ProjectID: "p1", EnvMode: domain.EnvModeWorktree, WorkspacePath: "/repo/wt"},
		active:  domain.Revision{RevisionID: "rev1", ThreadID: "t1", ContentDigest: digest},
	}
	adapter := &fakeVcsAdapter{
		config: &domain.ProjectConfig{Checks: []domain.ProjectCheckConfig{{
			Name: "test", Command: parts, CommandHash: domain.CommandHash("pnpm\x00test"),
		}}},
		snap: domain.Snapshot{Format: "AHG1", ContentDigest: digest, DiffSummaryJSON: "{}"},
	}
	svc, err := NewService(ServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Harnesses:   harness.NewRegistry(nil),
		Supervisors: func() domain.ProcessSupervisor { return fakeSupervisor{} },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	ctx := t.Context()
	input := domain.StartCheckInput{ThreadID: "t1", RevisionID: "rev1", ExpectedRevisionDigest: digest, CheckName: "test"}
	if _, err := svc.StartCheck(ctx, input); !domain.HasCode(err, domain.ErrCodeCommandApprovalRequired) {
		t.Fatalf("unapproved check err = %v, want COMMAND_APPROVAL_REQUIRED", err)
	}
	if _, err := svc.ApproveProjectCommand(ctx, domain.ApproveCommandInput{ProjectID: "p1", CommandParts: parts}); err != nil {
		t.Fatal(err)
	}
	if !st.approvals["p1"][domain.CommandHash("pnpm\x00test")] {
		t.Fatalf("approval not stored under NUL-joined command hash: %+v", st.approvals)
	}
	if _, err := svc.StartCheck(ctx, input); err != nil {
		t.Fatalf("approved multi-arg check rejected: %v", err)
	}
}

func TestApproveCommandFallbackFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   domain.ApproveCommandInput
		text string
	}{
		{"command", domain.ApproveCommandInput{Command: "go test ./..."}, "go test ./..."},
		{"legacy command_text", domain.ApproveCommandInput{CommandText: "pnpm test"}, "pnpm test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeStore{project: domain.Project{ProjectID: "p1", WorkspaceRoot: "/repo", State: domain.ProjectStateActive}}
			svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
			if err != nil {
				t.Fatal(err)
			}
			tc.in.ProjectID = "p1"
			if _, err := svc.ApproveProjectCommand(t.Context(), tc.in); err != nil {
				t.Fatal(err)
			}
			if !st.approvals["p1"][domain.CommandHash(tc.text)] {
				t.Fatalf("approval hash for %q missing: %+v", tc.text, st.approvals)
			}
		})
	}
	st := &fakeStore{project: domain.Project{ProjectID: "p1", WorkspaceRoot: "/repo", State: domain.ProjectStateActive}}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveProjectCommand(t.Context(), domain.ApproveCommandInput{ProjectID: "p1"}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("empty command err = %v, want INVALID_REQUEST", err)
	}
	if _, err := svc.ApproveProjectCommand(t.Context(), domain.ApproveCommandInput{ProjectID: "p1", CommandParts: []string{"", "test"}}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("empty command_parts[0] err = %v, want INVALID_REQUEST", err)
	}
}

func TestUpdateProjectPreservesIgnoreRepositoriesWhenOmitted(t *testing.T) {
	st := &fakeStore{project: domain.Project{
		ProjectID:     "p1",
		Name:          "before",
		WorkspaceRoot: "/repo",
		State:         domain.ProjectStateActive,
		Settings:      domain.ProjectSettings{IgnoreRepositories: []string{"vendor", "dist"}},
	}}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	name := "after"
	got, err := svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
		ProjectID: "p1",
		Name:      &name,
		Settings:  &domain.ProjectSettingsPatch{DefaultEnvMode: new(domain.EnvModeWorktree)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Settings.IgnoreRepositories, []string{"vendor", "dist"}) {
		t.Fatalf("returned ignore_repositories = %v, want preserved", got.Settings.IgnoreRepositories)
	}
	if st.updated == nil || !slices.Equal(st.updated.Settings.IgnoreRepositories, []string{"vendor", "dist"}) {
		t.Fatalf("stored ignore_repositories = %+v, want preserved", st.updated)
	}
	if got.Settings.DefaultEnvMode != domain.EnvModeWorktree {
		t.Fatalf("default_env_mode = %q, want worktree", got.Settings.DefaultEnvMode)
	}

	got, err = svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
		ProjectID: "p1",
		Settings:  &domain.ProjectSettingsPatch{IgnoreRepositories: &[]string{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Settings.IgnoreRepositories) != 0 {
		t.Fatalf("explicit empty ignore_repositories = %v, want cleared", got.Settings.IgnoreRepositories)
	}
}

func TestDispatchNextQueuedRequeuesWithFreshContext(t *testing.T) {
	st := &fakeStore{queued: &domain.QueuedTurn{QueueID: "q1", ThreadID: "t1", HarnessID: "slow", Instruction: "again"}}
	svc, err := NewService(ServiceOptions{
		Store:     st,
		Adapter:   &fakeVcsAdapter{},
		Harnesses: harness.NewRegistry([]domain.HarnessProfile{{ID: "slow", Protocol: "test"}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.dispatchNextQueuedWithin("t1", 25*time.Millisecond)
	if !st.requeued {
		t.Fatalf("failed dispatch did not re-enqueue turn (ctx err = %v)", st.requeueCtx)
	}
	if st.requeueCtx != nil {
		t.Fatalf("requeue used canceled context: %v", st.requeueCtx)
	}
	if st.queued == nil || st.queued.QueueID != "q1" {
		t.Fatalf("restored queue item = %+v", st.queued)
	}
}

type probeDriver struct {
	mu     sync.Mutex
	result domain.ProbeResult
}

func (d *probeDriver) Protocol() string { return "probe" }

func (d *probeDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.result, nil
}

func (d *probeDriver) set(res domain.ProbeResult) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.result = res
}

func (*probeDriver) RunTurn(context.Context, domain.HarnessProfile, domain.TurnRequest, domain.TurnSink) (domain.TurnResult, error) {
	return domain.TurnResult{}, nil
}

func (*probeDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func TestProbeHarnessPersistsUnavailableResults(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "harness-probe-cache.json")
	driver := &probeDriver{}
	profiles := []domain.HarnessProfile{{ID: "probe-harness", Protocol: "probe", Executable: "agenthub-probe-missing-executable"}}
	svc, err := NewService(ServiceOptions{
		Store:          &fakeStore{},
		Adapter:        &fakeVcsAdapter{},
		Harnesses:      harness.NewRegistry(profiles, driver),
		ProbeCachePath: cachePath,
	})
	if err != nil {
		t.Fatal(err)
	}
	driver.set(domain.ProbeResult{HarnessID: "probe-harness", Protocol: "probe", Available: true, Version: "1.0"})
	if _, err := svc.ProbeHarness(t.Context(), "probe-harness"); err != nil {
		t.Fatal(err)
	}
	if cache := harness.LoadProbeCache(cachePath); !cache["probe-harness"].Available {
		t.Fatalf("available probe not persisted: %+v", cache)
	}

	driver.set(domain.ProbeResult{HarnessID: "probe-harness", Protocol: "probe", AuthRequired: true, Reason: "login required"})
	if _, err := svc.ProbeHarness(t.Context(), "probe-harness"); err != nil {
		t.Fatal(err)
	}
	entry, ok := harness.LoadProbeCache(cachePath)["probe-harness"]
	if !ok || entry.Available || !entry.AuthRequired || entry.Reason != "login required" {
		t.Fatalf("unavailable probe result not persisted: %+v", entry)
	}

	driver.set(domain.ProbeResult{HarnessID: "probe-harness", Protocol: "probe", Available: true, Version: "canceled"})
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := svc.ProbeHarness(canceled, "probe-harness"); err != nil {
		t.Fatal(err)
	}
	if entry := harness.LoadProbeCache(cachePath)["probe-harness"]; entry.Available || entry.Version == "canceled" {
		t.Fatalf("canceled probe overwrote persisted cache: %+v", entry)
	}
}
