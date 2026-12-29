package embedded

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func doRequest(t *testing.T, method, url, token string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, string(body)
}

func TestStartOnEphemeralPortWithSQLite(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "edge.db")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := Start(ctx, Options{
		Addr:         "127.0.0.1:0",
		StoreBackend: "sqlite",
		StoreDBPath:  dbPath,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	if !strings.HasPrefix(srv.Addr(), "127.0.0.1:") || strings.HasSuffix(srv.Addr(), ":0") {
		t.Fatalf("Addr() = %q, want bound loopback ip:port", srv.Addr())
	}
	if want := "http://" + srv.Addr(); srv.BaseURL() != want {
		t.Fatalf("BaseURL() = %q, want %q", srv.BaseURL(), want)
	}
	token := srv.AuthToken()
	if !strings.HasPrefix(token, "aght_") || len(token) != len("aght_")+64 {
		t.Fatalf("AuthToken() = %q, want aght_<64 hex>", token)
	}

	// Health is exempt from auth and must report 200 as soon as Start returns.
	resp, body := doRequest(t, http.MethodGet, srv.BaseURL()+"/v1/health", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/health = %d body=%s, want 200", resp.StatusCode, body)
	}

	// Authenticated API: missing and wrong bearer tokens must be rejected.
	projectsURL := srv.BaseURL() + "/v1/projects"
	resp, _ = doRequest(t, http.MethodGet, projectsURL, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /v1/projects without token = %d, want 401", resp.StatusCode)
	}
	resp, _ = doRequest(t, http.MethodGet, projectsURL, "aght_wrong")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /v1/projects with wrong token = %d, want 401", resp.StatusCode)
	}

	// The exposed token must be accepted and the seeded local project returned.
	resp, body = doRequest(t, http.MethodGet, projectsURL, token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/projects with token = %d body=%s, want 200", resp.StatusCode, body)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("projects response is not JSON: %v body=%s", err, body)
	}
	if !strings.Contains(body, "proj_local") {
		t.Fatalf("projects response = %s, want seeded proj_local", body)
	}

	// Close shuts down serving and releases the SQLite handle/WAL.
	if err := srv.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case err := <-waitAsync(srv):
		if err != nil {
			t.Fatalf("Wait after Close = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not return after Close")
	}

	// Second Close and Wait must be idempotent.
	if err := srv.Close(context.Background()); err != nil {
		t.Fatalf("second Close = %v, want nil", err)
	}
	if err := srv.Wait(); err != nil {
		t.Fatalf("Wait() after Close = %v, want nil", err)
	}

	// The bound port must refuse connections once closed.
	client := &http.Client{Timeout: 2 * time.Second}
	if _, err := client.Get(projectsURL); err == nil {
		t.Fatal("request after Close succeeded, want connection failure")
	}

	// The Windows file lock must be released: removing the DB directory
	// (t.TempDir cleanup runs the same RemoveAll) must succeed right now.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read temp dir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected sqlite files on disk")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("RemoveAll after Close: %v (sqlite file lock still held?)", err)
	}
}

func waitAsync(srv *Server) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- srv.Wait() }()
	return ch
}

func TestStartMemoryBackendAndExplicitToken(t *testing.T) {
	srv, err := Start(context.Background(), Options{
		Addr:           "127.0.0.1:0",
		StoreBackend:   "memory",
		LocalAuthToken: "aght_explicit_test_token",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close(context.Background())

	if srv.AuthToken() != "aght_explicit_test_token" {
		t.Fatalf("AuthToken() = %q, want explicit token", srv.AuthToken())
	}
	resp, _ := doRequest(t, http.MethodGet, srv.BaseURL()+"/v1/projects", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token = %d, want 401", resp.StatusCode)
	}
	resp, body := doRequest(t, http.MethodGet, srv.BaseURL()+"/v1/projects", srv.AuthToken())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("explicit token = %d body=%s, want 200", resp.StatusCode, body)
	}
}

func TestStartDevModeHasNoAuthToken(t *testing.T) {
	srv, err := Start(context.Background(), Options{Addr: "127.0.0.1:0", Dev: true})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close(context.Background())

	if srv.AuthToken() != "" {
		t.Fatalf("AuthToken() in dev mode = %q, want empty", srv.AuthToken())
	}
	resp, body := doRequest(t, http.MethodGet, srv.BaseURL()+"/v1/projects", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dev mode projects = %d body=%s, want 200", resp.StatusCode, body)
	}
}

func TestStartContextCancellationShutsDown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	srv, err := Start(ctx, Options{Addr: "127.0.0.1:0", ShutdownTimeout: 3 * time.Second})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	cancel()
	select {
	case err := <-waitAsync(srv):
		if err != nil {
			t.Fatalf("Wait after ctx cancel = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("context cancellation did not shut down server")
	}
	if err := srv.Close(context.Background()); err != nil {
		t.Fatalf("Close after ctx cancel = %v, want nil", err)
	}
}

func TestStartRejectsInvalidOptions(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	cases := []struct {
		name string
		ctx  context.Context
		opts Options
		want string
	}{
		{"cancelled context", canceled, Options{Addr: "127.0.0.1:0"}, "context canceled"},
		{"sqlite without path", context.Background(), Options{Addr: "127.0.0.1:0", StoreBackend: "sqlite"}, "requires StoreDBPath"},
		{"memory with path", context.Background(), Options{Addr: "127.0.0.1:0", StoreBackend: "memory", StoreDBPath: filepath.Join(t.TempDir(), "x.db")}, "requires StoreBackend"},
		{"unknown backend", context.Background(), Options{Addr: "127.0.0.1:0", StoreBackend: "postgres"}, "unknown StoreBackend"},
		{"non-loopback addr", context.Background(), Options{Addr: "0.0.0.0:3210"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, err := Start(tc.ctx, tc.opts)
			if err == nil {
				_ = srv.Close(context.Background())
				t.Fatal("Start succeeded, want error")
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Start error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestStartSQLiteErrorReleasesStore(t *testing.T) {
	// Pointing SQLite at a directory makes open fail cleanly without leaking.
	_, err := Start(context.Background(), Options{
		Addr:         "127.0.0.1:0",
		StoreBackend: "sqlite",
		StoreDBPath:  t.TempDir(),
	})
	if err == nil {
		t.Fatal("Start with directory as sqlite db path succeeded, want error")
	}
	if !strings.Contains(err.Error(), "sqlite") {
		t.Fatalf("error = %v, want sqlite context", err)
	}
}

func TestStartSQLiteRestoresProjectsAfterRestart(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "restart.db")

	first, err := Start(context.Background(), Options{Addr: "127.0.0.1:0", StoreBackend: "sqlite", StoreDBPath: dbPath})
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	resp, _ := doRequest(t, http.MethodGet, first.BaseURL()+"/v1/health", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first health = %d, want 200", resp.StatusCode)
	}
	createReq, _ := http.NewRequest(http.MethodPost, first.BaseURL()+"/v1/projects", strings.NewReader(`{"projectId":"proj_persist","name":"Persist"}`))
	createReq.Header.Set("Authorization", "Bearer "+first.AuthToken())
	createReq.Header.Set("Content-Type", "application/json")
	createResp, err := http.DefaultClient.Do(createReq)
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/projects = %d, want 201", createResp.StatusCode)
	}
	if err := first.Close(context.Background()); err != nil {
		t.Fatalf("first Close: %v", err)
	}

	second, err := Start(context.Background(), Options{Addr: "127.0.0.1:0", StoreBackend: "sqlite", StoreDBPath: dbPath})
	if err != nil {
		t.Fatalf("second Start after Close: %v", err)
	}
	defer second.Close(context.Background())
	_, body := doRequest(t, http.MethodGet, second.BaseURL()+"/v1/projects", second.AuthToken())
	if !strings.Contains(body, "proj_persist") {
		t.Fatalf("restored projects = %s, want proj_persist", body)
	}
}

func TestBuildConfigDefaultsAndTimeout(t *testing.T) {
	cfg, repo, err := buildConfig(Options{})
	if err != nil {
		t.Fatalf("buildConfig: %v", err)
	}
	if cfg.Addr != DefaultAddr {
		t.Fatalf("Addr = %q, want %q", cfg.Addr, DefaultAddr)
	}
	if cfg.ShutdownTimeout != DefaultShutdownTimeout {
		t.Fatalf("ShutdownTimeout = %v, want %v", cfg.ShutdownTimeout, DefaultShutdownTimeout)
	}
	if cfg.AdapterRegistry == nil {
		t.Fatal("AdapterRegistry is nil")
	}
	if len(cfg.AdapterRegistry.List()) == 0 {
		t.Fatal("AdapterRegistry has no adapters")
	}
	repo.Close()
}

func TestDesktopDefaultResolvesToClaudeACP(t *testing.T) {
	cfg, repo, err := buildConfig(Options{DefaultAgent: "claude-code"})
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	agent, err := cfg.AdapterRegistry.Resolve("")
	if err != nil || cfg.AgentDefault != "claude-acp" || agent.Metadata().ID != cfg.AgentDefault {
		t.Fatalf("default %q resolved to %v: %v", cfg.AgentDefault, agent, err)
	}
	if _, err := cfg.AdapterRegistry.Resolve("claude-code"); err == nil {
		t.Fatal("retired adapter registered")
	}
}
