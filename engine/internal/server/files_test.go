package server

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestRawFileHTMLPreviewSandbox(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	files := map[string]struct{ path, mime string }{
		"index.html": {write("index.html", "<!doctype html><script>document.body.append('ok')</script>"), "text/html; charset=utf-8"},
		"page.htm":   {write("page.htm", "<p>ok</p>"), "text/html; charset=utf-8"},
		"upper.HTML": {write("upper.HTML", "<p>upper</p>"), "text/html; charset=utf-8"},
		"notes.txt":  {write("notes.txt", "plain"), "text/plain; charset=utf-8"},
	}
	svc := &fakeService{resolve: func(rel string) (string, string, int64, error) {
		f, ok := files[rel]
		if !ok {
			return "", "", 0, domain.NewError(domain.ErrCodeNotFound, "not found")
		}
		info, err := os.Stat(f.path)
		if err != nil {
			return "", "", 0, err
		}
		return f.path, f.mime, info.Size(), nil
	}}
	l := start(t, svc, Options{})
	for _, tc := range []struct {
		name, url, wantType, wantCSP, wantBody string
	}{
		{"raw html preview", "/v2/threads/t1/file?path=index.html&raw=1&preview=html", "text/html; charset=utf-8", "sandbox allow-scripts", "<script>"},
		{"files/raw html preview", "/v2/projects/p1/files/raw?path=page.htm&preview=html", "text/html; charset=utf-8", "sandbox allow-scripts", "<p>ok</p>"},
		{"uppercase extension", "/v2/projects/p1/files/raw?path=upper.HTML&preview=html", "text/html; charset=utf-8", "sandbox allow-scripts", "<p>upper</p>"},
		{"non-html ignores preview", "/v2/threads/t1/file?path=notes.txt&raw=1&preview=html", "text/plain; charset=utf-8", "sandbox", "plain"},
		{"files/raw non-html strict sandbox", "/v2/projects/p1/files/raw?path=notes.txt&preview=html", "text/plain; charset=utf-8", "sandbox", "plain"},
		{"html without preview stays strict", "/v2/threads/t1/files/raw?path=index.html", "text/html; charset=utf-8", "sandbox", "<script>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := l.do(t, l.cli(t, "GET", tc.url, ""), 200, "")
			if got := resp.Header.Get("Content-Type"); got != tc.wantType {
				t.Fatalf("Content-Type = %q, want %q", got, tc.wantType)
			}
			if got := resp.Header.Get("Content-Security-Policy"); got != tc.wantCSP {
				t.Fatalf("Content-Security-Policy = %q, want %q", got, tc.wantCSP)
			}
			if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("missing X-Content-Type-Options: nosniff")
			}
			if strings.Contains(resp.Header.Get("Content-Security-Policy"), "allow-same-origin") {
				t.Fatal("HTML preview must stay in an opaque origin")
			}
			if !strings.Contains(body, tc.wantBody) {
				t.Fatalf("body = %q, want %q", body, tc.wantBody)
			}
		})
	}
}

func TestApproveCommandRequestFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want domain.ApproveCommandInput
	}{
		{"command_parts", `{"command_parts":["pnpm","test"]}`, domain.ApproveCommandInput{ProjectID: "p1", CommandParts: []string{"pnpm", "test"}}},
		{"command fallback", `{"command":"go test ./..."}`, domain.ApproveCommandInput{ProjectID: "p1", Command: "go test ./..."}},
		{"legacy command_text", `{"command_text":"go vet ./..."}`, domain.ApproveCommandInput{ProjectID: "p1", CommandText: "go vet ./..."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got domain.ApproveCommandInput
			l := start(t, &fakeService{approved: &got}, Options{})
			l.do(t, l.cli(t, "POST", "/v2/projects/p1/approve-command", tc.body), 200, "")
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("decoded input = %+v, want %+v", got, tc.want)
			}
		})
	}
	l := start(t, &fakeService{}, Options{})
	l.do(t, l.cli(t, "POST", "/v2/projects/p1/approve-command", `{"command_parts":["pnpm","test"],"unexpected":true}`), 400, "INVALID_REQUEST")
}
