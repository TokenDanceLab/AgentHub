package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type cliRequestRecord struct {
	method string
	uri    string
	body   []byte
}

func readRequestRecord(r *http.Request) cliRequestRecord {
	body, _ := io.ReadAll(r.Body)
	return cliRequestRecord{method: r.Method, uri: r.RequestURI, body: body}
}

func jsonReply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func newMockEngine(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, runtimeForServer(srv))
	return dir
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(t.Context(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRunCLIPayloadsRegistrationAndHarnessDefault(t *testing.T) {
	var mu sync.Mutex
	var records []cliRequestRecord
	var installed map[string]bool
	var snapshotCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := readRequestRecord(r)
		mu.Lock()
		records = append(records, rec)
		mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects":
			jsonReply(w, http.StatusCreated, domain.Project{ProjectID: "proj-1", Name: "demo", WorkspaceRoot: "x"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/snapshot":
			mu.Lock()
			snapshotCalls++
			snapshot := installed
			mu.Unlock()
			jsonReply(w, http.StatusOK, domain.EngineSnapshot{
				Harnesses:        []domain.HarnessProfile{{ID: "missing"}, {ID: "ready"}},
				HarnessInstalled: snapshot,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/threads":
			jsonReply(w, http.StatusCreated, createThreadResponse{
				Thread: domain.Thread{ThreadID: "t1"},
				Run:    &domain.Run{RunID: "r1", ThreadID: "t1", State: domain.RunStateRunning, HarnessID: "h1"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	writeRuntimeFile(t, dir, runtimeForServer(srv))

	drain := func() []cliRequestRecord {
		mu.Lock()
		defer mu.Unlock()
		out := records
		records = nil
		return out
	}
	setInstalled := func(value map[string]bool) {
		mu.Lock()
		defer mu.Unlock()
		installed = value
	}
	decodeCreate := func(t *testing.T, rec cliRequestRecord) domain.CreateThreadInput {
		t.Helper()
		if rec.method != http.MethodPost || rec.uri != "/api/v1/threads" {
			t.Fatalf("unexpected request %s %s", rec.method, rec.uri)
		}
		var in domain.CreateThreadInput
		if err := json.Unmarshal(rec.body, &in); err != nil {
			t.Fatal(err)
		}
		return in
	}

	t.Run("directory positional registers project and posts thread", func(t *testing.T) {
		projectDir := filepath.Join(t.TempDir(), "workspace")
		code, out, errOut := runCLI(t, "run", projectDir, "fix the tests",
			"--data-dir", dir, "--harness", "h1", "--model", "m1", "--effort", "high",
			"--env-mode", "worktree", "--runtime-mode", "supervised", "--title", "My title", "--json")
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d stderr=%q", code, errOut)
		}
		var parsed createThreadResponse
		if err := json.Unmarshal([]byte(out), &parsed); err != nil || parsed.Thread.ThreadID != "t1" || parsed.Run == nil || parsed.Run.RunID != "r1" {
			t.Fatalf("unexpected json stdout: %q (%v)", out, err)
		}
		reqs := drain()
		if len(reqs) != 2 {
			t.Fatalf("expected project + thread requests, got %+v", reqs)
		}
		var reg domain.RegisterProjectInput
		if reqs[0].method != http.MethodPost || reqs[0].uri != "/api/v1/projects" || json.Unmarshal(reqs[0].body, &reg) != nil || reg.WorkspaceRoot != projectDir {
			t.Fatalf("unexpected project registration: %+v", reqs[0])
		}
		create := decodeCreate(t, reqs[1])
		want := domain.CreateThreadInput{
			ProjectID: "proj-1", Title: "My title", Instruction: "fix the tests",
			EnvMode: domain.EnvModeWorktree, RuntimeMode: domain.RuntimeModeSupervised,
			Model: "m1", ReasoningEffort: "high", HarnessID: "h1", StartRun: true,
		}
		if create != want {
			t.Fatalf("create payload = %+v, want %+v", create, want)
		}
		mu.Lock()
		calls := snapshotCalls
		mu.Unlock()
		if calls != 0 {
			t.Fatalf("explicit --harness should not read snapshot, calls=%d", calls)
		}
	})

	t.Run("project flag with prompt positional and trailing flags", func(t *testing.T) {
		code, out, errOut := runCLI(t, "run", "summarize", "--project", "proj-9", "--harness", "h2", "--data-dir", dir)
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d stderr=%q", code, errOut)
		}
		if !strings.Contains(out, "thread: t1\n") || !strings.Contains(out, "run: r1\n") || !strings.Contains(out, "state: running\n") {
			t.Fatalf("unexpected human stdout: %q", out)
		}
		reqs := drain()
		if len(reqs) != 1 {
			t.Fatalf("expected only thread request, got %+v", reqs)
		}
		create := decodeCreate(t, reqs[0])
		if create.ProjectID != "proj-9" || create.Instruction != "summarize" || create.HarnessID != "h2" || !create.StartRun {
			t.Fatalf("unexpected create payload: %+v", create)
		}
	})

	t.Run("prompt flag with directory positional", func(t *testing.T) {
		projectDir := filepath.Join(t.TempDir(), "workspace-2")
		code, _, errOut := runCLI(t, "run", "--data-dir", dir, projectDir, "--prompt", "hello world", "--harness", "h1")
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d stderr=%q", code, errOut)
		}
		reqs := drain()
		if len(reqs) != 2 {
			t.Fatalf("expected project + thread requests, got %+v", reqs)
		}
		create := decodeCreate(t, reqs[1])
		if create.ProjectID != "proj-1" || create.Instruction != "hello world" {
			t.Fatalf("unexpected create payload: %+v", create)
		}
	})

	t.Run("harness defaults to first installed harness", func(t *testing.T) {
		setInstalled(map[string]bool{"missing": false, "ready": true})
		projectDir := filepath.Join(t.TempDir(), "workspace-3")
		code, _, errOut := runCLI(t, "run", projectDir, "default harness", "--data-dir", dir)
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d stderr=%q", code, errOut)
		}
		reqs := drain()
		if len(reqs) != 3 || reqs[1].uri != "/api/v1/snapshot" {
			t.Fatalf("expected project + snapshot + thread requests, got %+v", reqs)
		}
		create := decodeCreate(t, reqs[2])
		if create.HarnessID != "ready" {
			t.Fatalf("default harness = %q, want ready", create.HarnessID)
		}
	})

	t.Run("no installed harness requires explicit flag", func(t *testing.T) {
		setInstalled(map[string]bool{"missing": false, "ready": false})
		code, out, errOut := runCLI(t, "run", filepath.Join(t.TempDir(), "workspace-4"), "needs harness", "--data-dir", dir)
		if code != 2 || out != "" || !strings.Contains(errOut, "run requires --harness") {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
		}
		reqs := drain()
		for _, req := range reqs {
			if req.uri == "/api/v1/threads" {
				t.Fatalf("thread created without harness: %+v", reqs)
			}
		}
	})

	t.Run("usage diagnostics", func(t *testing.T) {
		cases := []struct {
			args []string
			want string
		}{
			{[]string{"run", "--data-dir", dir}, "run requires a directory path or --project"},
			{[]string{"run", "somedir", "--data-dir", dir}, "run requires a prompt"},
			{[]string{"run", "a", "b", "c", "--data-dir", dir}, "unexpected argument"},
			{[]string{"run", "--project", "p1", "--data-dir", dir}, "run requires a prompt"},
			{[]string{"run", "--project", "p1", "one", "two", "--data-dir", dir}, "unexpected argument"},
			{[]string{"run", "--project", "p1", "one", "--prompt", "two", "--data-dir", dir}, "either positionally or with --prompt"},
			{[]string{"run", "somedir", "go", "--data-dir", dir, "--env-mode", "bogus"}, "--env-mode must be one of"},
			{[]string{"run", "--project", "p1", "go", "--data-dir", dir, "--runtime-mode", "bogus"}, "--runtime-mode must be one of"},
		}
		for _, tc := range cases {
			code, out, errOut := runCLI(t, tc.args...)
			if code != 2 || out != "" || !strings.Contains(errOut, tc.want) {
				t.Fatalf("%v: code=%d stdout=%q stderr=%q, want %q", tc.args, code, out, errOut, tc.want)
			}
		}
	})
}

func TestRunCLIPathDeniedHint(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	dir := newMockEngine(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/projects" {
			http.NotFound(w, r)
			return
		}
		var in domain.RegisterProjectInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		if in.WorkspaceRoot == "/denied" {
			jsonReply(w, http.StatusForbidden, problemBody("PATH_DENIED", "path outside workspace"))
			return
		}
		jsonReply(w, http.StatusForbidden, problemBody("FORBIDDEN", "not allowed"))
	})

	code, out, errOut := runCLI(t, "run", "/denied", "do work", "--data-dir", dir, "--harness", "h1")
	if code != 1 || out != "" {
		t.Fatalf("PATH_DENIED: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	for _, want := range []string{"PATH_DENIED", "agenthub serve --allow <dir>", "AgentHub Desktop"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("PATH_DENIED stderr missing %q: %q", want, errOut)
		}
	}

	code, out, errOut = runCLI(t, "run", "/forbidden", "do work", "--data-dir", dir, "--harness", "h1")
	if code != 1 || out != "" || !strings.Contains(errOut, "FORBIDDEN") || strings.Contains(errOut, "hint:") {
		t.Fatalf("FORBIDDEN: code=%d stdout=%q stderr=%q", code, out, errOut)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 2 || paths[0] != "POST /api/v1/projects" || paths[1] != "POST /api/v1/projects" {
		t.Fatalf("registration failure must stop before thread creation: %v", paths)
	}
}

func TestThreadListTableAndJSON(t *testing.T) {
	snap := domain.EngineSnapshot{
		Seq: 4,
		Projects: []domain.Project{
			{ProjectID: "p1", Name: "Alpha"},
			{ProjectID: "p2"},
		},
		Threads: []domain.Thread{
			{ThreadID: "t1", ProjectID: "p1", Title: "Fix the bug", State: domain.ThreadStateActive, UpdatedAt: 1700000000000},
			{ThreadID: "t2", ProjectID: "p2", Title: "Second", State: domain.ThreadStateSettled},
		},
		ThreadSummaries: map[string]domain.ThreadSummary{
			"t1": {Badge: "running", HarnessID: "h1"},
			"t2": {},
		},
	}
	rawSnap, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	dir := newMockEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/snapshot" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(rawSnap)
	})

	code, out, errOut := runCLI(t, "thread", "list", "--data-dir", dir)
	if code != 0 || errOut != "" {
		t.Fatalf("human list: code=%d stderr=%q", code, errOut)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected header + 2 rows, got %q", out)
	}
	header := lines[0]
	colPos := func(line, token string) int { return strings.Index(line, token) }
	for _, col := range []string{"ID", "STATE", "PROJECT", "TITLE", "UPDATED"} {
		if colPos(header, col) < 0 {
			t.Fatalf("missing column %q in header %q", col, header)
		}
	}
	if colPos(lines[1], "t1") != colPos(header, "ID") ||
		colPos(lines[1], "running") != colPos(header, "STATE") ||
		colPos(lines[1], "Alpha") != colPos(header, "PROJECT") ||
		colPos(lines[1], "Fix the bug") != colPos(header, "TITLE") ||
		colPos(lines[1], "2023-11-14T22:13:20Z") != colPos(header, "UPDATED") {
		t.Fatalf("row columns are not aligned with header:\n%s\n%s", header, lines[1])
	}
	if colPos(lines[2], "t2") != colPos(header, "ID") ||
		colPos(lines[2], "settled") != colPos(header, "STATE") ||
		colPos(lines[2], "p2") != colPos(header, "PROJECT") ||
		colPos(lines[2], "Second") != colPos(header, "TITLE") ||
		colPos(lines[2], "-") != colPos(header, "UPDATED") {
		t.Fatalf("fallback columns are not aligned:\n%s\n%s", header, lines[2])
	}

	code, jsonOut, errOut := runCLI(t, "thread", "list", "--json", "--data-dir", dir)
	if code != 0 || errOut != "" {
		t.Fatalf("json list: code=%d stderr=%q", code, errOut)
	}
	if jsonOut != string(rawSnap)+"\n" {
		t.Fatalf("json output was not the raw snapshot:\n got %q\nwant %q", jsonOut, string(rawSnap)+"\n")
	}
	var decoded domain.EngineSnapshot
	if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil || len(decoded.Threads) != 2 || decoded.ThreadSummaries["t1"].Badge != "running" {
		t.Fatalf("json output did not preserve snapshot: %v %+v", err, decoded)
	}
}

func TestThreadShowHumanAndJSON(t *testing.T) {
	detail := domain.ThreadDetail{
		Thread: domain.Thread{
			ThreadID: "t1", ProjectID: "p1", Title: "Fix bug",
			EnvMode: domain.EnvModeLocal, RuntimeMode: domain.RuntimeModeSupervised,
			Model: "m1", ReasoningEffort: "high", WorkspacePath: "/work", State: domain.ThreadStateActive,
		},
		Runs: []domain.Run{
			{RunID: "r0", Kind: domain.RunKindAgent, State: domain.RunStateCompleted, HarnessID: "h0"},
			{RunID: "r1", Kind: domain.RunKindAgent, State: domain.RunStateCompleted, HarnessID: "h1"},
		},
		Interactions: []domain.Interaction{
			{InteractionID: "i1", RunID: "r2", Kind: domain.InteractionKindPermission, Tier: domain.PermissionTierT1, ActionSummary: "Approve write", State: domain.InteractionStatePending},
		},
	}
	snap := domain.EngineSnapshot{
		Seq:      9,
		Projects: []domain.Project{{ProjectID: "p1", Name: "Demo"}},
		Threads:  []domain.Thread{detail.Thread},
		ThreadSummaries: map[string]domain.ThreadSummary{
			"t1": {Badge: "verified", HarnessID: "h1"},
		},
		Selected: &detail,
	}
	dir := newMockEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/snapshot":
			if r.URL.Query().Get("thread_id") == "missing" {
				jsonReply(w, http.StatusNotFound, problemBody("NOT_FOUND", "selected thread not found"))
				return
			}
			jsonReply(w, http.StatusOK, snap)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/threads/t1/diff":
			jsonReply(w, http.StatusOK, domain.LiveDiffResult{ThreadID: "t1", Summary: domain.DiffSummary{FilesChanged: 3}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/threads/broken/diff":
			jsonReply(w, http.StatusInternalServerError, problemBody("INTERNAL_ERROR", "diff unavailable"))
		default:
			http.NotFound(w, r)
		}
	})

	code, out, errOut := runCLI(t, "thread", "show", "t1", "--data-dir", dir)
	if code != 0 || errOut != "" {
		t.Fatalf("human show: code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"Thread:", "t1", "Title:", "Fix bug", "Project:", "Demo (p1)",
		"State:", "active (verified)", "Mode:", "local / supervised",
		"Model:", "m1 / high", "Latest run:", "completed (r1, h1)",
		"Pending interactions:", "1", "i1", "permission/T1", "Approve write", "Changed files:", "3",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("show output missing %q:\n%s", want, out)
		}
	}

	code, jsonOut, errOut := runCLI(t, "thread", "show", "t1", "--json", "--data-dir", dir)
	if code != 0 || errOut != "" {
		t.Fatalf("json show: code=%d stderr=%q", code, errOut)
	}
	var got domain.ThreadDetail
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil || got.Thread.ThreadID != "t1" || len(got.Runs) != 2 || len(got.Interactions) != 1 {
		t.Fatalf("unexpected json show output: %v %s", err, jsonOut)
	}
	if strings.Contains(jsonOut, `"projects"`) || strings.Contains(jsonOut, `"selected"`) {
		t.Fatalf("--json should emit the thread detail only: %s", jsonOut)
	}

	code, out, errOut = runCLI(t, "thread", "show", "missing", "--data-dir", dir)
	if code != 1 || out != "" || !strings.Contains(errOut, "NOT_FOUND") {
		t.Fatalf("missing thread: code=%d stdout=%q stderr=%q", code, out, errOut)
	}

	brokenDir := newMockEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/snapshot":
			jsonReply(w, http.StatusOK, domain.EngineSnapshot{
				Projects: []domain.Project{{ProjectID: "p1", Name: "Demo"}},
				Selected: &domain.ThreadDetail{Thread: domain.Thread{ThreadID: "broken", ProjectID: "p1", Title: "Broken", EnvMode: domain.EnvModeLocal, RuntimeMode: domain.RuntimeModeAutoEdit, State: domain.ThreadStateActive}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/threads/broken/diff":
			jsonReply(w, http.StatusInternalServerError, problemBody("INTERNAL_ERROR", "diff unavailable"))
		default:
			http.NotFound(w, r)
		}
	})
	code, out, errOut = runCLI(t, "thread", "show", "broken", "--data-dir", brokenDir)
	if code != 0 || errOut != "" || !strings.Contains(out, "Changed files:") || !strings.Contains(out, "n/a") {
		t.Fatalf("diff failure should degrade to n/a: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func problemBody(code, message string) map[string]any {
	return map[string]any{"code": code, "message": message}
}

func TestThreadSendPayloadsAndQueueFallback(t *testing.T) {
	newHandler := func(t *testing.T, busy bool, records *[]cliRequestRecord, mu *sync.Mutex) http.HandlerFunc {
		t.Helper()
		return func(w http.ResponseWriter, r *http.Request) {
			rec := readRequestRecord(r)
			mu.Lock()
			*records = append(*records, rec)
			mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/snapshot":
				if r.URL.Query().Get("thread_id") != "t1" {
					jsonReply(w, http.StatusNotFound, problemBody("NOT_FOUND", "selected thread not found"))
					return
				}
				jsonReply(w, http.StatusOK, domain.EngineSnapshot{
					Threads: []domain.Thread{{ThreadID: "t1", ProjectID: "p1", Title: "Thread", State: domain.ThreadStateActive}},
					ThreadSummaries: map[string]domain.ThreadSummary{
						"t1": {HarnessID: "summary-h"},
					},
					Selected: &domain.ThreadDetail{
						Thread: domain.Thread{ThreadID: "t1", ProjectID: "p1", Title: "Thread", State: domain.ThreadStateActive},
						Runs:   []domain.Run{{RunID: "old-run", Kind: domain.RunKindAgent, State: domain.RunStateRunning, HarnessID: "last-h"}},
					},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/threads/t1/runs":
				if busy {
					jsonReply(w, http.StatusConflict, problemBody("THREAD_BUSY", "another agent is active"))
					return
				}
				jsonReply(w, http.StatusAccepted, domain.Run{RunID: "r-new", ThreadID: "t1", State: domain.RunStateRunning, HarnessID: "last-h", Instruction: "hello there"})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/threads/t1/queue":
				jsonReply(w, http.StatusCreated, domain.QueuedTurn{QueueID: "q1", ThreadID: "t1", Position: 2, HarnessID: "last-h", Instruction: "queued msg"})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/threads/missing/runs":
				jsonReply(w, http.StatusNotFound, problemBody("NOT_FOUND", "thread not found"))
				return
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/snapshot" && r.URL.Query().Get("thread_id") == "missing":
				jsonReply(w, http.StatusNotFound, problemBody("NOT_FOUND", "thread not found"))
			default:
				http.NotFound(w, r)
			}
		}
	}

	var mu sync.Mutex
	var records []cliRequestRecord
	dir := newMockEngine(t, newHandler(t, false, &records, &mu))
	drain := func() []cliRequestRecord {
		mu.Lock()
		defer mu.Unlock()
		out := records
		records = nil
		return out
	}

	code, out, errOut := runCLI(t, "thread", "send", "t1", "hello there", "--data-dir", dir, "--model", "m1", "--effort", "high", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("send json: code=%d stderr=%q", code, errOut)
	}
	var sent domain.Run
	if err := json.Unmarshal([]byte(out), &sent); err != nil || sent.RunID != "r-new" {
		t.Fatalf("unexpected send json: %q", out)
	}
	reqs := drain()
	if len(reqs) != 2 || reqs[0].method != http.MethodGet || reqs[0].uri != "/api/v1/snapshot?thread_id=t1" || reqs[1].uri != "/api/v1/threads/t1/runs" {
		t.Fatalf("unexpected request sequence: %+v", reqs)
	}
	var start domain.StartRunInput
	if err := json.Unmarshal(reqs[1].body, &start); err != nil {
		t.Fatal(err)
	}
	want := domain.StartRunInput{HarnessID: "last-h", Model: "m1", ReasoningEffort: "high", Instruction: "hello there"}
	if !reflect.DeepEqual(start, want) {
		t.Fatalf("start payload = %+v, want %+v", start, want)
	}

	code, out, errOut = runCLI(t, "thread", "send", "t1", "hello there", "--data-dir", dir, "--harness", "override-h")
	if code != 0 || errOut != "" {
		t.Fatalf("send human: code=%d stderr=%q", code, errOut)
	}
	if out != "thread: t1\nrun: r-new\nstate: running\n" {
		t.Fatalf("unexpected human send output: %q", out)
	}
	reqs = drain()
	if len(reqs) != 2 {
		t.Fatalf("unexpected requests: %+v", reqs)
	}
	start = domain.StartRunInput{}
	if err := json.Unmarshal(reqs[1].body, &start); err != nil || start.HarnessID != "override-h" || start.Model != "" || start.ReasoningEffort != "" {
		t.Fatalf("explicit harness payload = %+v (%v)", start, err)
	}

	busyDir := newMockEngine(t, newHandler(t, true, &records, &mu))
	code, out, errOut = runCLI(t, "thread", "send", "t1", "queued msg", "--data-dir", busyDir)
	if code != 0 || errOut != "" {
		t.Fatalf("queued send: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "queued: q1") || !strings.Contains(out, "position: 2") {
		t.Fatalf("unexpected queued output: %q", out)
	}
	reqs = drain()
	if len(reqs) != 3 || reqs[1].uri != "/api/v1/threads/t1/runs" || reqs[2].uri != "/api/v1/threads/t1/queue" {
		t.Fatalf("unexpected busy request sequence: %+v", reqs)
	}
	var enqueue domain.EnqueueTurnInput
	if err := json.Unmarshal(reqs[2].body, &enqueue); err != nil {
		t.Fatal(err)
	}
	if enqueue.HarnessID != "last-h" || enqueue.Instruction != "queued msg" {
		t.Fatalf("enqueue payload = %+v", enqueue)
	}

	code, out, errOut = runCLI(t, "thread", "send", "missing", "hello", "--data-dir", dir)
	if code != 1 || out != "" || !strings.Contains(errOut, "NOT_FOUND") {
		t.Fatalf("missing thread send: code=%d stdout=%q stderr=%q", code, out, errOut)
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"thread", "send", "--data-dir", dir}, "requires <thread-id> <message>"},
		{[]string{"thread", "send", "t1", "--data-dir", dir}, "requires a message"},
		{[]string{"thread", "send", "t1", "msg", "extra", "--data-dir", dir}, "unexpected argument"},
		{[]string{"thread", "send", "t1", "   ", "--data-dir", dir}, "requires a message"},
	} {
		code, out, errOut := runCLI(t, tc.args...)
		if code != 2 || out != "" || !strings.Contains(errOut, tc.want) {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q want %q", tc.args, code, out, errOut, tc.want)
		}
	}
}

func TestThreadCancelAndApprovePayloads(t *testing.T) {
	var mu sync.Mutex
	var records []cliRequestRecord
	snapshot := domain.EngineSnapshot{
		Threads: []domain.Thread{{ThreadID: "t1", ProjectID: "p1", Title: "Thread", State: domain.ThreadStateActive}},
		Selected: &domain.ThreadDetail{
			Thread: domain.Thread{ThreadID: "t1", ProjectID: "p1", Title: "Thread", State: domain.ThreadStateActive},
			Runs: []domain.Run{
				{RunID: "r-done", Kind: domain.RunKindAgent, State: domain.RunStateCompleted},
				{RunID: "r-run", Kind: domain.RunKindAgent, State: domain.RunStateRunning},
			},
		},
	}
	idle := false
	dir := newMockEngine(t, func(w http.ResponseWriter, r *http.Request) {
		rec := readRequestRecord(r)
		mu.Lock()
		records = append(records, rec)
		mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/snapshot":
			snap := snapshot
			if idle {
				snap.Selected = &domain.ThreadDetail{
					Thread: snap.Threads[0],
					Runs:   []domain.Run{{RunID: "r-done", Kind: domain.RunKindAgent, State: domain.RunStateCompleted}},
				}
			}
			jsonReply(w, http.StatusOK, snap)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/runs/r-run/cancel":
			jsonReply(w, http.StatusAccepted, map[string]bool{"ok": true})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/interactions/i1/decide":
			jsonReply(w, http.StatusOK, map[string]bool{"ok": true})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/interactions/closed/decide":
			jsonReply(w, http.StatusConflict, problemBody("INTERACTION_CLOSED", "interaction closed"))
		default:
			http.NotFound(w, r)
		}
	})
	drain := func() []cliRequestRecord {
		mu.Lock()
		defer mu.Unlock()
		out := records
		records = nil
		return out
	}

	code, out, errOut := runCLI(t, "thread", "cancel", "t1", "--data-dir", dir, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("cancel json: code=%d stderr=%q", code, errOut)
	}
	var cancelOut struct {
		OK       bool   `json:"ok"`
		ThreadID string `json:"thread_id"`
		RunID    string `json:"run_id"`
	}
	if err := json.Unmarshal([]byte(out), &cancelOut); err != nil || !cancelOut.OK || cancelOut.ThreadID != "t1" || cancelOut.RunID != "r-run" {
		t.Fatalf("unexpected cancel json: %q", out)
	}
	reqs := drain()
	if len(reqs) != 2 || reqs[0].uri != "/api/v1/snapshot?thread_id=t1" || reqs[1].method != http.MethodPost || reqs[1].uri != "/api/v1/runs/r-run/cancel" {
		t.Fatalf("unexpected cancel requests: %+v", reqs)
	}
	code, out, errOut = runCLI(t, "thread", "cancel", "t1", "--data-dir", dir)
	if code != 0 || errOut != "" || !strings.Contains(out, "cancel requested for run r-run") {
		t.Fatalf("cancel human: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	drain()

	mu.Lock()
	idle = true
	mu.Unlock()
	code, out, errOut = runCLI(t, "thread", "cancel", "t1", "--data-dir", dir)
	if code != 1 || out != "" || !strings.Contains(errOut, "has no active run") {
		t.Fatalf("idle cancel: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	for _, req := range drain() {
		if strings.HasSuffix(req.uri, "/cancel") {
			t.Fatalf("idle cancel should not call cancel endpoint: %+v", req)
		}
	}

	for _, tc := range []struct {
		flags    []string
		want     domain.InteractionState
		comment  string
		answer   string
		remember bool
		wantOut  string
	}{
		{[]string{"--allow"}, domain.InteractionStateApprovedOnce, "", "", false, "approved i1 once"},
		{[]string{"--allow", "--remember-project"}, domain.InteractionStateApprovedOnce, "", "", true, "approved i1 once"},
		{[]string{"--allow-run", "--comment", "need it"}, domain.InteractionStateApprovedForRun, "need it", "", false, "approved i1 for this run"},
		{[]string{"--allow", "--answer", "use staging"}, domain.InteractionStateApprovedOnce, "", "use staging", false, "approved i1 once"},
		{[]string{"--deny", "--comment", "use staging instead"}, domain.InteractionStateRejected, "use staging instead", "", false, "denied i1"},
		{[]string{"--deny"}, domain.InteractionStateRejected, "", "", false, "denied i1"},
		{nil, domain.InteractionStateApprovedOnce, "", "", false, "approved i1 once"},
	} {
		args := append([]string{"thread", "approve", "i1", "--run", "r1", "--data-dir", dir}, tc.flags...)
		code, out, errOut := runCLI(t, args...)
		if code != 0 || errOut != "" || !strings.Contains(out, tc.wantOut) {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
		reqs := drain()
		if len(reqs) != 1 || reqs[0].method != http.MethodPost || reqs[0].uri != "/api/v1/interactions/i1/decide" {
			t.Fatalf("%v: unexpected requests %+v", args, reqs)
		}
		var decided domain.DecideInteractionInput
		if err := json.Unmarshal(reqs[0].body, &decided); err != nil {
			t.Fatal(err)
		}
		want := domain.DecideInteractionInput{
			InteractionID: "i1", RunID: "r1", Decision: tc.want,
			Answer: tc.answer, Comment: tc.comment, RememberForProject: tc.remember,
		}
		if decided != want {
			t.Fatalf("%v: decide payload = %+v, want %+v", args, decided, want)
		}
	}

	code, out, errOut = runCLI(t, "thread", "approve", "i1", "--run", "r1", "--deny", "--json", "--data-dir", dir)
	if code != 0 || errOut != "" {
		t.Fatalf("approve json: code=%d stderr=%q", code, errOut)
	}
	var approveOut struct {
		OK            bool                    `json:"ok"`
		InteractionID string                  `json:"interaction_id"`
		RunID         string                  `json:"run_id"`
		Decision      domain.InteractionState `json:"decision"`
	}
	if err := json.Unmarshal([]byte(out), &approveOut); err != nil || !approveOut.OK || approveOut.InteractionID != "i1" || approveOut.Decision != domain.InteractionStateRejected {
		t.Fatalf("unexpected approve json: %q", out)
	}
	drain()

	code, out, errOut = runCLI(t, "thread", "approve", "closed", "--run", "r1", "--allow", "--data-dir", dir)
	if code != 1 || out != "" || !strings.Contains(errOut, "INTERACTION_CLOSED") {
		t.Fatalf("closed interaction: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	drain()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"thread", "approve", "i1", "--data-dir", dir}, "requires --run"},
		{[]string{"thread", "approve", "--run", "r1", "--data-dir", dir}, "requires <interaction-id>"},
		{[]string{"thread", "approve", "i1", "--run", "r1", "--allow", "--deny", "--data-dir", dir}, "choose only one"},
		{[]string{"thread", "approve", "i1", "--run", "r1", "--deny", "--remember-project", "--data-dir", dir}, "--remember-project can only be used with an approval"},
		{[]string{"thread", "approve", "i1", "extra", "--run", "r1", "--data-dir", dir}, "unexpected argument"},
		{[]string{"thread", "cancel", "--data-dir", dir}, "requires <thread-id>"},
		{[]string{"thread", "cancel", "t1", "extra", "--data-dir", dir}, "unexpected argument"},
		{[]string{"thread", "show", "--data-dir", dir}, "requires <thread-id>"},
		{[]string{"thread", "show", "t1", "extra", "--data-dir", dir}, "unexpected argument"},
	} {
		code, out, errOut := runCLI(t, tc.args...)
		if code != 2 || out != "" || !strings.Contains(errOut, tc.want) {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q want %q", tc.args, code, out, errOut, tc.want)
		}
	}
	if reqs := drain(); len(reqs) != 0 {
		t.Fatalf("usage errors must not call the engine: %+v", reqs)
	}
}

func TestMainLoopCommandHelp(t *testing.T) {
	commands := [][]string{
		{"run"}, {"thread", "show"}, {"thread", "send"}, {"thread", "cancel"}, {"thread", "approve"}, {"thread", "list"},
	}
	for _, cmd := range commands {
		args := append(append([]string{}, cmd...), "--help")
		code, out, errOut := runCLI(t, args...)
		if code != 0 || !strings.Contains(out, "usage: agenthub") || errOut != "" {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
	code, out, errOut := runCLI(t, "help", "run")
	if code != 0 || !strings.Contains(out, "usage: agenthub run") || errOut != "" {
		t.Fatalf("help run: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(t, "help")
	if code != 0 || !strings.Contains(out, "  run ") || !strings.Contains(out, "thread") || errOut != "" {
		t.Fatalf("root help: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

type mainLoopDriver struct {
	entered chan string
	blocked chan struct{}
}

func (*mainLoopDriver) Protocol() string { return "scripted" }

func (*mainLoopDriver) Probe(_ context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{HarnessID: p.ID, Protocol: p.Protocol, Available: true}, nil
}

func (*mainLoopDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func (d *mainLoopDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	result := domain.TurnResult{Quiescent: true, StopReason: "end_turn"}
	switch {
	case strings.HasPrefix(req.Instruction, "edit "):
		name := strings.TrimSpace(strings.TrimPrefix(req.Instruction, "edit "))
		if err := os.WriteFile(filepath.Join(req.WorkspacePath, name), []byte("hello\n"), 0o600); err != nil {
			return result, err
		}
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "edited " + name + "\n"}); err != nil {
			return result, err
		}
	case req.Instruction == "block":
		d.entered <- "block"
		select {
		case <-d.blocked:
		case <-ctx.Done():
			return result, ctx.Err()
		}
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "unblocked\n"}); err != nil {
			return result, err
		}
	case req.Instruction == "cancel":
		d.entered <- "cancel"
		<-ctx.Done()
		return result, ctx.Err()
	case strings.HasPrefix(req.Instruction, "ask"):
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "need approval\n"}); err != nil {
			return result, err
		}
		outcome, err := sink.RequestPermission(ctx, domain.PermissionRequest{
			Owner: req.Owner, RuntimeMode: req.RuntimeMode, Tier: domain.PermissionTierT2,
			ScopeKey: "write", TargetPath: "write", ActionSummary: "Approve file write", ExpiresAt: time.Now().Add(time.Minute),
		})
		if err != nil {
			return result, err
		}
		if !outcome.Allow {
			return result, domain.NewError(domain.ErrCodeForbidden, "denied by approver")
		}
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "approved\n"}); err != nil {
			return result, err
		}
	case req.Instruction == "fail":
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "failing\n"}); err != nil {
			return result, err
		}
		return result, errors.New("boom")
	default:
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "part1 "}); err != nil {
			return result, err
		}
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "echo: " + req.Instruction + "\n"}); err != nil {
			return result, err
		}
	}
	return result, nil
}

type mainLoopEnv struct {
	dataDir string
	repoDir string
	addr    string
	token   string
	driver  *mainLoopDriver
}

func setupMainLoopEnv(t *testing.T) mainLoopEnv {
	t.Helper()
	repoDir := initTempGitRepo(t)
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	requireOK(t, err)
	t.Cleanup(func() { _ = st.Close() })
	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:           []string{repoDir},
		DefaultWorktreeRoot: filepath.Join(dataDir, "worktrees"),
		SnapshotRoot:        filepath.Join(dataDir, "snapshots"),
	})
	driver := &mainLoopDriver{entered: make(chan string, 8), blocked: make(chan struct{})}
	profile := domain.HarnessProfile{
		ID: "script", DisplayName: "Script", Protocol: driver.Protocol(),
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true},
	}
	svc, err := newEngineService(engineServiceOptions{
		Store:        st,
		Adapter:      adapter,
		Profiles:     []domain.HarnessProfile{profile},
		ExtraDrivers: []domain.HarnessDriver{driver},
		ScratchRoot:  filepath.Join(dataDir, "scratch"),
	})
	requireOK(t, err)
	t.Cleanup(svc.Shutdown)
	srv, err := server.New(svc, server.Options{Addr: "127.0.0.1:0", SessionKeyPath: filepath.Join(dataDir, "session.key")})
	requireOK(t, err)
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	rtBytes, err := json.Marshal(runtimeInfo{Addr: srv.Addr(), Token: srv.BearerToken(), PID: os.Getpid()})
	requireOK(t, err)
	requireOK(t, os.WriteFile(filepath.Join(dataDir, "runtime.json"), rtBytes, 0o600))
	return mainLoopEnv{dataDir: dataDir, repoDir: repoDir, addr: srv.Addr(), token: srv.BearerToken(), driver: driver}
}

func (e mainLoopEnv) selected(t *testing.T, threadID string) domain.ThreadDetail {
	t.Helper()
	status, raw := apiJSON(t, e.addr, e.token, http.MethodGet, "/api/v1/snapshot?thread_id="+url.QueryEscape(threadID), nil)
	if status != http.StatusOK {
		t.Fatalf("snapshot %s: HTTP %d %s", threadID, status, raw)
	}
	var snap domain.EngineSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil || snap.Selected == nil {
		t.Fatalf("decode snapshot: %v (%s)", err, raw)
	}
	return *snap.Selected
}

func (e mainLoopEnv) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func (e mainLoopEnv) threadByTitle(t *testing.T, title string) domain.Thread {
	t.Helper()
	var found domain.Thread
	e.waitFor(t, "thread "+title, func() bool {
		status, raw := apiJSON(t, e.addr, e.token, http.MethodGet, "/api/v1/snapshot", nil)
		if status != http.StatusOK {
			return false
		}
		var snap domain.EngineSnapshot
		if json.Unmarshal(raw, &snap) != nil {
			return false
		}
		for _, thread := range snap.Threads {
			if thread.Title == title {
				found = thread
				return true
			}
		}
		return false
	})
	return found
}

func TestRunWaitStreamsOutputAndThreadShowEndToEnd(t *testing.T) {
	env := setupMainLoopEnv(t)

	code, out, errOut := runCLI(t, "run", env.repoDir, "hello world", "--harness", "script", "--wait", "--json", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("run --wait --json: code=%d stderr=%q", code, errOut)
	}
	var result waitResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("decode wait result: %v (%q)", err, out)
	}
	if result.ThreadID == "" || result.RunID == "" || result.State != "completed" || !strings.Contains(result.Output, "echo: hello world") {
		t.Fatalf("unexpected wait result: %+v", result)
	}

	code, out, errOut = runCLI(t, "run", env.repoDir, "hello stream", "--harness", "script", "--wait", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("run --wait: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "part1 echo: hello stream") {
		t.Fatalf("streamed output missing reply: %q", out)
	}
	streamThread := env.threadByTitle(t, "hello stream")

	code, out, errOut = runCLI(t, "thread", "show", streamThread.ThreadID, "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("thread show: code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"Thread:", streamThread.ThreadID, "Title:", "hello stream",
		"Project:", streamThread.ProjectID, "State:", "active",
		"Mode:", "local / auto_edit", "Latest run:", "completed", "script",
		"Pending interactions:", "0", "Changed files:", "0",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("thread show missing %q:\n%s", want, out)
		}
	}

	code, out, errOut = runCLI(t, "thread", "send", streamThread.ThreadID, "edit note.txt", "--wait", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("thread send --wait: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "edited note.txt") {
		t.Fatalf("send streamed output missing reply: %q", out)
	}
	if _, err := os.Stat(filepath.Join(env.repoDir, "note.txt")); err != nil {
		t.Fatalf("driver did not edit the workspace: %v", err)
	}
	code, out, errOut = runCLI(t, "thread", "show", streamThread.ThreadID, "--data-dir", env.dataDir)
	if code != 0 || errOut != "" || !strings.Contains(out, "Changed files:") || !strings.Contains(out, "1") {
		t.Fatalf("reply changed files: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	selected := env.selected(t, streamThread.ThreadID)
	if len(selected.Runs) != 2 || selected.Runs[1].State != domain.RunStateCompleted || selected.Runs[1].HarnessID != "script" {
		t.Fatalf("send did not reuse last harness: %+v", selected.Runs)
	}

	code, out, errOut = runCLI(t, "thread", "show", streamThread.ThreadID, "--json", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("thread show --json: code=%d stderr=%q", code, errOut)
	}
	var detail domain.ThreadDetail
	if err := json.Unmarshal([]byte(out), &detail); err != nil || detail.Thread.ThreadID != streamThread.ThreadID || len(detail.Runs) != 2 {
		t.Fatalf("unexpected detail json: %v %s", err, out)
	}

	code, out, errOut = runCLI(t, "thread", "list", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("thread list: code=%d stderr=%q", code, errOut)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("expected table rows, got %q", out)
	}
	header := lines[0]
	for _, col := range []string{"ID", "STATE", "PROJECT", "TITLE", "UPDATED"} {
		if !strings.Contains(header, col) {
			t.Fatalf("missing column %q in %q", col, header)
		}
	}
	rowFound := false
	for _, line := range lines[1:] {
		if strings.Contains(line, streamThread.ThreadID) && strings.Contains(line, "hello stream") {
			rowFound = true
		}
	}
	if !rowFound {
		t.Fatalf("thread row missing from table: %q", out)
	}
	code, out, errOut = runCLI(t, "thread", "list", "--json", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("thread list --json: code=%d stderr=%q", code, errOut)
	}
	var listed domain.EngineSnapshot
	if err := json.Unmarshal([]byte(out), &listed); err != nil || len(listed.Threads) == 0 {
		t.Fatalf("thread list --json did not return snapshot: %v %s", err, out)
	}
}

func TestRunWaitExitCodesFailWaitingAndApproveEndToEnd(t *testing.T) {
	env := setupMainLoopEnv(t)

	code, out, errOut := runCLI(t, "run", env.repoDir, "fail", "--harness", "script", "--wait", "--data-dir", env.dataDir)
	if code != 1 || !strings.Contains(out, "failing") || !strings.Contains(errOut, "failed") {
		t.Fatalf("failed run: code=%d stdout=%q stderr=%q", code, out, errOut)
	}

	code, out, errOut = runCLI(t, "run", env.repoDir, "ask", "--harness", "script", "--runtime-mode", "supervised", "--wait", "--json", "--data-dir", env.dataDir)
	if code != 2 || errOut != "" {
		t.Fatalf("waiting run: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	var waiting waitResult
	if err := json.Unmarshal([]byte(out), &waiting); err != nil {
		t.Fatalf("decode waiting result: %v (%q)", err, out)
	}
	if waiting.State != "waiting_interaction" || len(waiting.Interactions) != 1 || !strings.Contains(waiting.Output, "need approval") {
		t.Fatalf("unexpected waiting result: %+v", waiting)
	}
	interaction := waiting.Interactions[0]
	if interaction.RunID != waiting.RunID {
		t.Fatalf("interaction run mismatch: %+v vs %s", interaction, waiting.RunID)
	}

	code, out, errOut = runCLI(t, "thread", "approve", interaction.InteractionID, "--run", waiting.RunID, "--allow", "--json", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("approve: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	var approved struct {
		OK            bool                    `json:"ok"`
		InteractionID string                  `json:"interaction_id"`
		RunID         string                  `json:"run_id"`
		Decision      domain.InteractionState `json:"decision"`
	}
	if err := json.Unmarshal([]byte(out), &approved); err != nil || !approved.OK || approved.InteractionID != interaction.InteractionID ||
		approved.RunID != waiting.RunID || approved.Decision != domain.InteractionStateApprovedOnce {
		t.Fatalf("unexpected approve output: %q", out)
	}
	env.waitFor(t, "approved run completion", func() bool {
		selected := env.selected(t, waiting.ThreadID)
		for _, run := range selected.Runs {
			if run.RunID == waiting.RunID {
				return run.State == domain.RunStateCompleted
			}
		}
		return false
	})
	status, raw := apiJSON(t, env.addr, env.token, http.MethodGet, "/api/v1/runs/"+url.PathEscape(waiting.RunID)+"/output", nil)
	if status != http.StatusOK || !strings.Contains(string(raw), "approved") {
		t.Fatalf("approved run output: HTTP %d %s", status, raw)
	}

	code, out, errOut = runCLI(t, "run", env.repoDir, "ask again", "--harness", "script", "--runtime-mode", "supervised", "--wait", "--json", "--data-dir", env.dataDir)
	if code != 2 || errOut != "" {
		t.Fatalf("second waiting run: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	var second waitResult
	if err := json.Unmarshal([]byte(out), &second); err != nil || len(second.Interactions) != 1 {
		t.Fatalf("decode second waiting result: %v (%q)", err, out)
	}
	code, out, errOut = runCLI(t, "thread", "approve", second.Interactions[0].InteractionID, "--run", second.RunID, "--deny", "--comment", "no thanks", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" || !strings.Contains(out, "denied") {
		t.Fatalf("deny: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	env.waitFor(t, "denied run failure", func() bool {
		selected := env.selected(t, second.ThreadID)
		for _, run := range selected.Runs {
			if run.RunID == second.RunID {
				return run.State == domain.RunStateFailed
			}
		}
		return false
	})
}

func TestThreadCancelAndQueuedSendEndToEnd(t *testing.T) {
	env := setupMainLoopEnv(t)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var cancelOut, cancelErr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"run", env.repoDir, "cancel", "--harness", "script", "--wait", "--json", "--data-dir", env.dataDir}, &cancelOut, &cancelErr)
	}()
	select {
	case entered := <-env.driver.entered:
		if entered != "cancel" {
			t.Fatalf("unexpected driver entry %q", entered)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("driver did not start cancel turn")
	}
	cancelThread := env.threadByTitle(t, "cancel")
	code, out, errOut := runCLI(t, "thread", "cancel", cancelThread.ThreadID, "--data-dir", env.dataDir)
	if code != 0 || errOut != "" || !strings.Contains(out, "cancel requested for run") {
		t.Fatalf("thread cancel: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	select {
	case code := <-done:
		if code != 1 {
			t.Fatalf("cancelled run exit = %d, stderr=%q", code, cancelErr.String())
		}
		var result waitResult
		if err := json.Unmarshal(cancelOut.Bytes(), &result); err != nil || result.State != "cancelled" {
			t.Fatalf("cancelled wait result: %v %q", err, cancelOut.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled run did not return")
	}

	code, out, errOut = runCLI(t, "run", env.repoDir, "block", "--harness", "script", "--data-dir", env.dataDir)
	if code != 0 || errOut != "" {
		t.Fatalf("blocking run start: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	blockThread := ""
	for _, line := range strings.Split(out, "\n") {
		if value, ok := strings.CutPrefix(line, "thread: "); ok {
			blockThread = strings.TrimSpace(value)
		}
	}
	if blockThread == "" {
		t.Fatalf("missing thread id in run output: %q", out)
	}
	select {
	case entered := <-env.driver.entered:
		if entered != "block" {
			t.Fatalf("unexpected driver entry %q", entered)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("driver did not block")
	}

	var sendOut, sendErr bytes.Buffer
	sendDone := make(chan int, 1)
	go func() {
		sendDone <- run(ctx, []string{"thread", "send", blockThread, "follow up", "--harness", "script", "--wait", "--data-dir", env.dataDir}, &sendOut, &sendErr)
	}()
	env.waitFor(t, "queued turn", func() bool {
		return len(env.selected(t, blockThread).Queue) == 1
	})
	close(env.driver.blocked)
	select {
	case code := <-sendDone:
		if code != 0 {
			t.Fatalf("queued send --wait exit=%d stdout=%q stderr=%q", code, sendOut.String(), sendErr.String())
		}
		if !strings.Contains(sendOut.String(), "part1 echo: follow up") {
			t.Fatalf("queued send output missing reply: %q", sendOut.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("queued send did not finish")
	}
	selected := env.selected(t, blockThread)
	if len(selected.Runs) != 2 {
		t.Fatalf("expected two runs after queued turn, got %+v", selected.Runs)
	}
	for _, run := range selected.Runs {
		if run.State != domain.RunStateCompleted {
			t.Fatalf("run %s state = %s, want completed", run.RunID, run.State)
		}
	}
	if len(selected.Queue) != 0 {
		t.Fatalf("queue not drained: %+v", selected.Queue)
	}
}
