package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain lets the compiled test binary double as a fake agenthub-edge child
// process on every OS (including Windows, which cannot exec a shell script).
func TestMain(m *testing.M) {
	switch mode := os.Getenv("AGENTHUB_EDGE_TEST_HELPER"); mode {
	case "env":
		out := os.Getenv("AGENTHUB_EDGE_TEST_OUT")
		_ = os.WriteFile(out, []byte(os.Getenv("AGENTHUB_EDGE_AUTH_TOKEN")), 0o644)
		fmt.Println("out-line")
		fmt.Fprintln(os.Stderr, "err-line")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "crash":
		counter := os.Getenv("AGENTHUB_EDGE_TEST_OUT")
		f, _ := os.OpenFile(counter, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if f != nil {
			_, _ = f.WriteString("x\n")
			_ = f.Close()
		}
		os.Exit(1)
	case "sleep":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestEdgeLaunchArgs(t *testing.T) {
	args := edgeLaunchArgs("fixtures/app-data/agenthub-edge.sqlite", "127.0.0.1:3210", nil)
	want := []string{
		"--store-backend", "sqlite",
		"--store-db", "fixtures/app-data/agenthub-edge.sqlite",
		"--addr", "127.0.0.1:3210",
		"--runner-profile", "claude-code",
	}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Fatalf("args = %v, want %v", args, want)
	}
	for _, a := range args {
		if a == "claude" || a == "codex" || a == "opencode" {
			t.Fatalf("launch args must never contain raw CLI names: %v", args)
		}
	}
}

func TestEdgeLaunchArgsIncludesAllowlistWhenProvided(t *testing.T) {
	home := `C:\Users\Test`
	args := edgeLaunchArgs("db.sqlite", "127.0.0.1:3210", &home)
	if len(args) != 10 || args[len(args)-2] != "--workspace-allowlist" || args[len(args)-1] != home {
		t.Fatalf("args = %v", args)
	}
}

func TestReadinessSnapshotIsSidecarOnly(t *testing.T) {
	svc := NewEdgeService(EdgeOptions{
		EdgePath:   "missing-agenthub-edge",
		Token:      "aght_" + strings.Repeat("a", 64),
		Getenv:     func(string) string { return "" },
		PortProbe:  func(int) bool { return false },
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

func TestReadinessReportsPreflightBlockerWhenBinaryMissing(t *testing.T) {
	svc := NewEdgeService(EdgeOptions{
		EdgePath:  filepath.Join(t.TempDir(), "missing-agenthub-edge"),
		Token:     "aght_ok",
		Getenv:    func(string) string { return "" },
		PortProbe: func(int) bool { return false },
	})
	r := svc.GetHostReadiness(context.Background())
	if r.Preflight.SidecarAvailable || r.Preflight.FallbackExecutableAvailable {
		t.Fatalf("preflight should report no binary: %+v", r.Preflight)
	}
	if r.Preflight.Status != "blocked" {
		t.Fatalf("status = %q", r.Preflight.Status)
	}
	if r.Preflight.Blocker == nil || *r.Preflight.Blocker != "Local Edge sidecar is not bundled and fallback executable is missing" {
		t.Fatalf("blocker = %v", r.Preflight.Blocker)
	}
}

func TestTokenGenerationFailureBlocksStartup(t *testing.T) {
	svc := NewEdgeService(EdgeOptions{
		EdgePath: "agenthub-edge",
		Getenv:   func(string) string { return "" },
		PortProbe: func(int) bool { return false },
		TokenGenerator: func() (string, error) {
			return "", errors.New("entropy unavailable")
		},
	})
	r := svc.GetHostReadiness(context.Background())
	if r.Preflight.Status != "blocked" || r.Preflight.AuthTokenReady {
		t.Fatalf("preflight = %+v", r.Preflight)
	}
	want := "Local Edge auth token is unavailable; refusing to start Local Edge: entropy unavailable"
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

func TestEdgeRestartBackoffSchedule(t *testing.T) {
	want := []time.Duration{2, 4, 8, 16, 32, 60, 60} // seconds for attempts 1..7
	for i, w := range want {
		got := edgeRestartBackoff(i + 1)
		if got != w*time.Second {
			t.Errorf("attempt %d: got %v want %v", i+1, got, w*time.Second)
		}
	}
}

func helperBinary(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return exe
}

func TestStartEdgePassesTokenEnvAndSpawns(t *testing.T) {
	dir := t.TempDir()
	outFile := filepath.Join(dir, "env.txt")
	t.Setenv("AGENTHUB_EDGE_TEST_HELPER", "env")
	t.Setenv("AGENTHUB_EDGE_TEST_OUT", outFile)

	svc := NewEdgeService(EdgeOptions{
		EdgePath:         helperBinary(t),
		AppDataDir:       filepath.Join(dir, "appdata"),
		Token:            "aght_testtoken",
		Getenv:           func(key string) string { if key == "HOME" { return dir }; return "" },
		PortProbe:        func(int) bool { return false },
		RestartBackoff:   func(int) time.Duration { return time.Hour },
		PersistTokenFile: true,
	})
	if err := svc.StartEdge(context.Background()); err != nil {
		t.Fatalf("StartEdge: %v", err)
	}
	// Wait for the child to write the env file.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(outFile); err == nil {
			if strings.TrimSpace(string(data)) == "aght_testtoken" {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, err := os.ReadFile(outFile)
	if err != nil || strings.TrimSpace(string(data)) != "aght_testtoken" {
		t.Fatalf("token env not observed: %q err=%v", string(data), err)
	}
	tokenFile := filepath.Join(dir, "appdata", EdgeAuthTokenFileName)
	if content, err := os.ReadFile(tokenFile); err != nil || string(content) != "aght_testtoken" {
		t.Fatalf("persisted token file = %q err=%v", string(content), err)
	}
	status := svc.status()
	if !status.Running || status.PID == nil || *status.PID <= 0 {
		t.Fatalf("status = %+v", status)
	}
	// Logs are captured to app-data/edge-logs.
	logs := edgeLogPaths(filepath.Join(dir, "appdata"))
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := os.ReadFile(logs.Stdout); err == nil && strings.Contains(string(c), "out-line") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if c, _ := os.ReadFile(logs.Stdout); !strings.Contains(string(c), "out-line") {
		t.Fatalf("stdout log = %q", string(c))
	}
	if c, _ := os.ReadFile(logs.Stderr); !strings.Contains(string(c), "err-line") {
		t.Fatalf("stderr log = %q", string(c))
	}

	if err := svc.StartEdge(context.Background()); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second StartEdge err = %v", err)
	}
	if err := svc.StopEdge(); err != nil {
		t.Fatalf("StopEdge: %v", err)
	}
	if svc.isRunning() {
		t.Fatalf("should not be running after stop")
	}
	if _, err := os.Stat(tokenFile); !os.IsNotExist(err) {
		t.Fatalf("token file should be removed on stop: %v", err)
	}
	if err := svc.StopEdge(); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("second StopEdge err = %v", err)
	}
}

func TestStartEdgeBlocksWhenPortOccupied(t *testing.T) {
	svc := NewEdgeService(EdgeOptions{
		EdgePath:  helperBinary(t),
		Token:     "aght_ok",
		Getenv:    func(string) string { return "" },
		PortProbe: func(int) bool { return true },
	})
	err := svc.StartEdge(context.Background())
	if err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("err = %v", err)
	}
}

func TestStartEdgeMissingBinaryLogsError(t *testing.T) {
	dir := t.TempDir()
	appData := filepath.Join(dir, "appdata")
	svc := NewEdgeService(EdgeOptions{
		EdgePath:   filepath.Join(dir, "agenthub-edge-missing"),
		AppDataDir: appData,
		Token:      "aght_ok",
		Getenv:     func(string) string { return "" },
		PortProbe:  func(int) bool { return false },
	})
	err := svc.StartEdge(context.Background())
	if err == nil || !strings.Contains(err.Error(), "fallback executable is missing") {
		t.Fatalf("err = %v", err)
	}
	diag := svc.GetLocalEdgeDiagnostics(context.Background())
	if diag.Status.LastError == nil || !strings.Contains(*diag.Status.LastError, "missing") {
		t.Fatalf("last_error = %v", diag.Status.LastError)
	}
	// Readiness now reports the fallback missing.
	if diag.Readiness.Preflight.FallbackExecutableAvailable {
		t.Fatalf("fallback should be reported missing")
	}
}

func TestStartEdgeAutoRestartsAfterCrash(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "starts.txt")
	t.Setenv("AGENTHUB_EDGE_TEST_HELPER", "crash")
	t.Setenv("AGENTHUB_EDGE_TEST_OUT", counter)

	svc := NewEdgeService(EdgeOptions{
		EdgePath:       helperBinary(t),
		AppDataDir:     filepath.Join(dir, "appdata"),
		Token:          "aght_ok",
		Getenv:         func(string) string { return "" },
		PortProbe:      func(int) bool { return false },
		RestartMax:     2,
		RestartBackoff: func(int) time.Duration { return 5 * time.Millisecond },
		Emit:           func(string, any) {},
	})
	if err := svc.StartEdge(context.Background()); err != nil {
		t.Fatalf("StartEdge: %v", err)
	}
	// Wait for 1 initial + 2 restarts = 3 spawns, and then no more.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(counter); err == nil && strings.Count(string(data), "x") >= 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
	data, _ := os.ReadFile(counter)
	starts := strings.Count(string(data), "x")
	if starts != 3 {
		t.Fatalf("starts = %d, want 3 (1 initial + 2 restarts)", starts)
	}
}

func TestHealthPollResetsRestartBudgetAndDetectsZombie(t *testing.T) {
	dir := t.TempDir()
	// A fake edge that never serves /v1/health; it just sleeps.
	t.Setenv("AGENTHUB_EDGE_TEST_HELPER", "sleep")
	var mu sync.Mutex
	var emitted []EdgeHealthPayload
	svc := NewEdgeService(EdgeOptions{
		EdgePath:       helperBinary(t),
		AppDataDir:     filepath.Join(dir, "appdata"),
		Token:          "aght_ok",
		Getenv:         func(string) string { return "" },
		PortProbe:      func(int) bool { return false },
		RestartMax:     2,
		RestartBackoff: func(int) time.Duration { return 10 * time.Millisecond },
		Emit: func(name string, payload any) {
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

	// Force the poll to treat the child as offline (port has no listener),
	// triggering zombie detection and a restart.
	svc.pollHealthOnce(context.Background())

	mu.Lock()
	count := len(emitted)
	mu.Unlock()
	if count != 1 || emitted[0].Online {
		t.Fatalf("expected one offline health event, got %+v", emitted)
	}
	if svc.isRunning() {
		t.Fatalf("zombie child should have been killed")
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
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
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
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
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
	if runtime.GOOS == "windows" {
		t.Skip("exec script fixture is unix-only")
	}
	dir := t.TempDir()
	cliPath := filepath.Join(dir, "fake-claude")
	if err := os.WriteFile(cliPath, []byte("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo 'claude 9.9.9'; fi\n"), 0o755); err != nil {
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
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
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

func TestDiagnosticsShapeAndLogTail(t *testing.T) {
	dir := t.TempDir()
	appData := filepath.Join(dir, "appdata")
	logs := edgeLogPaths(appData)
	if err := os.MkdirAll(logs.Directory, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var stdout strings.Builder
	for i := 0; i < 25; i++ {
		stdout.WriteString("line-" + strings.Repeat("x", i%3) + "\n")
	}
	_ = os.WriteFile(logs.Stdout, []byte(stdout.String()), 0o644)
	_ = os.WriteFile(logs.Stderr, []byte("err-a\nerr-b\n"), 0o644)

	svc := NewEdgeService(EdgeOptions{
		EdgePath:   filepath.Join(dir, "present-edge"),
		AppDataDir: appData,
		Token:      "aght_ok",
		Getenv:     func(string) string { return "" },
		PortProbe:  func(int) bool { return false },
		PackagedLogin: func() PackagedLoginReadiness {
			return BuildPackagedLoginReadiness(
				LoopbackReadiness{Available: true, BindHost: "127.0.0.1"},
				CredentialStoreReadiness{Available: true, Service: DefaultSecretService},
			)
		},
	})
	diag := svc.GetLocalEdgeDiagnostics(context.Background())
	if len(diag.LogTail.Stdout) != 20 {
		t.Fatalf("stdout tail lines = %d, want 20", len(diag.LogTail.Stdout))
	}
	if strings.Join(diag.LogTail.Stderr, "|") != "err-a|err-b" {
		t.Fatalf("stderr tail = %v", diag.LogTail.Stderr)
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
	for _, key := range []string{`"readiness"`, `"status"`, `"local_cli_discovery"`, `"packaged_login"`, `"log_tail"`, `"store_db_policy"`, `"direct_cli_spawn"`, `"credential_store"`} {
		if !strings.Contains(text, key) {
			t.Errorf("diagnostics JSON missing key %s", key)
		}
	}
}
