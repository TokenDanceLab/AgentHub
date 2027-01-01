package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/app"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type sqliteSplitSecretDriver struct{}

func (*sqliteSplitSecretDriver) Protocol() string { return "sqlite-split" }
func (*sqliteSplitSecretDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (*sqliteSplitSecretDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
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
	return domain.TurnResult{SessionID: "sess-sqlite-split", Quiescent: true}, nil
}
func (*sqliteSplitSecretDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func TestSplitSecretRedactedInSQLiteItemsJSONAcrossRestartAndExport(t *testing.T) {
	const secret = "sqlite-split-secret-token-9876543210"
	mid := len(secret) / 2
	halves := []string{secret[:mid], secret[mid:]}
	t.Setenv("CAPTURE_MCP_TOKEN", secret)
	dataDir := t.TempDir()
	workspace := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	profile := domain.HarnessProfile{
		ID: "sqlite-split", Protocol: "sqlite-split", Executable: "unused",
		Capabilities: domain.HarnessCapabilities{Streaming: true, MCPStdio: true},
	}
	makeService := func(st *store.Store) *app.Service {
		t.Helper()
		svc, err := app.NewService(app.ServiceOptions{
			Store:     st,
			Adapter:   gitadapter.New(gitadapter.AdapterConfig{Allowlist: []string{workspace}, SnapshotRoot: filepath.Join(dataDir, "snapshots")}),
			Harnesses: harness.NewRegistry([]domain.HarnessProfile{profile}, &sqliteSplitSecretDriver{}),
			DataDir:   dataDir,
			UserHome:  t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	svc := makeService(st)
	if _, err := svc.UpdateEnvironmentSettings(context.Background(), domain.EnvironmentSettingsPatch{
		MCPServers: &[]domain.MCPServerConfig{{
			Name: "local", Transport: "stdio", Command: "node", Args: []string{"mcp.js"},
			Env: []domain.EnvRef{{Name: "CAPTURE_MCP_TOKEN", From: "env"}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := domain.NowMillis()
	proj := domain.Project{
		ProjectID: domain.NewUUIDv7(), Name: "split", WorkspaceRoot: workspace,
		State: domain.ProjectStateActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	thread := domain.Thread{
		ThreadID: domain.NewUUIDv7(), ProjectID: proj.ProjectID, Title: "Split secret",
		EnvMode: domain.EnvModeLocal, RuntimeMode: domain.RuntimeModeAutoEdit,
		WorkspacePath: workspace, State: domain.ThreadStateActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateThread(ctx, thread); err != nil {
		t.Fatal(err)
	}
	run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "sqlite-split", Instruction: "use mcp"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := st.GetRun(ctx, run.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State.IsTerminal() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("run did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	svc.Shutdown()
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Restart from the same SQLite file and verify items_json persisted redacted.
	reopened, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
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
	page, err := reopened.GetRunOutput(ctx, run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	rawItems, err := json.Marshal(page.Items)
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(rawItems)) || leaked(page.Content) || !strings.Contains(string(rawItems), "[REDACTED]") {
		t.Fatalf("SQLite items_json leaked or missed redaction: %s", rawItems)
	}

	svc2 := makeService(reopened)
	defer svc2.Shutdown()
	reloaded, err := svc2.GetRunOutput(ctx, run.RunID, "")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(mustJSONBytes(t, reloaded))) || !strings.Contains(string(mustJSONBytes(t, reloaded)), "[REDACTED]") {
		t.Fatalf("post-restart GetRunOutput = %+v", reloaded)
	}
	md, err := svc2.ExportThread(ctx, thread.ThreadID, "md")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(md.Body)) || !strings.Contains(string(md.Body), "[REDACTED]") {
		t.Fatalf("markdown export leaked: %s", md.Body)
	}
	js, err := svc2.ExportThread(ctx, thread.ThreadID, "json")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(js.Body)) || !strings.Contains(string(js.Body), "[REDACTED]") {
		t.Fatalf("json export leaked: %s", js.Body)
	}
}

func mustJSONBytes(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type sqliteSplitUsageDriver struct{}

func (*sqliteSplitUsageDriver) Protocol() string { return "sqlite-split-usage" }
func (*sqliteSplitUsageDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (*sqliteSplitUsageDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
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
		{Kind: "usage", Usage: &domain.TokenUsage{Used: 1, Size: 2}},
		{Kind: "tool_call", CallID: "tc-1", Summary: "Running inspect"},
		{Kind: "tool_result", CallID: "tc-1", Summary: "Finished inspect"},
		{Kind: "text_delta", Delta: secret[mid:] + " end\n"},
		{Kind: "thinking", Delta: "reasoning token=" + secret[:mid]},
		{Kind: "usage", Usage: &domain.TokenUsage{Used: 3, Size: 4}},
		{Kind: "tool_call", CallID: "tc-2", Summary: "Checking logs"},
		{Kind: "thinking", Delta: secret[mid:] + " done\n"},
	} {
		if err := sink.Emit(ctx, ev); err != nil {
			return domain.TurnResult{Quiescent: true}, err
		}
	}
	return domain.TurnResult{SessionID: "sess-sqlite-split-usage", Quiescent: true}, nil
}
func (*sqliteSplitUsageDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

type splitRecordingBus struct {
	mu     sync.Mutex
	events []domain.LiveEvent
}

func (b *splitRecordingBus) Publish(ev domain.LiveEvent) {
	b.mu.Lock()
	b.events = append(b.events, ev)
	b.mu.Unlock()
}

func (b *splitRecordingBus) Subscribe(context.Context) (<-chan domain.LiveEvent, error) {
	ch := make(chan domain.LiveEvent)
	close(ch)
	return ch, nil
}

func (b *splitRecordingBus) snapshot() []domain.LiveEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]domain.LiveEvent(nil), b.events...)
}

func TestSplitSecretRedactedAcrossUsageEventsInSQLite(t *testing.T) {
	const secret = "sqlite-usage-secret-9876543210"
	mid := len(secret) / 2
	halves := []string{secret[:mid], secret[mid:]}
	t.Setenv("CAPTURE_MCP_TOKEN", secret)
	dataDir := t.TempDir()
	workspace := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	profile := domain.HarnessProfile{
		ID: "sqlite-split-usage", Protocol: "sqlite-split-usage", Executable: "unused",
		Capabilities: domain.HarnessCapabilities{Streaming: true, MCPStdio: true},
	}
	bus := &splitRecordingBus{}
	makeService := func(st *store.Store) *app.Service {
		t.Helper()
		svc, err := app.NewService(app.ServiceOptions{
			Store:     st,
			Adapter:   gitadapter.New(gitadapter.AdapterConfig{Allowlist: []string{workspace}, SnapshotRoot: filepath.Join(dataDir, "snapshots")}),
			Harnesses: harness.NewRegistry([]domain.HarnessProfile{profile}, &sqliteSplitUsageDriver{}),
			Events:    bus,
			DataDir:   dataDir,
			UserHome:  t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	svc := makeService(st)
	if _, err := svc.UpdateEnvironmentSettings(context.Background(), domain.EnvironmentSettingsPatch{
		MCPServers: &[]domain.MCPServerConfig{{
			Name: "local", Transport: "stdio", Command: "node", Args: []string{"mcp.js"},
			Env: []domain.EnvRef{{Name: "CAPTURE_MCP_TOKEN", From: "env"}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := domain.NowMillis()
	proj := domain.Project{
		ProjectID: domain.NewUUIDv7(), Name: "split-usage", WorkspaceRoot: workspace,
		State: domain.ProjectStateActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	thread := domain.Thread{
		ThreadID: domain.NewUUIDv7(), ProjectID: proj.ProjectID, Title: "Split secret usage",
		EnvMode: domain.EnvModeLocal, RuntimeMode: domain.RuntimeModeAutoEdit,
		WorkspacePath: workspace, State: domain.ThreadStateActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateThread(ctx, thread); err != nil {
		t.Fatal(err)
	}
	run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "sqlite-split-usage", Instruction: "use mcp"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := st.GetRun(ctx, run.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State.IsTerminal() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("run did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	svc.Shutdown()
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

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

	// Live SSE frames (including item upserts) must never carry the secret or a split half.
	sawMessageRedaction, sawReasoningRedaction := false, false
	for _, ev := range bus.snapshot() {
		raw, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		if leaked(string(raw)) {
			t.Fatalf("live SSE frame leaked split secret across usage: %s", raw)
		}
		if ev.Kind == "delta" && ev.Item != nil && strings.Contains(ev.Item.Text, "[REDACTED]") {
			switch ev.Item.Kind {
			case domain.RunItemKindMessage:
				sawMessageRedaction = true
			case domain.RunItemKindReasoning:
				sawReasoningRedaction = true
			}
		}
	}
	if !sawMessageRedaction || !sawReasoningRedaction {
		t.Fatalf("live SSE item frames missing redaction: message=%v reasoning=%v", sawMessageRedaction, sawReasoningRedaction)
	}

	// Restart from the same SQLite file and verify items_json persisted redacted.
	reopened, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	page, err := reopened.GetRunOutput(ctx, run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	rawItems, err := json.Marshal(page.Items)
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(rawItems)) || leaked(page.Content) || !strings.Contains(string(rawItems), "[REDACTED]") {
		t.Fatalf("SQLite items_json leaked or missed redaction across usage: %s", rawItems)
	}

	svc2 := makeService(reopened)
	defer svc2.Shutdown()
	reloaded, err := svc2.GetRunOutput(ctx, run.RunID, "")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(mustJSONBytes(t, reloaded))) || !strings.Contains(string(mustJSONBytes(t, reloaded)), "[REDACTED]") {
		t.Fatalf("post-restart GetRunOutput = %+v", reloaded)
	}
	md, err := svc2.ExportThread(ctx, thread.ThreadID, "md")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(md.Body)) || !strings.Contains(string(md.Body), "[REDACTED]") {
		t.Fatalf("markdown export leaked across usage: %s", md.Body)
	}
	js, err := svc2.ExportThread(ctx, thread.ThreadID, "json")
	if err != nil {
		t.Fatal(err)
	}
	if leaked(string(js.Body)) || !strings.Contains(string(js.Body), "[REDACTED]") {
		t.Fatalf("json export leaked across usage: %s", js.Body)
	}
}
