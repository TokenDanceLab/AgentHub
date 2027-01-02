package acp

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"

	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	sdk "github.com/coder/acp-go-sdk"
)

// The SDK dispatches permission requests concurrently with queued updates.
// Observe the original line order so the display uses the last diff before
// the request, even if a handler runs late. Never change the stream or the
// authorization inputs. Track each permission before dispatch, including
// during replay. Only the SDK's reader goroutine writes the edit index.
type editObserver struct {
	client  *client
	partial []byte
	active  map[sdk.ToolCallId][]string
	hints   map[sdk.ToolCallId]toolCallHint
}

type observedUpdate struct {
	SessionUpdate string
	ToolCallId    sdk.ToolCallId
	Status        sdk.ToolCallStatus
	Kind          sdk.ToolKind
	Title         string
	RawInput      json.RawMessage
	Locations     []struct{ Path string }
	Content       []struct {
		Type string
		Path string
	}
}

// toolCallHint is the display-only metadata observed from tool_call updates
// before a permission request. It never holds file bodies or raw argument
// objects and never participates in authorization.
type toolCallHint struct {
	title    string
	kind     sdk.ToolKind
	rawPaths []string
	command  string
}

func (o *editObserver) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		line, rest, ok := bytes.Cut(p, []byte{'\n'})
		if !ok {
			o.partial = append(o.partial, line...)
			break
		}
		if o.partial != nil {
			line = append(o.partial, line...)
			o.partial = nil
		}
		o.observe(line)
		p = rest
	}
	return n, nil
}

func (o *editObserver) observe(line []byte) {
	// Track requests using the same envelope types as the SDK. Extra fields
	// in permission params must not be interpreted as a session update.
	var frame struct {
		JSONRPC string
		ID      json.RawMessage
		Method  string
		Params  json.RawMessage
		Error   *sdk.RequestError
	}
	if json.Unmarshal(line, &frame) != nil {
		return
	}
	switch frame.Method {
	case sdk.ClientMethodSessionRequestPermission:
		o.client.replies.expect(frame.ID)
		var p struct {
			SessionId sdk.SessionId
			ToolCall  struct{ ToolCallId sdk.ToolCallId }
		}
		if json.Unmarshal(frame.Params, &p) == nil && o.client.bound(p.SessionId) {
			id := p.ToolCall.ToolCallId
			o.client.edits.record(id, o.active[id])
			hint, ok := o.hints[id]
			o.client.hints.record(id, hint, ok)
		}
	case sdk.ClientMethodSessionUpdate:
		// Read only routing, display and path fields. Do not retain diff bodies
		// or raw input.
		var p struct {
			SessionId sdk.SessionId
			Update    observedUpdate
		}
		if json.Unmarshal(frame.Params, &p) != nil || !o.client.bound(p.SessionId) {
			return
		}
		o.observeUpdate(p.Update)
	}
}

func (o *editObserver) observeUpdate(u observedUpdate) {
	id := u.ToolCallId
	if id == "" || (u.SessionUpdate != "tool_call" && u.SessionUpdate != "tool_call_update") {
		return
	}
	if u.Status == sdk.ToolCallStatusCompleted || u.Status == sdk.ToolCallStatusFailed {
		delete(o.active, id)
		delete(o.hints, id)
		return
	}
	o.rememberHint(id, u)
	if u.Kind != "" && u.Kind != sdk.ToolKindEdit {
		delete(o.active, id)
		return
	}
	if u.SessionUpdate == "tool_call" {
		delete(o.active, id)
	}
	if _, known := o.active[id]; !known && u.Kind != sdk.ToolKindEdit {
		return
	}
	if o.active == nil {
		o.active = make(map[sdk.ToolCallId][]string)
	}
	if u.Content != nil || u.SessionUpdate == "tool_call" {
		var paths []string
		for _, item := range u.Content {
			if item.Type == "diff" {
				paths = append(paths, item.Path)
			}
		}
		o.active[id] = paths
	}
}

// rememberHint keeps the latest display-only metadata for one tool call of any
// kind. Only the tool name, kind, action paths and command are read from raw
// input; file bodies and unrelated arguments are discarded immediately.
func (o *editObserver) rememberHint(id sdk.ToolCallId, u observedUpdate) {
	if o.hints == nil {
		o.hints = make(map[sdk.ToolCallId]toolCallHint)
	}
	hint := o.hints[id]
	if u.SessionUpdate == "tool_call" {
		hint = toolCallHint{}
	}
	if title := strings.TrimSpace(u.Title); title != "" {
		hint.title = title
	}
	if u.Kind != "" {
		hint.kind = u.Kind
	}
	var paths []string
	if len(u.RawInput) > 0 && string(u.RawInput) != "null" {
		var raw any
		if json.Unmarshal(u.RawInput, &raw) == nil {
			if m, ok := raw.(map[string]any); ok {
				if actionPaths, valid := harness.ActionPaths(m); valid {
					paths = append(paths, actionPaths...)
				}
				if cmd := approvalCommand(m); cmd != "" {
					hint.command = cmd
				}
			}
		}
	}
	for _, loc := range u.Locations {
		if loc.Path != "" {
			paths = append(paths, loc.Path)
		}
	}
	for _, item := range u.Content {
		if item.Type == "diff" && item.Path != "" {
			paths = append(paths, item.Path)
		}
	}
	if len(paths) > 0 {
		hint.rawPaths = paths
	}
	if hint.title != "" || hint.kind != "" || len(hint.rawPaths) > 0 || hint.command != "" {
		o.hints[id] = hint
	}
}

// The SDK callback has a tool ID but no JSON-RPC request ID. If requests
// overlap, suppress the hint until all callbacks for that ID have arrived.
// Even a request with no announced path must participate in this count.
type pendingEdits struct {
	mu   sync.Mutex
	byID map[sdk.ToolCallId]pendingEdit
}

type pendingEdit struct {
	count int
	paths []string
}

func (p *pendingEdits) record(id sdk.ToolCallId, paths []string) {
	if id == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.byID == nil {
		p.byID = make(map[sdk.ToolCallId]pendingEdit)
	}
	n := p.byID[id].count + 1
	if n > 1 {
		paths = nil
	}
	p.byID[id] = pendingEdit{count: n, paths: paths}
}

func (p *pendingEdits) take(id sdk.ToolCallId) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.byID[id]
	if entry.count > 1 {
		entry.count--
		p.byID[id] = entry
		return nil
	}
	delete(p.byID, id)
	return entry.paths
}

// pendingHints binds observed tool_call metadata to permission callbacks in
// wire order. Overlapping requests for one tool call are ambiguous and get no
// hint, matching pendingEdits.
type pendingHints struct {
	mu   sync.Mutex
	byID map[sdk.ToolCallId]pendingHint
}

type pendingHint struct {
	count   int
	hint    toolCallHint
	hasHint bool
}

func (p *pendingHints) record(id sdk.ToolCallId, hint toolCallHint, ok bool) {
	if id == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.byID == nil {
		p.byID = make(map[sdk.ToolCallId]pendingHint)
	}
	n := p.byID[id].count + 1
	if n > 1 {
		hint, ok = toolCallHint{}, false
	}
	p.byID[id] = pendingHint{count: n, hint: hint, hasHint: ok}
}

func (p *pendingHints) take(id sdk.ToolCallId) (toolCallHint, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.byID[id]
	if entry.count > 1 {
		entry.count--
		p.byID[id] = entry
		return toolCallHint{}, false
	}
	delete(p.byID, id)
	return entry.hint, entry.hasHint
}
