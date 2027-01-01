package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

func TestMCPE2E_ScopedToolsAndOpenCookieSession(t *testing.T) {
	repoDir := initTempGitRepo(t)
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    []string{repoDir},
		SnapshotRoot: filepath.Join(dataDir, "snapshots"),
	})
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	svc, err := newEngineService(engineServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Supervisors: proc.NewSupervisor,
		Checks: map[string]checkTemplate{
			"smoke": {Name: "smoke", Executable: testBin, Args: []string{"-test.run=^TestDeliveryCheckVerifier$", "-ah-check"}, Timeout: 10 * time.Second},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)

	srv, err := server.New(svc, server.Options{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	rtBytes, err := json.Marshal(runtimeInfo{Addr: srv.Addr(), Token: srv.BearerToken(), PID: os.Getpid()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "runtime.json"), rtBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Test `agenthub open --print-only`: obtains one-time callback URL, exchanges cookie, survives F5 refresh.
	var openOut, openErr bytes.Buffer
	if code := runOpenCLI(context.Background(), []string{"--data-dir", dataDir, "--print-only"}, &openOut, &openErr); code != 0 {
		t.Fatalf("open failed (%d): %s", code, openErr.String())
	}
	callbackURL := strings.TrimSpace(openOut.String())
	if !strings.HasPrefix(callbackURL, "http://"+srv.Addr()+"/auth/callback?code=") {
		t.Fatalf("unexpected open URL: %q", callbackURL)
	}
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Transport: &http.Transport{}, Timeout: 10 * time.Second}
	t.Cleanup(browser.CloseIdleConnections)
	resp, err := browser.Get(callbackURL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Path != "/" {
		t.Fatalf("expected 302 -> / 200, got %d at %s", resp.StatusCode, resp.Request.URL.String())
	}
	// Simulated F5 refresh using cookie alone succeeds without re-pairing!
	snapResp, err := browser.Get("http://" + srv.Addr() + "/api/v1/snapshot")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, snapResp.Body)
	_ = snapResp.Body.Close()
	if snapResp.StatusCode != http.StatusOK {
		t.Fatalf("F5 snapshot with cookie returned %d", snapResp.StatusCode)
	}
	// Cookie MUST be refused on CLI-only POST /api/v1/pair-code!
	pairReq, _ := http.NewRequest(http.MethodPost, "http://"+srv.Addr()+"/api/v1/pair-code", strings.NewReader("{}"))
	pairReq.Header.Set("Origin", "http://"+srv.Addr())
	pairReq.Header.Set("X-AgentHub-CSRF", "1")
	pairResp, err := browser.Do(pairReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, pairResp.Body)
	_ = pairResp.Body.Close()
	if pairResp.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie on /api/v1/pair-code expected 403, got %d", pairResp.StatusCode)
	}

	// 2. Create repo + work + edit file in worktree, then drive live engine through `agenthub mcp --work <id>` over stdio!
	_, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/projects", domain.RegisterProjectInput{WorkspaceRoot: repoDir})
	var repo domain.Project
	_ = json.Unmarshal(raw, &repo)
	_, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads", domain.CreateThreadInput{ProjectID: repo.ProjectID, Title: "MCP E2E", Goal: "test mcp", EnvMode: domain.EnvModeWorktree})
	var created struct {
		Work domain.Thread `json:"thread"`
	}
	_ = json.Unmarshal(raw, &created)
	if err := os.WriteFile(filepath.Join(created.Work.WorkspacePath, "hello.txt"), []byte("mcp-staged-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var mcpErr bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- runMCPCLI(ctx, []string{"--data-dir", dataDir, "--thread", created.Work.ThreadID}, inR, outW, &mcpErr)
		_ = outW.Close()
	}()
	scanner := bufio.NewScanner(outR)
	scanner.Buffer(nil, 2<<20)
	send := func(msg string) map[string]any {
		t.Helper()
		if _, err := io.WriteString(inW, msg+"\n"); err != nil {
			t.Fatal(err)
		}
		if !scanner.Scan() {
			t.Fatalf("mcp closed early: err=%v stderr=%s", scanner.Err(), mcpErr.String())
		}
		var reply map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &reply); err != nil {
			t.Fatalf("invalid json reply %q: %v", scanner.Text(), err)
		}
		return reply
	}

	// initialize -> stage_revision -> get_revision_diff -> run_check -> forbidden deliver rejected!
	initResp := send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	if initResp["error"] != nil {
		t.Fatalf("initialize error: %v", initResp)
	}
	stageResp := send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"stage_revision","arguments":{}}}`)
	stageRes := stageResp["result"].(map[string]any)
	if isErr, _ := stageRes["isError"].(bool); isErr {
		t.Fatalf("stage_revision failed: %v", stageRes)
	}
	stageText := stageRes["content"].([]any)[0].(map[string]any)["text"].(string)
	var rev domain.Revision
	if err := json.Unmarshal([]byte(stageText), &rev); err != nil || rev.RevisionID == "" {
		t.Fatalf("bad stage_revision payload: %s", stageText)
	}

	diffReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{
			"name":      "get_revision_diff",
			"arguments": map[string]any{"revision_id": rev.RevisionID, "content_digest": rev.ContentDigest},
		},
	})
	diffResp := send(string(diffReq))
	diffText := diffResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(diffText, "mcp-staged-content") {
		t.Fatalf("expected diff to contain staged content, got: %s", diffText)
	}

	checkReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]any{
			"name": "run_check",
			"arguments": map[string]any{
				"revision_id":              rev.RevisionID,
				"expected_revision_digest": rev.ContentDigest,
				"check_name":               "smoke",
			},
		},
	})
	checkResp := send(string(checkReq))
	if isErr, _ := checkResp["result"].(map[string]any)["isError"].(bool); isErr {
		t.Fatalf("run_check failed: %v", checkResp)
	}

	// Forbidden tool MUST be rejected!
	forbidResp := send(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"deliver","arguments":{}}}`)
	if forbidResp["error"] == nil {
		if res, ok := forbidResp["result"].(map[string]any); !ok || res["isError"] != true {
			t.Fatalf("expected forbidden deliver to fail, got %v", forbidResp)
		}
	}

	_ = inW.Close()
	if code := <-done; code != 0 {
		t.Fatalf("mcp exited %d: %s", code, mcpErr.String())
	}
}
