package acp

import (
	"cmp"
	"context"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	sdk "github.com/coder/acp-go-sdk"
)

// Approval card display bounds. Paths and commands are redacted, then cut.
const (
	maxApprovalPathBytes    = 512
	maxApprovalCmdBytes     = 240
	maxApprovalSummaryBytes = 480
)

// truncateUTF8Bytes returns the longest prefix of s that fits in limit bytes
// without splitting a UTF-8 rune.
func truncateUTF8Bytes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	end := limit
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

type client struct {
	req     domain.TurnRequest
	sink    domain.TurnSink
	ctx     context.Context
	abort   context.CancelCauseFunc
	session atomic.Pointer[sdk.SessionId]
	replies permissionReplies
	// One client per prompt. Tracks wire-ordered edit paths and display-only
	// tool hints observed before permission requests. Never holds file bodies
	// or participates in authorization.
	pending pendingCalls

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
		if len(display) > maxApprovalPathBytes {
			display = truncateUTF8Bytes(display, maxApprovalPathBytes) + "…"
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

// hintDisplayPaths adapts paths observed on an earlier tool_call update for
// the approval card. Such a notification may name targets outside the
// workspace, so these paths are redacted and bounded but never resolved or
// used for classification. Multi-line or control-character paths are dropped.
func (c *client) hintDisplayPaths(rawPaths []string) []string {
	clean := make([]string, 0, len(rawPaths))
	for _, p := range rawPaths {
		if strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			continue
		}
		clean = append(clean, p)
	}
	return c.relativeDisplayPaths(clean)
}

func approvalCommand(rawInput any) string {
	m, ok := rawInput.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"command", "cmd", "command_line", "CommandLine"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// approvalDisplayText redacts registered runtime secrets, then removes
// credential-shaped command arguments and bounds the result. Tool names and
// titles may embed a full command (for example "curl --token ..."), so every
// display string goes through the same cleanup as the command field.
func (c *client) approvalDisplayText(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if c.sink != nil {
		s = c.sink.Redact(s)
	}
	cleaned := sanitizeCommandForApproval(s)
	if len(cleaned) > maxApprovalCmdBytes {
		cleaned = truncateUTF8Bytes(cleaned, maxApprovalCmdBytes) + "…"
	}
	return cleaned
}

func (c *client) displayCommand(raw string) string {
	return c.approvalDisplayText(raw)
}

func (c *client) displayTitle(raw string) string {
	return c.approvalDisplayText(raw)
}

func (c *client) extractToolMetadata(rawInput any, locations []sdk.ToolCallLocation, content []sdk.ToolCallContent) (paths []string, cmd string) {
	var rawPaths []string
	if m, ok := rawInput.(map[string]any); ok {
		if p, ok := harness.ActionPaths(m); ok {
			rawPaths = append(rawPaths, p...)
		}
	}
	cmd = c.displayCommand(approvalCommand(rawInput))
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
		out = truncateUTF8Bytes(out, 2048) + "…"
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
