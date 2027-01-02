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
	Kind          json.RawMessage
	Title         json.RawMessage
	RawInput      json.RawMessage
	Locations     json.RawMessage
	Content       json.RawMessage
}

// toolCallHint is the display-only metadata observed from tool_call updates
// before a permission request. Each source field keeps its own snapshot so a
// partial update replaces only what it carries, and an explicit empty or null
// value clears that field. It never holds file bodies or raw argument objects
// and never participates in authorization.
type toolCallHint struct {
	title     string
	kind      sdk.ToolKind
	rawPaths  []string
	locations []string
	diffPaths []string
	command   string
}

func (h toolCallHint) empty() bool {
	return h.title == "" && h.kind == "" && h.command == "" &&
		len(h.rawPaths) == 0 && len(h.locations) == 0 && len(h.diffPaths) == 0
}

func (h toolCallHint) paths() []string {
	n := len(h.rawPaths) + len(h.locations) + len(h.diffPaths)
	if n == 0 {
		return nil
	}
	out := make([]string, 0, n)
	out = append(out, h.rawPaths...)
	out = append(out, h.locations...)
	out = append(out, h.diffPaths...)
	return out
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
			hint, ok := o.hints[id]
			o.client.pending.record(id, pendingToolSnapshot{
				editPaths: o.active[id],
				hint:      hint,
				hasHint:   ok,
			})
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

func decodeToolKind(raw json.RawMessage) (sdk.ToolKind, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var k sdk.ToolKind
	if json.Unmarshal(raw, &k) != nil {
		return "", true
	}
	return k, true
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
	kind, hasKind := decodeToolKind(u.Kind)
	o.rememberHint(id, u, kind, hasKind)
	if kind != "" && kind != sdk.ToolKindEdit {
		delete(o.active, id)
		return
	}
	if u.SessionUpdate == "tool_call" {
		delete(o.active, id)
	}
	if _, known := o.active[id]; !known && kind != sdk.ToolKindEdit {
		return
	}
	if o.active == nil {
		o.active = make(map[sdk.ToolCallId][]string)
	}
	if len(u.Content) > 0 || u.SessionUpdate == "tool_call" {
		var content []struct {
			Type string
			Path string
		}
		if len(u.Content) > 0 {
			_ = json.Unmarshal(u.Content, &content)
		}
		var paths []string
		for _, item := range content {
			if item.Type == "diff" {
				paths = append(paths, item.Path)
			}
		}
		o.active[id] = paths
	}
}

// rememberHint keeps the latest display-only metadata for one tool call of any
// kind. Raw input contributes only action paths and the command; locations and
// diff content are tracked as their own snapshots. Missing fields keep their
// previous value and an explicitly empty or null field clears it.
func (o *editObserver) rememberHint(id sdk.ToolCallId, u observedUpdate, kind sdk.ToolKind, hasKind bool) {
	if o.hints == nil {
		o.hints = make(map[sdk.ToolCallId]toolCallHint)
	}
	hint := o.hints[id]
	if u.SessionUpdate == "tool_call" {
		hint = toolCallHint{}
	}
	if len(u.Title) > 0 {
		var title string
		_ = json.Unmarshal(u.Title, &title)
		hint.title = strings.TrimSpace(title)
	}
	if hasKind {
		hint.kind = kind
	}
	if len(u.RawInput) > 0 {
		var paths []string
		hint.command = ""
		var raw any
		if json.Unmarshal(u.RawInput, &raw) == nil {
			if m, ok := raw.(map[string]any); ok {
				if actionPaths, valid := harness.ActionPaths(m); valid {
					paths = append(paths, actionPaths...)
				}
				hint.command = approvalCommand(m)
			}
		}
		hint.rawPaths = paths
	}
	if len(u.Locations) > 0 {
		var locs []struct{ Path string }
		_ = json.Unmarshal(u.Locations, &locs)
		var paths []string
		for _, loc := range locs {
			if loc.Path != "" {
				paths = append(paths, loc.Path)
			}
		}
		hint.locations = paths
	}
	if len(u.Content) > 0 {
		var content []struct {
			Type string
			Path string
		}
		_ = json.Unmarshal(u.Content, &content)
		var paths []string
		for _, item := range content {
			if item.Type == "diff" && item.Path != "" {
				paths = append(paths, item.Path)
			}
		}
		hint.diffPaths = paths
	}
	if hint.empty() {
		delete(o.hints, id)
	} else {
		o.hints[id] = hint
	}
}

// pendingToolSnapshot pairs the wire-ordered edit paths (for pathless edit
// requests) with display-only hints (for bare permission requests).
type pendingToolSnapshot struct {
	editPaths []string
	hint      toolCallHint
	hasHint   bool
}

// The SDK callback has a tool ID but no JSON-RPC request ID. If requests
// overlap, suppress both edit paths and hints until all callbacks for that ID
// have arrived. Even a request with no announced metadata participates in the
// overlap count.
type pendingCalls struct {
	mu   sync.Mutex
	byID map[sdk.ToolCallId]pendingCall
}

type pendingCall struct {
	count int
	snap  pendingToolSnapshot
}

func (p *pendingCalls) record(id sdk.ToolCallId, snap pendingToolSnapshot) {
	if id == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.byID == nil {
		p.byID = make(map[sdk.ToolCallId]pendingCall)
	}
	n := p.byID[id].count + 1
	if n > 1 {
		snap = pendingToolSnapshot{}
	}
	p.byID[id] = pendingCall{count: n, snap: snap}
}

func (p *pendingCalls) take(id sdk.ToolCallId) pendingToolSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.byID[id]
	if entry.count > 1 {
		entry.count--
		p.byID[id] = entry
		return pendingToolSnapshot{}
	}
	delete(p.byID, id)
	return entry.snap
}
