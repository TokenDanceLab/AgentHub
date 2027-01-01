package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestThreadDetailEndpoint(t *testing.T) {
	detail := &domain.ThreadDetail{
		Thread:           domain.Thread{ThreadID: "t1", Title: "Demo", State: domain.ThreadStateActive},
		ActiveSessionRef: "session-123",
		Runs: []domain.Run{{
			RunID: "r1", ThreadID: "t1", Attempt: 1, Kind: domain.RunKindAgent, HarnessID: "h1",
			State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent,
		}},
	}
	l := start(t, &fakeService{threadDetail: detail}, Options{})
	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/threads/t1", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("content-type = %q", res.Header.Get("Content-Type"))
	}
	var got domain.ThreadDetail
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Thread.ThreadID != "t1" || got.ActiveSessionRef != "session-123" || len(got.Runs) != 1 || got.Runs[0].RunID != "r1" {
		t.Fatalf("thread detail = %+v", got)
	}
	// Missing auth stays unauthorized; unknown thread maps to 404.
	l.do(t, l.request(t, "GET", "/api/v1/threads/t1", ""), 401, "UNAUTHORIZED")
	l2 := start(t, &fakeService{threadDetailErr: domain.NewError(domain.ErrCodeNotFound, "thread not found")}, Options{})
	l2.do(t, l2.cli(t, "GET", "/api/v1/threads/missing", ""), 404, "NOT_FOUND")
}

func TestSkillsEndpoint(t *testing.T) {
	svc := &fakeService{skills: []domain.SkillSummary{{
		Name: "alpha", Description: "Alpha skill", Source: "project",
		Path: "/repo/.agents/skills/alpha/SKILL.md", UserInvocable: true, Disabled: true,
	}}}
	l := start(t, svc, Options{})
	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/skills?project_id=p1", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %v", res.Header)
	}
	var body struct {
		Skills []domain.SkillSummary `json:"skills"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Skills) != 1 || body.Skills[0].Name != "alpha" || body.Skills[0].Source != "project" || !body.Skills[0].Disabled || !body.Skills[0].UserInvocable {
		t.Fatalf("skills payload = %+v", body)
	}
	// Nil list serializes as an empty array, never null.
	empty := start(t, &fakeService{}, Options{})
	_, raw = empty.do(t, empty.cli(t, "GET", "/api/v1/skills", ""), 200, "")
	if strings.TrimSpace(raw) != `{"skills":[]}` {
		t.Fatalf("empty skills body = %q", raw)
	}
	// Service validation errors surface as domain problem responses.
	bad := start(t, &fakeService{skillsErr: domain.NewError(domain.ErrCodeNotFound, "project not found")}, Options{})
	bad.do(t, bad.cli(t, "GET", "/api/v1/skills?project_id=missing", ""), 404, "NOT_FOUND")
}

func TestThreadExportEndpoint(t *testing.T) {
	secret := "fixture-secret-export-value"
	svc := &fakeService{export: &domain.ThreadExport{
		Format:      "md",
		ContentType: "text/markdown; charset=utf-8",
		Filename:    "agenthub-demo-t1.md",
		Body:        []byte("# Demo\n\nclean transcript without " + "redactions\n"),
	}}
	l := start(t, svc, Options{})
	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/export?format=md", ""), 200, "")
	if res.Header.Get("Content-Type") != "text/markdown; charset=utf-8" ||
		res.Header.Get("Cache-Control") != "no-store" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("export headers = %v", res.Header)
	}
	if res.Header.Get("Content-Disposition") != "" {
		t.Fatalf("inline export must not force download: %q", res.Header.Get("Content-Disposition"))
	}
	if !strings.Contains(raw, "# Demo") || strings.Contains(raw, secret) {
		t.Fatalf("export body = %q", raw)
	}
	res, _ = l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/export?format=md&download=1", ""), 200, "")
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="agenthub-demo-t1.md"` {
		t.Fatalf("content-disposition = %q", got)
	}
	svc.export = &domain.ThreadExport{
		Format:      "json",
		ContentType: "application/json; charset=utf-8",
		Filename:    `agenthub-demo"evil.md`,
		Body:        []byte(`{"schema":"agenthub.thread_export.v1"}`),
	}
	res, raw = l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/export?format=json&download=1", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json; charset=utf-8" || raw != `{"schema":"agenthub.thread_export.v1"}` {
		t.Fatalf("json export = %v %q", res.Header, raw)
	}
	if disp := res.Header.Get("Content-Disposition"); strings.ContainsAny(disp, "\r\n") || strings.Contains(disp, `"evil`) {
		t.Fatalf("unsafe content-disposition = %q", disp)
	}

	svc.export = nil
	svc.exportErr = domain.NewError(domain.ErrCodeInvalidRequest, "format must be md or json")
	l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/export?format=pdf", ""), 400, "INVALID_REQUEST")
	svc.exportErr = domain.NewError(domain.ErrCodeNotFound, "thread not found")
	l.do(t, l.cli(t, "GET", "/api/v1/threads/missing/export", ""), 404, "NOT_FOUND")
}
