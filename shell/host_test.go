package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
	"github.com/egoist/mygo"
)

func startHost(t *testing.T, args ...string) (*HostService, error) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"AppData", "HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(key, home)
	}
	fs := flag.NewFlagSet("agenthub-desktop", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	h, err := start(t.Context(), fs, args)
	if h != nil {
		t.Cleanup(func() {
			if err := h.Shutdown(nil); err != nil {
				t.Error(err)
			}
		})
	}
	return h, err
}

func TestCallerAndExternal(t *testing.T) {
	ctx := t.Context()
	opened := ""
	h := HostService{
		caller:   callerURL,
		open:     func(s string) error { opened = s; return nil },
		openDir:  func(string) error { return nil },
		openTerm: func(string) error { return nil },
	}
	for _, raw := range []string{"", "file:///tmp/index.html", "about:blank", "mygo://localhost.evil", "mygo://user@localhost/", "mygo://localhost:80", "http://localhost:5173"} {
		if raw != "" {
			h.caller = func(context.Context) string { return raw }
		}
		if info, err := h.Bootstrap(ctx); !errors.Is(err, errCaller) || info.BearerToken != "" {
			t.Fatalf("bootstrap allowed %q", raw)
		}
		if info, err := h.StartDemo(ctx); !errors.Is(err, errCaller) || info.BearerToken != "" {
			t.Fatalf("start demo allowed %q", raw)
		}
		if info, err := h.ExitDemo(ctx); !errors.Is(err, errCaller) || info.BearerToken != "" {
			t.Fatalf("exit demo allowed %q", raw)
		}
		if _, err := h.PickProjectDirectory(ctx); !errors.Is(err, errCaller) {
			t.Fatalf("picker allowed %q", raw)
		}
		if err := h.OpenDirectory(ctx, t.TempDir()); !errors.Is(err, errCaller) {
			t.Fatalf("open directory allowed %q", raw)
		}
		if err := h.OpenTerminal(ctx, t.TempDir()); !errors.Is(err, errCaller) {
			t.Fatalf("open terminal allowed %q", raw)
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
	endpoint := b.BaseURL + "/api/v1/snapshot"
	if b.DemoThreadID != "" {
		endpoint += "?thread_id=" + url.QueryEscape(b.DemoThreadID)
	}
	req, err := http.NewRequestWithContext(t.Context(), "GET", endpoint, nil)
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

func harnessProtocols(t *testing.T, body string) map[string]string {
	t.Helper()
	var s struct {
		Harnesses []struct{ ID, Protocol string }
	}
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatal(err)
	}
	protocols := make(map[string]string)
	for _, h := range s.Harnesses {
		protocols[h.ID] = h.Protocol
	}
	return protocols
}

func TestCustomHarness(t *testing.T) {
	data := filepath.Join(t.TempDir(), "engine data")
	config := filepath.Join(t.TempDir(), "local profiles.json")
	if err := os.WriteFile(config, []byte(`[{"id":"custom-shell","protocol":"cli","executable":"example-cli"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := startHost(t, "--data-dir="+data, "--harnesses", config)
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	b, err := h.Bootstrap(t.Context())
	if err != nil || b.DemoMode || b.DemoThreadID != "" {
		t.Fatalf("custom bootstrap: %v", err)
	}
	snapshot(t, b, webOrigin(), "", 401)
	snapshot(t, b, "https://example.org", b.BearerToken, 403)
	profiles := harnessProtocols(t, snapshot(t, b, webOrigin(), b.BearerToken, 200))
	if profiles["custom-shell"] != "cli" || profiles["demo"] != "" || len(profiles) < 2 {
		t.Fatal("expected the custom CLI in the normal workbench")
	}
	if _, err := os.Stat(filepath.Join(data, "engine.db")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(data, "runtime.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected runtime file")
	}
	if _, err := os.Stat(embedded.DefaultDataDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("custom engine touched the default data directory")
	}
}

func TestInvalidHostArguments(t *testing.T) {
	data := filepath.Join(t.TempDir(), "unused")
	file := filepath.Join(t.TempDir(), "profiles.json")
	if err := os.WriteFile(file, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--demo", "--harnesses", "missing.json"}, "--demo"},
		{[]string{"--data-dir", data, "--demo"}, "--demo"},
		{[]string{"--demo", "--harnesses="}, "harnesses"},
		{[]string{"--data-dir", "--harnesses=offline.json", "--data-dir", data}, "data-dir"},
		{[]string{"--data-dir", "--demo"}, "--data-dir"},
		{[]string{"--data-dir= "}, "--data-dir"},
		{[]string{"--harnesses="}, "--harnesses"},
		{[]string{"--harnesses"}, "harnesses"},
		{[]string{"--data-dir"}, "data-dir"},
		{[]string{"--allow", data}, "allow"},
		{[]string{"--addr", "0.0.0.0:0"}, "addr"},
		{[]string{"extra"}, "folder"},
		{[]string{t.TempDir(), t.TempDir()}, "positional"},
		{[]string{"--demo", t.TempDir()}, "--demo"},
		{[]string{"--harnesses", data}, "--harnesses"},
		{[]string{"--harnesses", t.TempDir()}, "--harnesses"},
		{[]string{"--harnesses", file, "--data-dir", file}, "--data-dir"},
	} {
		h, err := startHost(t, tc.args...)
		if h != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("start %q: got %v, want error mentioning %q", tc.args, err, tc.want)
		}
	}
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid arguments created the data directory")
	}
}

func TestInvalidHarnessConfig(t *testing.T) {
	data := t.TempDir()
	config := filepath.Join(t.TempDir(), "profiles.json")
	for _, body := range []string{
		`[{"id":"private-id",`,
		`[{"id":"private-id","private-key":"private-value"}]`,
		`[{"id":"private-id","protocol":"cli"}]`,
	} {
		if err := os.WriteFile(config, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		h, err := startHost(t, "--harnesses="+config, "--data-dir", data)
		if h != nil || err == nil || !strings.Contains(err.Error(), "--harnesses") || strings.Contains(err.Error(), "private-") {
			t.Fatal("expected an actionable error without profile contents")
		}
	}
}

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
	h, err := startHost(t)
	if err != nil {
		t.Fatal(err)
	}
	var openedDir, openedTerm string
	h.caller = func(context.Context) string { return frontend + "/" }
	h.openDir = func(p string) error { openedDir = p; return nil }
	h.openTerm = func(p string) error { openedTerm = p; return nil }

	b, err := h.Bootstrap(ctx)
	if err != nil || b.DemoMode || b.BearerToken == "" || !strings.HasPrefix(b.BaseURL, "http://127.0.0.1:") {
		t.Fatalf("invalid bootstrap: %v", err)
	}
	data := embedded.DefaultDataDir()
	if _, err := os.Stat(filepath.Join(data, "engine.db")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(data, "runtime.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected runtime file")
	}
	snapshot(t, b, webOrigin(), "", 401)
	snapshot(t, b, "https://example.org", b.BearerToken, 403)
	h.pick = func(string) ([]string, error) { return nil, nil }
	if r, err := h.PickProjectDirectory(ctx); r != nil || err != nil {
		t.Fatal("cancel did not return null")
	}

	// Plain non-Git folder is accepted immediately as vcs=none.
	plain := t.TempDir()
	h.pick = func(string) ([]string, error) { return []string{plain}, nil }
	plainProj, err := h.PickProjectDirectory(ctx)
	if err != nil || plainProj == nil || plainProj.ProjectID == "" || plainProj.VcsKind != "none" {
		t.Fatalf("plain project registration: %+v %v", plainProj, err)
	}

	// Escape hatches only open authorized directories.
	unauthorized := t.TempDir()
	if err := h.OpenDirectory(ctx, unauthorized); err == nil {
		t.Fatal("OpenDirectory allowed unauthorized path")
	}
	if err := h.OpenTerminal(ctx, unauthorized); err == nil {
		t.Fatal("OpenTerminal allowed unauthorized path")
	}
	if err := h.OpenDirectory(ctx, plainProj.WorkspaceRoot); err != nil || openedDir != plainProj.WorkspaceRoot {
		t.Fatalf("OpenDirectory: %v %q", err, openedDir)
	}
	if err := h.OpenTerminal(ctx, plainProj.WorkspaceRoot); err != nil || openedTerm != plainProj.WorkspaceRoot {
		t.Fatalf("OpenTerminal: %v %q", err, openedTerm)
	}

	// Standard Git repo works cleanly even with hostile ambient GIT_DIR.
	root := t.TempDir()
	if out, err := repoGit(ctx, root, "init", "-b", "trunk").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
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
	h.pick = func(string) ([]string, error) { return []string{root}, nil }
	project, err := h.PickProjectDirectory(ctx)
	if err != nil || project == nil || project.ProjectID == "" || project.DefaultBranch != "trunk" || project.VcsKind != "git" {
		t.Fatalf("git project registration: %+v %v", project, err)
	}
	if !strings.Contains(snapshot(t, b, webOrigin(), b.BearerToken, 200), project.ProjectID) {
		t.Fatal("registered project absent")
	}
	if err := h.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
	client := http.Client{Timeout: 2 * time.Second}
	if resp, err := client.Get(b.BaseURL); err == nil {
		resp.Body.Close()
		t.Fatal("engine still listening")
	}
}

func TestInAppDemoStartAndExit(t *testing.T) {
	ctx := t.Context()
	h, err := startHost(t)
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	normal, err := h.Bootstrap(ctx)
	if err != nil || normal.DemoMode || normal.CanExitDemo {
		t.Fatalf("normal bootstrap: %+v %v", normal, err)
	}
	if _, err := h.ExitDemo(ctx); err == nil {
		t.Fatal("ExitDemo succeeded outside demo mode")
	}

	demo, err := h.StartDemo(ctx)
	if err != nil || !demo.DemoMode || !demo.CanExitDemo || demo.DemoThreadID == "" || demo.BaseURL == normal.BaseURL {
		t.Fatalf("start demo: %+v %v", demo, err)
	}
	demoRepo := h.demoEngine.RepoPath
	again, err := h.StartDemo(ctx)
	if err != nil || again != demo {
		t.Fatalf("idempotent start demo: %+v want %+v (%v)", again, demo, err)
	}
	reloaded, err := h.Bootstrap(ctx)
	if err != nil || reloaded != demo {
		t.Fatalf("bootstrap during demo: %+v want %+v (%v)", reloaded, demo, err)
	}
	if _, err := h.PickProjectDirectory(ctx); err == nil {
		t.Fatal("PickProjectDirectory allowed during in-app demo")
	}
	if !strings.Contains(snapshot(t, demo, webOrigin(), demo.BearerToken, 200), demo.DemoThreadID) {
		t.Fatal("demo thread missing from demo snapshot")
	}

	back, err := h.ExitDemo(ctx)
	if err != nil || back != normal {
		t.Fatalf("exit demo: %+v want %+v (%v)", back, normal, err)
	}
	client := http.Client{Timeout: 2 * time.Second}
	if resp, err := client.Get(demo.BaseURL); err == nil {
		resp.Body.Close()
		t.Fatal("demo engine still listening after exit")
	}
	if _, err := os.Stat(demoRepo); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("demo temp repo not removed: %v", err)
	}
	if !strings.Contains(snapshot(t, normal, webOrigin(), normal.BearerToken, 200), `"harnesses"`) {
		t.Fatal("primary engine unavailable after exiting demo")
	}
}

func TestDevURLValidation(t *testing.T) {
	for _, bad := range []string{"https://127.0.0.1:5173", "http://example.com:5173", "http://127.0.0.1", "http://user@127.0.0.1:5173"} {
		if _, _, err := parseLoopbackDevURL(bad); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
	target, origin, err := parseLoopbackDevURL("http://127.0.0.1:5173")
	if err != nil || target != "http://127.0.0.1:5173/" || origin != "http://127.0.0.1:5173" {
		t.Fatalf("unexpected dev url parse: target=%q origin=%q err=%v", target, origin, err)
	}
	target, origin, err = parseLoopbackDevURL("http://LOCALHOST:5173/app?x=1#intro")
	if err != nil || target != "http://localhost:5173/app?x=1#intro" || origin != "http://localhost:5173" {
		t.Fatalf("unexpected canonical dev url parse: target=%q origin=%q err=%v", target, origin, err)
	}
	h := HostService{devOrigin: origin}
	if !h.isTrustedCaller("http://localhost:5173/app") || !h.isTrustedCaller("http://LOCALHOST:5173/app") || h.isTrustedCaller("http://127.0.0.1:5173/") || h.isTrustedCaller("http://127.0.0.1:9999/") {
		t.Fatal("dev origin trust check mismatch")
	}
	h = HostService{devOrigin: "http://127.0.0.1:5173"}
	if !h.isTrustedCaller("http://127.0.0.1:5173/index.html") || h.isTrustedCaller("http://localhost:5173/") {
		t.Fatal("loopback IP dev origin trust check mismatch")
	}
}

func TestFitWindowSize(t *testing.T) {
	for _, tc := range []struct {
		workW, workH int
		wantW, wantH int
	}{
		{0, 0, windowDefaultWidth, windowDefaultHeight},
		{1920, 1040, windowDefaultWidth, windowDefaultHeight},
		{1280, 680, 1280, 680},
		{1024, 560, 1024, windowMinHeight},
		{600, 400, windowMinWidth, windowMinHeight},
	} {
		w, h := fitWindowSize(tc.workW, tc.workH)
		if w != tc.wantW || h != tc.wantH {
			t.Errorf("fitWindowSize(%d, %d) = (%d, %d), want (%d, %d)", tc.workW, tc.workH, w, h, tc.wantW, tc.wantH)
		}
	}
}

func TestOpenDataDir(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	opened := ""
	h := HostService{
		dataDir: dataDir,
		caller:  func(context.Context) string { return frontend + "/" },
		openDir: func(p string) error { opened = p; return nil },
	}
	for _, raw := range []string{"", "file:///tmp/index.html", "https://example.org", "mygo://localhost.evil", "mygo://user@localhost/", "http://localhost:5173"} {
		h.caller = func(context.Context) string { return raw }
		if err := h.OpenDataDir(ctx); !errors.Is(err, errCaller) || opened != "" {
			t.Fatalf("OpenDataDir allowed %q: %v %q", raw, err, opened)
		}
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	if err := h.OpenDataDir(ctx); err != nil || opened != dataDir {
		t.Fatalf("OpenDataDir: %v %q", err, opened)
	}
	opened = ""
	h.demo = true
	if err := h.OpenDataDir(ctx); err == nil || opened != "" {
		t.Fatalf("OpenDataDir allowed in demo mode: %v", err)
	}
	h.demo = false
	h.demoEngine = &embedded.DemoInstance{}
	if err := h.OpenDataDir(ctx); err == nil || opened != "" {
		t.Fatalf("OpenDataDir allowed in in-app demo: %v", err)
	}
	h.demoEngine = nil
	h.dataDir = "  "
	if err := h.OpenDataDir(ctx); err == nil || opened != "" {
		t.Fatalf("OpenDataDir allowed without a data directory: %v", err)
	}
	h.dataDir = dataDir
	h.openDir = nil
	if err := h.OpenDataDir(ctx); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("OpenDataDir without opener: %v", err)
	}
	h.openDir = func(p string) error { opened = p; return nil }
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	if err := h.OpenDataDir(ctx); !errors.Is(err, errShutdown) || opened != "" {
		t.Fatalf("OpenDataDir after shutdown: %v %q", err, opened)
	}
}

func TestOpenDataDirDoesNotWidenAuthorizedPaths(t *testing.T) {
	ctx := t.Context()
	h, err := startHost(t)
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	opened := ""
	h.openDir = func(p string) error { opened = p; return nil }
	if err := h.OpenDataDir(ctx); err != nil || opened != h.dataDir || h.dataDir == "" {
		t.Fatalf("OpenDataDir: %v %q (dataDir %q)", err, opened, h.dataDir)
	}
	if err := h.OpenDirectory(ctx, h.dataDir); err == nil {
		t.Fatal("data directory bypassed the authorized workspace check")
	}
	if err := h.OpenTerminal(ctx, h.dataDir); err == nil {
		t.Fatal("data directory bypassed the authorized terminal check")
	}
	if err := h.OpenDirectory(ctx, t.TempDir()); err == nil {
		t.Fatal("arbitrary directory became authorized")
	}

	demo, err := startHost(t, "--demo")
	if err != nil {
		t.Fatal(err)
	}
	demo.caller = func(context.Context) string { return frontend + "/" }
	demo.openDir = func(p string) error {
		t.Fatalf("OpenDataDir opened %q in --demo mode", p)
		return nil
	}
	if err := demo.OpenDataDir(ctx); err == nil || !strings.Contains(err.Error(), "demo") {
		t.Fatalf("OpenDataDir in --demo mode: %v", err)
	}
}

func TestNotify(t *testing.T) {
	ctx := t.Context()
	var gotTitle, gotBody string
	calls := 0
	h := HostService{
		caller: func(context.Context) string { return frontend + "/" },
		notify: func(title, body string) error {
			calls++
			gotTitle, gotBody = title, body
			return nil
		},
	}
	for _, raw := range []string{"", "file:///tmp/index.html", "https://example.org", "mygo://localhost.evil", "http://localhost:5173"} {
		h.caller = func(context.Context) string { return raw }
		if err := h.Notify(ctx, "Title", "Body"); !errors.Is(err, errCaller) || calls != 0 {
			t.Fatalf("Notify allowed %q: %v", raw, err)
		}
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	if err := h.Notify(ctx, "  Thread\n\tAlert \x00 ", strings.Repeat("b", notificationBodyLimit+25)); err != nil {
		t.Fatal(err)
	}
	wantBody := strings.Repeat("b", notificationBodyLimit)
	if gotTitle != "Thread Alert" || gotBody != wantBody || calls != 1 {
		t.Fatalf("Notify sanitized = %q / %d body runes (calls %d)", gotTitle, len([]rune(gotBody)), calls)
	}
	longTitle := strings.Repeat("题", notificationTitleLimit+10)
	if err := h.Notify(ctx, longTitle, "body"); err != nil {
		t.Fatal(err)
	}
	if len([]rune(gotTitle)) != notificationTitleLimit || gotTitle != strings.Repeat("题", notificationTitleLimit) {
		t.Fatalf("Notify title not truncated: %d runes", len([]rune(gotTitle)))
	}
	if err := h.Notify(ctx, " \n\t ", " "); err == nil || calls != 2 {
		t.Fatalf("Notify accepted empty content: %v", err)
	}
	if err := h.Notify(ctx, "", "body only"); err != nil || gotTitle != "AgentHub" || gotBody != "body only" {
		t.Fatalf("Notify default title: %q / %q (%v)", gotTitle, gotBody, err)
	}
	wantErr := errors.New("notification denied")
	h.notify = func(string, string) error { return wantErr }
	if err := h.Notify(ctx, "title", "body"); !errors.Is(err, wantErr) {
		t.Fatalf("Notify swallowed delivery error: %v", err)
	}
	h.notify = nil
	if err := h.Notify(ctx, "title", "body"); !errors.Is(err, errNotificationsDisabled) {
		t.Fatalf("Notify without a running app: %v", err)
	}
	if err := showNativeNotification("title", "body"); !errors.Is(err, errNotificationsDisabled) {
		t.Fatalf("showNativeNotification in headless test: %v", err)
	}
	h.notify = func(title, body string) error { calls++; gotTitle = title; return nil }
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	before := calls
	if err := h.Notify(ctx, "title", "body"); !errors.Is(err, errShutdown) || calls != before {
		t.Fatalf("Notify after shutdown: %v", err)
	}
}

func TestWindowStatePersistence(t *testing.T) {
	dir := t.TempDir()
	store := newWindowStateStore(dir)
	if store.path != filepath.Join(dir, "window-state.json") {
		t.Fatalf("window state path = %q", store.path)
	}
	store.workArea = func() (int, int) { return 1920, 1040 }
	if states, err := store.LoadWindowStates(); err != nil || states != nil {
		t.Fatalf("missing window state: %v %v", states, err)
	}

	saved := map[string]mygo.WindowState{
		"main": {
			X: 120, Y: 80, Width: 1500, Height: 940,
			PixelX: 240, PixelY: 160, PixelWidth: 3000, PixelHeight: 1880,
		},
		"small":   {X: 10, Y: 20, Width: 200, Height: 100},
		"huge":    {X: 5, Y: 6, Width: 4000, Height: 3000, Maximized: true, PixelWidth: 8000, PixelHeight: 6000},
		"invalid": {X: 1, Y: 2, Width: 0, Height: 500},
	}
	if err := store.SaveWindowStates(saved); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "window-state.json")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "window-state.json" {
		t.Fatalf("unexpected files in data dir: %v", entries)
	}

	loaded, err := store.LoadWindowStates()
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded["main"]; got != saved["main"] {
		t.Fatalf("main state = %+v, want %+v", got, saved["main"])
	}
	if got := loaded["small"]; got.X != 10 || got.Y != 20 || got.Width != windowMinWidth || got.Height != windowMinHeight {
		t.Fatalf("small state = %+v", got)
	}
	if got := loaded["huge"]; got.X != 5 || got.Y != 6 || got.Width != 1920 || got.Height != 1040 || !got.Maximized || got.PixelWidth != 0 || got.PixelHeight != 0 || got.PixelX != 0 || got.PixelY != 0 {
		t.Fatalf("huge state = %+v", got)
	}
	if _, ok := loaded["invalid"]; ok {
		t.Fatalf("invalid state survived: %+v", loaded["invalid"])
	}

	store.workArea = func() (int, int) { return 0, 0 }
	fallback := map[string]mygo.WindowState{"main": {X: 1, Y: 2, Width: 1600, Height: 900}}
	if err := store.SaveWindowStates(fallback); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.LoadWindowStates()
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded["main"]; got.Width != windowDefaultWidth || got.Height != windowDefaultHeight {
		t.Fatalf("default-clamped state = %+v", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "window-state.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if states, err := store.LoadWindowStates(); err == nil || len(states) != 0 {
		t.Fatalf("corrupt window state: %v %v", states, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "window-state.json"), make([]byte, maxWindowStateBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if states, err := store.LoadWindowStates(); err == nil || len(states) != 0 {
		t.Fatalf("oversized window state: %v %v", states, err)
	}
}

func TestHostLifecycleAfterShutdown(t *testing.T) {
	ctx := t.Context()
	h, err := startHost(t)
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	page, err := h.RestoreWorkbench(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SaveWorkbench(ctx, page.Page, 1, WorkbenchState{ThreadID: "thread-1"}); err != nil {
		t.Fatal(err)
	}

	h.pick = func(string) ([]string, error) {
		t.Fatal("directory picker opened while in demo mode")
		return nil, nil
	}
	if _, err := h.StartDemo(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PickDirectory(ctx, "Open folder"); err == nil {
		t.Fatal("PickDirectory allowed during demo mode")
	}
	if _, err := h.ExitDemo(ctx); err != nil {
		t.Fatal(err)
	}
	h.pick = func(string) ([]string, error) { return []string{"/picked"}, nil }
	if picked, err := h.PickDirectory(ctx, "Open folder"); err != nil || picked != "/picked" {
		t.Fatalf("PickDirectory after demo: %q %v", picked, err)
	}

	active, err := h.RestoreWorkbench(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SaveWorkbench(ctx, active.Page, 1, WorkbenchState{ThreadID: "thread-2"}); err != nil {
		t.Fatal(err)
	}
	if current, err := h.RestoreWorkbench(ctx); err != nil || current.State.ThreadID != "thread-2" {
		t.Fatalf("draft was not saved before shutdown: %+v %v", current, err)
	}

	if err := h.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
	if err := h.Shutdown(nil); err != nil {
		t.Fatalf("second shutdown: %v", err)
	}
	if _, err := h.Bootstrap(ctx); !errors.Is(err, errShutdown) {
		t.Fatalf("Bootstrap after shutdown: %v", err)
	}
	if _, err := h.StartDemo(ctx); !errors.Is(err, errShutdown) {
		t.Fatalf("StartDemo after shutdown: %v", err)
	}
	if _, err := h.ExitDemo(ctx); !errors.Is(err, errShutdown) {
		t.Fatalf("ExitDemo after shutdown: %v", err)
	}
	if _, err := h.PickProjectDirectory(ctx); !errors.Is(err, errShutdown) {
		t.Fatalf("PickProjectDirectory after shutdown: %v", err)
	}
	if _, err := h.PickDirectory(ctx, "Open folder"); !errors.Is(err, errShutdown) {
		t.Fatalf("PickDirectory after shutdown: %v", err)
	}

	restored, err := h.RestoreWorkbench(ctx)
	if err != nil || restored.State.ThreadID != "" || len(restored.State.Drafts) != 0 {
		t.Fatalf("shutdown retained drafts: %+v %v", restored, err)
	}
	if err := h.SaveWorkbench(ctx, page.Page, 2, WorkbenchState{ThreadID: "stale"}); err != nil {
		t.Fatal(err)
	}
	if after, err := h.RestoreWorkbench(ctx); err != nil || after.State.ThreadID != "" {
		t.Fatalf("stale renderer revived drafts after shutdown: %+v %v", after, err)
	}
}

func TestOpenFile(t *testing.T) {
	ctx := t.Context()
	h, err := startHost(t)
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	opened := ""
	h.openFile = func(p string) error { opened = p; return nil }

	root := t.TempDir()
	h.pick = func(string) ([]string, error) { return []string{root}, nil }
	if _, err := h.PickProjectDirectory(ctx); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	realFile, err := existingFile(file)
	if err != nil {
		t.Fatal(err)
	}

	if err := h.OpenFile(ctx, file); err != nil || opened != realFile {
		t.Fatalf("OpenFile authorized file: %v %q, want %q", err, opened, realFile)
	}

	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	dataFile := filepath.Join(h.dataDir, "outside-workspace.txt")
	if err := os.MkdirAll(h.dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataFile, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "   ", root, sub, outsideDir, outsideFile, dataFile, filepath.Join(root, "missing.txt")} {
		opened = ""
		if err := h.OpenFile(ctx, bad); err == nil || opened != "" {
			t.Fatalf("OpenFile accepted %q: %v (%q)", bad, err, opened)
		}
	}

	// Symlinks are resolved before containment checks: an alias inside the root
	// to an authorized file opens, while directory links and escapes are refused.
	insideLink := filepath.Join(root, "alias.txt")
	if err := os.Symlink(file, insideLink); err == nil {
		opened = ""
		if err := h.OpenFile(ctx, insideLink); err != nil || opened != realFile {
			t.Fatalf("OpenFile authorized symlink: %v %q", err, opened)
		}
	}
	dirLink := filepath.Join(root, "dirlink")
	if err := os.Symlink(sub, dirLink); err == nil {
		opened = ""
		if err := h.OpenFile(ctx, dirLink); err == nil || opened != "" {
			t.Fatalf("OpenFile accepted directory symlink: %v %q", err, opened)
		}
	}
	escapeLink := filepath.Join(root, "escape.txt")
	if err := os.Symlink(outsideFile, escapeLink); err == nil {
		opened = ""
		if err := h.OpenFile(ctx, escapeLink); err == nil || opened != "" {
			t.Fatalf("OpenFile accepted symlink escape: %v %q", err, opened)
		}
	}

	for _, raw := range []string{"", "file:///tmp/index.html", "https://example.org", "mygo://localhost.evil", "mygo://user@localhost/", "http://localhost:5173"} {
		h.caller = func(context.Context) string { return raw }
		opened = ""
		if err := h.OpenFile(ctx, file); !errors.Is(err, errCaller) || opened != "" {
			t.Fatalf("OpenFile allowed %q: %v %q", raw, err, opened)
		}
	}
	h.caller = func(context.Context) string { return frontend + "/" }

	opened = ""
	h.demo = true
	if err := h.OpenFile(ctx, file); err == nil || !strings.Contains(err.Error(), "demo") || opened != "" {
		t.Fatalf("OpenFile allowed in --demo mode: %v %q", err, opened)
	}
	h.demo = false
	h.demoEngine = &embedded.DemoInstance{}
	if err := h.OpenFile(ctx, file); err == nil || !strings.Contains(err.Error(), "demo") || opened != "" {
		t.Fatalf("OpenFile allowed in in-app demo: %v %q", err, opened)
	}
	h.demoEngine = nil

	h.openFile = nil
	opened = ""
	if err := h.OpenFile(ctx, file); err == nil || !strings.Contains(err.Error(), "unavailable") || opened != "" {
		t.Fatalf("OpenFile without opener: %v %q", err, opened)
	}
	h.openFile = func(p string) error { opened = p; return nil }

	if err := h.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
	opened = ""
	if err := h.OpenFile(ctx, file); !errors.Is(err, errShutdown) || opened != "" {
		t.Fatalf("OpenFile after shutdown: %v %q", err, opened)
	}
}

func TestAttentionTitle(t *testing.T) {
	for _, tc := range []struct {
		count int
		want  string
	}{
		{-5, "AgentHub"},
		{0, "AgentHub"},
		{1, "(1) AgentHub"},
		{12, "(12) AgentHub"},
	} {
		if got := attentionTitle(tc.count); got != tc.want {
			t.Errorf("attentionTitle(%d) = %q, want %q", tc.count, got, tc.want)
		}
	}
}

func TestSetAttentionCount(t *testing.T) {
	ctx := t.Context()
	h := &HostService{caller: func(context.Context) string { return frontend + "/" }}
	for _, raw := range []string{"", "file:///tmp/index.html", "https://example.org", "mygo://localhost.evil", "mygo://user@localhost/", "http://localhost:5173"} {
		h.caller = func(context.Context) string { return raw }
		if err := h.SetAttentionCount(ctx, 4); !errors.Is(err, errCaller) || h.attentionCount() != 0 {
			t.Fatalf("SetAttentionCount allowed %q: %v (count %d)", raw, err, h.attentionCount())
		}
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	if err := h.SetAttentionCount(ctx, -7); err != nil {
		t.Fatal(err)
	}
	if got := h.attentionCount(); got != 0 {
		t.Fatalf("negative attention count = %d, want 0", got)
	}
	if err := h.SetAttentionCount(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if got := h.attentionCount(); got != 3 || attentionTitle(got) != "(3) AgentHub" {
		t.Fatalf("attention count = %d", got)
	}
	// The window/tray update is a no-op until MyGo is running; headless tests
	// must still record the clamped count without panicking.
	h.attachDesktop(nil, nil)
	if err := h.SetAttentionCount(ctx, -1); err != nil || h.attentionCount() != 0 || attentionTitle(h.attentionCount()) != "AgentHub" {
		t.Fatalf("headless clamp: %v %d", err, h.attentionCount())
	}
	if err := h.SetAttentionCount(ctx, 2); err != nil || h.attentionCount() != 2 {
		t.Fatalf("headless update: %v %d", err, h.attentionCount())
	}
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	if err := h.SetAttentionCount(ctx, 1); !errors.Is(err, errShutdown) || h.attentionCount() != 2 {
		t.Fatalf("SetAttentionCount after shutdown: %v (count %d)", err, h.attentionCount())
	}
}

func TestParseFolderArgument(t *testing.T) {
	dir := t.TempDir()
	real, err := existingDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := parseFolderArgument(nil, false); err != nil || got != "" {
		t.Fatalf("no positional argument: %q %v", got, err)
	}
	if got, err := parseFolderArgument([]string{dir}, false); err != nil || got != real {
		t.Fatalf("valid folder: %q %v", got, err)
	}
	if _, err := parseFolderArgument([]string{filepath.Join(dir, "missing")}, false); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("missing folder: %v", err)
	}
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := parseFolderArgument([]string{file}, false); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("file as folder: %v", err)
	}
	if _, err := parseFolderArgument([]string{dir}, true); err == nil || !strings.Contains(err.Error(), "--demo") {
		t.Fatalf("--demo with folder: %v", err)
	}
	if _, err := parseFolderArgument([]string{dir, dir}, false); err == nil || !strings.Contains(err.Error(), "positional") {
		t.Fatalf("extra positional args: %v", err)
	}
}

func TestLaunchFolderArgument(t *testing.T) {
	ctx := t.Context()
	folder := t.TempDir()
	file := filepath.Join(folder, "hello.txt")
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := startHost(t, folder)
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	b, err := h.Bootstrap(ctx)
	if err != nil || b.OpenedFolder == "" {
		t.Fatalf("bootstrap opened folder: %+v %v", b, err)
	}
	if !h.engine.IsAuthorizedPath(file) {
		t.Fatal("launch folder was not authorized")
	}
	var snap struct {
		Projects []struct {
			WorkspaceRoot string `json:"workspace_root"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(snapshot(t, b, webOrigin(), b.BearerToken, 200)), &snap); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range snap.Projects {
		if p.WorkspaceRoot == b.OpenedFolder {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("opened folder %q absent from workbench snapshot", b.OpenedFolder)
	}
}

func TestEngineLockedHandledGracefully(t *testing.T) {
	data := filepath.Join(t.TempDir(), "engine data")
	first, err := startHost(t, "--data-dir", data)
	if err != nil || first == nil {
		t.Fatalf("first instance: %v", err)
	}
	second, err := startHost(t, "--data-dir", data)
	if second != nil || !errors.Is(err, errEngineLocked) || !isEngineLocked(err) {
		t.Fatalf("second instance: host=%v err=%v", second, err)
	}

	var buf strings.Builder
	title, body := "", ""
	if got := handleStartError(err, func(t, b string) error {
		title, body = t, b
		return nil
	}, &buf); got != nil {
		t.Fatalf("handled notify returned %v", got)
	}
	if title != "AgentHub" || !strings.Contains(body, "already running") || buf.Len() != 0 {
		t.Fatalf("notify = %q / %q stderr=%q", title, body, buf.String())
	}

	buf.Reset()
	if got := handleStartError(err, func(string, string) error { return errNotificationsDisabled }, &buf); got != nil {
		t.Fatalf("stderr fallback returned %v", got)
	}
	msg := buf.String()
	if !strings.Contains(msg, "already running") || strings.Contains(msg, "ENGINE_LOCKED") || !strings.HasSuffix(msg, "\n") {
		t.Fatalf("stderr fallback = %q", msg)
	}

	other := errors.New("unrelated startup failure")
	if got := handleStartError(other, func(string, string) error {
		t.Fatal("notification sent for an unrelated error")
		return nil
	}, &buf); !errors.Is(got, other) {
		t.Fatalf("unrelated error = %v", got)
	}
}

func TestDesktopPrefsRPCsAndBootstrap(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	if err := saveDesktopPrefs(data, desktopPrefs{
		ThemeSource:   "dark",
		ZoomFactor:    1.25,
		CloseBehavior: "tray",
	}); err != nil {
		t.Fatal(err)
	}

	h, err := startHost(t, "--data-dir", data)
	if err != nil {
		t.Fatal(err)
	}

	// Untrusted callers must be rejected by all new RPCs.
	for _, raw := range []string{"", "file:///tmp/index.html", "https://example.org", "mygo://localhost.evil", "mygo://user@localhost/", "http://localhost:5173"} {
		h.caller = func(context.Context) string { return raw }
		if _, err := h.SetZoomFactor(ctx, 1.1); !errors.Is(err, errCaller) {
			t.Fatalf("SetZoomFactor allowed %q: %v", raw, err)
		}
		if _, err := h.GetZoomFactor(ctx); !errors.Is(err, errCaller) {
			t.Fatalf("GetZoomFactor allowed %q: %v", raw, err)
		}
		if err := h.SetThemeSource(ctx, "light"); !errors.Is(err, errCaller) {
			t.Fatalf("SetThemeSource allowed %q: %v", raw, err)
		}
		if err := h.SetCloseBehavior(ctx, "quit"); !errors.Is(err, errCaller) {
			t.Fatalf("SetCloseBehavior allowed %q: %v", raw, err)
		}
	}

	h.caller = func(context.Context) string { return frontend + "/" }
	b, err := h.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.Platform != runtime.GOOS || !b.NativeTitleBar || b.ZoomFactor != 1.25 || b.ThemeSource != "dark" || b.CloseBehavior != "tray" {
		t.Fatalf("bootstrap desktop metadata mismatch: %+v", b)
	}
	if got, err := h.GetZoomFactor(ctx); err != nil || got != 1.25 {
		t.Fatalf("GetZoomFactor initial = %v (%v), want 1.25", got, err)
	}

	// Clamping and rounding.
	if got, err := h.SetZoomFactor(ctx, 0.25); err != nil || got != 0.75 {
		t.Fatalf("SetZoomFactor low clamp = %v (%v), want 0.75", got, err)
	}
	if got, err := h.SetZoomFactor(ctx, 2.5); err != nil || got != 1.5 {
		t.Fatalf("SetZoomFactor high clamp = %v (%v), want 1.5", got, err)
	}
	if got, err := h.SetZoomFactor(ctx, 1.126); err != nil || got != 1.13 {
		t.Fatalf("SetZoomFactor round = %v (%v), want 1.13", got, err)
	}
	if got, err := h.GetZoomFactor(ctx); err != nil || got != 1.13 {
		t.Fatalf("GetZoomFactor updated = %v (%v), want 1.13", got, err)
	}

	// Invalid theme source / close behavior must be rejected without mutating saved state.
	if err := h.SetThemeSource(ctx, "sepia"); err == nil {
		t.Fatal("SetThemeSource accepted invalid theme")
	}
	if err := h.SetCloseBehavior(ctx, "minimize"); err == nil {
		t.Fatal("SetCloseBehavior accepted invalid mode")
	}

	// Valid updates persist to desktop-prefs.json and surface via Bootstrap.
	if err := h.SetThemeSource(ctx, " LIGHT "); err != nil {
		t.Fatalf("SetThemeSource valid: %v", err)
	}
	if err := h.SetCloseBehavior(ctx, " QUIT "); err != nil {
		t.Fatalf("SetCloseBehavior valid: %v", err)
	}
	b, err = h.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.ZoomFactor != 1.13 || b.ThemeSource != "light" || b.CloseBehavior != "quit" {
		t.Fatalf("bootstrap after updates = %+v", b)
	}
	persisted := loadDesktopPrefs(data)
	if persisted != (desktopPrefs{ThemeSource: "light", ZoomFactor: 1.13, CloseBehavior: "quit"}) {
		t.Fatalf("persisted prefs = %+v", persisted)
	}

	// persistZoomFactor ignores invalid values and persists valid clamped values.
	h.persistZoomFactor(0)
	h.persistZoomFactor(math.NaN())
	if got := loadDesktopPrefs(data).ZoomFactor; got != 1.13 {
		t.Fatalf("invalid persistZoomFactor overwrote zoom: %v", got)
	}
	h.persistZoomFactor(1.4)
	if got := loadDesktopPrefs(data).ZoomFactor; got != 1.4 {
		t.Fatalf("persistZoomFactor = %v, want 1.4", got)
	}

	// Shutdown rejects all preference RPCs.
	if err := h.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.SetZoomFactor(ctx, 1.0); !errors.Is(err, errShutdown) {
		t.Fatalf("SetZoomFactor after shutdown: %v", err)
	}
	if _, err := h.GetZoomFactor(ctx); !errors.Is(err, errShutdown) {
		t.Fatalf("GetZoomFactor after shutdown: %v", err)
	}
	if err := h.SetThemeSource(ctx, "dark"); !errors.Is(err, errShutdown) {
		t.Fatalf("SetThemeSource after shutdown: %v", err)
	}
	if err := h.SetCloseBehavior(ctx, "tray"); !errors.Is(err, errShutdown) {
		t.Fatalf("SetCloseBehavior after shutdown: %v", err)
	}
}

func TestShouldHideOnCloseAndSingleInstancePolicy(t *testing.T) {
	ctx := t.Context()
	h := &HostService{
		caller: func(context.Context) string { return frontend + "/" },
		prefs:  defaultDesktopPrefs(),
	}

	// Default "quit" never hides, even with a tray icon attached.
	if h.shouldHideOnClose() {
		t.Fatal("default quit mode should not hide on close")
	}
	h.attachDesktop(nil, &mygo.Tray{})
	if h.shouldHideOnClose() {
		t.Fatal("quit mode with tray should not hide on close")
	}

	// "tray" without a tray icon must not trap the window hidden.
	h.attachDesktop(nil, nil)
	if err := h.SetCloseBehavior(ctx, "tray"); err != nil {
		t.Fatal(err)
	}
	if h.shouldHideOnClose() {
		t.Fatal("tray mode without a tray icon should not hide on close")
	}

	// "tray" with a tray icon hides until an explicit quit begins.
	h.attachDesktop(nil, &mygo.Tray{})
	if !h.shouldHideOnClose() {
		t.Fatal("tray mode with tray should hide on close")
	}
	h.markQuitting()
	if h.shouldHideOnClose() {
		t.Fatal("explicit quit must override close-to-tray")
	}

	// Single-instance lock applies only to normal default-data-dir launches.
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{nil, true},
		{[]string{"--demo"}, false},
		{[]string{"--data-dir", t.TempDir()}, false},
	} {
		fs := flag.NewFlagSet("agenthub-desktop", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		cfg, err := parseLaunchConfig(fs, tc.args)
		if err != nil {
			t.Fatalf("parseLaunchConfig(%q): %v", tc.args, err)
		}
		if got := cfg.usesSingleInstance(); got != tc.want {
			t.Errorf("usesSingleInstance(%q) = %v, want %v", tc.args, got, tc.want)
		}
	}
}
