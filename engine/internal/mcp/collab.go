package mcp

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// CollabClient is the narrow surface the collaboration MCP server needs. It
// deliberately excludes approval, delivery, and settings mutations.
type CollabClient interface {
	GetSnapshot(ctx context.Context, selectedThreadID string) (domain.EngineSnapshot, error)
	GetThreadDetail(ctx context.Context, threadID string) (domain.ThreadDetail, error)
	GetThreadTranscript(ctx context.Context, threadID string, beforeAttempt, limit int) (domain.ThreadTranscript, error)
	DelegateTask(ctx context.Context, in domain.DelegateTaskInput) (domain.DelegateTaskResult, error)
	ListChildDelegations(ctx context.Context, parentThreadID string) ([]domain.DelegationSummary, error)
	GetDelegationStatus(ctx context.Context, childThreadID string) (domain.DelegationSummary, error)
	SendToThread(ctx context.Context, in domain.SendToThreadInput) (domain.SendToThreadResult, error)
	CancelThreadTree(ctx context.Context, threadID string) (int, error)
}

type CollabServer struct {
	threadID string
	client   CollabClient
}

func NewCollabServer(threadID string, client CollabClient) (*CollabServer, error) {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" || client == nil {
		return nil, errors.New("mcp: thread ID and client are required")
	}
	return &CollabServer{threadID: threadID, client: client}, nil
}

var collabTools = []tool{
	{
		Name:        "list_agents",
		Description: "List enabled and available agent harnesses with their models for delegation.",
		Schema:      emptySchema(),
	},
	{
		Name:        "delegate_task",
		Description: "Delegate an independent task to a new child thread. The child starts with fresh context and zero parent history.",
		Schema: inputSchema{
			Type: "object",
			Properties: map[string]object{
				"task":         {"type": "string", "minLength": 1, "description": "Self-contained task instruction for the child agent."},
				"title":        {"type": "string", "description": "Optional short title for the child thread."},
				"harness_id":   {"type": "string", "description": "Optional harness ID from list_agents."},
				"model":        {"type": "string", "description": "Optional model ID."},
				"isolation":    {"type": "string", "enum": []string{"shared", "worktree"}, "description": "Workspace isolation. shared (default) runs in the project workspace; worktree requires a Git repository with commits."},
				"runtime_mode": {"type": "string", "enum": []string{"supervised", "auto_edit", "full_access"}, "description": "Optional runtime mode ceiling; cannot exceed the caller thread's runtime mode."},
				"auto_wakeup":  {"type": "boolean", "description": "Opt-in: when all delegated children converge, automatically wake this thread with a bounded rollup."},
			},
			Required: []string{"task"},
		},
	},
	{
		Name:        "task_status",
		Description: "Read the status, concise conclusion, and touched files of a delegated child thread.",
		Schema: inputSchema{
			Type: "object",
			Properties: map[string]object{
				"child_thread_id": {"type": "string", "minLength": 1, "description": "Delegated child thread ID."},
			},
			Required: []string{"child_thread_id"},
		},
	},
	{
		Name:        "task_cancel",
		Description: "Cancel a delegated child thread and all of its delegated descendants.",
		Schema: inputSchema{
			Type: "object",
			Properties: map[string]object{
				"child_thread_id": {"type": "string", "minLength": 1, "description": "Delegated child thread ID."},
			},
			Required: []string{"child_thread_id"},
		},
	},
	{
		Name:        "thread_read",
		Description: "Read another thread in the same project. Defaults to a clean messages view (user instructions and assistant conclusions); pass view=activity for full activity items.",
		Schema: inputSchema{
			Type: "object",
			Properties: map[string]object{
				"thread_id":      {"type": "string", "minLength": 1, "description": "Thread ID in the same project."},
				"view":           {"type": "string", "enum": []string{"messages", "activity"}, "description": "messages (default) returns user instructions and assistant conclusions; activity returns full activity items."},
				"limit":          {"type": "integer", "minimum": 1, "maximum": 100, "description": "Maximum number of turns to return."},
				"before_attempt": {"type": "integer", "minimum": 0, "description": "Return turns older than this attempt number."},
			},
			Required: []string{"thread_id"},
		},
	},
	{
		Name:        "thread_send",
		Description: "Send a message to a thread in the same project. Starts immediately when the thread is idle or queues when it is busy.",
		Schema: inputSchema{
			Type: "object",
			Properties: map[string]object{
				"thread_id":     {"type": "string", "minLength": 1, "description": "Target thread ID in the same project."},
				"message":       {"type": "string", "minLength": 1, "description": "Instruction to send."},
				"mode":          {"type": "string", "enum": []string{"auto", "queue"}, "description": "auto (default) starts when idle or queues when busy; queue always enqueues."},
				"fresh_context": {"type": "boolean", "description": "true starts a fresh context without resuming prior turns."},
				"runtime_mode":  {"type": "string", "enum": []string{"supervised", "auto_edit", "full_access"}, "description": "Optional runtime mode ceiling; cannot widen the target thread's mode."},
			},
			Required: []string{"thread_id", "message"},
		},
	},
}

type collabToolSpec struct {
	allowed  map[string]string
	required []string
}

var collabArgSpecs = map[string]collabToolSpec{
	"list_agents": {allowed: map[string]string{}},
	"delegate_task": {
		allowed:  map[string]string{"task": "string", "title": "string", "harness_id": "string", "model": "string", "isolation": "string", "runtime_mode": "string", "auto_wakeup": "boolean"},
		required: []string{"task"},
	},
	"task_status": {
		allowed:  map[string]string{"child_thread_id": "string"},
		required: []string{"child_thread_id"},
	},
	"task_cancel": {
		allowed:  map[string]string{"child_thread_id": "string"},
		required: []string{"child_thread_id"},
	},
	"thread_read": {
		allowed:  map[string]string{"thread_id": "string", "view": "string", "limit": "integer", "before_attempt": "integer"},
		required: []string{"thread_id"},
	},
	"thread_send": {
		allowed:  map[string]string{"thread_id": "string", "message": "string", "mode": "string", "fresh_context": "boolean", "runtime_mode": "string"},
		required: []string{"thread_id", "message"},
	},
}

func parseCollabArgs(raw jsontext.Value, spec collabToolSpec) (map[string]jsontext.Value, error) {
	fields := map[string]jsontext.Value{}
	if raw != nil {
		if raw.Kind() != '{' || json.Unmarshal(raw, &fields) != nil {
			return nil, errors.New("arguments must be a JSON object")
		}
	}
	for name := range fields {
		if _, ok := spec.allowed[name]; !ok {
			return nil, fmt.Errorf("unknown argument %q", name)
		}
	}
	for _, name := range spec.required {
		value, ok := fields[name]
		if !ok {
			return nil, fmt.Errorf("missing required argument %q", name)
		}
		if value.Kind() != '"' {
			return nil, fmt.Errorf("argument %q must be a string", name)
		}
		var text string
		if json.Unmarshal(value, &text) != nil || strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("required argument %q must not be blank", name)
		}
	}
	for name, kind := range spec.allowed {
		value, ok := fields[name]
		if !ok {
			continue
		}
		switch kind {
		case "string":
			var text string
			if value.Kind() != '"' || json.Unmarshal(value, &text) != nil {
				return nil, fmt.Errorf("argument %q must be a string", name)
			}
		case "integer":
			var n int
			if value.Kind() != '0' || json.Unmarshal(value, &n) != nil {
				return nil, fmt.Errorf("argument %q must be an integer", name)
			}
		case "boolean":
			if value.Kind() != 't' && value.Kind() != 'f' {
				return nil, fmt.Errorf("argument %q must be a boolean", name)
			}
			var b bool
			if json.Unmarshal(value, &b) != nil {
				return nil, fmt.Errorf("argument %q must be a boolean", name)
			}
		default:
			return nil, fmt.Errorf("argument %q has an unsupported schema", name)
		}
	}
	return fields, nil
}

func argString(fields map[string]jsontext.Value, name string) string {
	value, ok := fields[name]
	if !ok {
		return ""
	}
	var text string
	_ = json.Unmarshal(value, &text)
	return text
}

func argInt(fields map[string]jsontext.Value, name string) (int, bool) {
	value, ok := fields[name]
	if !ok {
		return 0, false
	}
	var n int
	if json.Unmarshal(value, &n) != nil {
		return 0, false
	}
	return n, true
}

func argBool(fields map[string]jsontext.Value, name string) (bool, bool) {
	value, ok := fields[name]
	if !ok {
		return false, false
	}
	var b bool
	if json.Unmarshal(value, &b) != nil {
		return false, false
	}
	return b, true
}

func (s *CollabServer) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	reader := bufio.NewReaderSize(in, maxLine+2)
	type frame struct {
		line []byte
		err  error
	}
	frames := make(chan frame, 1)
	for ctx.Err() == nil {
		go func() {
			line, err := readLine(ctx, reader)
			frames <- frame{line, err}
		}()
		select {
		case <-ctx.Done():
			if c, ok := in.(io.Closer); ok {
				_ = c.Close()
			}
			return nil
		case f := <-frames:
			if f.err == io.EOF || ctx.Err() != nil {
				return nil
			}
			if f.err != nil {
				return f.err
			}
			reply := s.handle(ctx, f.line)
			if reply == nil || ctx.Err() != nil {
				continue
			}
			data, err := json.Marshal(reply)
			if err != nil {
				return err
			}
			if err := writeFrame(ctx, out, append(data, '\n')); err != nil && ctx.Err() == nil {
				return err
			}
		}
	}
	return nil
}

func (s *CollabServer) handle(ctx context.Context, line jsontext.Value) object {
	var req struct {
		Version string         `json:"jsonrpc"`
		ID      jsontext.Value `json:"id"`
		Method  string         `json:"method"`
		Params  jsontext.Value `json:"params"`
	}
	if !line.IsValid() {
		return rpcError(nil, -32700, "Parse error")
	}
	if json.Unmarshal(line, &req) != nil || req.Version != "2.0" || req.Method == "" {
		return rpcError(nil, -32600, "Invalid Request")
	}
	if req.ID == nil {
		return nil
	}
	if req.ID.Kind() != '"' && req.ID.Kind() != '0' {
		return rpcError(nil, -32600, "Invalid Request")
	}
	if req.Params == nil {
		req.Params = jsontext.Value("{}")
	}
	if req.Params.Kind() != '{' {
		return rpcError(req.ID, -32602, "Invalid params")
	}
	var result any
	switch req.Method {
	case "initialize":
		var params struct {
			Version string `json:"protocolVersion"`
		}
		if json.Unmarshal(req.Params, &params) != nil {
			return rpcError(req.ID, -32602, "Invalid params")
		}
		if params.Version != "2024-11-05" {
			params.Version = "2025-03-26"
		}
		result = object{
			"protocolVersion": params.Version,
			"capabilities":    object{"tools": object{}},
			"serverInfo":      object{"name": "agenthub-collab-mcp", "version": "1"},
			"instructions":    "Scoped to one bound AgentHub thread and its project. Use list_agents to inspect available harnesses, delegate_task to start an isolated child thread, task_status/task_cancel to manage delegated descendants, and thread_read/thread_send to collaborate with threads in the same project. Approval and delivery are not available through this server.",
		}
	case "ping":
		result = object{}
	case "tools/list":
		result = object{"tools": collabTools}
	case "tools/call":
		return s.call(ctx, req.ID, req.Params)
	default:
		return rpcError(req.ID, -32601, "Method not found")
	}
	return success(req.ID, result)
}

func (s *CollabServer) call(ctx context.Context, id, params jsontext.Value) object {
	var p struct {
		Name      string         `json:"name"`
		Arguments jsontext.Value `json:"arguments"`
	}
	if json.Unmarshal(params, &p) != nil || p.Name == "" {
		return rpcError(id, -32602, "Invalid params")
	}
	for _, t := range collabTools {
		if t.Name != p.Name {
			continue
		}
		spec, ok := collabArgSpecs[p.Name]
		if !ok {
			break
		}
		args, err := parseCollabArgs(p.Arguments, spec)
		if err != nil {
			return rpcError(id, -32602, "Invalid tool arguments: "+err.Error())
		}
		value, err := s.invoke(ctx, p.Name, args)
		return success(id, toolResult(value, err))
	}
	return rpcError(id, -32601, "Unknown tool")
}

func (s *CollabServer) invoke(ctx context.Context, name string, args map[string]jsontext.Value) (any, error) {
	switch name {
	case "list_agents":
		return s.listAgents(ctx)
	case "delegate_task":
		return s.delegateTask(ctx, args)
	case "task_status":
		return s.taskStatus(ctx, args)
	case "task_cancel":
		return s.taskCancel(ctx, args)
	case "thread_read":
		return s.threadRead(ctx, args)
	case "thread_send":
		return s.threadSend(ctx, args)
	default:
		return nil, domain.NewError(domain.ErrCodeForbidden, "unknown tool")
	}
}

func (s *CollabServer) listAgents(ctx context.Context) (any, error) {
	snap, err := s.client.GetSnapshot(ctx, s.threadID)
	if err != nil {
		return nil, err
	}
	if snap.Selected == nil || snap.Selected.Thread.ThreadID != s.threadID {
		return nil, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	enabledIDs := snap.Environment.Settings.EnabledHarnesses
	enabled := make(map[string]bool, len(enabledIDs))
	for _, id := range enabledIDs {
		enabled[id] = true
	}
	harnesses := make([]object, 0, len(snap.Harnesses))
	for _, profile := range snap.Harnesses {
		if len(enabledIDs) > 0 && !enabled[profile.ID] {
			continue
		}
		status, hasStatus := snap.HarnessStatus[profile.ID]
		available := snap.HarnessInstalled[profile.ID]
		if hasStatus {
			available = status.Available
		}
		if !available {
			continue
		}
		entry := object{
			"id":           profile.ID,
			"display_name": cmp.Or(profile.DisplayName, profile.ID),
			"protocol":     profile.Protocol,
			"available":    true,
		}
		models := make([]object, 0, len(status.Models))
		if hasStatus {
			if status.CurrentModel != "" {
				entry["default_model"] = status.CurrentModel
			}
			for _, choice := range status.Models {
				models = append(models, object{
					"id":          choice.ID,
					"name":        choice.Name,
					"vendor":      choice.Vendor,
					"description": choice.Description,
					"group":       choice.Group,
				})
			}
			if len(status.ThoughtLevels) > 0 {
				levels := make([]object, 0, len(status.ThoughtLevels))
				for _, choice := range status.ThoughtLevels {
					levels = append(levels, object{"id": choice.ID, "name": choice.Name, "description": choice.Description})
				}
				entry["thought_levels"] = levels
				if status.CurrentThoughtLevel != "" {
					entry["default_thought_level"] = status.CurrentThoughtLevel
				}
			}
		}
		entry["models"] = models
		harnesses = append(harnesses, entry)
	}
	result := object{"thread_id": s.threadID, "harnesses": harnesses}
	if snap.Selected != nil && snap.Selected.Thread.ProjectID != "" {
		result["project_id"] = snap.Selected.Thread.ProjectID
	}
	return result, nil
}

func (s *CollabServer) callerThread(ctx context.Context) (domain.ThreadDetail, error) {
	detail, err := s.client.GetThreadDetail(ctx, s.threadID)
	if err != nil {
		return domain.ThreadDetail{}, err
	}
	if detail.Thread.ThreadID != s.threadID {
		return domain.ThreadDetail{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	return detail, nil
}

func (s *CollabServer) scopedTarget(ctx context.Context, targetID string) (domain.ThreadDetail, domain.ThreadDetail, error) {
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return domain.ThreadDetail{}, domain.ThreadDetail{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	caller, err := s.callerThread(ctx)
	if err != nil {
		return domain.ThreadDetail{}, domain.ThreadDetail{}, err
	}
	target, err := s.client.GetThreadDetail(ctx, targetID)
	if err != nil {
		return domain.ThreadDetail{}, domain.ThreadDetail{}, err
	}
	if target.Thread.ThreadID != targetID {
		return domain.ThreadDetail{}, domain.ThreadDetail{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	if target.Thread.ProjectID != caller.Thread.ProjectID {
		return domain.ThreadDetail{}, domain.ThreadDetail{}, domain.NewError(domain.ErrCodeForbidden, "thread belongs to another project")
	}
	return caller, target, nil
}

func (s *CollabServer) isDelegatedDescendant(ctx context.Context, target domain.Thread) (bool, error) {
	const maxWalk = 32
	seen := map[string]bool{target.ThreadID: true}
	cur := target
	for range maxWalk {
		if cur.OriginKind != domain.OriginKindDelegate || cur.ParentThreadID == "" {
			return false, nil
		}
		parentID := cur.ParentThreadID
		if parentID == s.threadID {
			return true, nil
		}
		if seen[parentID] {
			return false, nil
		}
		seen[parentID] = true
		parent, err := s.client.GetThreadDetail(ctx, parentID)
		if err != nil {
			if domain.HasCode(err, domain.ErrCodeNotFound) {
				return false, nil
			}
			return false, err
		}
		cur = parent.Thread
	}
	return false, nil
}

func (s *CollabServer) delegatedChild(ctx context.Context, args map[string]jsontext.Value) (domain.DelegationSummary, error) {
	childID := strings.TrimSpace(argString(args, "child_thread_id"))
	caller, target, err := s.scopedTarget(ctx, childID)
	if err != nil {
		return domain.DelegationSummary{}, err
	}
	descendant, err := s.isDelegatedDescendant(ctx, target.Thread)
	if err != nil {
		return domain.DelegationSummary{}, err
	}
	if !descendant {
		return domain.DelegationSummary{}, domain.NewError(domain.ErrCodeForbidden, "thread is not a delegated descendant of this thread")
	}
	summary, err := s.client.GetDelegationStatus(ctx, childID)
	if err != nil {
		return domain.DelegationSummary{}, err
	}
	if summary.Thread.ThreadID != childID {
		return domain.DelegationSummary{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	if summary.Thread.ProjectID != caller.Thread.ProjectID {
		return domain.DelegationSummary{}, domain.NewError(domain.ErrCodeForbidden, "thread belongs to another project")
	}
	return summary, nil
}

func (s *CollabServer) delegateTask(ctx context.Context, args map[string]jsontext.Value) (any, error) {
	autoWakeup, _ := argBool(args, "auto_wakeup")
	in := domain.DelegateTaskInput{
		ParentThreadID: s.threadID,
		Task:           argString(args, "task"),
		Title:          argString(args, "title"),
		HarnessID:      argString(args, "harness_id"),
		Model:          argString(args, "model"),
		Isolation:      argString(args, "isolation"),
		RuntimeMode:    domain.RuntimeMode(argString(args, "runtime_mode")),
		AutoWakeup:     autoWakeup,
	}
	result, err := s.client.DelegateTask(ctx, in)
	if err != nil {
		return nil, err
	}
	return object{
		"child_thread_id": result.Thread.ThreadID,
		"run_id":          result.Run.RunID,
		"title":           result.Thread.Title,
		"env_mode":        result.Thread.EnvMode,
	}, nil
}

func (s *CollabServer) taskStatus(ctx context.Context, args map[string]jsontext.Value) (any, error) {
	summary, err := s.delegatedChild(ctx, args)
	if err != nil {
		return nil, err
	}
	touched := summary.TouchedFiles
	if touched == nil {
		touched = []string{}
	}
	return object{
		"child_thread_id": summary.Thread.ThreadID,
		"work_state":      string(summary.WorkState),
		"summary":         summary.Summary,
		"touched_files":   touched,
	}, nil
}

func (s *CollabServer) taskCancel(ctx context.Context, args map[string]jsontext.Value) (any, error) {
	summary, err := s.delegatedChild(ctx, args)
	if err != nil {
		return nil, err
	}
	cancelled, err := s.client.CancelThreadTree(ctx, summary.Thread.ThreadID)
	if err != nil {
		return nil, err
	}
	return object{
		"child_thread_id": summary.Thread.ThreadID,
		"cancelled_runs":  cancelled,
	}, nil
}

func (s *CollabServer) threadRead(ctx context.Context, args map[string]jsontext.Value) (any, error) {
	targetID := strings.TrimSpace(argString(args, "thread_id"))
	view := strings.ToLower(strings.TrimSpace(argString(args, "view")))
	if view == "" {
		view = "messages"
	}
	if view != "messages" && view != "activity" {
		return nil, domain.NewError(domain.ErrCodeInvalidRequest, "view must be messages or activity")
	}
	limit := 0
	if n, ok := argInt(args, "limit"); ok {
		if n <= 0 || n > 100 {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "limit must be between 1 and 100")
		}
		limit = n
	}
	beforeAttempt := 0
	if n, ok := argInt(args, "before_attempt"); ok {
		if n < 0 {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "before_attempt must not be negative")
		}
		beforeAttempt = n
	}
	_, target, err := s.scopedTarget(ctx, targetID)
	if err != nil {
		return nil, err
	}
	transcript, err := s.client.GetThreadTranscript(ctx, targetID, beforeAttempt, limit)
	if err != nil {
		return nil, err
	}
	if transcript.ThreadID != "" && transcript.ThreadID != targetID {
		return nil, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	if view == "activity" {
		return object{
			"thread_id":    targetID,
			"view":         "activity",
			"thread":       target.Thread,
			"runs":         target.Runs,
			"queue":        target.Queue,
			"interactions": target.Interactions,
			"revisions":    target.Revisions,
			"checks":       target.Checks,
			"decisions":    target.Decisions,
			"deliveries":   target.Deliveries,
			"transcript":   transcript,
		}, nil
	}
	turns := make([]object, 0, len(transcript.Turns))
	for _, turn := range transcript.Turns {
		assistant := ""
		for _, item := range turn.Items {
			if item.Kind == domain.RunItemKindMessage && strings.TrimSpace(item.Text) != "" {
				assistant = strings.TrimSpace(item.Text)
			}
		}
		turns = append(turns, object{
			"attempt":   turn.Run.Attempt,
			"run_id":    turn.Run.RunID,
			"state":     turn.Run.State,
			"user":      turn.Run.Instruction,
			"assistant": assistant,
		})
	}
	return object{
		"thread_id":      targetID,
		"view":           "messages",
		"total_runs":     transcript.TotalRuns,
		"has_more":       transcript.HasMore,
		"oldest_attempt": transcript.OldestAttempt,
		"turns":          turns,
	}, nil
}

func (s *CollabServer) threadSend(ctx context.Context, args map[string]jsontext.Value) (any, error) {
	targetID := strings.TrimSpace(argString(args, "thread_id"))
	mode := strings.ToLower(strings.TrimSpace(argString(args, "mode")))
	if mode != "" && mode != "auto" && mode != "queue" {
		return nil, domain.NewError(domain.ErrCodeInvalidRequest, "mode must be auto or queue")
	}
	_, target, err := s.scopedTarget(ctx, targetID)
	if err != nil {
		return nil, err
	}
	in := domain.SendToThreadInput{
		ThreadID:    targetID,
		Instruction: argString(args, "message"),
		Mode:        mode,
		RuntimeMode: domain.RuntimeMode(argString(args, "runtime_mode")),
	}
	if in.RuntimeMode != "" {
		current := target.Thread.RuntimeMode
		if domain.RuntimeModeRank(current) == 0 {
			current = domain.RuntimeModeAutoEdit
		}
		if domain.RuntimeModeRank(in.RuntimeMode) == 0 {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "invalid runtime_mode")
		}
		if domain.RuntimeModeRank(in.RuntimeMode) > domain.RuntimeModeRank(current) {
			return nil, domain.NewError(domain.ErrCodeForbidden, "runtime_mode cannot be wider than the target thread's runtime_mode")
		}
	}
	if fresh, ok := argBool(args, "fresh_context"); ok {
		resume := !fresh
		in.ResumeSession = &resume
	}
	result, err := s.client.SendToThread(ctx, in)
	if err != nil {
		return nil, err
	}
	return result, nil
}
