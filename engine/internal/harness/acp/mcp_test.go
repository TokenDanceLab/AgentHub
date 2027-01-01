package acp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	sdk "github.com/coder/acp-go-sdk"
)

func mcpSpec() *domain.SessionSpec {
	return &domain.SessionSpec{MCPServers: []domain.MaterializedMCPServer{
		{
			Name: "local", Transport: "stdio", Command: "node", Args: []string{"srv.js"},
			Env: map[string]string{"GH_TOKEN": "resolved-secret-value"},
		},
		{
			Name: "remote", Transport: "http", URL: "https://mcp.example.com/mcp",
			Headers: map[string]string{"Authorization": "Bearer other-secret"},
		},
	}}
}

func TestProbeRecordsMCPCapabilities(t *testing.T) {
	d, p, _, _, _ := fixture(t, "codex-acp", "allow")
	p.Args = []string{"mcp-http-on"}
	probe, err := d.Probe(t.Context(), p)
	if err != nil || !probe.Available || !probe.MCPStdio || !probe.MCPHTTP || !probe.MCPSse {
		t.Fatalf("probe with http mcp capability = %+v err=%v", probe, err)
	}
	d2, p2, _, _, _ := fixture(t, "codex-acp", "allow")
	p2.Args = []string{"mcp-http-off"}
	probe2, err := d2.Probe(t.Context(), p2)
	if err != nil || !probe2.Available || !probe2.MCPStdio || probe2.MCPHTTP || probe2.MCPSse {
		t.Fatalf("probe without http mcp capability = %+v err=%v", probe2, err)
	}
}

func TestRunTurnInjectsFilteredMCPServersAcrossSessionPaths(t *testing.T) {
	cases := []struct {
		name       string
		args       string
		profile    domain.HarnessCapabilities
		resumeID   string
		wantNames  []string
		wantNotice string
		wantRPCs   []string
	}{
		{
			name: "new-stdio-http-off", args: "mcp-http-off",
			profile:   domain.HarnessCapabilities{Streaming: true, SessionResume: true, MCPStdio: true},
			wantNames: []string{"local"}, wantNotice: "HTTP",
			wantRPCs: []string{"initialize", "session/new", "session/prompt"},
		},
		{
			name: "new-profile-declares-http-agent-denies", args: "mcp-http-off",
			profile:   domain.HarnessCapabilities{Streaming: true, SessionResume: true, MCPStdio: true, MCPHTTP: true},
			wantNames: []string{"local"}, wantNotice: "HTTP",
			wantRPCs: []string{"initialize", "session/new", "session/prompt"},
		},
		{
			name: "new-http-supported", args: "mcp-http-on",
			profile:   domain.HarnessCapabilities{Streaming: true, SessionResume: true, MCPStdio: true, MCPHTTP: true},
			wantNames: []string{"local", "remote"},
			wantRPCs:  []string{"initialize", "session/new", "session/prompt"},
		},
		{
			name: "new-profile-without-http-caps", args: "mcp-http-on",
			profile:   domain.HarnessCapabilities{Streaming: true, SessionResume: true, MCPStdio: true},
			wantNames: []string{"local"}, wantNotice: "HTTP",
			wantRPCs: []string{"initialize", "session/new", "session/prompt"},
		},
		{
			name: "new-profile-without-mcp-caps", args: "mcp-http-on",
			profile:   domain.HarnessCapabilities{Streaming: true, SessionResume: true},
			wantNames: []string{},
			wantRPCs:  []string{"initialize", "session/new", "session/prompt"},
		},
		{
			name: "load-carries-servers", args: "mcp-http-off-load-only",
			profile:   domain.HarnessCapabilities{Streaming: true, SessionResume: true, MCPStdio: true},
			resumeID:  "session",
			wantNames: []string{"local"}, wantNotice: "HTTP",
			wantRPCs: []string{"initialize", "session/load", "session/prompt"},
		},
		{
			name: "resume-carries-servers", args: "mcp-http-off-resume-only",
			profile:   domain.HarnessCapabilities{Streaming: true, SessionResume: true, MCPStdio: true, MCPHTTP: true},
			resumeID:  "session",
			wantNames: []string{"local"}, wantNotice: "HTTP",
			wantRPCs: []string{"initialize", "session/resume", "session/prompt"},
		},
		{
			name: "resume-with-http", args: "mcp-http-on-resume-only",
			profile:   domain.HarnessCapabilities{Streaming: true, SessionResume: true, MCPStdio: true, MCPHTTP: true},
			resumeID:  "session",
			wantNames: []string{"local", "remote"},
			wantRPCs:  []string{"initialize", "session/resume", "session/prompt"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, p, req, s, supervisor := fixture(t, "codex-acp", tc.args)
			p.Args = []string{tc.args}
			p.Capabilities = tc.profile
			req.Session = mcpSpec()
			req.ResumeSessionID = tc.resumeID
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			res, err := d.RunTurn(ctx, p, req, s)
			if err != nil || !res.Quiescent || res.StopReason != "end_turn" {
				t.Fatalf("RunTurn = %+v err=%v", res, err)
			}
			if !slices.Equal(supervisor.requests, tc.wantRPCs) {
				t.Fatalf("RPCs = %v, want %v", supervisor.requests, tc.wantRPCs)
			}
			var payload strings.Builder
			var notices []string
			for _, ev := range s.events {
				switch ev.Kind {
				case "text_delta":
					payload.WriteString(ev.Delta)
				case "notice":
					notices = append(notices, ev.Summary)
				}
			}
			var got []sdk.McpServer
			if err := json.Unmarshal([]byte(strings.TrimSpace(payload.String())), &got); err != nil {
				t.Fatalf("agent payload %q is not mcpServers JSON: %v", payload.String(), err)
			}
			var names []string
			for _, server := range got {
				switch {
				case server.Stdio != nil:
					names = append(names, server.Stdio.Name)
					if server.Stdio.Name == "local" {
						if server.Stdio.Command != "node" || !slices.Equal(server.Stdio.Args, []string{"srv.js"}) {
							t.Fatalf("stdio payload = %+v", server.Stdio)
						}
						foundEnv := false
						for _, env := range server.Stdio.Env {
							if env.Name == "GH_TOKEN" && env.Value == "resolved-secret-value" {
								foundEnv = true
							}
						}
						if !foundEnv {
							t.Fatalf("stdio env missing: %+v", server.Stdio.Env)
						}
					}
				case server.Http != nil:
					names = append(names, server.Http.Name)
					if server.Http.Name == "remote" {
						if server.Http.Url != "https://mcp.example.com/mcp" || len(server.Http.Headers) != 1 ||
							server.Http.Headers[0].Name != "Authorization" || server.Http.Headers[0].Value != "Bearer other-secret" {
							t.Fatalf("http payload = %+v", server.Http)
						}
					}
				default:
					t.Fatalf("unexpected mcp server transport: %+v", server)
				}
			}
			if !slices.Equal(names, tc.wantNames) {
				t.Fatalf("delivered servers = %v, want %v", names, tc.wantNames)
			}
			if tc.wantNotice != "" {
				found := false
				for _, notice := range notices {
					if strings.Contains(notice, tc.wantNotice) && strings.Contains(notice, "remote") {
						found = true
					}
					if strings.Contains(notice, "resolved-secret-value") || strings.Contains(notice, "other-secret") {
						t.Fatalf("notice leaked a secret value: %q", notice)
					}
				}
				if !found {
					t.Fatalf("expected filtered-server notice, got %v", notices)
				}
			} else if len(notices) != 0 {
				t.Fatalf("unexpected notices: %v", notices)
			}
		})
	}
}

func TestRunTurnPromptSkillPrefixAndNativeSkills(t *testing.T) {
	spec := &domain.SessionSpec{SkillPromptPrefix: "<agenthub-skills>ctx</agenthub-skills>"}
	for _, tc := range []struct {
		name       string
		native     bool
		wantPrefix bool
	}{
		{"injected", false, true},
		{"native-passthrough", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, p, req, s, _ := fixture(t, "codex-acp", "hello")
			p.Args = []string{"acp"}
			p.Capabilities.NativeSkills = tc.native
			req.Session = spec
			req.Instruction = "use $alpha"
			res, err := d.RunTurn(t.Context(), p, req, s)
			if err != nil || !res.Quiescent {
				t.Fatalf("RunTurn = %+v err=%v", res, err)
			}
			var deltas strings.Builder
			for _, ev := range s.events {
				if ev.Kind == "text_delta" {
					deltas.WriteString(ev.Delta)
				}
			}
			got := deltas.String()
			if tc.wantPrefix {
				if !strings.HasPrefix(got, spec.SkillPromptPrefix) || !strings.Contains(got, "use $alpha") {
					t.Fatalf("prompt missing injected skill context: %q", got)
				}
			} else if got != "use $alpha" {
				t.Fatalf("native skill runner prompt = %q, want raw instruction", got)
			}
		})
	}
}
