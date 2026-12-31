package acp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/coder/acp-go-sdk"
)

// This peer can overlap a permission request with the response that ends
// replay or cancellation. Both requests deliberately reuse the tool call.
func runPermissionPeer() {
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	ask := func(id string) {
		_ = out.Encode(map[string]any{"id": id, "jsonrpc": "2.0", "method": "session/request_permission",
			"params": map[string]any{"sessionId": "session", "update": "preview", "_meta": map[string]string{"padding": strings.Repeat("x", 128<<10)},
				"toolCall": map[string]any{"toolCallId": "call", "kind": "edit", "title": id, "rawInput": map[string]string{"file_path": "doc.go"}},
				"options":  []map[string]string{{"kind": "allow_once", "name": "Allow once", "optionId": "once"}}}})
	}
	var prompt json.RawMessage
	replied := map[string]bool{}
	for {
		var msg struct {
			ID     json.RawMessage
			Method string
			Result sdk.RequestPermissionResponse
		}
		if in.Decode(&msg) != nil {
			return
		}
		reply := func(id json.RawMessage, v any) {
			_ = out.Encode(map[string]any{"id": id, "jsonrpc": "2.0", "result": v})
		}
		switch msg.Method {
		case "initialize":
			reply(msg.ID, sdk.InitializeResponse{ProtocolVersion: sdk.ProtocolVersionNumber, AgentCapabilities: sdk.AgentCapabilities{LoadSession: true}})
		case "session/load":
			// The SDK ignores this malformed envelope, so it cannot owe a reply.
			_ = out.Encode(map[string]any{"id": 12, "jsonrpc": 2.0, "method": "session/request_permission"})
			ask("historical")
			reply(msg.ID, sdk.LoadSessionResponse{})
		case "session/prompt":
			if !replied["historical"] {
				os.Exit(19)
			}
			prompt = msg.ID
			ask("current")
		case "session/cancel":
			reply(prompt, sdk.PromptResponse{StopReason: sdk.StopReasonCancelled})
		case "":
			var id string
			if json.Unmarshal(msg.ID, &id) != nil || msg.Result.Outcome.Cancelled == nil {
				os.Exit(20)
			}
			replied[id] = true
			if id == "current" {
				_ = os.WriteFile("cancelled", []byte("acknowledged"), 0600)
			}
		}
	}
}

func TestReplayApprovalsEndBeforePrompt(t *testing.T) {
	d, p, req, s, _ := fixture(t, "codex-acp", "cancel")
	p.Args = []string{"permission-boundaries"}
	req.ResumeSessionID = "session"
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := d.RunTurn(ctx, p, req, s); done <- err }()
	select {
	case request := <-s.requests:
		if request.ActionSummary != "current" {
			t.Fatalf("replayed approval: %+v", request)
		}
	case err := <-done:
		t.Fatalf("peer did not receive the denial before prompt: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := d.Cancel(ctx, req.Owner); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) || len(s.requests) != 0 {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(req.WorkspacePath, "cancelled")); err != nil {
		t.Fatal("peer did not receive the pending denial")
	}
}
