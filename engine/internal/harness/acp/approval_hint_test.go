package acp

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	sdk "github.com/coder/acp-go-sdk"
)

func hintFixture(t *testing.T) (*client, *sink) {
	t.Helper()
	_, _, req, s, _ := fixture(t, "codex-acp", "allow")
	c := &client{req: req, sink: s, ctx: t.Context()}
	c.session.Store(new(sdk.SessionId("session")))
	return c, s
}

func observeFrames(t *testing.T, c *client, frames ...string) {
	t.Helper()
	observer := &editObserver{client: c}
	for _, frame := range frames {
		if _, err := io.WriteString(observer, frame+"\n"); err != nil {
			t.Fatal(err)
		}
	}
}

func updateFrame(session, body string) string {
	return `{"method":"session/update","params":{"sessionId":"` + session + `","update":` + body + "}}"
}

func permissionFrame(session, callID string) string {
	return `{"id":1,"method":"session/request_permission","params":{"sessionId":"` + session + `","toolCall":{"toolCallId":"` + callID + `"},"options":[{"kind":"allow_once","name":"Allow once","optionId":"once"}]}}`
}

func barePermission(id string) sdk.RequestPermissionRequest {
	return sdk.RequestPermissionRequest{
		SessionId: "session",
		ToolCall:  sdk.ToolCallUpdate{ToolCallId: sdk.ToolCallId(id)},
		Options:   []sdk.PermissionOption{{Kind: sdk.PermissionOptionKindAllowOnce, Name: "Allow once", OptionId: "once"}},
	}
}

type approvalMeta struct {
	Kind    string   `json:"kind"`
	Paths   []string `json:"paths"`
	Command string   `json:"command"`
	CallID  string   `json:"call_id"`
}

func decodeApprovalMeta(t *testing.T, payload string) approvalMeta {
	t.Helper()
	var meta approvalMeta
	if err := json.Unmarshal([]byte(payload), &meta); err != nil {
		t.Fatal(err)
	}
	return meta
}

func TestPendingToolCallHintEnrichesBarePermissionDisplay(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside", "proof.txt")
	for _, tc := range []struct {
		name        string
		update      string
		wantTier    domain.PermissionTier
		wantSummary string
		wantKind    string
		wantPaths   []string
		wantCommand string
		secretFree  []string
	}{
		{
			name:        "write outside workspace",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"write","kind":"other","status":"in_progress","rawInput":{"file_path":` + mustJSON(outside) + `,"content":"fixture-secret body","sandbox_permissions":"danger-full-access","justification":"outside target"}}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "write",
			wantKind:    "other",
			wantPaths:   []string{outside},
			secretFree:  []string{"fixture-secret", "danger-full-access", "justification", "body"},
		},
		{
			name:        "command sanitized",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"pwsh","kind":"other","status":"in_progress","rawInput":{"command":"echo fixture-secret --token mytok","description":"run"}}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "pwsh [cmd: echo [REDACTED] --token [REDACTED]]",
			wantKind:    "other",
			wantCommand: "echo [REDACTED] --token [REDACTED]",
			secretFree:  []string{"fixture-secret", "mytok"},
		},
		{
			name:        "workspace relative path",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"write","kind":"other","status":"in_progress","rawInput":{"file_path":"src/new.txt","content":"x"}}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "write",
			wantKind:    "other",
			wantPaths:   []string{"src/new.txt"},
			secretFree:  []string{"content"},
		},
		{
			name:        "secret path redacted",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"write","kind":"other","status":"in_progress","rawInput":{"file_path":"notes/fixture-secret/plan.md"}}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "write",
			wantKind:    "other",
			wantPaths:   []string{"notes/[REDACTED]/plan.md"},
			secretFree:  []string{"fixture-secret"},
		},
		{
			name:        "hint title redacted",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"show fixture-secret","kind":"other","status":"in_progress","rawInput":{"file_path":"src/a.txt"}}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "show [REDACTED]",
			wantKind:    "other",
			wantPaths:   []string{"src/a.txt"},
			secretFree:  []string{"fixture-secret"},
		},
		{
			name:        "hint title command credentials sanitized and deduplicated",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"curl --token raw-tok https://example.test","kind":"execute","status":"in_progress","rawInput":{"command":"curl --token raw-tok https://example.test"}}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "curl --token [REDACTED] https://example.test",
			wantKind:    "execute",
			wantCommand: "curl --token [REDACTED] https://example.test",
			secretFree:  []string{"raw-tok"},
		},
		{
			name:        "hint title credentials sanitized without command field",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"curl -H Authorization: Bearer bear-999 API_KEY=k999","kind":"other","status":"in_progress"}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "curl -H Authorization: Bearer [REDACTED] API_KEY=[REDACTED]",
			wantKind:    "other",
			secretFree:  []string{"bear-999", "k999"},
		},
		{
			name:        "control character path dropped",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"write","kind":"other","status":"in_progress","rawInput":{"file_path":"bad\npath"}}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "write",
			wantKind:    "other",
			secretFree:  []string{"bad"},
		},
		{
			name:        "locations and diffs supply paths",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"edit","kind":"edit","status":"in_progress","locations":[{"path":"src/a.go"}],"content":[{"type":"diff","path":"src/b.go","newText":"fixture-secret body"}]}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "edit",
			wantKind:    "edit",
			wantPaths:   []string{"src/a.go", "src/b.go"},
			secretFree:  []string{"fixture-secret", "body"},
		},
		{
			name:        "hint kind never relaxes tier",
			update:      `{"sessionUpdate":"tool_call","toolCallId":"call-1","title":"edit","kind":"edit","status":"in_progress","rawInput":{"file_path":"doc.go"}}`,
			wantTier:    domain.PermissionTierT2,
			wantSummary: "edit",
			wantKind:    "edit",
			wantPaths:   []string{"doc.go"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, s := hintFixture(t)
			observeFrames(t, c, updateFrame("session", tc.update), permissionFrame("session", "call-1"))
			reply, err := c.RequestPermission(t.Context(), barePermission("call-1"))
			if err != nil {
				t.Fatal(err)
			}
			if reply.Outcome.Selected == nil || string(reply.Outcome.Selected.OptionId) != "once" {
				t.Fatalf("outcome = %+v", reply.Outcome)
			}
			if len(s.requests) != 1 {
				t.Fatal("missing permission request")
			}
			r := <-s.requests
			if r.Tier != tc.wantTier || r.ScopeKey != "" || r.ActionSummary != tc.wantSummary {
				t.Fatalf("permission = %+v", r)
			}
			if tc.wantTier == domain.PermissionTierT2 && r.TargetPath != "" {
				t.Fatalf("hint target reached authorization: %q", r.TargetPath)
			}
			if r.CommandText != tc.wantCommand || r.CommandHash != "" {
				t.Fatalf("command = %q/%q, want %q with no hash", r.CommandText, r.CommandHash, tc.wantCommand)
			}
			meta := decodeApprovalMeta(t, r.PayloadJSON)
			if meta.Kind != tc.wantKind || !slices.Equal(meta.Paths, tc.wantPaths) || meta.Command != tc.wantCommand || meta.CallID != "call-1" {
				t.Fatalf("payload = %+v, want kind=%q paths=%v command=%q", meta, tc.wantKind, tc.wantPaths, tc.wantCommand)
			}
			for _, banned := range tc.secretFree {
				if strings.Contains(r.ActionSummary+r.PayloadJSON, banned) {
					t.Fatalf("approval leaked %q: %s / %s", banned, r.ActionSummary, r.PayloadJSON)
				}
			}
		})
	}
}

func mustJSON(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func TestBarePermissionWithoutHintKeepsGenericDisplay(t *testing.T) {
	const writeHint = `{"sessionUpdate":"tool_call","toolCallId":"call-x","title":"write","kind":"other","status":"in_progress","rawInput":{"file_path":"src/new.txt"}}`
	t.Run("no prior update", func(t *testing.T) {
		c, s := hintFixture(t)
		observeFrames(t, c, permissionFrame("session", "call-x"))
		reply, err := c.RequestPermission(t.Context(), barePermission("call-x"))
		if err != nil {
			t.Fatal(err)
		}
		if reply.Outcome.Selected == nil || string(reply.Outcome.Selected.OptionId) != "once" {
			t.Fatalf("outcome = %+v", reply.Outcome)
		}
		r := <-s.requests
		meta := decodeApprovalMeta(t, r.PayloadJSON)
		if r.Tier != domain.PermissionTierT2 || r.ScopeKey != "" || r.ActionSummary != "Unknown tool" || meta.Kind != "" || meta.Paths != nil || meta.CallID != "call-x" {
			t.Fatalf("generic permission = %+v / %+v", r, meta)
		}
	})
	t.Run("completed update clears hint", func(t *testing.T) {
		c, s := hintFixture(t)
		observeFrames(t, c, updateFrame("session", writeHint),
			updateFrame("session", `{"sessionUpdate":"tool_call_update","toolCallId":"call-x","status":"completed"}`),
			permissionFrame("session", "call-x"))
		if _, err := c.RequestPermission(t.Context(), barePermission("call-x")); err != nil {
			t.Fatal(err)
		}
		r := <-s.requests
		if r.ActionSummary != "Unknown tool" || len(decodeApprovalMeta(t, r.PayloadJSON).Paths) != 0 {
			t.Fatalf("completed call still hinted: %+v", r)
		}
	})
	t.Run("other session ignored", func(t *testing.T) {
		c, s := hintFixture(t)
		observeFrames(t, c, updateFrame("other", writeHint), permissionFrame("session", "call-x"))
		if _, err := c.RequestPermission(t.Context(), barePermission("call-x")); err != nil {
			t.Fatal(err)
		}
		r := <-s.requests
		if r.ActionSummary != "Unknown tool" {
			t.Fatalf("unbound session leaked hint: %+v", r)
		}
	})
	t.Run("overlapping requests are ambiguous", func(t *testing.T) {
		c, s := hintFixture(t)
		observeFrames(t, c, updateFrame("session", writeHint), permissionFrame("session", "call-x"), permissionFrame("session", "call-x"))
		for range 2 {
			if _, err := c.RequestPermission(t.Context(), barePermission("call-x")); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			r := <-s.requests
			if r.ActionSummary != "Unknown tool" || len(decodeApprovalMeta(t, r.PayloadJSON).Paths) != 0 {
				t.Fatalf("ambiguous hint reached approval: %+v", r)
			}
		}
	})
	t.Run("request metadata wins over hint", func(t *testing.T) {
		c, s := hintFixture(t)
		observeFrames(t, c, updateFrame("session", writeHint), permissionFrame("session", "call-x"))
		request := sdk.RequestPermissionRequest{
			SessionId: "session",
			ToolCall: sdk.ToolCallUpdate{
				ToolCallId: "call-x", Kind: sdk.Ptr(sdk.ToolKindEdit), Title: sdk.Ptr("custom"),
				RawInput: map[string]any{"file_path": "src/request.txt"},
			},
			Options: []sdk.PermissionOption{{Kind: sdk.PermissionOptionKindAllowOnce, Name: "Allow once", OptionId: "once"}},
		}
		if _, err := c.RequestPermission(t.Context(), request); err != nil {
			t.Fatal(err)
		}
		r := <-s.requests
		meta := decodeApprovalMeta(t, r.PayloadJSON)
		if r.ActionSummary != "custom" || !slices.Equal(meta.Paths, []string{"src/request.txt"}) {
			t.Fatalf("request metadata replaced by hint: %+v / %+v", r, meta)
		}
	})
}

func TestHintPartialUpdatesAndExplicitClears(t *testing.T) {
	t.Run("locations update preserves untouched diff paths", func(t *testing.T) {
		c, s := hintFixture(t)
		observeFrames(t, c,
			updateFrame("session", `{"sessionUpdate":"tool_call","toolCallId":"call-p","title":"edit","kind":"edit","status":"in_progress","locations":[{"path":"safe.go"}],"content":[{"type":"diff","path":"../outside.go","newText":"body"}]}`),
			updateFrame("session", `{"sessionUpdate":"tool_call_update","toolCallId":"call-p","locations":[{"path":"safe.go"}]}`),
			permissionFrame("session", "call-p"),
		)
		if _, err := c.RequestPermission(t.Context(), barePermission("call-p")); err != nil {
			t.Fatal(err)
		}
		r := <-s.requests
		meta := decodeApprovalMeta(t, r.PayloadJSON)
		if r.ActionSummary != "edit" || meta.Kind != "edit" || !slices.Equal(meta.Paths, []string{"safe.go", "../outside.go"}) {
			t.Fatalf("partial update dropped untouched diff path: summary=%q meta=%+v", r.ActionSummary, meta)
		}
	})

	t.Run("explicit empty content and command clear cached fields while keeping untouched fields", func(t *testing.T) {
		c, s := hintFixture(t)
		observeFrames(t, c,
			updateFrame("session", `{"sessionUpdate":"tool_call","toolCallId":"call-c","title":"shell","kind":"execute","status":"in_progress","locations":[{"path":"keep.go"}],"content":[{"type":"diff","path":"stale.go"}],"rawInput":{"command":"echo old","file_path":"stale_raw.go"}}`),
			updateFrame("session", `{"sessionUpdate":"tool_call_update","toolCallId":"call-c","content":[],"rawInput":{"command":""}}`),
			permissionFrame("session", "call-c"),
		)
		if _, err := c.RequestPermission(t.Context(), barePermission("call-c")); err != nil {
			t.Fatal(err)
		}
		r := <-s.requests
		meta := decodeApprovalMeta(t, r.PayloadJSON)
		if r.ActionSummary != "shell" || r.CommandText != "" || meta.Command != "" || !slices.Equal(meta.Paths, []string{"keep.go"}) {
			t.Fatalf("explicit clear left stale fields: summary=%q cmd=%q meta=%+v", r.ActionSummary, r.CommandText, meta)
		}
	})

	t.Run("clearing all fields removes hint completely", func(t *testing.T) {
		c, s := hintFixture(t)
		observeFrames(t, c,
			updateFrame("session", `{"sessionUpdate":"tool_call","toolCallId":"call-z","title":"write","kind":"edit","locations":[{"path":"a.go"}],"content":[{"type":"diff","path":"b.go"}],"rawInput":{"command":"echo x"}}`),
			updateFrame("session", `{"sessionUpdate":"tool_call_update","toolCallId":"call-z","title":"","kind":"","locations":[],"content":[],"rawInput":{}}`),
			permissionFrame("session", "call-z"),
		)
		if _, err := c.RequestPermission(t.Context(), barePermission("call-z")); err != nil {
			t.Fatal(err)
		}
		r := <-s.requests
		meta := decodeApprovalMeta(t, r.PayloadJSON)
		if r.ActionSummary != "Unknown tool" || meta.Kind != "" || len(meta.Paths) != 0 || meta.Command != "" {
			t.Fatalf("cleared hint persisted stale values: summary=%q meta=%+v", r.ActionSummary, meta)
		}
	})
}

func TestBarePermissionHintThroughDriver(t *testing.T) {
	for _, tc := range []struct {
		mode        string
		wantSummary string
		wantKind    string
		wantPaths   []string
	}{
		{"bare-permission", "write", "other", []string{"src/new.txt"}},
		{"bare-permission-unknown", "Unknown tool", "", nil},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			d, p, req, s, _ := fixture(t, "codex-acp", tc.mode)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			res, err := d.RunTurn(ctx, p, req, s)
			if err != nil || !res.Quiescent || res.StopReason != "end_turn" {
				t.Fatal(res, err)
			}
			if len(s.requests) != 1 {
				t.Fatal("missing permission request")
			}
			r := <-s.requests
			meta := decodeApprovalMeta(t, r.PayloadJSON)
			if r.Tier != domain.PermissionTierT2 || r.ScopeKey != "" || r.ActionSummary != tc.wantSummary ||
				meta.Kind != tc.wantKind || !slices.Equal(meta.Paths, tc.wantPaths) {
				t.Fatalf("permission = %+v / %+v", r, meta)
			}
			if strings.Contains(r.ActionSummary+r.PayloadJSON, "fixture-secret") {
				t.Fatalf("approval leaked body: %s / %s", r.ActionSummary, r.PayloadJSON)
			}
		})
	}
}
