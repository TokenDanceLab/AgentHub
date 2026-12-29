package acp

import (
	"encoding/json"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
)

func testProfile(t *testing.T, id string) *AcpAdapter {
	t.Helper()
	for _, cfg := range Profiles("", "", "", "") {
		if cfg.ID == id {
			return NewAcpAdapterConfig(cfg)
		}
	}
	t.Fatalf("missing profile %q", id)
	return nil
}

func TestProfiles(t *testing.T) {
	npx := "npx"
	if runtime.GOOS == "windows" {
		npx = "npx.cmd"
	}
	reg := adapters.NewRegistry()
	for _, tt := range []struct {
		id, name, version, binary string
		args, keys                []string
	}{
		{"claude-acp", "Claude Code (ACP)", "0.67.0 (npx)", npx, []string{"-y", "@agentclientprotocol/claude-agent-acp@0.67.0"}, []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL"}},
		{"codex-acp", "Codex (ACP)", "1.1.7 (npx)", npx, []string{"-y", "@agentclientprotocol/codex-acp@1.1.7"}, []string{"OPENAI_API_KEY", "OPENAI_BASE_URL"}},
		{"opencode-acp", "OpenCode (ACP)", "1.18.5 (binary)", "opencode", []string{"acp"}, []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "OPENROUTER_API_KEY", "GEMINI_API_KEY"}},
	} {
		t.Run(tt.id, func(t *testing.T) {
			for _, key := range tt.keys {
				t.Setenv(key, "")
			}
			a := testProfile(t, tt.id)
			m := a.Metadata()
			if m.ID != tt.id || m.Name != tt.name || m.Description == "" || m.Version != tt.id+" "+tt.version {
				t.Errorf("metadata: %+v", m)
			}
			c := a.Capabilities()
			if !a.NeedsStdin() || !c.Streaming || !c.ToolCalls || !c.FileChanges || !c.PermissionHooks || !c.ThinkingVisible || !c.MultiTurn {
				t.Errorf("missing capabilities: %+v", c)
			}
			rc := RunProcessContext{Prompt: "secret prompt", WorkDir: t.TempDir()}
			path, args, env, dir := a.BuildCommand(rc)
			if path != tt.binary || !slices.Equal(args, tt.args) || dir != rc.WorkDir || env != nil {
				t.Fatalf("unexpected command: %s %v dir=%q keys=%v", path, args, dir, adapters.EnvNamesOnly(env))
			}
			for _, key := range tt.keys {
				t.Setenv(key, "rotated")
			}
			_, _, env, _ = a.BuildCommand(rc)
			for _, key := range tt.keys {
				if !slices.Contains(env, key+"=rotated") {
					t.Errorf("missing rotated %s", key)
				}
			}
			if err := reg.Register(a); err != nil {
				t.Fatal(err)
			}
			if got, ok := reg.Get(tt.id); !ok || got != a || !slices.Contains(reg.ListIDs(), tt.id) {
				t.Fatal("profile not registered")
			}
			if reg.Register(testProfile(t, tt.id)) == nil {
				t.Fatal("duplicate accepted")
			}
			checkProfileStream(t, a)
		})
	}
	if err := reg.Register(NewAcpAdapterConfig(AcpAdapterConfig{ID: "acp", Binary: "fake-agent"})); err != nil {
		t.Fatal(err)
	}
}

func TestProfileOverridesAndPreflight(t *testing.T) {
	for _, cfg := range Profiles("missing-claude", "missing-codex", "missing-opencode", "default-model") {
		a := NewAcpAdapterConfig(cfg)
		path, _, env, _ := a.BuildCommand(RunProcessContext{})
		if path != "missing-"+strings.TrimSuffix(cfg.ID, "-acp") || a.Available() {
			t.Fatalf("unexpected launcher %q", path)
		}
		if err := a.PreflightCheck(); err == nil || !strings.Contains(err.Error(), cfg.ID+" launcher") {
			t.Errorf("missing launcher: %v", err)
		}
		if cfg.ID == "claude-acp" {
			_, _, override, _ := a.BuildCommand(RunProcessContext{Model: "per-run"})
			if !slices.Contains(env, "ANTHROPIC_MODEL=default-model") || !slices.Contains(override, "ANTHROPIC_MODEL=per-run") {
				t.Error("model precedence lost")
			}
		}
	}
}

func checkProfileStream(t *testing.T, adapter *AcpAdapter) {
	t.Helper()
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-1", ProjectID: "proj-acp", ThreadID: "thread-acp"}

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	notifications := [][]byte{
		sessionUpdateLine("sess-mock-1",
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ACP streaming answer."}}`),
		sessionUpdateLine("sess-mock-1",
			`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"agent reasoning..."}}`),
	}

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, notifications)

	ctx := adapters.SDKAdapterContext(t.Context(), RunProcessContext{
		Prompt:  "hello agent",
		WorkDir: `C:\work`,
	})
	err := adapter.ParseStream(ctx, agentToClientR, clientToAgentW, emitter, run)
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}

	if got := strings.Join(agent.gotMethods(), ","); got != "initialize,session/new,session/prompt" {
		t.Fatalf("request sequence = %q", got)
	}

	got := emitterAll(emitter)
	want := []string{
		BusEventTextDelta,
		BusEventThinking,
		BusEventResult,
	}
	if len(got) != len(want) {
		t.Fatalf("emitted %d events, want %d: %+v", len(got), len(want), got)
	}
	for i, typ := range want {
		if got[i].eventType != typ {
			t.Errorf("event[%d] type = %q, want %q", i, got[i].eventType, typ)
		}
	}
	if got[0].payload.(map[string]any)["content"] != "ACP streaming answer." {
		t.Errorf("text_delta content = %v, want streamed answer", got[0].payload)
	}
	if got[2].payload.(map[string]any)["stop_reason"] != "end_turn" {
		t.Errorf("result stop_reason = %v, want end_turn", got[2].payload)
	}
}

func TestCLIInvocationPlanRedactsPromptEnvAndPaths(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "private-key-value")
	a := testProfile(t, "claude-acp")
	a.profile.Binary = "/private/tools/npx"
	plan := adapters.BuildCLIInvocationPlan(a, RunProcessContext{Prompt: "private-prompt", WorkDir: "/private/workspace", Model: "private-model"})
	if plan.AdapterID != "claude-acp" || plan.CommandName != "npx" || plan.WorkDir != "workspace" || !plan.PromptRedacted || plan.Observed || plan.RealTested || !slices.Contains(plan.ArgFlags, "-y") || !slices.Contains(plan.EnvNames, "ANTHROPIC_API_KEY") {
		t.Fatalf("unexpected plan metadata: %+v", plan)
	}
	data, err := json.Marshal(plan.Payload())
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatal("failed to produce redacted invocation plan")
	}
}
