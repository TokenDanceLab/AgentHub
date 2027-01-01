package mcp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type tool struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Schema      inputSchema `json:"inputSchema"`
}

type inputSchema struct {
	Type                 string            `json:"type"`
	Properties           map[string]object `json:"properties"`
	Required             []string          `json:"required,omitempty"`
	AdditionalProperties bool              `json:"additionalProperties"`
}

func revisionIDProperty() object {
	return object{"type": "string", "minLength": 1, "description": "Revision ID belonging to the bound thread."}
}

func digestProperty() object {
	return object{"type": "string", "pattern": "^[0-9a-f]{64}$", "description": "Content digest of that revision (64 lowercase hex characters)."}
}

func emptySchema() inputSchema {
	return inputSchema{Type: "object", Properties: map[string]object{}}
}

var tools = []tool{
	{
		Name:        "stage_revision",
		Description: "Capture an immutable draft revision of the bound thread's current worktree.",
		Schema:      emptySchema(),
	},
	{
		Name:        "run_check",
		Description: "Start a configured check template against a revision of the bound thread.",
		Schema: inputSchema{
			Type: "object",
			Properties: map[string]object{
				"revision_id":              revisionIDProperty(),
				"expected_revision_digest": digestProperty(),
				"check_name":               {"type": "string", "minLength": 1, "description": "Check template name from check_templates."},
			},
			Required: []string{"revision_id", "expected_revision_digest", "check_name"},
		},
	},
	{
		Name:        "get_thread_status",
		Description: "Read the bound thread with its revisions, checks, decisions, delivery receipts, allowed actions and blockers.",
		Schema:      emptySchema(),
	},
	{
		Name:        "get_revision_diff",
		Description: "Read one page of a bound revision's diff. Pass next_cursor as cursor to continue.",
		Schema: inputSchema{
			Type: "object",
			Properties: map[string]object{
				"revision_id":    revisionIDProperty(),
				"content_digest": digestProperty(),
				"cursor":         {"type": "string", "description": "Opaque next_cursor returned by the previous page."},
			},
			Required: []string{"revision_id", "content_digest"},
		},
	},
}

func (schema inputSchema) parse(raw jsontext.Value) (map[string]string, error) {
	fields := map[string]any{}
	if raw != nil {
		if raw.Kind() != '{' || json.Unmarshal(raw, &fields) != nil {
			return nil, errors.New("arguments must be a JSON object")
		}
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	args := make(map[string]string, len(fields))
	for _, name := range names {
		if schema.Properties[name] == nil {
			return nil, fmt.Errorf("unknown argument %q", name)
		}
		value, ok := fields[name].(string)
		if !ok {
			return nil, fmt.Errorf("argument %q must be a string", name)
		}
		args[name] = value
	}
	for _, name := range schema.Required {
		value, ok := args[name]
		if !ok {
			return nil, fmt.Errorf("missing required argument %q", name)
		}
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("required argument %q must not be blank", name)
		}
	}
	for _, name := range []string{"content_digest", "expected_revision_digest"} {
		if value, ok := args[name]; ok && !domain.IsValidDigest(value) {
			return nil, fmt.Errorf("argument %q must be a 64-character lowercase hex digest", name)
		}
	}
	return args, nil
}

func (s *Server) call(ctx context.Context, id, params jsontext.Value) object {
	var p struct {
		Name      string         `json:"name"`
		Arguments jsontext.Value `json:"arguments"`
	}
	if json.Unmarshal(params, &p) != nil || p.Name == "" {
		return rpcError(id, -32602, "Invalid params")
	}
	for _, t := range tools {
		if t.Name != p.Name {
			continue
		}
		args, err := t.Schema.parse(p.Arguments)
		if err != nil {
			return rpcError(id, -32602, "Invalid tool arguments: "+err.Error())
		}
		value, err := s.invoke(ctx, p.Name, args)
		return success(id, toolResult(value, err))
	}
	return rpcError(id, -32601, "Unknown tool")
}

func toolResult(value any, err error) object {
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) && de != nil {
			value = object{"code": de.Code, "message": de.Message, "details": de.Details}
		} else {
			value = object{"code": "INTERNAL_ERROR", "message": "Internal error"}
		}
	}
	data, marshalErr := json.Marshal(value)
	if marshalErr != nil {
		data = []byte(`{"code":"INTERNAL_ERROR","message":"Internal error"}`)
	}
	return object{
		"content": []object{{"type": "text", "text": string(data)}},
		"isError": err != nil || marshalErr != nil,
	}
}

func (s *Server) invoke(ctx context.Context, name string, args map[string]string) (any, error) {
	switch name {
	case "stage_revision":
		rev, err := s.client.CaptureRevision(ctx, s.threadID)
		if err == nil && rev.ThreadID != s.threadID {
			return nil, domain.NewError(domain.ErrCodeNotFound, "revision not found")
		}
		return rev, err
	case "run_check":
		in := domain.StartCheckInput{
			ThreadID: s.threadID, RevisionID: args["revision_id"],
			ExpectedRevisionDigest: args["expected_revision_digest"], CheckName: args["check_name"],
		}
		check, err := s.client.StartCheck(ctx, in)
		if err == nil && check.RevisionID != in.RevisionID {
			return nil, domain.NewError(domain.ErrCodeNotFound, "check not found")
		}
		return check, err
	case "get_thread_status", "get_revision_diff":
		snap, err := s.client.GetSnapshot(ctx, s.threadID)
		if err != nil {
			return nil, err
		}
		if snap.Selected == nil || snap.Selected.Thread.ThreadID != s.threadID {
			return nil, domain.NewError(domain.ErrCodeNotFound, "thread not found")
		}
		if name == "get_thread_status" {
			return status(snap.Selected, snap.CheckTemplates), nil
		}
		return s.diff(ctx, snap.Selected.Revisions, args)
	default:
		return nil, domain.NewError(domain.ErrCodeForbidden, "unknown tool")
	}
}

func (s *Server) diff(ctx context.Context, revisions []domain.Revision, args map[string]string) (domain.RevisionDiff, error) {
	req := domain.DiffRequest{
		ThreadID: s.threadID, RevisionID: args["revision_id"],
		ContentDigest: args["content_digest"], Cursor: args["cursor"],
	}
	for _, rev := range revisions {
		if rev.ThreadID == s.threadID && rev.RevisionID == req.RevisionID {
			page, err := s.client.GetRevisionDiff(ctx, req)
			if err != nil || (page.ThreadID == s.threadID && page.RevisionID == req.RevisionID && page.ContentDigest == req.ContentDigest) {
				return page, err
			}
			break
		}
	}
	return domain.RevisionDiff{}, domain.NewError(domain.ErrCodeNotFound, "revision not found")
}

func status(d *domain.ThreadDetail, templates []string) object {
	owned := make(map[string]bool, len(d.Revisions))
	var revisions []domain.Revision
	for _, r := range d.Revisions {
		if r.ThreadID == d.Thread.ThreadID {
			owned[r.RevisionID] = true
			revisions = append(revisions, r)
		}
	}
	var checks []domain.Check
	for _, c := range d.Checks {
		if owned[c.RevisionID] {
			checks = append(checks, c)
		}
	}
	var decisions []domain.Decision
	for _, v := range d.Decisions {
		if owned[v.RevisionID] {
			decisions = append(decisions, v)
		}
	}
	var deliveries []domain.Delivery
	for _, receipt := range d.Deliveries {
		if receipt.ThreadID == d.Thread.ThreadID && owned[receipt.RevisionID] {
			deliveries = append(deliveries, receipt)
		}
	}
	return object{
		"thread": d.Thread, "revisions": revisions, "checks": checks, "decisions": decisions,
		"deliveries": deliveries, "allowed_actions": d.AllowedActions, "blockers": d.Blockers,
		"check_templates": templates,
	}
}
