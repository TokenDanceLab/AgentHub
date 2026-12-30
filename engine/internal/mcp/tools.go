package mcp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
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

var (
	identifier = object{"type": "string", "minLength": 1}
	digest     = object{"type": "string", "pattern": "^[0-9a-f]{64}$"}
	tools      = []tool{
		{"stage_revision", "Capture a draft revision of the bound worktree.", inputSchema{Type: "object"}},
		{"run_check", "Run a configured check template on the expected revision.", inputSchema{
			Type:       "object",
			Properties: map[string]object{"revision_id": identifier, "expected_revision_digest": digest, "check_name": identifier},
			Required:   []string{"revision_id", "expected_revision_digest", "check_name"},
		}},
		{"get_work_status", "Read the bound work, revisions, checks, decisions, delivery receipts and blockers.", inputSchema{Type: "object"}},
		{"get_revision_diff", "Read a page of the bound revision's diff. Pass next_cursor as cursor to continue.", inputSchema{
			Type:       "object",
			Properties: map[string]object{"revision_id": identifier, "content_digest": digest, "cursor": {"type": "string"}},
			Required:   []string{"revision_id", "content_digest"},
		}},
	}
)

// Arguments are flat string objects. Match the advertised field names exactly,
// including case, and distinguish omitted optional fields from explicit null.
func (schema inputSchema) parse(raw jsontext.Value) (map[string]string, bool) {
	var fields map[string]*string
	if raw != nil && (raw.Kind() != '{' || json.Unmarshal(raw, &fields) != nil) {
		return nil, false
	}
	args := make(map[string]string, len(fields))
	for name, value := range fields {
		if schema.Properties[name] == nil || value == nil {
			return nil, false
		}
		if (name == "content_digest" || name == "expected_revision_digest") && !domain.IsValidDigest(*value) {
			return nil, false
		}
		args[name] = *value
	}
	for _, name := range schema.Required {
		if strings.TrimSpace(args[name]) == "" {
			return nil, false
		}
	}
	return args, true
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
		args, ok := t.Schema.parse(p.Arguments)
		if !ok {
			return rpcError(id, -32602, "Invalid tool arguments")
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
		rev, err := s.client.CaptureRevision(ctx, s.workID)
		if err == nil && rev.WorkID != s.workID {
			return nil, domain.NewError(domain.ErrCodeNotFound, "revision not found")
		}
		return rev, err
	case "run_check":
		in := domain.StartCheckInput{
			WorkID: s.workID, RevisionID: args["revision_id"],
			ExpectedRevisionDigest: args["expected_revision_digest"], CheckName: args["check_name"],
		}
		check, err := s.client.StartCheck(ctx, in)
		if err == nil && check.RevisionID != in.RevisionID {
			return nil, domain.NewError(domain.ErrCodeNotFound, "check not found")
		}
		return check, err
	case "get_work_status", "get_revision_diff":
		snap, err := s.client.GetSnapshot(ctx, s.workID)
		if err != nil {
			return nil, err
		}
		if snap.Selected == nil || snap.Selected.Work.WorkID != s.workID {
			return nil, domain.NewError(domain.ErrCodeNotFound, "work not found")
		}
		if name == "get_work_status" {
			return status(snap.Selected, snap.CheckTemplates), nil
		}
		return s.diff(ctx, snap.Selected.Revisions, args)
	default:
		return nil, domain.NewError(domain.ErrCodeForbidden, "unknown tool")
	}
}

func (s *Server) diff(ctx context.Context, revisions []domain.Revision, args map[string]string) (domain.RevisionDiff, error) {
	req := domain.DiffRequest{
		WorkID: s.workID, RevisionID: args["revision_id"],
		ContentDigest: args["content_digest"], Cursor: args["cursor"],
	}
	// The engine may resolve the work from the revision ID alone.
	for _, rev := range revisions {
		if rev.WorkID == s.workID && rev.RevisionID == req.RevisionID {
			page, err := s.client.GetRevisionDiff(ctx, req)
			if err != nil || (page.WorkID == s.workID && page.RevisionID == req.RevisionID && page.ContentDigest == req.ContentDigest) {
				return page, err
			}
			break
		}
	}
	return domain.RevisionDiff{}, domain.NewError(domain.ErrCodeNotFound, "revision not found")
}

// Keep unrelated collections and execution details out of the model context.
// Checks and decisions carry only a revision ID, so scope those via owned IDs.
func status(d *domain.WorkDetail, templates []string) object {
	owned := make(map[string]bool, len(d.Revisions))
	var revisions []domain.Revision
	for _, r := range d.Revisions {
		if r.WorkID == d.Work.WorkID {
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
		if receipt.WorkID == d.Work.WorkID && owned[receipt.RevisionID] {
			deliveries = append(deliveries, receipt)
		}
	}
	return object{
		"work": d.Work, "revisions": revisions, "checks": checks, "decisions": decisions,
		"deliveries": deliveries, "allowed_actions": d.AllowedActions, "blockers": d.Blockers,
		"check_templates": templates,
	}
}
