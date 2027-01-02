package acp

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
	sdk "github.com/coder/acp-go-sdk"
)

func (c *client) RequestPermission(ctx context.Context, p sdk.RequestPermissionRequest) (sdk.RequestPermissionResponse, error) {
	denied := sdk.RequestPermissionResponse{Outcome: sdk.NewRequestPermissionOutcomeCancelled()}
	if !c.bound(p.SessionId) {
		return denied, nil
	}
	snap := c.pending.take(p.ToolCall.ToolCallId)
	announced, hint, hasHint := snap.editPaths, snap.hint, snap.hasHint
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
	bare := call.Kind == nil && call.Title == nil && call.RawInput == nil && len(call.Locations) == 0 && call.Content == nil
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
		displayCmd = c.displayCommand(rawCmd)
	}
	// Some ACP bridges, such as DeepSeek Harness, send session/request_permission
	// with only a toolCallId. Fill display-only context from the tool_call update
	// observed earlier in wire order. The tier above stays classified from the
	// request itself, so a prior notification can never relax authorization.
	if bare && hasHint {
		if title == "" {
			title = hint.title
		}
		if kind == "" {
			kind = string(hint.kind)
		}
		if len(paths) == 0 {
			paths = c.hintDisplayPaths(hint.paths())
		}
		if displayCmd == "" && strings.TrimSpace(hint.command) != "" {
			displayCmd = c.displayCommand(hint.command)
		}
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
	// The persisted summary is display text too: a bridge may put the full
	// command in the title, so apply the same credential cleanup as the command.
	displayTitle := c.displayTitle(title)
	summary := cmp.Or(displayTitle, kind, "Unknown tool")
	if displayCmd != "" {
		if displayTitle == "" || displayTitle == displayCmd {
			summary = displayCmd
		} else {
			summary = displayTitle + " [cmd: " + displayCmd + "]"
		}
	}
	if len(summary) > maxApprovalSummaryBytes {
		summary = truncateUTF8Bytes(summary, maxApprovalSummaryBytes) + "…"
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
