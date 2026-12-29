package httpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWorktreeRoutesRequireEdgeAuth proves the /v1/worktrees routes are wired
// behind the real localAuthMiddleware: unauthenticated requests get 401 and
// an authenticated request reaches the handler (returning a non-401 status).
func TestWorktreeRoutesRequireEdgeAuth(t *testing.T) {
	allow := t.TempDir()
	plain := filepath.Join(allow, "not-a-repo")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatalf("mkdir plain: %v", err)
	}
	handler, err := newHandlerFromConfig(Config{WorkspaceAllowlist: []string{allow}})
	if err != nil {
		t.Fatalf("newHandlerFromConfig: %v", err)
	}
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	const token = "edge-worktree-test-token"
	authed := localAuthMiddleware(mux, token, "", "")

	repoJSON := quoteJSON(plain)
	cases := []struct {
		method       string
		path         string
		body         string
		authedStatus int
	}{
		{http.MethodGet, "/v1/worktrees?repoRoot=" + plain, "", http.StatusBadRequest},
		{http.MethodPost, "/v1/worktrees", `{"repoRoot":` + repoJSON + `,"threadId":"t1"}`, http.StatusBadRequest},
		{http.MethodDelete, "/v1/worktrees", `{"repoRoot":` + repoJSON + `,"worktreePath":` + repoJSON + `}`, http.StatusBadRequest},
		{http.MethodPost, "/v1/worktrees:prune", `{"repoRoot":` + repoJSON + `}`, http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			unauthReq := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			unauthRec := httptest.NewRecorder()
			authed.ServeHTTP(unauthRec, unauthReq)
			if unauthRec.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated %s %s status = %d, want 401", tc.method, tc.path, unauthRec.Code)
			}
			if got := unauthRec.Header().Get("WWW-Authenticate"); got == "" {
				t.Fatalf("unauthenticated %s %s missing WWW-Authenticate header", tc.method, tc.path)
			}

			okReq := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			okReq.Header.Set("Authorization", "Bearer "+token)
			okRec := httptest.NewRecorder()
			authed.ServeHTTP(okRec, okReq)
			if okRec.Code != tc.authedStatus {
				t.Fatalf("authenticated %s %s status = %d, want %d (handler reached); body=%s", tc.method, tc.path, okRec.Code, tc.authedStatus, okRec.Body.String())
			}
		})
	}
}

// TestServerWiringConfiguresWorktreeManager verifies the composition root
// constructs worktree.Manager from Config.WorkspaceAllowlist. Handler creation
// is exercised directly so the test does not bind a listener.
func TestServerWiringConfiguresWorktreeManager(t *testing.T) {
	allow := t.TempDir()
	handler, err := newHandlerFromConfig(Config{WorkspaceAllowlist: []string{allow}})
	if err != nil {
		t.Fatalf("newHandlerFromConfig: %v", err)
	}
	if handler.WorktreeManager == nil {
		t.Fatal("WorktreeManager is nil after newHandlerFromConfig")
	}

	// End-to-end through the configured manager: POST /v1/worktrees must reach
	// git validation rather than failing with allowlist_empty/outside_allowlist.
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	repo := filepath.Join(allow, "demo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/worktrees", strings.NewReader(`{"repoRoot":`+quoteJSON(repo)+`,"threadId":"t1"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /v1/worktrees on non-git dir status = %d, want 400 (reached manager validation); body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error.Code != "worktree_not_git_repository" {
		t.Fatalf("error code = %q, want worktree_not_git_repository", body.Error.Code)
	}
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
