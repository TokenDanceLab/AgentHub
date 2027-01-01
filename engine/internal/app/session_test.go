package app

import (
	"context"
	"encoding/json"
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
	project        domain.Project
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
	return s.env, nil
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

func (s *sessionStore) GetRunOutput(_ context.Context, runID string) (domain.RunOutputPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	page, ok := s.outputs[runID]
	if !ok {
		return domain.RunOutputPage{}, domain.NewError(domain.ErrCodeNotFound, "output not found")
	}
	return page, nil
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
	if byName["alpha"].Source != "project" || !byName["alpha"].Disabled || byName["alpha"].Description != "project alpha" {
		t.Fatalf("project precedence/disabled wrong: %+v", byName["alpha"])
	}
	if byName["beta"].Source != "data" || !byName["beta"].Disabled {
		t.Fatalf("environment disabled not applied: %+v", byName["beta"])
	}
	if byName["gamma"].Source != "user" || !byName["gamma"].Disabled {
		t.Fatalf("project disabled not applied: %+v", byName["gamma"])
	}
	// Without a project scope only environment disabled flags apply.
	list, err = svc.ListSkills(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Name == "beta" && !s.Disabled {
			t.Fatalf("env disabled lost without project: %+v", s)
		}
		if s.Name == "gamma" && s.Disabled {
			t.Fatalf("project disabled leaked without project: %+v", s)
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
	if _, err := svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettings{MCPServers: bad}); !domain.HasCode(err, domain.ErrCodeMCPConfigSecretLiteral) {
		t.Fatalf("plaintext MCP secret err = %v, want mcp_config_secret_literal", err)
	}
	if st.updatedEnv != nil {
		t.Fatal("invalid environment settings were persisted")
	}
	good := []domain.MCPServerConfig{{
		Name: "github", Transport: "stdio", Command: "npx",
		Env: []domain.EnvRef{{Name: "GITHUB_TOKEN", From: "env"}},
	}}
	meta, err := svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettings{
		MCPServers: good, DisabledSkills: []string{" Alpha ", "alpha", ""},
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
	meta, err = svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettings{DefaultEnvMode: domain.EnvModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Settings.MCPServers) != 1 || strings.Join(meta.Settings.DisabledSkills, ",") != "alpha" {
		t.Fatalf("omitted MCP/skill settings were wiped: %+v", meta.Settings)
	}
	// Explicit empty lists clear them.
	meta, err = svc.UpdateEnvironmentSettings(t.Context(), domain.EnvironmentSettings{
		MCPServers: []domain.MCPServerConfig{}, DisabledSkills: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Settings.MCPServers) != 0 || len(meta.Settings.DisabledSkills) != 0 {
		t.Fatalf("explicit clear failed: %+v", meta.Settings)
	}

	// Project settings reject plaintext credentials and preserve omitted fields.
	projectBad := domain.UpdateProjectInput{ProjectID: "p1", Settings: &domain.ProjectSettings{MCPServers: bad}}
	if _, err := svc.UpdateProject(t.Context(), projectBad); !domain.HasCode(err, domain.ErrCodeMCPConfigSecretLiteral) {
		t.Fatalf("project plaintext MCP err = %v", err)
	}
	st.project.Settings.MCPServers = good
	st.project.Settings.DisabledSkills = []string{"alpha"}
	if _, err := svc.UpdateProject(t.Context(), domain.UpdateProjectInput{
		ProjectID: "p1", Settings: &domain.ProjectSettings{DefaultEnvMode: domain.EnvModeWorktree},
	}); err != nil {
		t.Fatal(err)
	}
	if st.updatedProject == nil || len(st.updatedProject.Settings.MCPServers) != 1 || len(st.updatedProject.Settings.DisabledSkills) != 1 {
		t.Fatalf("project omitted MCP/skill settings were wiped: %+v", st.updatedProject)
	}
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
	writeTestSkill(t, filepath.Join(projectRoot, ".agents", "skills"), "alpha", "alpha description", "# Alpha\nUse the workflow body from skill.")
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
			DisabledSkills: []string{"alpha"}, // would disable alpha; override below for skill injection? keep separate test
		},
	}
	// Project disabled must subtract; keep alpha enabled for prompt injection test.
	st.project.Settings.DisabledSkills = nil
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
