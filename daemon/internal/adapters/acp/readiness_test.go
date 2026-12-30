package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/acp-go-sdk"
)

const (
	readinessPeerLeakSentinel  = "SECRET_PROTOCOL_PAYLOAD_MUST_NOT_APPEAR"
	readinessEnvSecret         = "SECRET_ENV_MUST_NOT_REACH_PROBE_CHILD"
	readinessLingeringDeadline = 15 * time.Second
)

func TestMain(m *testing.M) {
	base := strings.ToLower(filepath.Base(os.Args[0]))
	switch {
	case strings.Contains(base, "agenthub-acp-probe-compatible"):
		os.Exit(runSyntheticReadinessPeer(acp.ProtocolVersionNumber, false, false, false))
	case strings.Contains(base, "agenthub-acp-probe-incompatible"):
		os.Exit(runSyntheticReadinessPeer(999, false, false, false))
	case strings.Contains(base, "agenthub-acp-probe-env"):
		os.Exit(runSyntheticReadinessPeer(acp.ProtocolVersionNumber, true, false, false))
	case strings.Contains(base, "agenthub-acp-probe-eof"):
		os.Exit(runSyntheticReadinessPeer(acp.ProtocolVersionNumber, false, true, false))
	case strings.Contains(base, "agenthub-acp-probe-lingering"):
		os.Exit(runSyntheticReadinessPeer(acp.ProtocolVersionNumber, false, false, true))
	case strings.Contains(base, "agenthub-acp-probe-silent"):
		os.Exit(runSyntheticSilentPeer())
	default:
		os.Exit(m.Run())
	}
}

func runSyntheticReadinessPeer(protocolVersion acp.ProtocolVersion, dumpEnvironment, writeEOFMarker, lingerAfterResponse bool) int {
	executable, err := os.Executable()
	if err != nil {
		return 1
	}
	args, err := json.Marshal(os.Args[1:])
	if err != nil {
		return 1
	}
	if err := os.WriteFile(executable+".args", args, 0o600); err != nil {
		return 1
	}
	if dumpEnvironment {
		if err := os.WriteFile(executable+".env", []byte(strings.Join(os.Environ(), "\n")), 0o600); err != nil {
			return 1
		}
	}
	fmt.Fprintln(os.Stderr, readinessPeerLeakSentinel)

	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return 1
	}
	var request struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
	}
	if err := json.Unmarshal(line, &request); err != nil {
		return 1
	}
	if request.JSONRPC != "2.0" || request.Method != "initialize" || len(request.ID) == 0 {
		return 1
	}

	var listener net.Listener
	if lingerAfterResponse {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 1
		}
		if err := os.WriteFile(executable+".addr", []byte(listener.Addr().String()), 0o600); err != nil {
			return 1
		}
		if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(readinessLingeringDeadline)); err != nil {
			return 1
		}
	}

	response := map[string]any{
		"jsonrpc": "2.0",
		"id":      request.ID,
		"result": map[string]any{
			"protocolVersion": protocolVersion,
			"agentInfo": map[string]any{
				"name":    "synthetic-readiness-peer",
				"title":   readinessPeerLeakSentinel,
				"version": "1.0.0",
			},
			"agentCapabilities": map[string]any{},
			"authMethods":       []any{},
		},
	}
	if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
		return 1
	}
	if lingerAfterResponse {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return 0
			}
			_ = connection.Close()
		}
	}
	_, _ = io.Copy(io.Discard, reader)
	if writeEOFMarker {
		if err := os.WriteFile(executable+".eof", []byte("eof\n"), 0o600); err != nil {
			return 1
		}
	}
	return 0
}

func runSyntheticSilentPeer() int {
	fmt.Fprintln(os.Stderr, readinessPeerLeakSentinel)
	_, _ = io.Copy(io.Discard, os.Stdin)
	return 0
}

func TestInspectReadinessDistinguishesCLIAndNpxLauncher(t *testing.T) {
	pathDir := t.TempDir()
	writeFakePathCommand(t, pathDir, DefaultNpxPath())
	writeFakePathCommand(t, pathDir, platformCommandName("claude"))
	t.Setenv("PATH", pathDir)

	npx := DefaultNpxPath()
	report := InspectReadiness(t.Context(), ReadinessConfig{
		ClaudeACPPath:   npx,
		CodexACPPath:    npx,
		OpencodeACPPath: "opencode",
	})

	if report.Schema != ReadinessSchemaV1 || len(report.Runtimes) != 3 {
		t.Fatalf("report = %+v", report)
	}
	claude := runtimeByID(t, report, "claude-acp")
	if claude.CLI.Status != "found" {
		t.Fatalf("claude CLI = %+v, want found on PATH", claude.CLI)
	}
	if claude.Launcher.Status != "found" || claude.Launcher.Kind != "package_runner" {
		t.Fatalf("claude launcher = %+v, want found package runner", claude.Launcher)
	}
	if claude.Adapter.Status != "unverified" || claude.Adapter.Reason != "npx_launcher_only" {
		t.Fatalf("claude adapter = %+v, npx must not imply adapter availability", claude.Adapter)
	}
	if claude.Protocol.Status != "unverified" || claude.Protocol.AgentVersion != nil {
		t.Fatalf("claude protocol = %+v, want unverified", claude.Protocol)
	}

	codex := runtimeByID(t, report, "codex-acp")
	if codex.CLI.Status != "missing" {
		t.Fatalf("codex CLI = %+v, want missing", codex.CLI)
	}
	if codex.Adapter.Status != "unverified" || codex.Adapter.Reason != "npx_launcher_only" {
		t.Fatalf("codex adapter = %+v, want unverified npx launcher", codex.Adapter)
	}

	opencode := runtimeByID(t, report, "opencode-acp")
	if opencode.CLI.Status != "missing" || opencode.Launcher.Status != "missing" {
		t.Fatalf("opencode CLI/launcher = %+v/%+v, want missing", opencode.CLI, opencode.Launcher)
	}
	if opencode.Adapter.Status != "unavailable" || opencode.Adapter.Reason != "launcher_not_found" {
		t.Fatalf("opencode adapter = %+v, want unavailable", opencode.Adapter)
	}
	for _, runtimeReport := range report.Runtimes {
		if runtimeReport.Authentication != "unknown" || runtimeReport.Session != "unknown" {
			t.Fatalf("%s auth/session = %q/%q, want unknown/unknown", runtimeReport.ID, runtimeReport.Authentication, runtimeReport.Session)
		}
	}

	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"resolvedPath", `"command":`, `"args":`, pathDir} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("default report includes unnecessary host detail %q: %s", forbidden, encoded)
		}
	}
}

func TestInspectReadinessReportsMissingCLIAndLaunchers(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	report := InspectReadiness(t.Context(), ReadinessConfig{
		ClaudeACPPath:   "missing-claude-acp",
		CodexACPPath:    "missing-codex-acp",
		OpencodeACPPath: "missing-opencode",
	})
	for _, runtimeReport := range report.Runtimes {
		if runtimeReport.CLI.Status != "missing" || runtimeReport.Launcher.Status != "missing" {
			t.Errorf("%s CLI/launcher = %+v/%+v, want missing", runtimeReport.ID, runtimeReport.CLI, runtimeReport.Launcher)
		}
		if runtimeReport.Adapter.Status != "unavailable" || runtimeReport.Adapter.Reason != "launcher_not_found" {
			t.Errorf("%s adapter = %+v, want unavailable launcher", runtimeReport.ID, runtimeReport.Adapter)
		}
		if runtimeReport.Protocol.Status != "unverified" || runtimeReport.Protocol.Reason != "launcher_not_found" {
			t.Errorf("%s protocol = %+v, want unverified launcher_not_found", runtimeReport.ID, runtimeReport.Protocol)
		}
	}
}

func TestInspectReadinessExplicitInitializeCompatibleIsSanitized(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	peer := readinessPeerExecutable(t, "compatible")

	report := InspectReadiness(t.Context(), ReadinessConfig{
		ClaudeACPPath: "missing-claude-acp",
		CodexACPPath:  "missing-codex-acp",
		InitializePaths: map[string]string{
			"claude-acp": peer,
		},
		ProbeTimeout: 10 * time.Second,
	})
	claude := runtimeByID(t, report, "claude-acp")
	if claude.Adapter.Status != "verified" || claude.Adapter.Reason != "initialize_succeeded" {
		t.Fatalf("adapter = %+v, want verified initialize", claude.Adapter)
	}
	if claude.Protocol.Status != "compatible" || claude.Protocol.Reason != "protocol_compatible" {
		t.Fatalf("protocol = %+v, want compatible", claude.Protocol)
	}
	if claude.Protocol.AgentVersion == nil || *claude.Protocol.AgentVersion != acp.ProtocolVersionNumber {
		t.Fatalf("agent version = %v, want %d", claude.Protocol.AgentVersion, acp.ProtocolVersionNumber)
	}
	if claude.Protocol.TimeoutMs != 10_000 {
		t.Fatalf("timeoutMs = %d, want 10000", claude.Protocol.TimeoutMs)
	}
	if claude.Authentication != "unknown" || claude.Session != "unknown" {
		t.Fatalf("auth/session = %q/%q, want unknown", claude.Authentication, claude.Session)
	}
	assertPeerArgs(t, peer, nil)

	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), readinessPeerLeakSentinel) || strings.Contains(string(encoded), "synthetic-readiness-peer") {
		t.Fatalf("report leaked peer stderr or raw initialize metadata: %s", encoded)
	}
	if strings.Contains(string(encoded), peer) {
		t.Fatalf("report leaked explicit executable path: %s", encoded)
	}
}

func TestInspectReadinessCredentialIsolation(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("OPENAI_API_KEY", readinessEnvSecret)
	t.Setenv("ANTHROPIC_API_KEY", readinessEnvSecret)
	t.Setenv("AGENTHUB_SERVER_TOKEN", readinessEnvSecret)
	peer := readinessPeerExecutable(t, "env")

	report := InspectReadiness(t.Context(), ReadinessConfig{
		InitializePaths: map[string]string{
			"claude-acp": peer,
		},
		ProbeTimeout: 10 * time.Second,
	})
	if got := runtimeByID(t, report, "claude-acp"); got.Protocol.Status != "compatible" {
		t.Fatalf("protocol = %+v, want compatible", got.Protocol)
	}

	environmentBytes, err := os.ReadFile(peer + ".env")
	if err != nil {
		t.Fatalf("read child environment: %v", err)
	}
	environment := string(environmentBytes)
	if strings.Contains(environment, readinessEnvSecret) {
		t.Fatalf("secret reached probe child environment")
	}
	for _, key := range []string{"OPENAI_API_KEY=", "ANTHROPIC_API_KEY=", "AGENTHUB_SERVER_TOKEN="} {
		if strings.Contains(environment, key) {
			t.Fatalf("child environment retained %s", key)
		}
	}

	var home string
	var pathValue string
	for _, entry := range strings.Split(environment, "\n") {
		if strings.HasPrefix(entry, "HOME=") {
			home = strings.TrimPrefix(entry, "HOME=")
		}
		if strings.HasPrefix(entry, "PATH=") {
			pathValue = strings.TrimPrefix(entry, "PATH=")
		}
	}
	if pathValue == "" {
		t.Fatal("child environment dropped PATH needed by local Node shebang adapters")
	}
	if home == "" || !strings.HasPrefix(filepath.Base(home), "agenthub-acp-probe-") {
		t.Fatalf("child HOME = %q, want isolated readiness temp directory", home)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("isolated probe directory was not removed: stat error = %v", err)
	}
}

func TestInspectReadinessExplicitInitializeIncompatible(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	peer := readinessPeerExecutable(t, "incompatible")

	report := InspectReadiness(t.Context(), ReadinessConfig{
		InitializePaths: map[string]string{
			"opencode-acp": peer,
		},
		ProbeTimeout: 10 * time.Second,
	})
	opencode := runtimeByID(t, report, "opencode-acp")
	if opencode.Adapter.Status != "blocked" || opencode.Adapter.Reason != "protocol_version_mismatch" {
		t.Fatalf("adapter = %+v, want blocked protocol mismatch", opencode.Adapter)
	}
	if opencode.Protocol.Status != "incompatible" || opencode.Protocol.Reason != "protocol_version_mismatch" {
		t.Fatalf("protocol = %+v, want incompatible", opencode.Protocol)
	}
	if opencode.Protocol.AgentVersion == nil || *opencode.Protocol.AgentVersion != 999 {
		t.Fatalf("agent version = %v, want 999", opencode.Protocol.AgentVersion)
	}
	assertPeerArgs(t, peer, []string{"acp"})
}

func TestInspectReadinessExplicitInitializeTimeoutIsBounded(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	peer := readinessPeerExecutable(t, "silent")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	started := time.Now()
	report := InspectReadiness(ctx, ReadinessConfig{
		InitializePaths: map[string]string{
			"opencode-acp": peer,
		},
		ProbeTimeout: 300 * time.Millisecond,
	})
	elapsed := time.Since(started)

	if elapsed > 5*time.Second {
		t.Fatalf("probe elapsed %s, want bounded cleanup", elapsed)
	}
	opencode := runtimeByID(t, report, "opencode-acp")
	if opencode.Adapter.Status != "blocked" || opencode.Adapter.Reason != "initialize_timeout" {
		t.Fatalf("adapter = %+v, want blocked timeout", opencode.Adapter)
	}
	if opencode.Protocol.Status != "timeout" || opencode.Protocol.Reason != "initialize_timeout" {
		t.Fatalf("protocol = %+v, want timeout", opencode.Protocol)
	}
	if opencode.Protocol.AgentVersion != nil || opencode.Protocol.TimeoutMs != 300 {
		t.Fatalf("protocol = %+v, want timeout details without negotiated version", opencode.Protocol)
	}
}

func TestInspectReadinessWindowsCmdWrapperCleansWorkDirAfterEOF(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows .cmd wrapper regression")
	}
	tempRoot := t.TempDir()
	t.Setenv("TEMP", tempRoot)
	t.Setenv("TMP", tempRoot)
	peer := readinessPeerExecutable(t, "eof")
	wrapper := readinessCmdWrapper(t, "claude-acp.cmd", peer)

	report := InspectReadiness(t.Context(), ReadinessConfig{
		InitializePaths: map[string]string{"claude-acp": wrapper},
		ProbeTimeout:    10 * time.Second,
	})
	claude := runtimeByID(t, report, "claude-acp")
	if claude.Adapter.Status != "verified" || claude.Protocol.Status != "compatible" {
		t.Fatalf("cmd wrapper = adapter %+v protocol %+v, want compatible", claude.Adapter, claude.Protocol)
	}
	assertPeerArgs(t, peer, nil)
	eofMarker, err := os.ReadFile(peer + ".eof")
	if err != nil {
		t.Fatalf("read EOF confirmation marker: %v", err)
	}
	if string(eofMarker) != "eof\n" {
		t.Fatalf("EOF confirmation marker = %q, want %q", eofMarker, "eof\n")
	}

	leftovers, err := filepath.Glob(filepath.Join(tempRoot, "agenthub-acp-probe-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("probe work directories remained after cmd wrapper exited: %v", leftovers)
	}
}

func TestInspectReadinessWindowsCmdWrapperKillsLingeringChild(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows .cmd wrapper regression")
	}
	tempRoot := t.TempDir()
	t.Setenv("TEMP", tempRoot)
	t.Setenv("TMP", tempRoot)
	peer := readinessPeerExecutable(t, "lingering")
	wrapper := readinessCmdWrapper(t, "codex-acp.cmd", peer)

	started := time.Now()
	report := InspectReadiness(t.Context(), ReadinessConfig{
		InitializePaths: map[string]string{"codex-acp": wrapper},
		ProbeTimeout:    10 * time.Second,
	})
	elapsed := time.Since(started)

	codex := runtimeByID(t, report, "codex-acp")
	if codex.Adapter.Status != "verified" || codex.Protocol.Status != "compatible" {
		t.Fatalf("cmd wrapper = adapter %+v protocol %+v, want compatible", codex.Adapter, codex.Protocol)
	}
	if elapsed >= 10*time.Second {
		t.Fatalf("probe elapsed %s, want forced child-tree shutdown after the EOF grace", elapsed)
	}
	assertPeerArgs(t, peer, nil)
	addressBytes, err := os.ReadFile(peer + ".addr")
	if err != nil {
		t.Fatalf("read lingering child address: %v", err)
	}
	address := strings.TrimSpace(string(addressBytes))
	rebindCtx, cancelRebind := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancelRebind()
	rebound, err := (&net.ListenConfig{}).Listen(rebindCtx, "tcp", address)
	if err != nil {
		t.Fatalf("lingering child still holds %s after probe returned: %v", address, err)
	}
	if err := rebound.Close(); err != nil {
		t.Fatalf("close rebound listener: %v", err)
	}

	leftovers, err := filepath.Glob(filepath.Join(tempRoot, "agenthub-acp-probe-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("lingering child retained probe work directories: %v", leftovers)
	}
}

func TestInspectReadinessRejectsPackageRunnerAndMissingExplicitPaths(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	marker := filepath.Join(dir, "executed")
	runner := filepath.Join(dir, "npx")
	contents := "#!/bin/sh\ntouch '" + marker + "'\n"
	if runtime.GOOS == "windows" {
		runner += ".cmd"
		contents = "@echo off\r\necho executed>\"" + marker + "\"\r\n"
	}
	if err := os.WriteFile(runner, []byte(contents), 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing-acp")
	directory := filepath.Join(dir, "not-a-file")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}

	report := InspectReadiness(t.Context(), ReadinessConfig{
		InitializePaths: map[string]string{
			"claude-acp":   runner,
			"codex-acp":    missing,
			"opencode-acp": directory,
		},
	})

	claude := runtimeByID(t, report, "claude-acp")
	if claude.Adapter.Reason != "explicit_path_package_runner" {
		t.Fatalf("claude adapter = %+v, want package-runner rejection", claude.Adapter)
	}
	codex := runtimeByID(t, report, "codex-acp")
	if codex.Adapter.Reason != "explicit_path_not_found" {
		t.Fatalf("codex adapter = %+v, want missing-path diagnostic", codex.Adapter)
	}
	opencode := runtimeByID(t, report, "opencode-acp")
	if opencode.Adapter.Reason != "explicit_path_not_file" {
		t.Fatalf("opencode adapter = %+v, want not-a-file diagnostic", opencode.Adapter)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("package runner executed; marker stat error = %v", err)
	}
}

func TestInspectReadinessValidatesResolvedSymlinkTarget(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	peer := readinessPeerExecutable(t, "compatible")
	link := filepath.Join(t.TempDir(), "trusted-acp-link")
	if runtime.GOOS == "windows" {
		link += ".exe"
	}
	if err := os.Symlink(peer, link); err != nil {
		t.Skipf("symlink creation unavailable on this host: %v", err)
	}

	report := InspectReadiness(t.Context(), ReadinessConfig{
		InitializePaths: map[string]string{"claude-acp": link},
		ProbeTimeout:    10 * time.Second,
	})
	claude := runtimeByID(t, report, "claude-acp")
	if claude.Adapter.Status != "verified" || claude.Protocol.Status != "compatible" {
		t.Fatalf("symlinked executable = adapter %+v protocol %+v, want compatible", claude.Adapter, claude.Protocol)
	}
	assertPeerArgs(t, peer, nil)
}

func TestInspectReadinessRejectsPackageRunnerAfterSymlinkResolution(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	target := filepath.Join(dir, "npx")
	link := filepath.Join(dir, "trusted-adapter")
	if runtime.GOOS == "windows" {
		target += ".exe"
		link += ".exe"
	}
	if err := os.WriteFile(target, []byte("not executed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation unavailable on this host: %v", err)
	}

	report := InspectReadiness(t.Context(), ReadinessConfig{
		InitializePaths: map[string]string{"codex-acp": link},
	})
	codex := runtimeByID(t, report, "codex-acp")
	if codex.Adapter.Status != "blocked" || codex.Adapter.Reason != "explicit_path_package_runner" {
		t.Fatalf("adapter = %+v, want package-runner rejection after EvalSymlinks", codex.Adapter)
	}
}

func TestValidateStandaloneExecutableRejectsNonExecutableRegularFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows executable checks use platform resolution rather than Unix mode bits")
	}
	path := filepath.Join(t.TempDir(), "non-executable-adapter")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if resolved, reason := validateStandaloneExecutable(path); resolved != "" || reason != "explicit_path_not_executable" {
		t.Fatalf("validateStandaloneExecutable() = (%q, %q), want not-executable rejection", resolved, reason)
	}
}

func runtimeByID(t *testing.T, report ReadinessReport, id string) RuntimeReadiness {
	t.Helper()
	for _, runtimeReport := range report.Runtimes {
		if runtimeReport.ID == id {
			return runtimeReport
		}
	}
	t.Fatalf("missing runtime %q", id)
	return RuntimeReadiness{}
}

func writeFakePathCommand(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("not executed by readiness diagnostics"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func platformCommandName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".cmd"
	}
	return name
}

func readinessPeerExecutable(t *testing.T, kind string) string {
	t.Helper()
	name := "agenthub-acp-probe-" + kind
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	destination := filepath.Join(t.TempDir(), name)
	if err := os.Link(os.Args[0], destination); err == nil {
		return destination
	}

	source, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatalf("open test executable: %v", err)
	}
	defer source.Close()
	target, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatalf("create peer executable: %v", err)
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		t.Fatalf("copy peer executable: %v", err)
	}
	if err := target.Close(); err != nil {
		t.Fatalf("close peer executable: %v", err)
	}
	return destination
}

func assertPeerArgs(t *testing.T, peer string, want []string) {
	t.Helper()
	data, err := os.ReadFile(peer + ".args")
	if err != nil {
		t.Fatalf("read peer arguments: %v", err)
	}
	var got []string
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("decode peer arguments: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("peer args = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("peer args = %#v, want %#v", got, want)
		}
	}
}

func readinessCmdWrapper(t *testing.T, name, peer string) string {
	t.Helper()
	wrapper := filepath.Join(t.TempDir(), name)
	contents := fmt.Sprintf("@echo off\r\n\"%s\" %%*\r\n", peer)
	if err := os.WriteFile(wrapper, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return wrapper
}
