package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

type sessionStore struct {
	domain.Store

	mu             sync.Mutex
	env            domain.EnvironmentMeta
	envErr         error
	seq            int64
	project        domain.Project
	projectErr     error
	thread         domain.Thread
	detail         domain.ThreadDetail
	detailErr      error
	runs           map[string]domain.Run
	outputs        map[string]domain.RunOutputPage
	updatedEnv     *domain.EnvironmentSettings
	updatedProject *domain.Project
	transitioned   chan domain.RunOutputPage
}

func newSessionStore() *sessionStore {
	return &sessionStore{
		runs:         map[string]domain.Run{},
		outputs:      map[string]domain.RunOutputPage{},
		transitioned: make(chan domain.RunOutputPage, 4),
	}
}

func (s *sessionStore) GetEnvironment(context.Context) (domain.EnvironmentMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.envErr != nil {
		return domain.EnvironmentMeta{}, s.envErr
	}
	return s.env, nil
}

func (s *sessionStore) LatestEventSeq(context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seq, nil
}

func (s *sessionStore) UpdateEnvironmentSettings(_ context.Context, settings domain.EnvironmentSettings, now int64) (domain.EnvironmentMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.env.Settings = settings
	s.env.UpdatedAt = now
	copied := settings
	s.updatedEnv = &copied
	return s.env, nil
}

func (s *sessionStore) GetProject(_ context.Context, id string) (domain.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.projectErr != nil {
		return domain.Project{}, s.projectErr
	}
	if s.project.ProjectID == "" || s.project.ProjectID != id {
		return domain.Project{}, domain.NewError(domain.ErrCodeNotFound, "project not found")
	}
	return s.project, nil
}

func (s *sessionStore) UpdateProject(_ context.Context, p domain.Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.project = p
	copied := p
	s.updatedProject = &copied
	return nil
}

func (s *sessionStore) GetIdleThread(_ context.Context, id string) (domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.thread.ThreadID == id {
		return s.thread, nil
	}
	if s.detail.Thread.ThreadID == id {
		return s.detail.Thread, nil
	}
	return domain.Thread{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
}

func (s *sessionStore) ReadThreadDetail(_ context.Context, id string) (domain.ThreadDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.detailErr != nil {
		return domain.ThreadDetail{}, s.detailErr
	}
	if s.detail.Thread.ThreadID != id {
		return domain.ThreadDetail{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	return s.detail, nil
}

func (s *sessionStore) CreateRun(_ context.Context, run domain.Run) (domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run.Attempt == 0 {
		run.Attempt = 1
	}
	s.runs[run.RunID] = run
	return run, nil
}

func (s *sessionStore) TransitionRunWithOutput(_ context.Context, runID string, _ domain.RunState, next domain.Run, page domain.RunOutputPage, _ *domain.Revision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[runID]
	run.State = next.State
	run.ResourceState = next.ResourceState
	run.FinishedAt = next.FinishedAt
	run.ErrorCode = next.ErrorCode
	run.ErrorMessage = next.ErrorMessage
	s.runs[runID] = run
	s.outputs[runID] = page
	s.transitioned <- page
	return nil
}

func (s *sessionStore) GetRun(_ context.Context, id string) (domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[id]
	if !ok {
		return domain.Run{}, domain.NewError(domain.ErrCodeNotFound, "run not found")
	}
	return run, nil
}

func (s *sessionStore) PopNextQueuedTurn(context.Context, string) (domain.QueuedTurn, bool, error) {
	return domain.QueuedTurn{}, false, nil
}

func (s *sessionStore) PopQueuedTurn(context.Context, string, string) (domain.QueuedTurn, bool, error) {
	return domain.QueuedTurn{}, false, nil
}

func (s *sessionStore) GetRunOutput(_ context.Context, runID string) (domain.RunOutputPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	page, ok := s.outputs[runID]
	if !ok {
		return domain.RunOutputPage{}, domain.NewError(domain.ErrCodeNotFound, "output not found")
	}
	return page, nil
}

func (*sessionStore) ListRunItems(context.Context, string) ([]domain.RunItem, error) {
	return nil, nil
}

func writeTestSkill(t *testing.T, root, name, description, body string) string {
	t.Helper()
	path := filepath.Join(root, name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\ndescription: " + description + "\n---\n" + body
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListSkillsAppliesEnvironmentAndProjectDisabled(t *testing.T) {
	projectRoot := t.TempDir()
	dataDir := t.TempDir()
	home := t.TempDir()
	writeTestSkill(t, filepath.Join(projectRoot, ".agents", "skills"), "alpha", "project alpha", "project alpha body")
	writeTestSkill(t, filepath.Join(dataDir, "skills"), "alpha", "data alpha", "data alpha body")
	writeTestSkill(t, filepath.Join(dataDir, "skills"), "beta", "data beta", "data beta body")
	writeTestSkill(t, filepath.Join(home, ".agents", "skills"), "gamma", "user gamma", "user gamma body")

	st := newSessionStore()
	st.env = domain.EnvironmentMeta{EnvironmentID: "env", Settings: domain.DefaultEnvironmentSettings()}
	st.env.Settings.DisabledSkills = []string{"BETA"}
	st.project = domain.Project{
		ProjectID: "p1", WorkspaceRoot: projectRoot, State: domain.ProjectStateActive,
		Settings: domain.ProjectSettings{DisabledSkills: []string{"alpha", "gamma"}},
	}
	svc, err := NewService(ServiceOptions{
		Store: st, Adapter: &fakeVcsAdapter{},
		DataDir: dataDir, UserHome: home,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListSkills(t.Context(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("skills = %+v", list)
	}
	byName := map[string]domain.SkillSummary{}
	for _, s := range list {
		byName[s.Name] = s
	}
	if byName["alpha"].Source != "data" || !byName["alpha"].Disabled || byName["alpha"].Description != "data alpha" || byName["alpha"].DisabledBy != "project" {
		t.Fatalf("data precedence/disabled scope wrong: %+v", byName["alpha"])
	}
	if byName["beta"].Source != "data" || !byName["beta"].Disabled || byName["beta"].DisabledBy != "environment" {
		t.Fatalf("environment disabled not applied: %+v", byName["beta"])
	}
	if byName["gamma"].Source != "user" || !byName["gamma"].Disabled || byName["gamma"].DisabledBy != "project" {
		t.Fatalf("project disabled not applied: %+v", byName["gamma"])
	}
	// Without a project scope only environment disabled flags apply.
	list, err = svc.ListSkills(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Name == "beta" && (!s.Disabled || s.DisabledBy != "environment") {
			t.Fatalf("env disabled lost without project: %+v", s)
		}
		if s.Name == "gamma" && s.Disabled {
			t.Fatalf("project disabled leaked without project: %+v", s)
		}
		if s.Name == "alpha" && (s.Source != "data" || s.Disabled || s.DisabledBy != "") {
			t.Fatalf("project disabled leaked onto data skill without project: %+v", s)
		}
	}
	_, err = svc.ListSkills(t.Context(), "missing")
	if !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("unknown project err = %v, want NOT_FOUND", err)
	}
}

func TestEnvironmentAndProjectSettingsValidateMCP(t *testing.T) {
	st := newSessionStore()
	st.env = domain.EnvironmentMeta{EnvironmentID: "env", Settings: domain.DefaultEnvironmentSettings()}
	st.project = domain.Project{ProjectID: "p1", WorkspaceRoot: "/repo", State: domain.ProjectStateActive}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	bad := []domain.MCPServerConfig{{
		Name: "secret", Transport: "http", URL: "https://example.com",
		Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: "Bearer sk-live-plaintext"}},
	}}
	if _, err := svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{MCPServers: &bad}); !domain.HasCode(err, domain.ErrCodeMCPConfigSecretLiteral) {
		t.Fatalf("plaintext MCP secret err = %v, want mcp_config_secret_literal", err)
	}
	if st.updatedEnv != nil {
		t.Fatal("invalid environment settings were persisted")
	}
	good := []domain.MCPServerConfig{{
		Name: "github", Transport: "stdio", Command: "npx",
		Env: []domain.EnvRef{{Name: "GITHUB_TOKEN", From: "env"}},
	}}
	meta, err := svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{
		MCPServers: &good, DisabledSkills: &[]string{" Alpha ", "alpha", ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Settings.MCPServers) != 1 || meta.Settings.MCPServers[0].Name != "github" {
		t.Fatalf("MCP settings not saved: %+v", meta.Settings)
	}
	if strings.Join(meta.Settings.DisabledSkills, ",") != "alpha" {
		t.Fatalf("disabled skills not normalized: %v", meta.Settings.DisabledSkills)
	}
	// Omitting the new fields preserves them instead of clearing them.
	meta, err = svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{DefaultEnvMode: new(domain.EnvModeLocal)})
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Settings.MCPServers) != 1 || strings.Join(meta.Settings.DisabledSkills, ",") != "alpha" {
		t.Fatalf("omitted MCP/skill settings were wiped: %+v", meta.Settings)
	}
	// Explicit empty lists clear them.
	meta, err = svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{
		MCPServers: &[]domain.MCPServerConfig{}, DisabledSkills: &[]string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Settings.MCPServers) != 0 || len(meta.Settings.DisabledSkills) != 0 {
		t.Fatalf("explicit clear failed: %+v", meta.Settings)
	}

	// Project settings reject plaintext credentials and preserve omitted fields.
	projectBad := domain.UpdateProjectInput{ProjectID: "p1", Settings: &domain.ProjectSettingsPatch{MCPServers: &bad}}
	if _, err := svc.UpdateProject(t.Context(), projectBad); !domain.HasCode(err, domain.ErrCodeMCPConfigSecretLiteral) {
		t.Fatalf("project plaintext MCP err = %v", err)
	}
	st.project.Settings.MCPServers = good
	st.project.Settings.DisabledSkills = []string{"alpha"}
	if _, err := svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
		ProjectID: "p1", Settings: &domain.ProjectSettingsPatch{DefaultEnvMode: new(domain.EnvModeWorktree)},
	}); err != nil {
		t.Fatal(err)
	}
	if st.updatedProject == nil || len(st.updatedProject.Settings.MCPServers) != 1 || len(st.updatedProject.Settings.DisabledSkills) != 1 {
		t.Fatalf("project omitted MCP/skill settings were wiped: %+v", st.updatedProject)
	}
}

func TestEnvironmentSettingsPATCHPreservesOmittedFields(t *testing.T) {
	st := newSessionStore()
	st.env = domain.EnvironmentMeta{
		EnvironmentID: "env", Epoch: 3,
		Settings: domain.EnvironmentSettings{
			DefaultEnvMode:     domain.EnvModeWorktree,
			WorktreeRoot:       "/wt/root",
			BranchPrefix:       "team/",
			DefaultRuntimeMode: domain.RuntimeModeFullAccess,
			EnabledHarnesses:   []string{"codex", "claude"},
			CustomHarnesses:    []domain.HarnessProfile{{ID: "custom-review", DisplayName: "Custom Review", Protocol: "acp", Executable: "custom-agent"}},
			MCPServers:         []domain.MCPServerConfig{{Name: "github", Transport: "stdio", Command: "npx", Env: []domain.EnvRef{{Name: "GITHUB_TOKEN", From: "env"}}}},
			DisabledSkills:     []string{"beta"},
		},
	}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{DisabledSkills: &[]string{"alpha"}})
	if err != nil {
		t.Fatal(err)
	}
	got := meta.Settings
	if got.DefaultEnvMode != domain.EnvModeWorktree || got.WorktreeRoot != "/wt/root" || got.BranchPrefix != "team/" ||
		got.DefaultRuntimeMode != domain.RuntimeModeFullAccess || strings.Join(got.EnabledHarnesses, ",") != "codex,claude" ||
		len(got.CustomHarnesses) != 1 || got.CustomHarnesses[0].ID != "custom-review" ||
		len(got.MCPServers) != 1 || got.MCPServers[0].Name != "github" ||
		strings.Join(got.DisabledSkills, ",") != "alpha" {
		t.Fatalf("single-field environment PATCH wiped other fields: %+v", got)
	}
	if st.updatedEnv == nil || st.updatedEnv.WorktreeRoot != "/wt/root" || st.updatedEnv.BranchPrefix != "team/" ||
		st.updatedEnv.DefaultRuntimeMode != domain.RuntimeModeFullAccess || strings.Join(st.updatedEnv.EnabledHarnesses, ",") != "codex,claude" ||
		len(st.updatedEnv.CustomHarnesses) != 1 || len(st.updatedEnv.MCPServers) != 1 {
		t.Fatalf("stored environment settings lost fields: %+v", st.updatedEnv)
	}
	meta, err = svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{WorktreeRoot: new("/wt/other")})
	if err != nil {
		t.Fatal(err)
	}
	got = meta.Settings
	if got.WorktreeRoot != "/wt/other" || got.DefaultEnvMode != domain.EnvModeWorktree || got.BranchPrefix != "team/" ||
		got.DefaultRuntimeMode != domain.RuntimeModeFullAccess || strings.Join(got.DisabledSkills, ",") != "alpha" ||
		len(got.CustomHarnesses) != 1 || len(got.MCPServers) != 1 {
		t.Fatalf("worktree_root PATCH wiped other fields: %+v", got)
	}
	boom := errors.New("settings storage unavailable")
	st.envErr = boom
	if _, err := svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{DisabledSkills: &[]string{}}); !errors.Is(err, boom) {
		t.Fatalf("settings read error was swallowed: %v", err)
	}
	st.envErr = nil
}

func TestProjectSettingsPATCHPreservesOmittedFields(t *testing.T) {
	approval := map[string]string{"repo-skill": strings.Repeat("a", 64)}
	st := newSessionStore()
	st.project = domain.Project{
		ProjectID: "p1", Name: "proj", WorkspaceRoot: "/repo", State: domain.ProjectStateActive,
		Settings: domain.ProjectSettings{
			DefaultEnvMode:     domain.EnvModeWorktree,
			WorktreeRoot:       "/proj-wt",
			BranchPrefix:       "proj/",
			DefaultRuntimeMode: domain.RuntimeModeSupervised,
			DefaultBranch:      "develop",
			IgnoreRepositories: []string{"vendor", "dist"},
			MCPServers:         []domain.MCPServerConfig{{Name: "github", Transport: "stdio", Command: "npx", Env: []domain.EnvRef{{Name: "GITHUB_TOKEN", From: "env"}}}},
			DisabledSkills:     []string{"alpha"},
			ApprovedSkills:     approval,
		},
	}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	check := func(got domain.ProjectSettings, wantEnv domain.EnvMode) {
		t.Helper()
		if got.DefaultEnvMode != wantEnv || got.WorktreeRoot != "/proj-wt" || got.BranchPrefix != "proj/" ||
			got.DefaultRuntimeMode != domain.RuntimeModeSupervised || got.DefaultBranch != "develop" ||
			strings.Join(got.IgnoreRepositories, ",") != "vendor,dist" ||
			len(got.MCPServers) != 1 || got.MCPServers[0].Name != "github" ||
			got.ApprovedSkills["repo-skill"] != strings.Repeat("a", 64) {
			t.Fatalf("project PATCH wiped unrelated fields: %+v", got)
		}
	}
	got, err := svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
		ProjectID: "p1", Settings: &domain.ProjectSettingsPatch{DisabledSkills: &[]string{"beta"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	check(got.Settings, domain.EnvModeWorktree)
	if strings.Join(got.Settings.DisabledSkills, ",") != "beta" {
		t.Fatalf("disabled_skills patch not applied: %+v", got.Settings.DisabledSkills)
	}
	got, err = svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
		ProjectID: "p1", Settings: &domain.ProjectSettingsPatch{DefaultEnvMode: new(domain.EnvModeLocal)},
	})
	if err != nil {
		t.Fatal(err)
	}
	check(got.Settings, domain.EnvModeLocal)
	if strings.Join(got.Settings.DisabledSkills, ",") != "beta" {
		t.Fatalf("disabled_skills lost after env mode PATCH: %+v", got.Settings.DisabledSkills)
	}
	nextApproval := map[string]string{"other-skill": strings.Repeat("b", 64)}
	got, err = svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
		ProjectID: "p1", Settings: &domain.ProjectSettingsPatch{ApprovedSkills: &nextApproval},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings.DefaultEnvMode != domain.EnvModeLocal || got.Settings.WorktreeRoot != "/proj-wt" ||
		got.Settings.BranchPrefix != "proj/" || got.Settings.DefaultRuntimeMode != domain.RuntimeModeSupervised ||
		got.Settings.DefaultBranch != "develop" || strings.Join(got.Settings.IgnoreRepositories, ",") != "vendor,dist" ||
		len(got.Settings.MCPServers) != 1 || strings.Join(got.Settings.DisabledSkills, ",") != "beta" {
		t.Fatalf("approved_skills PATCH wiped other fields: %+v", got.Settings)
	}
	if len(got.Settings.ApprovedSkills) != 1 || got.Settings.ApprovedSkills["other-skill"] != strings.Repeat("b", 64) {
		t.Fatalf("approved_skills patch not applied: %+v", got.Settings.ApprovedSkills)
	}
}

func TestListSkillsProjectApprovalAndDisabledScope(t *testing.T) {
	projectRoot := t.TempDir()
	dataDir := t.TempDir()
	home := t.TempDir()
	path := writeTestSkill(t, filepath.Join(projectRoot, ".agents", "skills"), "repo-skill", "repo", "body")
	writeTestSkill(t, filepath.Join(dataDir, "skills"), "data-skill", "data", "body")
	st := newSessionStore()
	st.env = domain.EnvironmentMeta{EnvironmentID: "env", Settings: domain.DefaultEnvironmentSettings()}
	st.env.Settings.DisabledSkills = []string{"data-skill"}
	st.project = domain.Project{ProjectID: "p1", WorkspaceRoot: projectRoot, State: domain.ProjectStateActive}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}, DataDir: dataDir, UserHome: home})
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListSkills(t.Context(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]domain.SkillSummary{}
	for _, s := range list {
		byName[s.Name] = s
	}
	repo := byName["repo-skill"]
	if repo.ApprovalRequired != true || repo.Approved || repo.ContentHash == "" || repo.DisabledBy != "" {
		t.Fatalf("unapproved project skill summary = %+v", repo)
	}
	if data := byName["data-skill"]; !data.Approved || data.ApprovalRequired || !data.Disabled || data.DisabledBy != "environment" {
		t.Fatalf("data skill summary = %+v", data)
	}
	st.project.Settings.ApprovedSkills = map[string]string{"repo-skill": skillContentHash(t, path)}
	st.project.Settings.DisabledSkills = []string{"repo-skill"}
	list, err = svc.ListSkills(t.Context(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Name == "repo-skill" && (!s.Approved || !s.ApprovalRequired || !s.Disabled || s.DisabledBy != "project") {
			t.Fatalf("approved+disabled project summary = %+v", s)
		}
	}
}

// buildSessionSpec must surface settings read failures instead of silently
// running without project/env constraints.
func TestBuildSessionSpecPropagatesSettingsReadErrors(t *testing.T) {
	st := newSessionStore()
	st.env = domain.EnvironmentMeta{EnvironmentID: "env", Settings: domain.DefaultEnvironmentSettings()}
	st.project = domain.Project{ProjectID: "p1", WorkspaceRoot: t.TempDir(), State: domain.ProjectStateActive}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	thread := domain.Thread{ThreadID: "t1", ProjectID: "p1", WorkspacePath: st.project.WorkspaceRoot}
	profile := domain.HarnessProfile{ID: "p"}
	if _, err := svc.buildSessionSpec(t.Context(), thread, profile, domain.RuntimeModeAutoEdit, "hi", nil); err != nil {
		t.Fatalf("healthy session spec: %v", err)
	}
	thread.ProjectID = "missing"
	if _, err := svc.buildSessionSpec(t.Context(), thread, profile, domain.RuntimeModeAutoEdit, "hi", nil); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("missing project err = %v, want NOT_FOUND", err)
	}
}

func skillContentHash(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type captureDriver struct {
	mu          sync.Mutex
	req         domain.TurnRequest
	started     chan struct{}
	startedOnce sync.Once
}

func (d *captureDriver) Protocol() string { return "capture" }
func (*captureDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (d *captureDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	d.mu.Lock()
	d.req = req
	d.mu.Unlock()
	d.startedOnce.Do(func() { close(d.started) })
	if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "resolved token=" + os.Getenv("CAPTURE_MCP_TOKEN") + " end\n"}); err != nil {
		return domain.TurnResult{Quiescent: true}, err
	}
	return domain.TurnResult{SessionID: "sess-capture", Quiescent: true}, nil
}
func (*captureDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func TestStartRunMaterializesSessionSpecAndRedactsSecrets(t *testing.T) {
	projectRoot := t.TempDir()
	dataDir := t.TempDir()
	home := t.TempDir()
	alphaPath := writeTestSkill(t, filepath.Join(projectRoot, ".agents", "skills"), "alpha", "alpha description", "# Alpha\nUse the workflow body from skill.")
	if err := os.MkdirAll(filepath.Join(dataDir, "skills", "beta"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestSkill(t, filepath.Join(dataDir, "skills"), "beta", "disabled beta", "disabled body")
	t.Setenv("CAPTURE_MCP_TOKEN", "secret-token-value")

	st := newSessionStore()
	st.env = domain.EnvironmentMeta{EnvironmentID: "env", Settings: domain.DefaultEnvironmentSettings()}
	st.env.Settings.DisabledSkills = []string{"beta"}
	st.env.Settings.MCPServers = []domain.MCPServerConfig{
		{Name: "local", Transport: "stdio", Command: "node", Args: []string{"mcp.js"}, Env: []domain.EnvRef{{Name: "CAPTURE_MCP_TOKEN", From: "env"}}},
		{Name: "remote", Transport: "http", URL: "https://mcp.example.com", Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: "Bearer ${CAPTURE_MCP_TOKEN}"}}},
		{Name: "missing", Transport: "stdio", Command: "srv", Env: []domain.EnvRef{{Name: "UNSET_CAPTURE_VAR", From: "env"}}},
	}
	st.project = domain.Project{
		ProjectID: "p1", WorkspaceRoot: projectRoot, State: domain.ProjectStateActive,
		Settings: domain.ProjectSettings{
			ApprovedSkills: map[string]string{"alpha": skillContentHash(t, alphaPath)},
		},
	}
	st.thread = domain.Thread{
		ThreadID: "t1", ProjectID: "p1", Title: "Capture", EnvMode: domain.EnvModeLocal,
		RuntimeMode: domain.RuntimeModeAutoEdit, WorkspacePath: projectRoot, State: domain.ThreadStateActive,
	}
	profile := domain.HarnessProfile{
		ID: "capture", Protocol: "capture", Executable: "unused",
		Capabilities: domain.HarnessCapabilities{Streaming: true, MCPStdio: true, MCPHTTP: false},
	}
	driver := &captureDriver{started: make(chan struct{})}
	svc, err := NewService(ServiceOptions{
		Store: st, Adapter: &fakeVcsAdapter{},
		Harnesses: harness.NewRegistry([]domain.HarnessProfile{profile}, driver),
		DataDir:   dataDir, UserHome: home,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)

	run, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: "t1", HarnessID: "capture", Instruction: "please use $alpha and $beta",
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-driver.started:
	case <-time.After(5 * time.Second):
		t.Fatal("driver did not start")
	}
	var page domain.RunOutputPage
	select {
	case page = <-st.transitioned:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not finish")
	}
	driver.mu.Lock()
	req := driver.req
	driver.mu.Unlock()
	if req.Session == nil {
		t.Fatal("TurnRequest.Session was not materialized")
	}
	if req.Session.ModeCeiling != domain.RuntimeModeAutoEdit {
		t.Fatalf("mode ceiling = %q", req.Session.ModeCeiling)
	}
	if len(req.Session.MCPServers) != 1 || req.Session.MCPServers[0].Name != "local" ||
		req.Session.MCPServers[0].Env["CAPTURE_MCP_TOKEN"] != "secret-token-value" {
		t.Fatalf("materialized MCP servers = %+v", req.Session.MCPServers)
	}
	if !strings.Contains(req.Session.SkillPromptPrefix, "BEGIN SKILL: alpha") || strings.Contains(req.Session.SkillPromptPrefix, "disabled body") {
		t.Fatalf("skill prompt prefix = %q", req.Session.SkillPromptPrefix)
	}
	// Serialized request/session must never expose materialized secrets.
	encoded, _ := json.Marshal(req.Session)
	if strings.Contains(string(encoded), "secret-token-value") || strings.Contains(string(encoded), "local") {
		t.Fatalf("SessionSpec serialized runtime secrets: %s", encoded)
	}
	// Output stream and persisted page redact the resolved MCP secret.
	if strings.Contains(page.Content, "secret-token-value") || !strings.Contains(page.Content, "[REDACTED]") {
		t.Fatalf("run output not redacted: %q", page.Content)
	}
	encodedPage, _ := json.Marshal(page)
	if strings.Contains(string(encodedPage), "secret-token-value") {
		t.Fatalf("run page leaked secret: %s", encodedPage)
	}
	var notices []string
	for _, item := range page.Items {
		if item.Kind == domain.RunItemKindNotice {
			notices = append(notices, item.Text)
		}
	}
	joined := strings.Join(notices, "\n")
	if !strings.Contains(joined, "UNSET_CAPTURE_VAR") || !strings.Contains(joined, "missing") || !strings.Contains(joined, "mcp_server_skipped_missing_env") {
		t.Fatalf("missing-env notice not recorded: %q", joined)
	}
	if strings.Contains(joined, "secret-token-value") {
		t.Fatalf("notice leaked secret value: %q", joined)
	}
	// The HTTP server was filtered out by profile capability with a notice.
	if !strings.Contains(joined, "remote") || !strings.Contains(joined, "HTTP") {
		t.Fatalf("unsupported HTTP transport notice missing: %q", joined)
	}
	if run.RunID == "" {
		t.Fatal("missing run id")
	}
	// Terminal run finished and stored state completed.
	done, _ := st.GetRun(t.Context(), run.RunID)
	if done.State != domain.RunStateCompleted {
		t.Fatalf("run state = %q, want completed", done.State)
	}
}

type recordingBus struct {
	mu     sync.Mutex
	events []domain.LiveEvent
}

func (b *recordingBus) Publish(ev domain.LiveEvent) {
	b.mu.Lock()
	b.events = append(b.events, ev)
	b.mu.Unlock()
}

func (b *recordingBus) Subscribe(context.Context) (<-chan domain.LiveEvent, error) {
	ch := make(chan domain.LiveEvent)
	close(ch)
	return ch, nil
}

func (b *recordingBus) snapshot() []domain.LiveEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]domain.LiveEvent(nil), b.events...)
}

type splitSecretDriver struct{}

func (*splitSecretDriver) Protocol() string { return "split-capture" }
func (*splitSecretDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (*splitSecretDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	secret := ""
	for _, server := range req.Session.MCPServers {
		if v := server.Env["CAPTURE_MCP_TOKEN"]; v != "" {
			secret = v
		}
	}
	if secret == "" {
		return domain.TurnResult{Quiescent: true}, errors.New("missing materialized secret")
	}
	mid := len(secret) / 2
	for _, ev := range []domain.TurnEvent{
		{Kind: "text_delta", Delta: "message token=" + secret[:mid]},
		{Kind: "text_delta", Delta: secret[mid:] + " end\n"},
		{Kind: "thinking", Delta: "reasoning token=" + secret[:mid]},
		{Kind: "thinking", Delta: secret[mid:] + " done\n"},
	} {
		if err := sink.Emit(ctx, ev); err != nil {
			return domain.TurnResult{Quiescent: true}, err
		}
	}
	return domain.TurnResult{SessionID: "sess-split", Quiescent: true}, nil
}
func (*splitSecretDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func TestSplitSecretRedactedAcrossStreamsPersistenceAndExports(t *testing.T) {
	const secret = "split-secret-token-value-123456"
	mid := len(secret) / 2
	halves := []string{secret[:mid], secret[mid:]}
	t.Setenv("CAPTURE_MCP_TOKEN", secret)
	projectRoot := t.TempDir()
	dataDir := t.TempDir()
	home := t.TempDir()

	st := newSessionStore()
	st.env = domain.EnvironmentMeta{EnvironmentID: "env", Settings: domain.DefaultEnvironmentSettings()}
	st.env.Settings.MCPServers = []domain.MCPServerConfig{{
		Name: "local", Transport: "stdio", Command: "node", Args: []string{"mcp.js"},
		Env: []domain.EnvRef{{Name: "CAPTURE_MCP_TOKEN", From: "env"}},
	}}
	st.project = domain.Project{ProjectID: "p1", WorkspaceRoot: projectRoot, State: domain.ProjectStateActive}
	thread := domain.Thread{
		ThreadID: "t1", ProjectID: "p1", Title: "Split secret", EnvMode: domain.EnvModeLocal,
		RuntimeMode: domain.RuntimeModeAutoEdit, WorkspacePath: projectRoot, State: domain.ThreadStateActive,
	}
	st.thread = thread
	profile := domain.HarnessProfile{
		ID: "split-capture", Protocol: "split-capture", Executable: "unused",
		Capabilities: domain.HarnessCapabilities{Streaming: true, MCPStdio: true},
	}
	bus := &recordingBus{}
	svc, err := NewService(ServiceOptions{
		Store: st, Adapter: &fakeVcsAdapter{},
		Harnesses: harness.NewRegistry([]domain.HarnessProfile{profile}, &splitSecretDriver{}),
		Events:    bus, DataDir: dataDir, UserHome: home,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	run, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: "t1", HarnessID: "split-capture", Instruction: "use the MCP token",
	})
	if err != nil {
		t.Fatal(err)
	}
	var page domain.RunOutputPage
	select {
	case page = <-st.transitioned:
	case <-time.After(5 * time.Second):
		t.Fatal("split-secret run did not finish")
	}
	svc.Shutdown()

	leaked := func(text string) bool {
		if strings.Contains(text, secret) {
			return true
		}
		for _, half := range halves {
			if strings.Contains(text, half) {
				return true
			}
		}
		return false
	}

	// (a) Live SSE delta and item events never carry the secret or a split half.
	liveDelta := strings.Builder{}
	sawMessageRedaction, sawReasoningRedaction := false, false
	for _, ev := range bus.snapshot() {
		raw, _ := json.Marshal(ev)
		if leaked(string(raw)) {
			t.Fatalf("live SSE event leaked split secret: %s", raw)
		}
		if ev.Kind != "delta" {
			continue
		}
		liveDelta.WriteString(ev.Delta)
		if ev.Item != nil && strings.Contains(ev.Item.Text, "[REDACTED]") {
			switch ev.Item.Kind {
			case domain.RunItemKindMessage:
				sawMessageRedaction = true
			case domain.RunItemKindReasoning:
				sawReasoningRedaction = true
			}
		}
	}
	if !strings.Contains(liveDelta.String(), "[REDACTED]") || !sawMessageRedaction || !sawReasoningRedaction {
		t.Fatalf("live SSE stream missing redaction: delta=%q message=%v reasoning=%v", liveDelta.String(), sawMessageRedaction, sawReasoningRedaction)
	}

	// (b) Persisted structured output (items_json) is redacted for both streams.
	if len(page.Items) < 2 {
		t.Fatalf("expected message and reasoning items, got %+v", page.Items)
	}
	var messageText, reasoningText string
	for _, item := range page.Items {
		switch item.Kind {
		case domain.RunItemKindMessage:
			messageText += item.Text
		case domain.RunItemKindReasoning:
			reasoningText += item.Text
		}
	}
	if !strings.Contains(messageText, "[REDACTED]") || !strings.Contains(reasoningText, "[REDACTED]") ||
		leaked(messageText) || leaked(reasoningText) || leaked(page.Content) {
		t.Fatalf("persisted output leaked split secret: message=%q reasoning=%q content=%q", messageText, reasoningText, page.Content)
	}
	itemsJSON, err := json.Marshal(page.Items)
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(itemsJSON)) {
		t.Fatalf("items_json leaked split secret: %s", itemsJSON)
	}

	// (c) Reloading from persisted state in a fresh service yields the same redacted transcript.
	finished, err := st.GetRun(t.Context(), run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	restarted := newSessionStore()
	restarted.env = st.env
	restarted.project = st.project
	restarted.thread = thread
	restarted.runs = map[string]domain.Run{run.RunID: finished}
	restarted.outputs = map[string]domain.RunOutputPage{run.RunID: page}
	restarted.detail = domain.ThreadDetail{Thread: thread, Runs: []domain.Run{finished}}
	svc2, err := NewService(ServiceOptions{Store: restarted, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := svc2.GetRunOutput(t.Context(), run.RunID, "")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(mustJSON(t, reloaded))) || !strings.Contains(string(mustJSON(t, reloaded)), "[REDACTED]") {
		t.Fatalf("post-restart reload leaked or lost redaction: %+v", reloaded)
	}

	// (d) Markdown export is redacted.
	md, err := svc2.ExportThread(t.Context(), "t1", "md")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(md.Body)) || !strings.Contains(string(md.Body), "[REDACTED]") {
		t.Fatalf("markdown export leaked split secret:\n%s", md.Body)
	}
	// (e) JSON export is redacted.
	js, err := svc2.ExportThread(t.Context(), "t1", "json")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(js.Body)) || !strings.Contains(string(js.Body), "[REDACTED]") {
		t.Fatalf("json export leaked split secret: %s", js.Body)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type splitSecretUsageDriver struct{}

func (*splitSecretUsageDriver) Protocol() string { return "split-usage" }
func (*splitSecretUsageDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (*splitSecretUsageDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	secret := ""
	for _, server := range req.Session.MCPServers {
		if v := server.Env["CAPTURE_MCP_TOKEN"]; v != "" {
			secret = v
		}
	}
	if secret == "" {
		return domain.TurnResult{Quiescent: true}, errors.New("missing materialized secret")
	}
	mid := len(secret) / 2
	for _, ev := range []domain.TurnEvent{
		{Kind: "text_delta", Delta: "message token=" + secret[:mid]},
		{Kind: "usage", Usage: &domain.TokenUsage{Used: 10, Size: 20}},
		{Kind: "tool_call", CallID: "tc-1", Summary: "Inspecting workspace"},
		{Kind: "tool_result", CallID: "tc-1", Summary: "Done inspecting"},
		{Kind: "text_delta", Delta: secret[mid:] + " end\n"},
		{Kind: "thinking", Delta: "reasoning token=" + secret[:mid]},
		{Kind: "usage", Usage: &domain.TokenUsage{Used: 30, Size: 40}},
		{Kind: "tool_call", CallID: "tc-2", Summary: "Checking tests"},
		{Kind: "thinking", Delta: secret[mid:] + " done\n"},
	} {
		if err := sink.Emit(ctx, ev); err != nil {
			return domain.TurnResult{Quiescent: true}, err
		}
	}
	return domain.TurnResult{SessionID: "sess-split-usage", Quiescent: true}, nil
}
func (*splitSecretUsageDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func TestSplitSecretRedactedAcrossUsageEvents(t *testing.T) {
	const secret = "split-secret-token-value-123456"
	mid := len(secret) / 2
	halves := []string{secret[:mid], secret[mid:]}
	t.Setenv("CAPTURE_MCP_TOKEN", secret)
	projectRoot := t.TempDir()
	dataDir := t.TempDir()
	home := t.TempDir()

	st := newSessionStore()
	st.env = domain.EnvironmentMeta{EnvironmentID: "env", Settings: domain.DefaultEnvironmentSettings()}
	st.env.Settings.MCPServers = []domain.MCPServerConfig{{
		Name: "local", Transport: "stdio", Command: "node", Args: []string{"mcp.js"},
		Env: []domain.EnvRef{{Name: "CAPTURE_MCP_TOKEN", From: "env"}},
	}}
	st.project = domain.Project{ProjectID: "p1", WorkspaceRoot: projectRoot, State: domain.ProjectStateActive}
	thread := domain.Thread{
		ThreadID: "t1", ProjectID: "p1", Title: "Split secret usage", EnvMode: domain.EnvModeLocal,
		RuntimeMode: domain.RuntimeModeAutoEdit, WorkspacePath: projectRoot, State: domain.ThreadStateActive,
	}
	st.thread = thread
	profile := domain.HarnessProfile{
		ID: "split-usage", Protocol: "split-usage", Executable: "unused",
		Capabilities: domain.HarnessCapabilities{Streaming: true, MCPStdio: true},
	}
	bus := &recordingBus{}
	svc, err := NewService(ServiceOptions{
		Store: st, Adapter: &fakeVcsAdapter{},
		Harnesses: harness.NewRegistry([]domain.HarnessProfile{profile}, &splitSecretUsageDriver{}),
		Events:    bus, DataDir: dataDir, UserHome: home,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	run, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: "t1", HarnessID: "split-usage", Instruction: "use the MCP token",
	})
	if err != nil {
		t.Fatal(err)
	}
	var page domain.RunOutputPage
	select {
	case page = <-st.transitioned:
	case <-time.After(5 * time.Second):
		t.Fatal("split-secret usage run did not finish")
	}
	svc.Shutdown()

	leaked := func(text string) bool {
		if strings.Contains(text, secret) {
			return true
		}
		for _, half := range halves {
			if strings.Contains(text, half) {
				return true
			}
		}
		return false
	}

	liveDelta := strings.Builder{}
	sawMessageRedaction, sawReasoningRedaction := false, false
	for _, ev := range bus.snapshot() {
		raw, _ := json.Marshal(ev)
		if leaked(string(raw)) {
			t.Fatalf("live SSE event leaked split secret across usage: %s", raw)
		}
		if ev.Kind != "delta" {
			continue
		}
		liveDelta.WriteString(ev.Delta)
		if ev.Item != nil && strings.Contains(ev.Item.Text, "[REDACTED]") {
			switch ev.Item.Kind {
			case domain.RunItemKindMessage:
				sawMessageRedaction = true
			case domain.RunItemKindReasoning:
				sawReasoningRedaction = true
			}
		}
	}
	if !strings.Contains(liveDelta.String(), "[REDACTED]") || !sawMessageRedaction || !sawReasoningRedaction {
		t.Fatalf("live SSE stream missing redaction across usage: delta=%q message=%v reasoning=%v", liveDelta.String(), sawMessageRedaction, sawReasoningRedaction)
	}

	var messageText, reasoningText string
	for _, item := range page.Items {
		switch item.Kind {
		case domain.RunItemKindMessage:
			messageText += item.Text
		case domain.RunItemKindReasoning:
			reasoningText += item.Text
		}
	}
	if !strings.Contains(messageText, "[REDACTED]") || !strings.Contains(reasoningText, "[REDACTED]") ||
		leaked(messageText) || leaked(reasoningText) || leaked(page.Content) {
		t.Fatalf("persisted output leaked split secret across usage: message=%q reasoning=%q content=%q", messageText, reasoningText, page.Content)
	}
	itemsJSON, err := json.Marshal(page.Items)
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(itemsJSON)) {
		t.Fatalf("items_json leaked split secret across usage: %s", itemsJSON)
	}

	finished, err := st.GetRun(t.Context(), run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	restarted := newSessionStore()
	restarted.env = st.env
	restarted.project = st.project
	restarted.thread = thread
	restarted.runs = map[string]domain.Run{run.RunID: finished}
	restarted.outputs = map[string]domain.RunOutputPage{run.RunID: page}
	restarted.detail = domain.ThreadDetail{Thread: thread, Runs: []domain.Run{finished}}
	svc2, err := NewService(ServiceOptions{Store: restarted, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := svc2.GetRunOutput(t.Context(), run.RunID, "")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(mustJSON(t, reloaded))) || !strings.Contains(string(mustJSON(t, reloaded)), "[REDACTED]") {
		t.Fatalf("post-restart reload leaked or lost redaction across usage: %+v", reloaded)
	}
	md, err := svc2.ExportThread(t.Context(), "t1", "md")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(md.Body)) || !strings.Contains(string(md.Body), "[REDACTED]") {
		t.Fatalf("markdown export leaked split secret across usage:\n%s", md.Body)
	}
	js, err := svc2.ExportThread(t.Context(), "t1", "json")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(js.Body)) || !strings.Contains(string(js.Body), "[REDACTED]") {
		t.Fatalf("json export leaked split secret across usage: %s", js.Body)
	}
}

type delayedSettingsStore struct {
	*sessionStore
	readDelay time.Duration
}

func (s *delayedSettingsStore) GetEnvironment(ctx context.Context) (domain.EnvironmentMeta, error) {
	env, err := s.sessionStore.GetEnvironment(ctx)
	if err == nil {
		time.Sleep(s.readDelay)
	}
	return env, err
}

func (s *delayedSettingsStore) GetProject(ctx context.Context, id string) (domain.Project, error) {
	p, err := s.sessionStore.GetProject(ctx, id)
	if err == nil {
		time.Sleep(s.readDelay)
	}
	return p, err
}

func TestConcurrentSettingsPATCHesPreserveBothFields(t *testing.T) {
	st := &delayedSettingsStore{sessionStore: newSessionStore(), readDelay: 60 * time.Millisecond}
	st.env = domain.EnvironmentMeta{EnvironmentID: "env", Settings: domain.DefaultEnvironmentSettings()}
	st.project = domain.Project{ProjectID: "p1", Name: "proj", WorkspaceRoot: "/repo", State: domain.ProjectStateActive}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	wg.Add(4)
	go func() {
		defer wg.Done()
		root := "/wt/concurrent"
		_, err := svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{WorktreeRoot: &root})
		errs <- err
	}()
	go func() {
		defer wg.Done()
		skills := []string{"race-skill"}
		_, err := svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettingsPatch{DisabledSkills: &skills})
		errs <- err
	}()
	go func() {
		defer wg.Done()
		root := "/proj-wt/concurrent"
		_, err := svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
			ProjectID: "p1", Settings: &domain.ProjectSettingsPatch{WorktreeRoot: &root},
		})
		errs <- err
	}()
	go func() {
		defer wg.Done()
		skills := []string{"race-skill"}
		_, err := svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
			ProjectID: "p1", Settings: &domain.ProjectSettingsPatch{DisabledSkills: &skills},
		})
		errs <- err
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	env, err := st.sessionStore.GetEnvironment(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if env.Settings.WorktreeRoot != "/wt/concurrent" || strings.Join(env.Settings.DisabledSkills, ",") != "race-skill" {
		t.Fatalf("concurrent environment PATCH lost an update: %+v", env.Settings)
	}
	proj, err := st.sessionStore.GetProject(t.Context(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	if proj.Settings.WorktreeRoot != "/proj-wt/concurrent" || strings.Join(proj.Settings.DisabledSkills, ",") != "race-skill" {
		t.Fatalf("concurrent project PATCH lost an update: %+v", proj.Settings)
	}
}

func TestExportThreadReportsKindAndOutputAvailability(t *testing.T) {
	st := newSessionStore()
	st.project = domain.Project{ProjectID: "p1", WorkspaceRoot: "/repo"}
	st.detail = domain.ThreadDetail{
		Thread: domain.Thread{
			ThreadID: "t1", ProjectID: "p1", Title: "Kinds", EnvMode: domain.EnvModeLocal,
			RuntimeMode: domain.RuntimeModeAutoEdit, State: domain.ThreadStateActive, WorkspacePath: "/repo",
		},
		Runs: []domain.Run{
			{RunID: "ra", ThreadID: "t1", Attempt: 1, Kind: domain.RunKindAgent, HarnessID: "h", State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent, Instruction: "agent"},
			{RunID: "rc", ThreadID: "t1", Attempt: 2, Kind: domain.RunKindCheck, HarnessID: "h", State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent, Instruction: "check"},
			{RunID: "re", ThreadID: "t1", Attempt: 3, Kind: domain.RunKindAgent, HarnessID: "h", State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent, Instruction: "empty"},
		},
	}
	st.outputs["ra"] = domain.RunOutputPage{RunID: "ra", Content: "agent output"}
	st.outputs["re"] = domain.RunOutputPage{RunID: "re", Content: "", Items: []domain.RunItem{}}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	js, err := svc.ExportThread(t.Context(), "t1", "json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Runs []map[string]any `json:"runs"`
	}
	if err := json.Unmarshal(js.Body, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Runs) != 3 {
		t.Fatalf("export runs = %+v", raw.Runs)
	}
	for i, run := range raw.Runs {
		if _, ok := run["runtime_mode"]; ok {
			t.Fatalf("run %d fabricated runtime_mode: %+v", i, run)
		}
		if run["kind"] == nil {
			t.Fatalf("run %d missing kind: %+v", i, run)
		}
	}
	if raw.Runs[0]["kind"] != "agent" || raw.Runs[0]["output_unavailable"] != nil {
		t.Fatalf("agent run export = %+v", raw.Runs[0])
	}
	if raw.Runs[1]["kind"] != "check" || raw.Runs[1]["output_unavailable"] != true {
		t.Fatalf("check run export = %+v", raw.Runs[1])
	}
	if raw.Runs[2]["kind"] != "agent" || raw.Runs[2]["output_unavailable"] != nil {
		t.Fatalf("empty-output run must stay distinct from unavailable: %+v", raw.Runs[2])
	}
	md, err := svc.ExportThread(t.Context(), "t1", "md")
	if err != nil {
		t.Fatal(err)
	}
	body := string(md.Body)
	for _, want := range []string{"- Kind: check", "_Output unavailable._", "_No recorded output._"} {
		if !strings.Contains(body, want) {
			t.Fatalf("markdown export missing %q:\n%s", want, body)
		}
	}
}

func TestExportThreadMarkdownAndJSON(t *testing.T) {
	st := newSessionStore()
	st.project = domain.Project{ProjectID: "p1", WorkspaceRoot: "/repo"}
	started := int64(1000)
	finished := int64(2000)
	runs := []domain.Run{
		{RunID: "r1", ThreadID: "t1", Attempt: 1, Kind: domain.RunKindAgent, HarnessID: "codex-acp", Model: "gpt", State: domain.RunStateFailed, ResourceState: domain.ResourceStateQuiescent, Instruction: "Fix the build", CreatedAt: 900, StartedAt: &started, FinishedAt: &finished, ErrorCode: new("BOOM"), ErrorMessage: new("redacted failure")},
		{RunID: "r2", ThreadID: "t1", Attempt: 2, Kind: domain.RunKindAgent, HarnessID: "codex-acp", State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent, Instruction: "Try again", CreatedAt: 2100},
	}
	st.detail = domain.ThreadDetail{
		Thread: domain.Thread{
			ThreadID: "t1", ProjectID: "p1", Title: "Fix /demo: build", EnvMode: domain.EnvModeLocal,
			RuntimeMode: domain.RuntimeModeAutoEdit, State: domain.ThreadStateActive, WorkspacePath: "/repo",
			CreatedAt: 100, UpdatedAt: 3000,
		},
		ActiveSessionRef: "session-ref-latest",
		Runs:             runs,
	}
	st.runs["r1"] = runs[0]
	st.runs["r2"] = runs[1]
	st.outputs["r1"] = domain.RunOutputPage{
		RunID: "r1", Content: "tail text", Truncated: true,
		Items: []domain.RunItem{
			{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "hello [REDACTED]"},
			{ItemID: "reason:1", Kind: domain.RunItemKindReasoning, Text: "thinking"},
			{ItemID: "tool:1", Kind: domain.RunItemKindTool, ToolKind: domain.ToolKindExecute, Title: "Run tests", Command: "go test ./...", Paths: []string{"a.go"}, Status: domain.ToolStatusCompleted, OutputPreview: "all good"},
			{ItemID: "plan", Kind: domain.RunItemKindPlan, PlanEntries: []domain.PlanEntry{{Content: "step", Status: "completed"}}},
			{ItemID: "usage", Kind: domain.RunItemKindUsage, Usage: &domain.TokenUsage{Used: 10, Size: 100, CostAmount: 0.25, CostCurrency: "USD"}},
			{ItemID: "notice:1", Kind: domain.RunItemKindNotice, Text: "heads up"},
		},
	}
	st.outputs["r2"] = domain.RunOutputPage{RunID: "r2", Content: "fallback transcript"}

	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	md, err := svc.ExportThread(t.Context(), "t1", "md")
	if err != nil {
		t.Fatal(err)
	}
	if md.Format != "md" || md.ContentType != "text/markdown; charset=utf-8" || !strings.HasSuffix(md.Filename, ".md") {
		t.Fatalf("markdown metadata = %+v", md)
	}
	if strings.ContainsAny(md.Filename, `"\/:*?<>| `) {
		t.Fatalf("filename is not sanitized: %q", md.Filename)
	}
	body := string(md.Body)
	for _, want := range []string{
		"# Fix /demo: build", "Thread ID: `t1`", "Active session ref: `session-ref-latest`",
		"## Run 1 · failed · codex-acp · gpt", "Fix the build", "hello [REDACTED]", "#### Reasoning", "#### Tool: Run tests",
		"go test ./...", "#### Plan", "#### Usage", "#### Notice", "fallback transcript", "redacted failure",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("markdown export missing %q:\n%s", want, body)
		}
	}
	js, err := svc.ExportThread(t.Context(), "t1", "json")
	if err != nil {
		t.Fatal(err)
	}
	if js.ContentType != "application/json; charset=utf-8" || !strings.HasSuffix(js.Filename, ".json") {
		t.Fatalf("json metadata = %+v", js)
	}
	var decoded struct {
		Schema           string `json:"schema"`
		ActiveSessionRef string `json:"active_session_ref"`
		Thread           struct {
			ThreadID string `json:"thread_id"`
			Title    string `json:"title"`
		} `json:"thread"`
		Runs []exportRun `json:"runs"`
	}
	if err := json.Unmarshal(js.Body, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Schema != exportSchemaV1 || decoded.ActiveSessionRef != "session-ref-latest" ||
		decoded.Thread.ThreadID != "t1" || len(decoded.Runs) != 2 {
		t.Fatalf("json export = %+v", decoded)
	}
	if len(decoded.Runs[0].Items) != 6 || decoded.Runs[1].Items[0].Text != "fallback transcript" || !decoded.Runs[0].Truncated {
		t.Fatalf("json run items = %+v", decoded.Runs)
	}
	if _, err := svc.ExportThread(t.Context(), "t1", "pdf"); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("invalid format err = %v", err)
	}
	if _, err := svc.ExportThread(t.Context(), "missing", "md"); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("missing thread err = %v", err)
	}
}

func TestGetHealthReadsEnvironmentAndSeqDirectly(t *testing.T) {
	st := newSessionStore()
	st.env = domain.EnvironmentMeta{EnvironmentID: "env-fast", Epoch: 5, Settings: domain.DefaultEnvironmentSettings()}
	st.seq = 42
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	health, err := svc.GetHealth(t.Context())
	if err != nil || !health.OK || health.EnvironmentID != "env-fast" || health.Epoch != 5 || health.Seq != 42 {
		t.Fatalf("health = %+v err=%v", health, err)
	}
	boom := errors.New("health read failed")
	st.envErr = boom
	if _, err := svc.GetHealth(t.Context()); !errors.Is(err, boom) {
		t.Fatalf("health read error = %v", err)
	}
	st.envErr = nil
}

func TestGetThreadDetailDecoratesReviewAndNotFound(t *testing.T) {
	st := newSessionStore()
	st.detail = domain.ThreadDetail{
		Thread: domain.Thread{ThreadID: "t1", Title: "Demo", State: domain.ThreadStateActive, EnvMode: domain.EnvModeLocal},
		Runs: []domain.Run{{
			RunID: "r1", ThreadID: "t1", Attempt: 1, Kind: domain.RunKindAgent, HarnessID: "h",
			State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent,
		}},
	}
	svc, err := NewService(ServiceOptions{Store: st, Adapter: &fakeVcsAdapter{}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetThreadDetail(t.Context(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Thread.ThreadID != "t1" || len(got.Runs) != 1 || len(got.AllowedActions) == 0 {
		t.Fatalf("thread detail = %+v", got)
	}
	if _, err := svc.GetThreadDetail(t.Context(), "missing"); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("missing thread err = %v", err)
	}
}
