package acp

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"sync/atomic"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
	sdk "github.com/coder/acp-go-sdk"
)

type client struct {
	req     domain.TurnRequest
	sink    domain.TurnSink
	ctx     context.Context
	abort   context.CancelCauseFunc
	session atomic.Pointer[sdk.SessionId]
}

func (c *client) bound(id sdk.SessionId) bool {
	current := c.session.Load()
	return current != nil && *current == id && c.ctx.Err() == nil
}

func (c *client) SessionUpdate(_ context.Context, n sdk.SessionNotification) error {
	if !c.bound(n.SessionId) {
		return nil
	}
	emit := func(e domain.TurnEvent) error {
		e.SessionID = string(n.SessionId)
		err := c.sink.Emit(c.ctx, e)
		if err != nil {
			c.abort(err)
		}
		return err
	}
	u := n.Update
	var id sdk.ToolCallId
	var status sdk.ToolCallStatus
	switch {
	case u.AgentMessageChunk != nil:
		if text := u.AgentMessageChunk.Content.Text; text != nil && text.Text != "" {
			return emit(domain.TurnEvent{Kind: "text_delta", Delta: text.Text})
		}
	case u.ToolCall != nil:
		call := u.ToolCall
		id, status = call.ToolCallId, call.Status
		if err := emit(domain.TurnEvent{Kind: "tool_call", CallID: string(id), Summary: cmp.Or(call.Title, string(call.Kind))}); err != nil {
			return err
		}
	case u.ToolCallUpdate != nil && u.ToolCallUpdate.Status != nil:
		id, status = u.ToolCallUpdate.ToolCallId, *u.ToolCallUpdate.Status
	}
	if status == sdk.ToolCallStatusCompleted || status == sdk.ToolCallStatusFailed {
		return emit(domain.TurnEvent{Kind: "tool_result", CallID: string(id), Summary: string(status)})
	}
	return nil
}

func (c *client) RequestPermission(ctx context.Context, p sdk.RequestPermissionRequest) (sdk.RequestPermissionResponse, error) {
	denied := sdk.RequestPermissionResponse{Outcome: sdk.NewRequestPermissionOutcomeCancelled()}
	if !c.bound(p.SessionId) || ctx.Err() != nil {
		return denied, nil
	}
	var once sdk.PermissionOptionId
	for _, option := range p.Options {
		if option.Kind == sdk.PermissionOptionKindAllowOnce {
			once = option.OptionId
			break
		}
	}
	if once == "" {
		return denied, nil
	}
	for _, option := range p.Options {
		if option.OptionId == once && option.Kind != sdk.PermissionOptionKindAllowOnce {
			return denied, nil
		}
	}
	call := p.ToolCall
	raw, ok := call.RawInput.(map[string]any)
	if !ok && call.RawInput != nil {
		return denied, nil
	}
	paths, valid := harness.ActionPaths(raw)
	if !valid {
		return denied, nil
	}
	for _, loc := range call.Locations {
		paths = append(paths, loc.Path)
	}
	for _, content := range call.Content {
		if content.Diff != nil {
			paths = append(paths, content.Diff.Path)
		}
	}
	var target string
	for _, path := range paths {
		resolved, err := pathguard.ResolveWithin(c.req.WorktreeRoot, path)
		if path == "" || err != nil {
			return denied, nil
		}
		if target == "" {
			target = resolved
		}
	}
	var kind, title string
	if call.Kind != nil {
		kind = string(*call.Kind)
	}
	if call.Title != nil {
		title = *call.Title
	}
	if len(paths) > 0 {
		raw = maps.Clone(raw)
		if raw == nil {
			raw = make(map[string]any)
		}
		raw["paths"] = paths
	}
	tier, scope, allowed := harness.ClassifyAction(c.req.WorktreeRoot, kind, title, target, raw)
	if !allowed {
		return denied, nil
	}
	// Only persist action metadata. Raw arguments can contain file bodies or credentials.
	payload, err := json.Marshal(map[string]any{"kind": kind, "paths": paths, "call_id": call.ToolCallId})
	if err != nil {
		return denied, nil
	}
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	outcome, err := c.sink.RequestPermission(wait, domain.PermissionRequest{
		Owner: c.req.Owner, RequestID: domain.NewUUIDv7(), Tier: tier, ScopeKey: scope,
		ActionSummary: cmp.Or(title, kind, "Unknown tool"), TargetPath: target, PayloadJSON: string(payload), ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	if err != nil || !outcome.Allow || wait.Err() != nil || !c.bound(p.SessionId) {
		return denied, nil
	}
	return sdk.RequestPermissionResponse{Outcome: sdk.NewRequestPermissionOutcomeSelected(once)}, nil
}

// These methods are deliberately absent from our advertised capabilities.
func (*client) ReadTextFile(context.Context, sdk.ReadTextFileRequest) (sdk.ReadTextFileResponse, error) {
	return sdk.ReadTextFileResponse{}, sdk.NewMethodNotFound("fs/read_text_file")
}
func (*client) WriteTextFile(context.Context, sdk.WriteTextFileRequest) (sdk.WriteTextFileResponse, error) {
	return sdk.WriteTextFileResponse{}, sdk.NewMethodNotFound("fs/write_text_file")
}
func (*client) CreateTerminal(context.Context, sdk.CreateTerminalRequest) (sdk.CreateTerminalResponse, error) {
	return sdk.CreateTerminalResponse{}, sdk.NewMethodNotFound("terminal/create")
}
func (*client) KillTerminal(context.Context, sdk.KillTerminalRequest) (sdk.KillTerminalResponse, error) {
	return sdk.KillTerminalResponse{}, sdk.NewMethodNotFound("terminal/kill")
}
func (*client) TerminalOutput(context.Context, sdk.TerminalOutputRequest) (sdk.TerminalOutputResponse, error) {
	return sdk.TerminalOutputResponse{}, sdk.NewMethodNotFound("terminal/output")
}
func (*client) ReleaseTerminal(context.Context, sdk.ReleaseTerminalRequest) (sdk.ReleaseTerminalResponse, error) {
	return sdk.ReleaseTerminalResponse{}, sdk.NewMethodNotFound("terminal/release")
}
func (*client) WaitForTerminalExit(context.Context, sdk.WaitForTerminalExitRequest) (sdk.WaitForTerminalExitResponse, error) {
	return sdk.WaitForTerminalExitResponse{}, sdk.NewMethodNotFound("terminal/wait_for_exit")
}
