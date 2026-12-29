package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func doEdgeRequest(t *testing.T, method, url, token string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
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

func newEphemeralEdgeService(t *testing.T, appDataDir string) *EdgeService {
	t.Helper()
	return NewEdgeService(EdgeOptions{
		AppDataDir:    appDataDir,
		EphemeralPort: true,
		Getenv:        func(key string) string { return "" },
		Emit:          func(string, any) {},
	})
}

func TestReadinessSnapshotIsInProcessReady(t *testing.T) {
	svc := NewEdgeService(EdgeOptions{
		Token:  "aght_" + strings.Repeat("a", 64),
		Getenv: func(string) string { return "" },
	})
	r := svc.GetHostReadiness(context.Background())

	if r.SidecarName != "agenthub-edge" || r.TargetID != "local-edge" || r.Route != "local-edge-api" {
		t.Fatalf("identity = %+v", r)
	}
	if r.BindAddr != "127.0.0.1:3210" || r.HealthURL != "http://127.0.0.1:3210/v1/health" {
		t.Fatalf("addr = %q/%q", r.BindAddr, r.HealthURL)
	}
	if r.LogPaths.Stdout != "<app-data>/edge-logs/local-edge.stdout.log" {
		t.Fatalf("stdout = %q", r.LogPaths.Stdout)
	}
	if !r.Preflight.AuthTokenReady {
		t.Fatalf("auth token should be ready")
	}
	// Edge is embedded in the desktop binary: no sidecar binary or fallback is
	// required, so preflight is ready even before Start.
	if !r.Preflight.SidecarAvailable || r.Preflight.FallbackExecutableAvailable {
		t.Fatalf("preflight = %+v", r.Preflight)
	}
	if r.Preflight.Status != "ready" || r.Preflight.Blocker != nil {
		t.Fatalf("preflight status = %+v", r.Preflight)
	}
	wantArgs := "--store-backend|sqlite|--store-db|<app-data>/agenthub-edge.sqlite|--addr|127.0.0.1:3210|--runner-profile|claude-code"
	if strings.Join(r.SidecarArgs, "|") != wantArgs {
		t.Fatalf("sidecar_args = %v", r.SidecarArgs)
	}
	if r.Running || r.DirectCLISpawn {
		t.Fatalf("running=%v direct=%v", r.Running, r.DirectCLISpawn)
	}
	// Readiness must never leak user paths or raw CLI names.
	for _, arg := range r.SidecarArgs {
		if strings.Contains(arg, "Users") || strings.Contains(arg, "AppData") {
			t.Fatalf("readiness leaked user path: %v", r.SidecarArgs)
		}
	}
	if r.StoreDBPolicy != ReadinessStoreDBPlaceholder {
		t.Fatalf("store_db_policy = %q", r.StoreDBPolicy)
	}
	if r.StoreReadinessManifestSchema != EdgeStoreReadinessManifestSchema || r.ExpectedStoreMigrationVersion != EdgeStoreExpectedMigrationVersion {
		t.Fatalf("store schema = %q v%d", r.StoreReadinessManifestSchema, r.ExpectedStoreMigrationVersion)
	}
}

func noCLI(string) (string, error) { return "", os.ErrNotExist }

func TestTokenGenerationFailureBlocksStartup(t *testing.T) {
	svc := NewEdgeService(EdgeOptions{
		LookPath: noCLI,
		Getenv:   func(string) string { return "" },
		TokenGenerator: func() (string, error) {
			return "", errors.New("entropy unavailable: private-token-fixture")
		},
	})
	r := svc.GetHostReadiness(context.Background())
	if r.Preflight.Status != "blocked" || r.Preflight.AuthTokenReady {
		t.Fatalf("preflight = %+v", r.Preflight)
	}
	want := "Local Edge auth token is unavailable; refusing to start Local Edge"
	if r.Preflight.Blocker == nil || *r.Preflight.Blocker != want {
		t.Fatalf("blocker = %v", r.Preflight.Blocker)
	}
	if _, err := svc.GetAuthToken(context.Background()); err == nil || err.Error() != want {
		t.Fatalf("GetAuthToken err = %v", err)
	}
	if err := svc.StartEdge(context.Background()); err == nil || err.Error() != want {
		t.Fatalf("StartEdge err = %v", err)
	}
	st := svc.GetLocalEdgeDiagnostics(context.Background()).Status
	if st.LastError == nil || *st.LastError != want {
		t.Fatalf("last_error = %v", st.LastError)
	}
}

func TestGenerateLocalAuthTokenShape(t *testing.T) {
	token, err := generateLocalAuthToken()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if !strings.HasPrefix(token, "aght_") {
		t.Fatalf("prefix = %q", token)
	}
	if len(token) != len("aght_")+64 {
		t.Fatalf("length = %d", len(token))
	}
	hexPart := token[len("aght_"):]
	for _, r := range hexPart {
		if !strings.ContainsRune("0123456789abcdef", r) {
			t.Fatalf("non-hex char %q in %q", r, token)
		}
	}
	token2, _ := generateLocalAuthToken()
	if token == token2 {
		t.Fatalf("tokens must be unique")
	}
}

func TestGenerateTokenFailureFromReader(t *testing.T) {
	_, err := generateLocalAuthTokenFrom(failingReader{})
	if err == nil || !strings.Contains(err.Error(), "Failed to generate Edge auth token") {
		t.Fatalf("err = %v", err)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestStartEdgeRunsEmbeddedEdgeInProcess(t *testing.T) {
	dir := t.TempDir()
	appData := filepath.Join(dir, "appdata")

	// A canceled caller context must block startup.
	startCtx, cancelStart := context.WithCancel(context.Background())
	cancelStart()
	canceled := newEphemeralEdgeService(t, appData)
	if err := canceled.StartEdge(startCtx); err == nil {
		t.Fatal("StartEdge with canceled ctx succeeded, want error")
	}

	svc := newEphemeralEdgeService(t, appData)
	if err := svc.StartEdge(context.Background()); err != nil {
		t.Fatalf("StartEdge: %v", err)
	}
	// The server lifetime is owned by EdgeService, not by the caller's ctx:
	// MyGo cancels the context passed to a bound method when the page
	// navigates away, which must not stop Local Edge.
	token, err := svc.GetAuthToken(context.Background())
	if err != nil {
		t.Fatalf("GetAuthToken: %v", err)
	}
	if !strings.HasPrefix(token, "aght_") || len(token) != len("aght_")+64 {
		t.Fatalf("token = %q, want aght_<64 hex>", token)
	}

	readiness := svc.GetHostReadiness(context.Background())
	if !readiness.Running {
		t.Fatalf("readiness not running: %+v", readiness)
	}
	if readiness.PID == nil || *readiness.PID != os.Getpid() {
		t.Fatalf("readiness pid = %v, want in-process pid %d", readiness.PID, os.Getpid())
	}
	if readiness.Port <= 0 || strings.HasSuffix(readiness.BindAddr, ":0") {
		t.Fatalf("readiness bound endpoint = %q port=%d", readiness.BindAddr, readiness.Port)
	}
	// The listener is on loopback and the readiness health URL is reachable.
	resp, body := doEdgeRequest(t, http.MethodGet, readiness.HealthURL, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d body=%s, want 200", readiness.HealthURL, resp.StatusCode, body)
	}

	// Authenticated Edge API rejects missing / wrong tokens and accepts the
	// in-process token exposed through GetAuthToken.
	projectsURL := "http://" + readiness.BindAddr + "/v1/projects"
	resp, _ = doEdgeRequest(t, http.MethodGet, projectsURL, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /v1/projects without token = %d, want 401", resp.StatusCode)
	}
	resp, _ = doEdgeRequest(t, http.MethodGet, projectsURL, "aght_wrong")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /v1/projects with wrong token = %d, want 401", resp.StatusCode)
	}
	resp, body = doEdgeRequest(t, http.MethodGet, projectsURL, token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/projects with token = %d body=%s, want 200", resp.StatusCode, body)
	}
	if !strings.Contains(body, "proj_local") {
		t.Fatalf("projects body = %s, want seeded proj_local", body)
	}

	// Second StartEdge while running must fail closed.
	if err := svc.StartEdge(context.Background()); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second StartEdge err = %v", err)
	}

	// The SQLite store must live under appdata and exist on disk.
	dbPath := edgeStoreDBPath(appData)
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("sqlite store missing at %s: %v", dbPath, err)
	}

	if err := svc.StopEdge(); err != nil {
		t.Fatalf("StopEdge: %v", err)
	}
	if st := svc.GetHostReadiness(context.Background()); st.Running || st.PID != nil {
		t.Fatalf("readiness after stop = %+v", st)
	}

	// The listener must refuse connections after StopEdge.
	client := &http.Client{Timeout: 2 * time.Second}
	if _, err := client.Get(readiness.HealthURL); err == nil {
		t.Fatal("health request after StopEdge succeeded, want connection failure")
	}

	// The Windows file lock must be released: removing the app-data directory
	// (t.TempDir cleanup runs the same RemoveAll) must succeed right now.
	if err := os.RemoveAll(appData); err != nil {
		t.Fatalf("RemoveAll after StopEdge: %v (sqlite file lock still held?)", err)
	}

	// Second StopEdge must report not running.
	if err := svc.StopEdge(); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("second StopEdge err = %v", err)
	}
}

func TestStartEdgePersistsTokenFileAndRemovesOnStop(t *testing.T) {
	dir := t.TempDir()
	appData := filepath.Join(dir, "appdata")
	svc := NewEdgeService(EdgeOptions{
		AppDataDir:       appData,
		EphemeralPort:    true,
		Token:            "aght_testtoken",
		Getenv:           func(string) string { return "" },
		Emit:             func(string, any) {},
		PersistTokenFile: true,
	})
	if err := svc.StartEdge(context.Background()); err != nil {
		t.Fatalf("StartEdge: %v", err)
	}
	tokenFile := filepath.Join(appData, EdgeAuthTokenFileName)
	if content, err := os.ReadFile(tokenFile); err != nil || string(content) != "aght_testtoken" {
		t.Fatalf("persisted token file = %q err=%v", string(content), err)
	}
	if err := svc.StopEdge(); err != nil {
		t.Fatalf("StopEdge: %v", err)
	}
	if _, err := os.Stat(tokenFile); !os.IsNotExist(err) {
		t.Fatalf("token file should be removed on stop: %v", err)
	}
}

func TestStartEdgeFailsWhenPortOccupied(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	svc := NewEdgeService(EdgeOptions{
		LookPath:   noCLI,
		AppDataDir: filepath.Join(t.TempDir(), "appdata"),
		Port:       port,
		Token:      "aght_ok",
		Getenv:     func(string) string { return "" },
		Emit:       func(string, any) {},
	})
	err = svc.StartEdge(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Failed to start Edge Server") {
		t.Fatalf("StartEdge err = %v", err)
	}
	if svc.GetHostReadiness(t.Context()).Running {
		t.Fatal("service must not report running after failed start")
	}
	diag := svc.GetLocalEdgeDiagnostics(context.Background())
	if diag.Status.LastError == nil || !strings.Contains(*diag.Status.LastError, "Failed to start Edge Server") {
		t.Fatalf("last_error = %v", diag.Status.LastError)
	}
}

func TestHealthPollReportsOnlineAndEmitsEvent(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	var emitted []EdgeHealthPayload
	svc := NewEdgeService(EdgeOptions{
		AppDataDir:    filepath.Join(dir, "appdata"),
		EphemeralPort: true,
		Getenv:        func(string) string { return "" },
		Emit: func(name string, payload any) {
			if name != EdgeHealthEvent.Name() {
				return
			}
			if p, ok := payload.(EdgeHealthPayload); ok {
				mu.Lock()
				emitted = append(emitted, p)
				mu.Unlock()
			}
		},
	})
	if err := svc.StartEdge(context.Background()); err != nil {
		t.Fatalf("StartEdge: %v", err)
	}
	defer func() { _ = svc.StopEdge() }()

	health := svc.pollHealthOnce(context.Background())
	if !health.Online {
		t.Fatalf("health = %+v, want online", health)
	}
	mu.Lock()
	count := len(emitted)
	last := EdgeHealthPayload{}
	if count > 0 {
		last = emitted[count-1]
	}
	mu.Unlock()
	if count != 1 || !last.Online {
		t.Fatalf("emitted = %+v, want one online event", emitted)
	}

	// After stop there is no listener, so the probe reports offline.
	if err := svc.StopEdge(); err != nil {
		t.Fatalf("StopEdge: %v", err)
	}
	health = svc.pollHealthOnce(context.Background())
	if health.Online {
		t.Fatalf("health after stop = %+v, want offline", health)
	}
}

func TestParseHealthPayloadVariants(t *testing.T) {
	legacy := parseEdgeHealthPayload([]byte(`{"status":"ok","version":"v1","edgeId":"local"}`))
	if !legacy.Online || legacy.Version == nil || *legacy.Version != "v1" || legacy.EdgeID == nil || *legacy.EdgeID != "local" {
		t.Fatalf("legacy = %+v", legacy)
	}
	envelope := parseEdgeHealthPayload([]byte(`{"code":"OK","data":{"status":"ok","version":"v2","edge_id":"edge-9"}}`))
	if !envelope.Online || envelope.Version == nil || *envelope.Version != "v2" || envelope.EdgeID == nil || *envelope.EdgeID != "edge-9" {
		t.Fatalf("envelope = %+v", envelope)
	}
	invalid := parseEdgeHealthPayload([]byte(`not json`))
	if !invalid.Online || invalid.Version != nil || invalid.EdgeID != nil {
		t.Fatalf("invalid = %+v", invalid)
	}
}

func TestLocalCLIDiscoveryMissingProbeIsNoSpend(t *testing.T) {
	svc := NewEdgeService(EdgeOptions{
		Token:    "aght_ok",
		Getenv:   func(string) string { return "" },
		LookPath: noCLI,
	})
	item := svc.discoverCLI(context.Background(), "codex", "Codex CLI", "agenthub-definitely-missing-cli", "AGENTHUB_MISSING_CLI")
	if item.ID != "codex" || item.Name != "Codex CLI" || item.Installed || item.Version != nil {
		t.Fatalf("item = %+v", item)
	}
	if item.Path != "agenthub-definitely-missing-cli" || !item.NoSpend {
		t.Fatalf("item = %+v", item)
	}
}

func TestLocalCLIDiscoveryManifestAdvertisesGate(t *testing.T) {
	svc := NewEdgeService(EdgeOptions{
		Token:    "aght_ok",
		Getenv:   func(string) string { return "" },
		LookPath: noCLI,
	})
	manifest := svc.GetLocalCLIDiscovery(context.Background())
	if manifest.Mode != "no-spend-discovery" || manifest.ReadinessDoc != "docs/developer-quickstart.md" {
		t.Fatalf("manifest = %+v", manifest)
	}
	if len(manifest.Items) != 3 {
		t.Fatalf("items = %d", len(manifest.Items))
	}
	ids := map[string]bool{}
	for _, item := range manifest.Items {
		if !item.NoSpend {
			t.Errorf("item %s must be no-spend", item.ID)
		}
		ids[item.ID] = true
	}
	for _, want := range []string{"codex", "claude-code", "opencode"} {
		if !ids[want] {
			t.Errorf("missing item %s", want)
		}
	}
}

func TestCLIDiscoveryEnvOverrideAndVersionProbe(t *testing.T) {
	for _, key := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "AGENTHUB_DAEMON_AUTH_TOKEN"} {
		t.Setenv(key, "dummy-probe-credential")
	}
	cliPath := filepath.Join(t.TempDir(), "fake-claude")
	script := "#!/bin/sh\n" +
		"[ -z \"$OPENAI_API_KEY$ANTHROPIC_API_KEY$AGENTHUB_DAEMON_AUTH_TOKEN\" ] || exit 1\n" +
		"if [ \"$1\" = \"--version\" ]; then echo 'claude 9.9.9'; fi\n"
	if runtime.GOOS == "windows" {
		cliPath += ".cmd"
		script = "@echo off\r\n" +
			"if defined OPENAI_API_KEY exit /b 1\r\n" +
			"if defined ANTHROPIC_API_KEY exit /b 1\r\n" +
			"if defined AGENTHUB_DAEMON_AUTH_TOKEN exit /b 1\r\n" +
			"if \"%1\"==\"--version\" echo claude 9.9.9\r\n"
	}
	if err := os.WriteFile(cliPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake cli: %v", err)
	}
	svc := NewEdgeService(EdgeOptions{
		Token: "aght_ok",
		Getenv: func(key string) string {
			if key == "AGENTHUB_CLAUDE_CODE_PATH" {
				return cliPath
			}
			return ""
		},
		LookPath: noCLI,
	})
	manifest := svc.GetLocalCLIDiscovery(context.Background())
	var claude *LocalCliDiscoveryItem
	for i := range manifest.Items {
		if manifest.Items[i].ID == "claude-code" {
			claude = &manifest.Items[i]
		}
	}
	if claude == nil || !claude.Installed || claude.Path != cliPath {
		t.Fatalf("claude = %+v", claude)
	}
	if claude.Version == nil || *claude.Version != "claude 9.9.9" {
		t.Fatalf("version = %v", claude.Version)
	}
}

func TestDiagnosticsShapeIsBackwardCompatible(t *testing.T) {
	dir := t.TempDir()
	appData := filepath.Join(dir, "appdata")
	svc := NewEdgeService(EdgeOptions{
		LookPath:      noCLI,
		AppDataDir:    appData,
		EphemeralPort: true,
		Token:         "aght_ok",
		Getenv:        func(string) string { return "" },
		Emit:          func(string, any) {},
		PackagedLogin: func() PackagedLoginReadiness {
			return BuildPackagedLoginReadiness(
				LoopbackReadiness{Available: true, BindHost: "127.0.0.1"},
				CredentialStoreReadiness{Available: true, Service: DefaultSecretService},
			)
		},
	})
	if err := svc.StartEdge(context.Background()); err != nil {
		t.Fatalf("StartEdge: %v", err)
	}
	defer func() { _ = svc.StopEdge() }()

	diag := svc.GetLocalEdgeDiagnostics(context.Background())
	if !diag.Readiness.Running || !diag.Status.Running {
		t.Fatalf("diagnostics not running: %+v", diag)
	}
	// In-process Edge writes no per-process log files.
	if len(diag.LogTail.Stdout) != 0 || len(diag.LogTail.Stderr) != 0 {
		t.Fatalf("log tail = %+v, want empty", diag.LogTail)
	}
	if diag.Readiness.Preflight.Status != "ready" || !diag.Readiness.Preflight.SidecarAvailable {
		t.Fatalf("preflight = %+v", diag.Readiness.Preflight)
	}
	if diag.PackagedLogin.RealE2E.Status != "proposal_only" {
		t.Fatalf("real_e2e = %+v", diag.PackagedLogin.RealE2E)
	}
	if diag.LocalCLIDiscovery.Mode != "no-spend-discovery" {
		t.Fatalf("discovery mode = %q", diag.LocalCLIDiscovery.Mode)
	}
	// JSON tags match the historical Tauri payload consumed by the renderer.
	raw, err := json.Marshal(diag)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	text := string(raw)
	for _, key := range []string{
		`"readiness"`, `"status"`, `"local_cli_discovery"`, `"packaged_login"`, `"log_tail"`,
		`"store_db_policy"`, `"direct_cli_spawn"`, `"credential_store"`,
		`"sidecar_available"`, `"fallback_executable_available"`, `"auth_token_ready"`,
		`"store_backend"`, `"sidecar_args"`, `"expected_store_migration_version"`,
	} {
		if !strings.Contains(text, key) {
			t.Errorf("diagnostics JSON missing key %s", key)
		}
	}
	// Diagnostics must never echo the bearer token.
	token, _ := svc.GetAuthToken(context.Background())
	if token != "" && strings.Contains(text, token) {
		t.Fatal("diagnostics JSON leaked the Edge auth token")
	}
}

func TestEmbeddedDirectSDK(t *testing.T) {
	// A missing override must never fall through to a real provider or local CLI.
	for _, provider := range []string{"OPENAI", "ANTHROPIC"} {
		t.Setenv(provider+"_BASE_URL", "http://127.0.0.1:0")
		t.Setenv(provider+"_API_KEY", "")
	}
	if runtime.GOOS == "windows" {
		t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32"))
	} else {
		t.Setenv("PATH", "/usr/bin:/bin")
	}
	for _, tc := range []struct{ provider, source string }{
		{"openai", "env"}, {"openai", "options"},
		{"anthropic", "env"}, {"anthropic", "options"},
	} {
		t.Run(tc.provider+"/"+tc.source, func(t *testing.T) {
			provider := tc.provider
			ctx := t.Context()
			key := "dummy-" + provider + "-credential"
			const model = "desktop-fixture-model"
			called := make(chan struct{}, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model  string
					Stream bool
				}
				if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != model || !body.Stream {
					t.Error("expected a streaming POST using the configured model")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if provider == "openai" {
					if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+key {
						t.Error("incorrect OpenAI endpoint or API key")
					}
					io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
				} else {
					if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != key {
						t.Error("incorrect Anthropic endpoint or API key")
					}
					io.WriteString(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n")
				}
				select {
				case called <- struct{}{}:
				default:
					t.Error("unexpected repeated SDK call")
				}
			}))
			defer upstream.Close()
			dir := t.TempDir()
			env := map[string]string{
				"HOME":                   dir,
				"AGENTHUB_DEFAULT_AGENT": provider + "-sdk",
				"AGENTHUB_AGENT_MODEL":   model,
				"ANTHROPIC_API_KEY":      "  ",
			}
			var events []any
			opts := EdgeOptions{
				AppDataDir: dir, EphemeralPort: true, LookPath: noCLI,
				Getenv: func(k string) string { return env[k] },
				Emit:   func(name string, payload any) { events = append(events, name, payload) },
			}
			prefix := strings.ToUpper(provider)
			if tc.source == "env" {
				env[prefix+"_API_KEY"], env[prefix+"_BASE_URL"] = key, upstream.URL+"/v1"
			} else {
				// Explicit options win even if a different value is in the environment.
				env[prefix+"_API_KEY"], env[prefix+"_BASE_URL"] = "wrong-key", "http://127.0.0.1:0"
				env["AGENTHUB_AGENT_MODEL"], env["AGENTHUB_DEFAULT_AGENT"] = "wrong-model", "unknown-agent"
				opts.DefaultAgent, opts.AgentModel = provider+"-sdk", model
				if provider == "openai" {
					opts.OpenAIAPIKey, opts.OpenAIBaseURL = key, upstream.URL
				} else {
					opts.AnthropicAPIKey, opts.AnthropicBaseURL = key, upstream.URL
				}
			}
			svc := NewEdgeService(opts)
			if err := svc.StartEdge(ctx); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if svc.GetHostReadiness(ctx).Running {
					_ = svc.StopEdge()
				}
			}()
			token, err := svc.GetAuthToken(ctx)
			if err != nil || token == "" {
				t.Fatal("missing Edge bearer")
			}
			r := svc.GetHostReadiness(ctx)
			resp, _ := doEdgeRequest(t, http.MethodGet, r.HealthURL, "")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("health: %d", resp.StatusCode)
			}
			base := "http://" + r.BindAddr + "/v1"
			resp, _ = doEdgeRequest(t, http.MethodGet, base+"/agents", "")
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("unauthenticated agents: %d", resp.StatusCode)
			}
			resp, agents := doEdgeRequest(t, http.MethodGet, base+"/agents", token)
			var catalog struct {
				Data struct{ Items []struct{ ID, Status string } }
			}
			if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(agents), &catalog) != nil {
				t.Fatalf("agents: %d", resp.StatusCode)
			}
			status := map[string]string{}
			for _, a := range catalog.Data.Items {
				status[a.ID] = a.Status
			}
			_, openai := status["openai-sdk"]
			_, anthropic := status["anthropic-sdk"]
			if status[provider+"-sdk"] != "available" || openai == anthropic {
				t.Fatalf("unexpected adapter availability: %v", status)
			}

			// Omit agentId and model so the real registry must use the desktop defaults.
			raw, err := json.Marshal(map[string]string{"threadId": "thread_local", "workDir": dir, "prompt": "hello"})
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/runs", bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			resp, err = (&http.Client{Timeout: 5 * time.Second}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusAccepted {
				t.Fatalf("submit run: %d", resp.StatusCode)
			}
			runs := waitForSDKRun(t, base, token)
			select {
			case <-called:
			default:
				t.Fatal("run finished without hitting the local SDK endpoint")
			}
			if !svc.pollHealthOnce(ctx).Online || len(events) == 0 {
				t.Fatal("missing online event")
			}
			for name, value := range map[string]any{
				"readiness":   svc.GetHostReadiness(ctx),
				"diagnostics": svc.GetLocalEdgeDiagnostics(ctx),
				"events":      events, "agents": agents, "runs": runs,
			} {
				data, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(data, []byte(key)) || bytes.Contains(data, []byte(token)) {
					t.Fatalf("%s leaked credentials", name)
				}
			}
			if err := svc.StopEdge(); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(dir); err != nil {
				t.Fatalf("SQLite lock after StopEdge: %v", err)
			}
		})
	}
}

func waitForSDKRun(t *testing.T, base, token string) string {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for SDK run")
		case <-tick.C:
			resp, raw := doEdgeRequest(t, http.MethodGet, base+"/runs?threadId=thread_local", token)
			var runs struct {
				Data struct{ Items []struct{ Status string } }
			}
			if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &runs) != nil || len(runs.Data.Items) != 1 {
				t.Fatalf("expected one SDK run, HTTP %d", resp.StatusCode)
			}
			switch status := runs.Data.Items[0].Status; status {
			case "finished":
				return raw
			case "failed", "cancelled":
				t.Fatalf("SDK run %s", status)
			}
		}
	}
}
