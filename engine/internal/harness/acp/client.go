package acp

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"maps"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
	sdk "github.com/coder/acp-go-sdk"
)

type client struct {
	req       domain.TurnRequest
	sink      domain.TurnSink
	ctx       context.Context
	abort     context.CancelCauseFunc
	session   atomic.Pointer[sdk.SessionId]
	restoreID atomic.Uint64
	restored  atomic.Bool
	// One client per prompt. Retain only announced edit paths, never file bodies.
	edits pendingEdits
}

// The SDK writes one serialized JSON-RPC frame at a time under its write
// lock. Check at that boundary as cancellation may win during encoding.
type sessionInput struct {
	client *client
	stdin  io.Writer
}

func (w sessionInput) Write(frame []byte) (int, error) {
	c := w.client
	restoring := c.req.ResumeSessionID != "" && c.session.Load() == nil
	if restoring || c.ctx.Err() != nil {
		var request struct {
			Method string
			ID     json.RawMessage
		}
		if err := json.Unmarshal(frame, &request); err != nil {
			return 0, err
		}
		switch request.Method {
		case sdk.AgentMethodSessionPrompt:
			if err := context.Cause(c.ctx); err != nil {
				return 0, err
			}
		case sdk.AgentMethodSessionLoad, sdk.AgentMethodSessionResume:
			var id uint64
			if err := json.Unmarshal(request.ID, &id); err != nil {
				return 0, err
			}
			c.restoreID.Store(id)
		}
	}
	return w.stdin.Write(frame)
}

// Missing and null results decode to the same zero value as {} in the
// typed SDK. Only the first response for the restore request can confirm it.
func (c *client) observeRestore(line []byte) {
	id := c.restoreID.Load()
	if id == 0 {
		return
	}
	var response struct {
		ID     uint64
		Method string
		Result *struct{}
	}
	if json.Unmarshal(line, &response) == nil && response.Method == "" && response.ID == id {
		c.restoreID.Store(0)
		c.restored.Store(response.Result != nil)
	}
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

func diffPaths(paths []string, content []sdk.ToolCallContent) []string {
	for _, item := range content {
		if item.Diff != nil {
			paths = append(paths, item.Diff.Path)
		}
	}
	return paths
}

func (c *client) RequestPermission(ctx context.Context, p sdk.RequestPermissionRequest) (sdk.RequestPermissionResponse, error) {
	denied := sdk.RequestPermissionResponse{Outcome: sdk.NewRequestPermissionOutcomeCancelled()}
	if !c.bound(p.SessionId) {
		return denied, nil
	}
	announced := c.edits.take(p.ToolCall.ToolCallId)
	if ctx.Err() != nil {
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
	paths = diffPaths(paths, call.Content)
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
	// Some agents announce a diff before sending a pathless edit request.
	// Validate its paths for display only, after classifying the request on
	// its own. A notification must never qualify a request for a run grant.
	if tier == domain.PermissionTierT2 && kind == string(sdk.ToolKindEdit) && len(paths) == 0 && call.Content == nil && call.Locations == nil {
		for _, path := range announced {
			if _, err := pathguard.ResolveWithin(c.req.WorktreeRoot, path); path == "" || err != nil {
				return denied, nil
			}
			paths = append(paths, path)
		}
	}
	// Only persist action metadata. Raw arguments can contain file bodies or credentials.
	// For execute-like requests, expose the redacted classified command so approvers
	// cannot be misled by a benign display title.
	displayCmd := ""
	if rawCmd, ok := raw["command"].(string); ok && strings.TrimSpace(rawCmd) != "" {
		displayCmd = sanitizeCommandForApproval(c.sink.Redact(rawCmd))
	}
	// Keep the authorization decision and the resolved target bound to the
	// original input. Only display metadata crosses the persistence boundary.
	title, kind = c.sink.Redact(title), c.sink.Redact(kind)
	for i, path := range paths {
		paths[i] = c.sink.Redact(path)
	}
	meta := map[string]any{"kind": kind, "paths": paths, "call_id": c.sink.Redact(string(call.ToolCallId))}
	if displayCmd != "" {
		meta["command"] = displayCmd
	}
	payload, err := json.Marshal(meta)
	if err != nil {
		return denied, nil
	}
	summary := cmp.Or(title, kind, "Unknown tool")
	if displayCmd != "" {
		if strings.TrimSpace(title) == "" || strings.TrimSpace(title) == displayCmd {
			summary = displayCmd
		} else {
			summary = title + " [cmd: " + displayCmd + "]"
		}
	}
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	outcome, err := c.sink.RequestPermission(wait, domain.PermissionRequest{
		Owner: c.req.Owner, RequestID: domain.NewUUIDv7(), Tier: tier, ScopeKey: scope,
		ActionSummary: summary, TargetPath: target, PayloadJSON: string(payload), ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	if err != nil || !outcome.Allow || wait.Err() != nil || !c.bound(p.SessionId) {
		return denied, nil
	}
	return sdk.RequestPermissionResponse{Outcome: sdk.NewRequestPermissionOutcomeSelected(once)}, nil
}

var (
	cmdBearerPattern = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[^\s'"]+`)
	cmdSecretAssign  = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:KEY|TOKEN|SECRET|PASSWORD|PASSWD|AUTH)[A-Z0-9_]*)=([^\s'"]+|'[^']*'|"[^"]*")`)
	cmdSecretFlag    = regexp.MustCompile(`(?i)(--?(?:api[-_]?key|token|secret|password|passwd|auth(?:orization)?)(?:=|\s+))([^\s'"]+|'[^']*'|"[^"]*")`)
)

func sanitizeCommandForApproval(raw string) string {
	s := strings.Join(strings.Fields(raw), " ")
	s = cmdBearerPattern.ReplaceAllString(s, "$1 [REDACTED]")
	s = cmdSecretAssign.ReplaceAllString(s, "$1=[REDACTED]")
	s = cmdSecretFlag.ReplaceAllString(s, "$1[REDACTED]")
	const maxRunes = 240
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes-3]) + "..."
	}
	return s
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
