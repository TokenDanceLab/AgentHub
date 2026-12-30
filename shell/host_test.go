package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCallerAndExternal(t *testing.T) {
	ctx := t.Context()
	opened := ""
	h := HostService{caller: callerURL, open: func(s string) error { opened = s; return nil }}
	for _, raw := range []string{"", "file:///tmp/index.html", "about:blank", "mygo://localhost.evil", "mygo://user@localhost/", "mygo://localhost:80", "http://localhost:5173"} {
		if raw != "" {
			h.caller = func(context.Context) string { return raw }
		}
		if info, err := h.Bootstrap(ctx); !errors.Is(err, errCaller) || info.BearerToken != "" {
			t.Fatalf("bootstrap allowed %q", raw)
		}
		if _, err := h.PickRepoDirectory(ctx); !errors.Is(err, errCaller) {
			t.Fatalf("picker allowed %q", raw)
		}
		if err := h.OpenExternal(ctx, "https://example.org"); !errors.Is(err, errCaller) {
			t.Fatalf("open allowed %q", raw)
		}
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	for _, raw := range []string{"https:opaque", "file:///tmp", "javascript:alert(1)", "http://example.org", "https://user@example.org", "https://example.org\\foo", "https://example.org\n"} {
		if h.OpenExternal(ctx, raw) == nil || opened != "" {
			t.Fatalf("opened %q", raw)
		}
	}
	const link = "https://example.org/docs?q=go#intro"
	if err := h.OpenExternal(ctx, link); err != nil || opened != link {
		t.Fatalf("open: %v %q", err, opened)
	}
}

func snapshot(t *testing.T, b BootstrapInfo, origin, token string, status int) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", b.BaseURL+"/v2/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", origin)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("snapshot status %d, want %d", resp.StatusCode, status)
	}
	if status == 200 && resp.Header.Get("Access-Control-Allow-Origin") != origin {
		t.Fatal("missing CORS grant")
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// Native launchers may have a different worktree and index in their environment.
func repoGit(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
	for _, key := range []string{"PATH", "SystemRoot", "TMPDIR", "TEMP", "TMP"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	return cmd
}

func TestNormalHost(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	h, err := start(ctx, false, data)
	if err != nil {
		t.Fatal(err)
	}
	defer h.engine.Shutdown(nil)
	h.caller = func(context.Context) string { return frontend + "/" }
	b, err := h.Bootstrap(ctx)
	if err != nil || b.DemoMode || b.BearerToken == "" || !strings.HasPrefix(b.BaseURL, "http://127.0.0.1:") {
		t.Fatalf("invalid bootstrap: %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "runtime.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected runtime file")
	}
	snapshot(t, b, webOrigin(), "", 401)
	snapshot(t, b, "https://example.org", b.BearerToken, 403)
	h.pick = func() ([]string, error) { return nil, nil }
	if r, err := h.PickRepoDirectory(ctx); r != nil || err != nil {
		t.Fatal("cancel did not return null")
	}
	root := t.TempDir()
	h.pick = func() ([]string, error) { return []string{root}, nil }
	if _, err := h.PickRepoDirectory(ctx); err == nil {
		t.Fatal("accepted non-repository")
	}
	if out, err := repoGit(ctx, root, "init", "-b", "trunk").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if _, err := h.PickRepoDirectory(ctx); err == nil {
		t.Fatal("accepted an unborn branch")
	}
	if out, err := repoGit(ctx, root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "core.hooksPath="+os.DevNull, "commit", "--allow-empty", "-m", "initial").CombinedOutput(); err != nil {
		t.Fatalf("commit: %v %s", err, out)
	}
	foreign := t.TempDir()
	if err := repoGit(ctx, foreign, "init", "-b", "foreign").Run(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(foreign, ".git"))
	t.Setenv("GIT_WORK_TREE", foreign)
	repo, err := h.PickRepoDirectory(ctx)
	if err != nil || repo == nil || repo.RepoID == "" || repo.DefaultBranch != "trunk" {
		t.Fatalf("registration: %+v %v", repo, err)
	}
	if !strings.Contains(snapshot(t, b, webOrigin(), b.BearerToken, 200), repo.RepoID) {
		t.Fatal("registered repository absent")
	}
	if err := h.engine.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
	client := http.Client{Timeout: 2 * time.Second}
	if resp, err := client.Get(b.BaseURL); err == nil {
		resp.Body.Close()
		t.Fatal("engine still listening")
	}
}
