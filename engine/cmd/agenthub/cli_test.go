package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func writeRuntimeFile(t *testing.T, dir string, rt runtimeInfo) {
	t.Helper()
	raw, err := json.Marshal(rt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runtime.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func runtimeForServer(srv *httptest.Server) runtimeInfo {
	return runtimeInfo{Addr: strings.TrimPrefix(srv.URL, "http://"), Token: "test-token"}
}

func TestRootUsageHelpAndVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(t.Context(), nil, &out, &errOut); code != 2 || out.Len() != 0 ||
		!strings.Contains(errOut.String(), "usage: agenthub <command>") {
		t.Fatalf("no args: code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run(t.Context(), []string{"nope"}, &out, &errOut); code != 2 || out.Len() != 0 ||
		!strings.Contains(errOut.String(), `unknown command "nope"`) || !strings.Contains(errOut.String(), "usage: agenthub <command>") {
		t.Fatalf("unknown command: code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}, {"help", "serve"}, {"help", "thread", "create"}} {
		out.Reset()
		errOut.Reset()
		if code := run(t.Context(), args, &out, &errOut); code != 0 ||
			!strings.Contains(out.String(), "usage: agenthub") || errOut.Len() != 0 {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", args, code, out.String(), errOut.String())
		}
	}
	out.Reset()
	errOut.Reset()
	if code := run(t.Context(), []string{"--version"}, &out, &errOut); code != 0 ||
		!strings.HasPrefix(out.String(), "agenthub ") || errOut.Len() != 0 {
		t.Fatalf("version: code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
}

func TestSubcommandHelpUsesStdout(t *testing.T) {
	commands := [][]string{
		{"serve"}, {"demo"}, {"open"}, {"mcp"}, {"recover"}, {"submit"}, {"deliver"},
		{"thread"}, {"thread", "create"}, {"thread", "list"},
		{"harness"}, {"harness", "list"}, {"harness", "probe"},
	}
	for _, cmd := range commands {
		args := append(append([]string{}, cmd...), "--help")
		var out, errOut bytes.Buffer
		if code := run(t.Context(), args, &out, &errOut); code != 0 ||
			!strings.Contains(out.String(), "usage: agenthub") || errOut.Len() != 0 {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", args, code, out.String(), errOut.String())
		}
	}
}

func TestCommandsRejectPositionalArguments(t *testing.T) {
	cases := [][]string{
		{"serve", "extra"},
		{"demo", "extra"},
		{"recover", "extra"},
		{"open", "extra"},
		{"mcp", "--thread", "t1", "extra"},
		{"submit", "--thread", "t1", "extra"},
		{"deliver", "--thread", "t1", "extra"},
		{"harness", "list", "extra"},
		{"harness", "probe", "--id", "h1", "extra"},
		{"thread", "list", "extra"},
		{"thread", "create", "extra"},
	}
	for _, args := range cases {
		var out, errOut bytes.Buffer
		code := run(t.Context(), args, &out, &errOut)
		if code != 2 || out.Len() != 0 || !strings.Contains(errOut.String(), "unexpected argument") {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", args, code, out.String(), errOut.String())
		}
	}
}

func TestFlagDiagnosticsAndGroupUsage(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"submit"}, "submit requires --thread"},
		{[]string{"submit", "--thread", "   "}, "submit requires --thread"},
		{[]string{"deliver"}, "deliver requires --thread"},
		{[]string{"mcp"}, "mcp requires --thread"},
		{[]string{"harness", "probe"}, "harness probe requires --id"},
		{[]string{"thread", "create", "--start"}, "thread create --start requires --harness"},
		{[]string{"thread", "create", "--env-mode", "bogus"}, "--env-mode must be one of"},
		{[]string{"thread", "create", "--runtime-mode", "bogus"}, "--runtime-mode must be one of"},
		{[]string{"deliver", "--thread", "t1", "--mode", "bogus"}, "--mode must be one of"},
		{[]string{"deliver", "--thread", "t1", "--digest", "bad"}, "--digest must be a 64-character"},
		{[]string{"thread"}, "usage: agenthub thread"},
		{[]string{"harness"}, "usage: agenthub harness"},
		{[]string{"thread", "bogus"}, `unknown thread subcommand "bogus"`},
		{[]string{"harness", "bogus"}, `unknown harness subcommand "bogus"`},
	}
	for _, tc := range cases {
		var out, errOut bytes.Buffer
		code := run(t.Context(), tc.args, &out, &errOut)
		if code != 2 || out.Len() != 0 || !strings.Contains(errOut.String(), tc.want) {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", tc.args, code, out.String(), errOut.String())
		}
	}
}

func TestRuntimeDiagnostics(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	code := run(t.Context(), []string{"submit", "--data-dir", dir, "--thread", "t1"}, &out, &errOut)
	if code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "engine not running") ||
		!strings.Contains(errOut.String(), "agenthub serve") {
		t.Fatalf("missing runtime: code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	if err := os.WriteFile(filepath.Join(dir, "runtime.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run(t.Context(), []string{"submit", "--data-dir", dir, "--thread", "t1"}, &out, &errOut)
	if code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "corrupt runtime file") ||
		!strings.Contains(errOut.String(), dir) {
		t.Fatalf("corrupt runtime: code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	writeRuntimeFile(t, dir, runtimeInfo{Addr: "127.0.0.1:1"})
	out.Reset()
	errOut.Reset()
	code = run(t.Context(), []string{"submit", "--data-dir", dir, "--thread", "t1"}, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "corrupt runtime file") {
		t.Fatalf("incomplete runtime: code=%d stderr=%q", code, errOut.String())
	}
}

func TestCallEngineEscapesIDsAndReportsErrors(t *testing.T) {
	t.Run("escaped paths", func(t *testing.T) {
		type request struct{ method, uri, auth string }
		recorded := make(chan request, 2)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorded <- request{method: r.Method, uri: r.RequestURI, auth: r.Header.Get("Authorization")}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"revision_id":"rev1"}`)
		}))
		defer srv.Close()
		dir := t.TempDir()
		writeRuntimeFile(t, dir, runtimeForServer(srv))

		var out, errOut bytes.Buffer
		if code := run(t.Context(), []string{"submit", "--data-dir", dir, "--thread", " a/b?c "}, &out, &errOut); code != 0 {
			t.Fatalf("submit exit=%d stderr=%q", code, errOut.String())
		}
		req := <-recorded
		if req.method != http.MethodPost || req.uri != "/api/v1/threads/a%2Fb%3Fc/revisions" || req.auth != "Bearer test-token" {
			t.Fatalf("unexpected request: %+v", req)
		}
		if got := strings.TrimSpace(out.String()); got != `{"revision_id":"rev1"}` {
			t.Fatalf("unexpected stdout: %q", got)
		}

		out.Reset()
		errOut.Reset()
		if code := run(t.Context(), []string{"harness", "probe", "--data-dir", dir, "--id", "h/1"}, &out, &errOut); code != 0 {
			t.Fatalf("probe exit=%d stderr=%q", code, errOut.String())
		}
		req = <-recorded
		if req.method != http.MethodPost || req.uri != "/api/v1/harnesses/h%2F1/probe" {
			t.Fatalf("unexpected probe request: %+v", req)
		}
	})

	t.Run("decoded domain error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"code":"STALE_REVISION","message":"digest changed","details":{"current_revision_id":"new"}}`)
		}))
		defer srv.Close()
		dir := t.TempDir()
		writeRuntimeFile(t, dir, runtimeForServer(srv))
		var out, errOut bytes.Buffer
		code := run(t.Context(), []string{"submit", "--data-dir", dir, "--thread", "t1"}, &out, &errOut)
		if code != 1 || out.Len() != 0 {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
		}
		for _, want := range []string{"engine error (HTTP 409)", "STALE_REVISION", "digest changed", `"current_revision_id":"new"`} {
			if !strings.Contains(errOut.String(), want) {
				t.Fatalf("stderr missing %q: %q", want, errOut.String())
			}
		}
	})

	t.Run("plain http error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "bad gateway\n", http.StatusBadGateway)
		}))
		defer srv.Close()
		dir := t.TempDir()
		writeRuntimeFile(t, dir, runtimeForServer(srv))
		var out, errOut bytes.Buffer
		if code := run(t.Context(), []string{"submit", "--data-dir", dir, "--thread", "t1"}, &out, &errOut); code != 1 ||
			!strings.Contains(errOut.String(), "HTTP 502: bad gateway") {
			t.Fatalf("code=%d stderr=%q", code, errOut.String())
		}
	})

	t.Run("oversized response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(bytes.Repeat([]byte("a"), maxCLIResponseBytes+1))
		}))
		defer srv.Close()
		dir := t.TempDir()
		writeRuntimeFile(t, dir, runtimeForServer(srv))
		var out, errOut bytes.Buffer
		if code := run(t.Context(), []string{"submit", "--data-dir", dir, "--thread", "t1"}, &out, &errOut); code != 1 ||
			!strings.Contains(errOut.String(), "exceeded 4 MiB") {
			t.Fatalf("code=%d stderr=%q", code, errOut.String())
		}
	})
}

func TestThreadCreateAndDeliverRequestPayloads(t *testing.T) {
	type recorded struct {
		method, uri string
		body        []byte
	}
	requests := make(chan recorded, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- recorded{method: r.Method, uri: r.RequestURI, body: body}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	writeRuntimeFile(t, dir, runtimeForServer(srv))

	var out, errOut bytes.Buffer
	code := run(t.Context(), []string{
		"thread", "create", "--data-dir", dir, "--project", "p1", "--title", "Title", "--goal", "Goal",
		"--instruction", "Do it", "--env-mode", "worktree", "--runtime-mode", "full_access",
		"--target", "main", "--model", "m1", "--reasoning-effort", "high", "--harness", "codex-acp", "--start",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("thread create exit=%d stderr=%q", code, errOut.String())
	}
	req := <-requests
	if req.method != http.MethodPost || req.uri != "/api/v1/threads" {
		t.Fatalf("unexpected request: %s %s", req.method, req.uri)
	}
	var create domain.CreateThreadInput
	if err := json.Unmarshal(req.body, &create); err != nil {
		t.Fatal(err)
	}
	wantCreate := domain.CreateThreadInput{
		ProjectID: "p1", Title: "Title", Goal: "Goal", Instruction: "Do it",
		EnvMode: domain.EnvModeWorktree, RuntimeMode: domain.RuntimeModeFullAccess,
		TargetBranch: "main", Model: "m1", ReasoningEffort: "high", HarnessID: "codex-acp", StartRun: true,
	}
	if !reflect.DeepEqual(create, wantCreate) {
		t.Fatalf("create payload = %+v, want %+v", create, wantCreate)
	}

	digest := strings.Repeat("a", 64)
	out.Reset()
	errOut.Reset()
	code = run(t.Context(), []string{
		"deliver", "--data-dir", dir, "--thread", "t1", "--revision", "r1", "--digest", digest,
		"--decision", "d1", "--mode", "branch", "--delivery-branch", "feat/x", "--idempotency-key", "key1",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("deliver exit=%d stderr=%q", code, errOut.String())
	}
	req = <-requests
	if req.method != http.MethodPost || req.uri != "/api/v1/deliveries" {
		t.Fatalf("unexpected request: %s %s", req.method, req.uri)
	}
	var deliver domain.DeliverInput
	if err := json.Unmarshal(req.body, &deliver); err != nil {
		t.Fatal(err)
	}
	wantDeliver := domain.DeliverInput{
		Op: "deliver", Mode: domain.DeliveryModeBranch, ThreadID: "t1", RevisionID: "r1",
		ExpectedRevisionDigest: digest, DecisionID: "d1", DeliveryBranch: "feat/x", IdempotencyKey: "key1",
	}
	if !reflect.DeepEqual(deliver, wantDeliver) {
		t.Fatalf("deliver payload = %+v, want %+v", deliver, wantDeliver)
	}
}

func TestDemoCancelledBeforeStartExitsCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errOut bytes.Buffer
	if code := runDemo(ctx, []string{"--print-only"}, &out, &errOut); code != 0 || errOut.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
}

func TestOpenPairErrorsAndBrowserGuard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/pair-code" || r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"code":"RATE_LIMITED","message":"too many pair codes"}`)
	}))
	defer srv.Close()
	_, err := requestPairURL(t.Context(), runtimeForServer(srv))
	if !domain.HasCode(err, domain.ErrCodeRateLimited) {
		t.Fatalf("expected RATE_LIMITED, got %v", err)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"url":"http://example.com/auth/callback?code=x"}`)
	}))
	defer bad.Close()
	if _, err := requestPairURL(t.Context(), runtimeForServer(bad)); err == nil ||
		!strings.Contains(err.Error(), "unexpected pair-code response") {
		t.Fatalf("accepted non-loopback pair URL: %v", err)
	}
	if err := openBrowserURL("http://example.com/auth/callback?code=x"); err == nil {
		t.Fatal("openBrowserURL accepted non-loopback URL")
	}
}
