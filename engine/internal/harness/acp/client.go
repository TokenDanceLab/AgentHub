package acp

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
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
	replies permissionReplies
	// One client per prompt. Retain only announced edit paths, never file bodies.
	edits pendingEdits

	toolMu        sync.Mutex
	seenCalls     map[sdk.ToolCallId]bool
	finishedCalls map[sdk.ToolCallId]bool
}

func (c *client) bound(id sdk.SessionId) bool {
	current := c.session.Load()
	return current != nil && *current == id && c.ctx.Err() == nil
}

func mapToolKind(kind sdk.ToolKind) domain.ToolKind {
	switch kind {
	case sdk.ToolKindRead:
		return domain.ToolKindRead
	case sdk.ToolKindEdit, sdk.ToolKindDelete, sdk.ToolKindMove:
		return domain.ToolKindEdit
	case sdk.ToolKindExecute:
		return domain.ToolKindExecute
	case sdk.ToolKindSearch, sdk.ToolKindFetch:
		return domain.ToolKindSearch
	default:
		return domain.ToolKindOther
	}
}

func (c *client) relativeDisplayPaths(rawPaths []string) []string {
	if len(rawPaths) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(rawPaths))
	out := make([]string, 0, min(len(rawPaths), 8))
	for _, p := range rawPaths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		display := p
		if c.req.WorkspacePath != "" && filepath.IsAbs(p) {
			if rel, err := filepath.Rel(c.req.WorkspacePath, p); err == nil && !strings.HasPrefix(rel, "..") {
				display = filepath.ToSlash(rel)
			}
		} else {
			display = filepath.ToSlash(p)
		}
		if c.sink != nil {
			display = c.sink.Redact(display)
		}
		if _, dup := seen[display]; dup {
			continue
		}
		seen[display] = struct{}{}
		out = append(out, display)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func (c *client) extractToolMetadata(rawInput any, locations []sdk.ToolCallLocation, content []sdk.ToolCallContent) (paths []string, cmd string) {
	var rawPaths []string
	if m, ok := rawInput.(map[string]any); ok {
		if p, ok := harness.ActionPaths(m); ok {
			rawPaths = append(rawPaths, p...)
		}
		for _, key := range []string{"command", "cmd", "command_line", "CommandLine"} {
			if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
				s := strings.TrimSpace(v)
				if c.sink != nil {
					s = c.sink.Redact(s)
				}
				cmd = sanitizeCommandForApproval(s)
				if len(cmd) > 240 {
					cmd = cmd[:240] + "…"
				}
				break
			}
		}
	}
	for _, loc := range locations {
		if loc.Path != "" {
			rawPaths = append(rawPaths, loc.Path)
		}
	}
	rawPaths = diffPaths(rawPaths, content)
	return c.relativeDisplayPaths(rawPaths), cmd
}

func (c *client) extractOutputPreview(content []sdk.ToolCallContent, rawOutput any) string {
	var sb strings.Builder
	for _, item := range content {
		if item.Content != nil && item.Content.Content.Text != nil {
			t := strings.TrimSpace(item.Content.Content.Text.Text)
			if t != "" {
				if sb.Len() > 0 {
					sb.WriteByte('\n')
				}
				sb.WriteString(t)
				if sb.Len() >= 2048 {
					break
				}
			}
		}
	}
	if sb.Len() == 0 && rawOutput != nil {
		if s, ok := rawOutput.(string); ok {
			sb.WriteString(strings.TrimSpace(s))
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return ""
	}
	if c.sink != nil {
		out = c.sink.Redact(out)
	}
	if len(out) > 2048 {
		out = out[:2048] + "…"
	}
	return out
}

func (c *client) markToolStarted(id sdk.ToolCallId) bool {
	if id == "" {
		return true
	}
	c.toolMu.Lock()
	defer c.toolMu.Unlock()
	if c.seenCalls == nil {
		c.seenCalls = make(map[sdk.ToolCallId]bool)
	}
	if c.seenCalls[id] {
		return false
	}
	c.seenCalls[id] = true
	return true
}

func (c *client) markToolFinished(id sdk.ToolCallId) bool {
	if id == "" {
		return true
	}
	c.toolMu.Lock()
	defer c.toolMu.Unlock()
	if c.finishedCalls == nil {
		c.finishedCalls = make(map[sdk.ToolCallId]bool)
	}
	if c.finishedCalls[id] {
		return false
	}
	c.finishedCalls[id] = true
	return true
}

func (c *client) SessionUpdate(_ context.Context, n sdk.SessionNotification) error {
	emit := func(e domain.TurnEvent) error {
		if c.sink == nil {
			return nil
		}
		e.SessionID = string(n.SessionId)
		err := c.sink.Emit(c.ctx, e)
		if err != nil {
			c.abort(err)
		}
		return err
	}
	u := n.Update
	if !c.bound(n.SessionId) {
		// New sessions have no replay history; capture commands advertised
		// before the prompt activates the session. Resumed replays stay dropped.
		if c.req.ResumeSessionID == "" && u.AvailableCommandsUpdate != nil {
			return emit(domain.TurnEvent{Kind: "available_commands", Commands: mapAvailableCommands(u.AvailableCommandsUpdate.AvailableCommands)})
		}
		return nil
	}
	var id sdk.ToolCallId
	var status sdk.ToolCallStatus
	var toolKind domain.ToolKind
	var title, command, preview string
	var paths []string
	switch {
	case u.AgentMessageChunk != nil:
		if text := u.AgentMessageChunk.Content.Text; text != nil && text.Text != "" {
			return emit(domain.TurnEvent{Kind: "text_delta", Delta: text.Text})
		}
	case u.AgentThoughtChunk != nil:
		if text := u.AgentThoughtChunk.Content.Text; text != nil && text.Text != "" {
			return emit(domain.TurnEvent{Kind: "thinking", Delta: text.Text})
		}
	case u.Plan != nil:
		return emit(domain.TurnEvent{Kind: "plan", PlanEntries: mapPlanEntries(u.Plan.Entries)})
	case u.PlanUpdate != nil && u.PlanUpdate.Plan.Items != nil:
		items := u.PlanUpdate.Plan.Items
		return emit(domain.TurnEvent{Kind: "plan", PlanID: string(items.Id), PlanEntries: mapPlanEntries(items.Entries)})
	case u.AvailableCommandsUpdate != nil:
		return emit(domain.TurnEvent{Kind: "available_commands", Commands: mapAvailableCommands(u.AvailableCommandsUpdate.AvailableCommands)})
	case u.UsageUpdate != nil:
		if usage := mapUsage(u.UsageUpdate); usage != nil {
			return emit(domain.TurnEvent{Kind: "usage", Usage: usage})
		}
	case u.ToolCall != nil:
		call := u.ToolCall
		id, status = call.ToolCallId, call.Status
		toolKind = mapToolKind(call.Kind)
		title = cmp.Or(call.Title, string(call.Kind))
		paths, command = c.extractToolMetadata(call.RawInput, call.Locations, call.Content)
		preview = c.extractOutputPreview(call.Content, call.RawOutput)
		if c.markToolStarted(id) {
			if err := emit(domain.TurnEvent{
				Kind:          "tool_call",
				CallID:        string(id),
				ToolKind:      toolKind,
				Summary:       title,
				Paths:         paths,
				Command:       command,
				Status:        domain.ToolStatusRunning,
				OutputPreview: preview,
			}); err != nil {
				return err
			}
		} else if len(paths) > 0 || command != "" || preview != "" {
			// Enrich an already-announced call with newly arrived paths/command without duplicating.
			if err := emit(domain.TurnEvent{
				Kind:          "tool_update",
				CallID:        string(id),
				ToolKind:      toolKind,
				Summary:       title,
				Paths:         paths,
				Command:       command,
				OutputPreview: preview,
			}); err != nil {
				return err
			}
		}
	case u.ToolCallUpdate != nil:
		upd := u.ToolCallUpdate
		id = upd.ToolCallId
		if upd.Status != nil {
			status = *upd.Status
		}
		if upd.Kind != nil {
			toolKind = mapToolKind(*upd.Kind)
		}
		if upd.Title != nil {
			title = *upd.Title
		}
		paths, command = c.extractToolMetadata(upd.RawInput, upd.Locations, upd.Content)
		preview = c.extractOutputPreview(upd.Content, upd.RawOutput)
		if status != sdk.ToolCallStatusCompleted && status != sdk.ToolCallStatusFailed && (title != "" || len(paths) > 0 || command != "" || preview != "") {
			if err := emit(domain.TurnEvent{
				Kind:          "tool_update",
				CallID:        string(id),
				ToolKind:      toolKind,
				Summary:       title,
				Paths:         paths,
				Command:       command,
				OutputPreview: preview,
			}); err != nil {
				return err
			}
		}
	}
	if (status == sdk.ToolCallStatusCompleted || status == sdk.ToolCallStatusFailed) && c.markToolFinished(id) {
		domStatus := domain.ToolStatusCompleted
		if status == sdk.ToolCallStatusFailed {
			domStatus = domain.ToolStatusFailed
		}
		return emit(domain.TurnEvent{
			Kind:          "tool_result",
			CallID:        string(id),
			ToolKind:      toolKind,
			Summary:       string(status),
			Paths:         paths,
			Command:       command,
			Status:        domStatus,
			OutputPreview: preview,
		})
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

const (
	maxPlanEntries = 64
	maxAgentCmd    = 128
)

func mapPlanEntries(entries []sdk.PlanEntry) []domain.PlanEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]domain.PlanEntry, 0, min(len(entries), maxPlanEntries))
	for _, entry := range entries {
		content := strings.TrimSpace(entry.Content)
		if content == "" {
			continue
		}
		out = append(out, domain.PlanEntry{
			Content:  content,
			Priority: strings.TrimSpace(string(entry.Priority)),
			Status:   strings.TrimSpace(string(entry.Status)),
		})
		if len(out) >= maxPlanEntries {
			break
		}
	}
	return out
}

func mapAvailableCommands(commands []sdk.AvailableCommand) []domain.AgentCommand {
	if len(commands) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, min(len(commands), maxAgentCmd))
	out := make([]domain.AgentCommand, 0, min(len(commands), maxAgentCmd))
	for _, command := range commands {
		name := strings.TrimSpace(strings.TrimPrefix(command.Name, "/"))
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		var hint string
		if command.Input != nil && command.Input.Unstructured != nil {
			hint = strings.TrimSpace(command.Input.Unstructured.Hint)
		}
		out = append(out, domain.AgentCommand{
			Name:        name,
			Description: strings.TrimSpace(command.Description),
			InputHint:   hint,
		})
		if len(out) >= maxAgentCmd {
			break
		}
	}
	return out
}

func mapUsage(update *sdk.SessionUsageUpdate) *domain.TokenUsage {
	if update == nil {
		return nil
	}
	usage := &domain.TokenUsage{Used: max(update.Used, 0), Size: max(update.Size, 0)}
	if cost := update.Cost; cost != nil && cost.Currency != "" && cost.Amount >= 0 {
		usage.CostAmount = cost.Amount
		usage.CostCurrency = strings.TrimSpace(cost.Currency)
	}
	if usage.Used == 0 && usage.Size == 0 && usage.CostAmount == 0 {
		return nil
	}
	return usage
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
	var kind, title string
	if call.Kind != nil {
		kind = string(*call.Kind)
	}
	if call.Title != nil {
		title = *call.Title
	}
	isReadKind := strings.EqualFold(kind, string(sdk.ToolKindRead)) || strings.EqualFold(kind, string(sdk.ToolKindSearch))
	var target string
	for _, path := range paths {
		if path == "" {
			return denied, nil
		}
		resolved, err := pathguard.ResolveWithin(c.req.WorkspacePath, path)
		if err != nil && isReadKind {
			for _, readRoot := range c.req.ReadOnlyRoots {
				if readRoot == "" {
					continue
				}
				if r, rErr := pathguard.ResolveWithin(readRoot, path); rErr == nil {
					resolved, err = r, nil
					break
				}
			}
		}
		if err != nil {
			return denied, nil
		}
		if target == "" {
			target = resolved
		}
	}
	if len(paths) > 0 {
		raw = maps.Clone(raw)
		if raw == nil {
			raw = make(map[string]any)
		}
		raw["paths"] = paths
	}
	tier, scope, allowed := harness.ClassifyActionWithReadRoots(c.req.WorkspacePath, c.req.ReadOnlyRoots, kind, title, target, raw)
	if !allowed {
		return denied, nil
	}
	// Some agents announce a diff before sending a pathless edit request.
	// Validate its paths for display only, after classifying the request on
	// its own. A notification must never qualify a request for a run grant.
	if tier == domain.PermissionTierT2 && kind == string(sdk.ToolKindEdit) && len(paths) == 0 && call.Content == nil && call.Locations == nil {
		for _, path := range announced {
			if _, err := pathguard.ResolveWithin(c.req.WorkspacePath, path); path == "" || err != nil {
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
	var commandHash string
	if tier == domain.PermissionTierT1 && strings.HasPrefix(scope, "command:") && displayCmd != "" {
		if rawCmd, ok := raw["command"].(string); ok && strings.TrimSpace(rawCmd) != "" {
			commandHash = harness.CommandHash(rawCmd)
		}
	}
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	outcome, err := c.sink.RequestPermission(wait, domain.PermissionRequest{
		Owner: c.req.Owner, ProjectID: c.req.ProjectID, RuntimeMode: c.req.RuntimeMode, RequestID: domain.NewUUIDv7(),
		Tier: tier, ScopeKey: scope, ActionSummary: summary, TargetPath: target, PayloadJSON: string(payload),
		ExpiresAt: time.Now().Add(5 * time.Minute), CommandHash: commandHash, CommandText: displayCmd,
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
