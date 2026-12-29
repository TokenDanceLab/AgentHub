package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initGitTestRepo creates a temporary git repository with one commit and
// returns its symlink-resolved root. Used by the worktree REST/run tests; the
// parent temp dir is cleaned up by t.TempDir.
func initGitTestRepo(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	runGitTest(t, repo, "init", "-q", "-b", "main")
	runGitTest(t, repo, "config", "user.email", "test@example.invalid")
	runGitTest(t, repo, "config", "user.name", "Worktree API Test")
	runGitTest(t, repo, "config", "commit.gpgsign", "false")
	runGitTest(t, repo, "config", "core.autocrlf", "false")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runGitTest(t, repo, "add", "README.md")
	runGitTest(t, repo, "commit", "-q", "-m", "initial commit")
	real, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	return real
}

func runGitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// worktreeTestHandler returns a handler wired with the git repo's parent as
// the workspace allowlist and a fake executor so runs can assert the context
// workDir without spawning a subprocess.
func worktreeTestHandler(t *testing.T, allowRoots ...string) (*Handler, *fakeRunExecutor) {
	t.Helper()
	h := newTestHandler()
	executor := &fakeRunExecutor{}
	h.Executor = executor
	h.WorkspaceAllowlist = allowRoots
	h.ensureDefaults()
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	return h, executor
}

func doWorktreeJSON(t *testing.T, mux *http.ServeMux, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decodeSuccessData(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response body %q: %v", rec.Body.String(), err)
	}
	if body["code"] != "ok" {
		t.Fatalf("response envelope code = %v, want ok; body=%s", body["code"], rec.Body.String())
	}
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("response data is not an object: %#v", body["data"])
	}
	return data
}

func requireErrorCodeAndStatus(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, wantStatus, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	errObj, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatalf("error body = %#v, want error object", body)
	}
	if errObj["code"] != wantCode {
		t.Fatalf("error code = %#v, want %q; body=%s", errObj["code"], wantCode, rec.Body.String())
	}
}

// Auth middleware integration (401 without bearer, 200/4xx with bearer) is
// covered in internal/httpserver/server_worktrees_test.go through the real
// localAuthMiddleware chain.

func TestWorktreeCRUDRoundTrip(t *testing.T) {
	repo := initGitTestRepo(t)
	h, _ := worktreeTestHandler(t, filepath.Dir(repo))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	// POST /v1/worktrees -> 201 with WorktreeInfo.
	createRec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees", map[string]any{
		"repoRoot": repo,
		"threadId": "thread_crud_1",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/worktrees status = %d, want 201; body=%s", createRec.Code, createRec.Body.String())
	}
	created := decodeSuccessData(t, createRec)
	wantPath := filepath.Join(repo, ".agenthub-worktrees", "thread_crud_1")
	if created["path"] != wantPath {
		t.Fatalf("created path = %v, want %q", created["path"], wantPath)
	}
	if created["branch"] != "refs/heads/agenthub/thread-thread_crud_1" {
		t.Fatalf("created branch = %v", created["branch"])
	}
	if created["branchShort"] != "agenthub/thread-thread_crud_1" {
		t.Fatalf("created branchShort = %v", created["branchShort"])
	}
	if created["threadId"] != "thread_crud_1" {
		t.Fatalf("created threadId = %v", created["threadId"])
	}
	if created["head"] == "" || created["main"] == true {
		t.Fatalf("created worktree info = %#v", created)
	}
	if info, err := os.Stat(wantPath); err != nil || !info.IsDir() {
		t.Fatalf("worktree directory %q missing after create: %v", wantPath, err)
	}

	// GET /v1/worktrees?repoRoot=... lists main + linked worktree.
	listRec := doWorktreeJSON(t, mux, http.MethodGet, "/v1/worktrees?repoRoot="+repo, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/worktrees status = %d, want 200; body=%s", listRec.Code, listRec.Body.String())
	}
	listed := decodeSuccessData(t, listRec)
	items, ok := listed["items"].([]any)
	if !ok {
		t.Fatalf("GET /v1/worktrees items = %#v", listed["items"])
	}
	if len(items) != 2 {
		t.Fatalf("GET /v1/worktrees returned %d entries, want 2 (main + linked): %#v", len(items), items)
	}
	var sawMain, sawLinked bool
	for _, raw := range items {
		entry, _ := raw.(map[string]any)
		if entry["main"] == true {
			sawMain = true
			if entry["path"] != repo {
				t.Fatalf("main entry path = %v, want %q", entry["path"], repo)
			}
		}
		if entry["path"] == wantPath {
			sawLinked = true
			if entry["branchShort"] != "agenthub/thread-thread_crud_1" {
				t.Fatalf("linked entry branchShort = %v", entry["branchShort"])
			}
		}
	}
	if !sawMain || !sawLinked {
		t.Fatalf("GET /v1/worktrees missed main=%v linked=%v: %#v", sawMain, sawLinked, items)
	}

	// Duplicate POST -> 409 conflict (ErrAlreadyExists).
	dupRec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees", map[string]any{
		"repoRoot": repo,
		"threadId": "thread_crud_1",
	})
	requireErrorCodeAndStatus(t, dupRec, http.StatusConflict, "worktree_already_exists")

	// DELETE /v1/worktrees removes the linked worktree.
	deleteRec := doWorktreeJSON(t, mux, http.MethodDelete, "/v1/worktrees", map[string]any{
		"repoRoot":     repo,
		"worktreePath": wantPath,
	})
	if deleteRec.Code != http.StatusOK {
		t.Fatalf("DELETE /v1/worktrees status = %d, want 200; body=%s", deleteRec.Code, deleteRec.Body.String())
	}
	deleted := decodeSuccessData(t, deleteRec)
	if deleted["removed"] != true || deleted["worktreePath"] != wantPath {
		t.Fatalf("DELETE response = %#v", deleted)
	}
	if _, err := os.Stat(wantPath); !os.IsNotExist(err) {
		t.Fatalf("worktree directory still present after delete: %v", err)
	}

	// POST /v1/worktrees:prune clears a stale worktree administrative record.
	w3Rec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees", map[string]any{
		"repoRoot": repo,
		"threadId": "thread_prune_3",
	})
	if w3Rec.Code != http.StatusCreated {
		t.Fatalf("POST worktree for prune status = %d, body=%s", w3Rec.Code, w3Rec.Body.String())
	}
	w3Path := decodeSuccessData(t, w3Rec)["path"].(string)
	if err := os.RemoveAll(w3Path); err != nil {
		t.Fatalf("remove worktree dir to simulate stale entry: %v", err)
	}
	pruneRec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees:prune", map[string]any{"repoRoot": repo})
	if pruneRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/worktrees:prune status = %d, want 200; body=%s", pruneRec.Code, pruneRec.Body.String())
	}
	if data := decodeSuccessData(t, pruneRec); data["pruned"] != true {
		t.Fatalf("prune response = %#v", data)
	}
	afterPrune := decodeSuccessData(t, doWorktreeJSON(t, mux, http.MethodGet, "/v1/worktrees?repoRoot="+repo, nil))
	remaining, _ := afterPrune["items"].([]any)
	if len(remaining) != 1 {
		t.Fatalf("after prune listed %d worktrees, want only main: %#v", len(remaining), remaining)
	}
}

func TestWorktreeSecurityGuards(t *testing.T) {
	repo := initGitTestRepo(t)
	outsideRoot := t.TempDir()
	plainDir := filepath.Join(filepath.Dir(repo), "not-a-repo")
	if err := os.MkdirAll(plainDir, 0o755); err != nil {
		t.Fatalf("mkdir plain dir: %v", err)
	}
	h, _ := worktreeTestHandler(t, filepath.Dir(repo))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	t.Run("path outside allowlist rejected 403", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			method string
			path   string
			body   map[string]any
		}{
			{"POST create", http.MethodPost, "/v1/worktrees", map[string]any{"repoRoot": outsideRoot, "threadId": "t1"}},
			{"GET list", http.MethodGet, "/v1/worktrees?repoRoot=" + outsideRoot, nil},
			{"DELETE remove", http.MethodDelete, "/v1/worktrees", map[string]any{"repoRoot": outsideRoot, "worktreePath": outsideRoot}},
			{"POST prune", http.MethodPost, "/v1/worktrees:prune", map[string]any{"repoRoot": outsideRoot}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec := doWorktreeJSON(t, mux, tc.method, tc.path, tc.body)
				requireErrorCodeAndStatus(t, rec, http.StatusForbidden, "worktree_outside_allowlist")
			})
		}
	})

	t.Run("traversal threadId rejected 400", func(t *testing.T) {
		for _, id := range []string{"../evil", "..", ".", "a/b", `a\b`, "a b", ""} {
			t.Run(id, func(t *testing.T) {
				rec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees", map[string]any{
					"repoRoot": repo,
					"threadId": id,
				})
				requireErrorCodeAndStatus(t, rec, http.StatusBadRequest, "worktree_invalid_thread_id")
			})
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(repo), "evil")); !os.IsNotExist(err) {
			t.Fatalf("traversal target was created on disk: %v", err)
		}
	})

	t.Run("non-git repoRoot rejected 400", func(t *testing.T) {
		rec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees", map[string]any{
			"repoRoot": plainDir,
			"threadId": "t1",
		})
		requireErrorCodeAndStatus(t, rec, http.StatusBadRequest, "worktree_not_git_repository")
	})

	t.Run("removing main repository rejected 403", func(t *testing.T) {
		rec := doWorktreeJSON(t, mux, http.MethodDelete, "/v1/worktrees", map[string]any{
			"repoRoot":     repo,
			"worktreePath": repo,
		})
		requireErrorCodeAndStatus(t, rec, http.StatusForbidden, "worktree_main_protected")
		if info, err := os.Stat(repo); err != nil || !info.IsDir() {
			t.Fatalf("main repository disappeared after rejected delete: %v", err)
		}
	})

	t.Run("removing unmanaged path rejected 404", func(t *testing.T) {
		stray := filepath.Join(filepath.Dir(repo), "stray")
		if err := os.MkdirAll(stray, 0o755); err != nil {
			t.Fatalf("mkdir stray: %v", err)
		}
		rec := doWorktreeJSON(t, mux, http.MethodDelete, "/v1/worktrees", map[string]any{
			"repoRoot":     repo,
			"worktreePath": stray,
		})
		requireErrorCodeAndStatus(t, rec, http.StatusNotFound, "worktree_not_managed")
	})

	t.Run("removing dirty worktree without force rejected 409", func(t *testing.T) {
		createRec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees", map[string]any{
			"repoRoot": repo,
			"threadId": "thread_dirty",
		})
		if createRec.Code != http.StatusCreated {
			t.Fatalf("create dirty worktree status = %d; body=%s", createRec.Code, createRec.Body.String())
		}
		wtPath := decodeSuccessData(t, createRec)["path"].(string)
		if err := os.WriteFile(filepath.Join(wtPath, "untracked.txt"), []byte("dirty\n"), 0o644); err != nil {
			t.Fatalf("write untracked file in worktree: %v", err)
		}
		rec := doWorktreeJSON(t, mux, http.MethodDelete, "/v1/worktrees", map[string]any{
			"repoRoot":     repo,
			"worktreePath": wtPath,
			"force":        false,
		})
		requireErrorCodeAndStatus(t, rec, http.StatusConflict, "worktree_dirty")
		if _, err := os.Stat(wtPath); err != nil {
			t.Fatalf("dirty worktree was removed despite non-force refusal: %v", err)
		}
		// With force=true the dirty worktree is removed.
		forceRec := doWorktreeJSON(t, mux, http.MethodDelete, "/v1/worktrees", map[string]any{
			"repoRoot":     repo,
			"worktreePath": wtPath,
			"force":        true,
		})
		if forceRec.Code != http.StatusOK {
			t.Fatalf("force delete dirty worktree status = %d; body=%s", forceRec.Code, forceRec.Body.String())
		}
		if _, err := os.Stat(wtPath); !os.IsNotExist(err) {
			t.Fatalf("dirty worktree still present after force delete: %v", err)
		}
	})

	t.Run("empty allowlist fails closed 403", func(t *testing.T) {
		closed := newTestHandler()
		closed.ensureDefaults()
		closedMux := http.NewServeMux()
		closed.RegisterRoutes(closedMux)
		rec := doWorktreeJSON(t, closedMux, http.MethodPost, "/v1/worktrees", map[string]any{
			"repoRoot": repo,
			"threadId": "t1",
		})
		requireErrorCodeAndStatus(t, rec, http.StatusForbidden, "worktree_allowlist_empty")
	})

	t.Run("missing required fields rejected 400", func(t *testing.T) {
		requireErrorCodeAndStatus(t,
			doWorktreeJSON(t, mux, http.MethodGet, "/v1/worktrees", nil),
			http.StatusBadRequest, "bad_request")
		requireErrorCodeAndStatus(t,
			doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees", map[string]any{"threadId": "t1"}),
			http.StatusBadRequest, "bad_request")
		requireErrorCodeAndStatus(t,
			doWorktreeJSON(t, mux, http.MethodDelete, "/v1/worktrees", map[string]any{"repoRoot": repo}),
			http.StatusBadRequest, "bad_request")
		requireErrorCodeAndStatus(t,
			doWorktreeJSON(t, mux, http.MethodPost, "/v1/worktrees:prune", map[string]any{}),
			http.StatusBadRequest, "bad_request")
	})

	t.Run("method not allowed", func(t *testing.T) {
		rec := doWorktreeJSON(t, mux, http.MethodGet, "/v1/worktrees:prune", nil)
		requireErrorCodeAndStatus(t, rec, http.StatusMethodNotAllowed, "method_not_allowed")
	})
}

// TestPostRunsWorktreeIsolationProvisionsAndReusesIsolatedWorktree covers the
// opt-in worktreeIsolation flag on POST /v1/runs: the run must execute in the
// isolated consolidated worktree path, never in the main repository tree.
func TestPostRunsWorktreeIsolationProvisionsAndReusesIsolatedWorktree(t *testing.T) {
	repo := initGitTestRepo(t)
	h, executor := worktreeTestHandler(t, filepath.Dir(repo))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	body := map[string]any{
		"projectId":         "proj_local",
		"threadId":          "thread_local",
		"prompt":            "isolated run",
		"workDir":           repo,
		"worktreeIsolation": true,
	}
	rec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/runs", body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /v1/runs status = %d, want 202; body=%s", rec.Code, rec.Body.String())
	}
	data := decodeSuccessData(t, rec)
	wantWorktree := filepath.Join(repo, ".agenthub-worktrees", "thread_local")

	runID, _ := data["runId"].(string)
	if runID == "" {
		t.Fatalf("response missing runId: %#v", data)
	}
	if data["workDir"] != wantWorktree {
		t.Fatalf("response workDir = %v, want isolated worktree %q", data["workDir"], wantWorktree)
	}
	if len(executor.contexts) != 1 {
		t.Fatalf("executor contexts = %d, want 1", len(executor.contexts))
	}
	if executor.contexts[0].WorkDir != wantWorktree {
		t.Fatalf("executor context workDir = %q, want isolated worktree %q", executor.contexts[0].WorkDir, wantWorktree)
	}
	stored, ok := h.Store.GetRun(runID)
	if !ok {
		t.Fatalf("run %q not stored", runID)
	}
	if stored.WorkDir != wantWorktree {
		t.Fatalf("stored run workDir = %q, want isolated worktree %q", stored.WorkDir, wantWorktree)
	}
	if info, err := os.Stat(wantWorktree); err != nil || !info.IsDir() {
		t.Fatalf("isolated worktree directory %q missing: %v", wantWorktree, err)
	}
	// The main repository working tree must remain untouched by provisioning.
	status := runGitTest(t, repo, "status", "--porcelain")
	if status != "" && !strings.Contains(status, ".agenthub-worktrees") {
		t.Fatalf("unexpected main repo status after worktree provisioning: %q", status)
	}

	// A second run for the same thread reuses the existing managed worktree
	// instead of failing with 409 already-exists.
	h.Store.SetRunStatus(runID, "finished")
	reuseRec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/runs", body)
	if reuseRec.Code != http.StatusAccepted {
		t.Fatalf("second POST /v1/runs status = %d, want 202; body=%s", reuseRec.Code, reuseRec.Body.String())
	}
	reuseData := decodeSuccessData(t, reuseRec)
	if reuseData["workDir"] != wantWorktree {
		t.Fatalf("reused run workDir = %v, want %q", reuseData["workDir"], wantWorktree)
	}
	if executor.contexts[1].WorkDir != wantWorktree {
		t.Fatalf("reused executor context workDir = %q, want %q", executor.contexts[1].WorkDir, wantWorktree)
	}
	if secondID, _ := reuseData["runId"].(string); secondID == runID || secondID == "" {
		t.Fatalf("reused run runId = %q, want a new run distinct from %q", secondID, runID)
	}
}

// TestPostRunsWorktreeIsolationFailsClosedOnNonGitDir verifies worktreeIsolation
// never silently executes in the requested directory when it is not a git
// repository root: no run record and no executor start may occur.
func TestPostRunsWorktreeIsolationFailsClosedOnNonGitDir(t *testing.T) {
	plainRoot := t.TempDir()
	h, executor := worktreeTestHandler(t, plainRoot)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	rec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/runs", map[string]any{
		"projectId":         "proj_local",
		"threadId":          "thread_local",
		"prompt":            "must not start",
		"workDir":           plainRoot,
		"worktreeIsolation": true,
	})
	requireErrorCodeAndStatus(t, rec, http.StatusBadRequest, "worktree_not_git_repository")
	if len(executor.started) != 0 {
		t.Fatalf("executor starts = %d, want 0", len(executor.started))
	}
	if runs := h.Store.ListRuns("thread_local"); len(runs) != 0 {
		t.Fatalf("stored runs = %d, want 0 (fail closed)", len(runs))
	}
}

// TestPostRunsWorktreeIsolationFailsClosedOnMissingOrEscapingWorkDir verifies
// empty and outside-allowlist workDir are refused before any run is created.
func TestPostRunsWorktreeIsolationFailsClosedOnMissingOrEscapingWorkDir(t *testing.T) {
	repo := initGitTestRepo(t)
	h, executor := worktreeTestHandler(t, repo)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	// Missing workDir -> 400 workdir_required.
	rec := doWorktreeJSON(t, mux, http.MethodPost, "/v1/runs", map[string]any{
		"projectId":         "proj_local",
		"threadId":          "thread_local",
		"prompt":            "no workdir",
		"worktreeIsolation": true,
	})
	requireErrorCodeAndStatus(t, rec, http.StatusBadRequest, "workdir_required")

	// Outside allowlist -> 403 worktree_outside_allowlist.
	otherRepo := initGitTestRepo(t)
	rec2 := doWorktreeJSON(t, mux, http.MethodPost, "/v1/runs", map[string]any{
		"projectId":         "proj_local",
		"threadId":          "thread_local",
		"prompt":            "escape allowlist",
		"workDir":           otherRepo,
		"worktreeIsolation": true,
	})
	requireErrorCodeAndStatus(t, rec2, http.StatusForbidden, "worktree_outside_allowlist")

	// Invalid threadId for the worktree directory -> 400 invalid_thread_id.
	// The thread exists in the store so the only violation is the worktree
	// directory name derived from it ("bad id" contains a space).
	if _, err := h.Store.CreateThread("bad id", "proj_local", "Bad Worktree Name", "", "", ""); err != nil {
		t.Fatalf("CreateThread bad id: %v", err)
	}
	rec3 := doWorktreeJSON(t, mux, http.MethodPost, "/v1/runs", map[string]any{
		"projectId":         "proj_local",
		"threadId":          "bad id",
		"prompt":            "bad worktree name",
		"workDir":           repo,
		"worktreeIsolation": true,
	})
	requireErrorCodeAndStatus(t, rec3, http.StatusBadRequest, "worktree_invalid_thread_id")

	// Default false: existing callers run in the main workdir unchanged.
	// Note thread_local may now have no active run; ensure clean state first.
	if runs := h.Store.ListRuns("thread_local"); len(runs) != 0 {
		t.Fatalf("stored runs = %d, want 0 after all rejected worktreeIsolation requests", len(runs))
	}
	if len(executor.started) != 0 {
		t.Fatalf("executor starts = %d, want 0", len(executor.started))
	}

	// Explicit worktreeIsolation=false keeps legacy behavior (no worktree created).
	rec4 := doWorktreeJSON(t, mux, http.MethodPost, "/v1/runs", map[string]any{
		"projectId":         "proj_local",
		"threadId":          "thread_local",
		"prompt":            "legacy",
		"workDir":           repo,
		"worktreeIsolation": false,
	})
	if rec4.Code != http.StatusAccepted {
		t.Fatalf("legacy POST /v1/runs status = %d, want 202; body=%s", rec4.Code, rec4.Body.String())
	}
	if executor.contexts[0].WorkDir != repo {
		t.Fatalf("legacy executor workDir = %q, want main repo %q", executor.contexts[0].WorkDir, repo)
	}
	if _, err := os.Stat(filepath.Join(repo, ".agenthub-worktrees", "thread_local")); !os.IsNotExist(err) {
		t.Fatalf("legacy run created a worktree unexpectedly: %v", err)
	}
}

func TestWorktreeRoutesRegisterOnMuxAndRejectMalformedJSON(t *testing.T) {
	h := newTestHandler()
	h.ensureDefaults()
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/v1/worktrees", "{not-json"},
		{http.MethodDelete, "/v1/worktrees", "{not-json"},
		{http.MethodPost, "/v1/worktrees:prune", "{not-json"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s %s malformed JSON status = %d, want 400; body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Unknown worktree sub-path is 404, not a panic.
	req := httptest.NewRequest(http.MethodGet, "/v1/worktrees/nope", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /v1/worktrees/nope status = %d, want 404", rec.Code)
	}
}
