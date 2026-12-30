package acp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/coder/acp-go-sdk"
)

const (
	// ReadinessSchemaV1 identifies the machine-readable ACP diagnostic contract.
	ReadinessSchemaV1 = "agenthub-acp-readiness-v1"

	// DefaultReadinessTimeout bounds one explicit initialize handshake.
	DefaultReadinessTimeout = 5 * time.Second
	// MaxReadinessTimeout is the hard upper bound for one initialize handshake.
	MaxReadinessTimeout = 30 * time.Second

	readinessMaxProtocolData = 1 << 20
	readinessCleanupGrace    = 250 * time.Millisecond
	readinessShutdownGrace   = 2 * time.Second
)

// ReadinessConfig selects the existing ACP launch paths plus optional,
// explicitly requested standalone-binary initialize probes.
type ReadinessConfig struct {
	ClaudeACPPath   string
	CodexACPPath    string
	OpencodeACPPath string
	InitializePaths map[string]string
	ProbeTimeout    time.Duration
}

// ReadinessReport is the stable JSON-facing ACP availability diagnostic.
type ReadinessReport struct {
	Schema   string             `json:"schema"`
	Runtimes []RuntimeReadiness `json:"runtimes"`
}

// RuntimeReadiness separates CLI discovery, configured launcher availability,
// adapter verification, and protocol compatibility for one built-in runtime.
type RuntimeReadiness struct {
	ID             string            `json:"id"`
	CLI            CLIReadiness      `json:"cli"`
	Launcher       LauncherReadiness `json:"launcher"`
	Adapter        AdapterReadiness  `json:"adapter"`
	Protocol       ProtocolReadiness `json:"protocol"`
	Authentication string            `json:"authentication"`
	Session        string            `json:"session"`
}

// CLIReadiness reports executable discovery only; it never runs the CLI.
type CLIReadiness struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// LauncherReadiness reports whether the configured launcher resolves. Its kind
// distinguishes package runners such as npx from a directly configured command.
type LauncherReadiness struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

// AdapterReadiness reports whether the adapter is merely configured, verified
// through initialize, unavailable, or blocked by a failed probe.
type AdapterReadiness struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// ProtocolReadiness reports only bounded initialize compatibility. It never
// exposes raw protocol frames, stderr, credentials, paths, or agent text.
type ProtocolReadiness struct {
	Status        string `json:"status"`
	Reason        string `json:"reason"`
	ClientVersion int    `json:"clientVersion"`
	AgentVersion  *int   `json:"agentVersion,omitempty"`
	TimeoutMs     int64  `json:"timeoutMs,omitempty"`
}

// InspectReadiness builds an ACP diagnostic report from the same Profiles used
// by runtime execution. Package runners are never executed. Only entries in
// InitializePaths are started, and only for one initialize exchange.
func InspectReadiness(ctx context.Context, cfg ReadinessConfig) ReadinessReport {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := cfg.ProbeTimeout
	if timeout <= 0 {
		timeout = DefaultReadinessTimeout
	}
	if timeout > MaxReadinessTimeout {
		timeout = MaxReadinessTimeout
	}

	profiles := Profiles(cfg.ClaudeACPPath, cfg.CodexACPPath, cfg.OpencodeACPPath, "")
	report := ReadinessReport{
		Schema:   ReadinessSchemaV1,
		Runtimes: make([]RuntimeReadiness, 0, len(profiles)),
	}
	for _, profile := range profiles {
		report.Runtimes = append(report.Runtimes, inspectRuntimeReadiness(ctx, profile, cfg.InitializePaths, timeout))
	}
	return report
}

func inspectRuntimeReadiness(
	ctx context.Context,
	profile AcpAdapterConfig,
	initializePaths map[string]string,
	timeout time.Duration,
) RuntimeReadiness {
	cliName, cliCommand := readinessCLI(profile)
	launcher := inspectLauncher(profile)
	report := RuntimeReadiness{
		ID:       profile.ID,
		CLI:      inspectCLI(cliName, cliCommand),
		Launcher: launcher,
		Protocol: ProtocolReadiness{
			Status:        "unverified",
			Reason:        "initialize_not_requested",
			ClientVersion: acp.ProtocolVersionNumber,
		},
		Authentication: "unknown",
		Session:        "unknown",
	}

	switch {
	case launcher.Status != "found":
		report.Adapter = AdapterReadiness{Status: "unavailable", Reason: "launcher_not_found"}
		report.Protocol.Reason = "launcher_not_found"
	case launcher.Kind == "package_runner":
		report.Adapter = AdapterReadiness{Status: "unverified", Reason: "npx_launcher_only"}
	default:
		report.Adapter = AdapterReadiness{Status: "unverified", Reason: "initialize_not_requested"}
	}

	explicitPath, requested := initializePaths[profile.ID]
	if !requested {
		return report
	}
	explicitPath = strings.TrimSpace(explicitPath)
	resolvedPath, reason := validateStandaloneExecutable(explicitPath)
	if reason != "" {
		report.Adapter = AdapterReadiness{Status: "blocked", Reason: reason}
		report.Protocol.Status = "unverified"
		report.Protocol.Reason = reason
		return report
	}

	outcome := runInitializeProbe(ctx, resolvedPath, profile.ID, timeout)
	report.Protocol.Status = outcome.status
	report.Protocol.Reason = outcome.reason
	report.Protocol.AgentVersion = outcome.agentVersion
	report.Protocol.TimeoutMs = outcome.timeoutMs
	switch outcome.status {
	case "compatible":
		report.Adapter = AdapterReadiness{Status: "verified", Reason: "initialize_succeeded"}
	case "incompatible":
		report.Adapter = AdapterReadiness{Status: "blocked", Reason: "protocol_version_mismatch"}
	case "timeout":
		report.Adapter = AdapterReadiness{Status: "blocked", Reason: "initialize_timeout"}
	default:
		report.Adapter = AdapterReadiness{Status: "blocked", Reason: outcome.reason}
	}
	return report
}

func readinessCLI(profile AcpAdapterConfig) (name, command string) {
	switch profile.ID {
	case "claude-acp":
		return "claude", "claude"
	case "codex-acp":
		return "codex", "codex"
	case "opencode-acp":
		return "opencode", profile.Binary
	default:
		return profile.ID, profile.Binary
	}
}

func inspectCLI(name, command string) CLIReadiness {
	report := CLIReadiness{Name: name, Status: "missing"}
	if strings.TrimSpace(command) == "" {
		return report
	}
	if _, err := exec.LookPath(command); err == nil {
		report.Status = "found"
	}
	return report
}

func inspectLauncher(profile AcpAdapterConfig) LauncherReadiness {
	kind := "command"
	if isPackageRunnerCommand(profile.Binary) {
		kind = "package_runner"
	}
	report := LauncherReadiness{Kind: kind, Status: "missing"}
	if profile.Binary != "" {
		if _, err := exec.LookPath(profile.Binary); err == nil {
			report.Status = "found"
		}
	}
	return report
}

func isPackageRunnerCommand(command string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(command)))
	for _, suffix := range []string{".exe", ".cmd", ".bat", ".com", ".ps1", ".js"} {
		base = strings.TrimSuffix(base, suffix)
	}
	switch base {
	case "npx", "npx-cli", "npm", "pnpm", "pnpx", "yarn", "yarnpkg", "bunx":
		return true
	default:
		return false
	}
}

func validateStandaloneExecutable(path string) (string, string) {
	switch {
	case path == "" || !filepath.IsAbs(path):
		return "", "explicit_path_invalid"
	case isPackageRunnerCommand(path):
		return "", "explicit_path_package_runner"
	}
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "explicit_path_not_found"
		}
		return "", "explicit_path_unavailable"
	}
	if !filepath.IsAbs(resolvedPath) {
		return "", "explicit_path_invalid"
	}
	if isPackageRunnerCommand(resolvedPath) {
		return "", "explicit_path_package_runner"
	}

	info, err := os.Stat(resolvedPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "explicit_path_not_found"
		}
		return "", "explicit_path_unavailable"
	}
	if !info.Mode().IsRegular() {
		return "", "explicit_path_not_file"
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return "", "explicit_path_not_executable"
	}
	validatedPath, err := exec.LookPath(resolvedPath)
	if err != nil {
		return "", "explicit_path_not_executable"
	}
	return filepath.Clean(validatedPath), ""
}

type readinessInitializeOutcome struct {
	status       string
	reason       string
	agentVersion *int
	timeoutMs    int64
}

func runInitializeProbe(ctx context.Context, executablePath, adapterID string, timeout time.Duration) readinessInitializeOutcome {
	outcome := readinessInitializeOutcome{
		status:    "failed",
		reason:    "initialize_failed",
		timeoutMs: max(int64(1), timeout.Milliseconds()),
	}

	workDir, err := os.MkdirTemp("", "agenthub-acp-probe-*")
	if err != nil {
		outcome.reason = "initialize_start_failed"
		return outcome
	}
	defer os.RemoveAll(workDir)

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := newReadinessCommand(probeCtx, executablePath, adapterID)
	cmd.Dir = workDir
	cmd.Env = readinessEnvironment(workDir)
	cmd.Stderr = io.Discard
	cmd.WaitDelay = readinessCleanupGrace

	stdin, err := cmd.StdinPipe()
	if err != nil {
		outcome.reason = "initialize_start_failed"
		return outcome
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		outcome.reason = "initialize_start_failed"
		return outcome
	}
	waitReleased, err := startReadinessProcess(cmd)
	if err != nil {
		_ = stdin.Close()
		if closer, ok := stdout.(io.Closer); ok {
			_ = closer.Close()
		}
		if errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
			outcome.status = "timeout"
			outcome.reason = "initialize_timeout"
		} else {
			outcome.reason = "initialize_start_failed"
		}
		return outcome
	}

	connection := acp.NewClientSideConnection(
		readinessClient{},
		stdin,
		io.LimitReader(stdout, readinessMaxProtocolData),
	)
	connection.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	response, callErr := connection.Initialize(probeCtx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo: &acp.Implementation{
			Name:    "agenthub-daemon-readiness",
			Version: "1",
		},
	})
	deadlineExceeded := errors.Is(callErr, context.DeadlineExceeded) || errors.Is(probeCtx.Err(), context.DeadlineExceeded)

	_ = stdin.Close()
	shutdownTimer := time.AfterFunc(readinessShutdownGrace, cancel)
	_ = cmd.Wait()
	shutdownTimer.Stop()
	cancel()
	waitReleased()

	if deadlineExceeded {
		outcome.status = "timeout"
		outcome.reason = "initialize_timeout"
		return outcome
	}
	if callErr != nil {
		return outcome
	}

	agentVersion := int(response.ProtocolVersion)
	outcome.agentVersion = &agentVersion
	if response.ProtocolVersion != acp.ProtocolVersionNumber {
		outcome.status = "incompatible"
		outcome.reason = "protocol_version_mismatch"
		return outcome
	}
	outcome.status = "compatible"
	outcome.reason = "protocol_compatible"
	return outcome
}

func newReadinessCommand(ctx context.Context, executablePath, adapterID string) *exec.Cmd {
	if adapterID == "opencode-acp" {
		return exec.CommandContext(ctx, executablePath, "acp")
	}
	return exec.CommandContext(ctx, executablePath)
}

func readinessEnvironment(workDir string) []string {
	env := []string{
		"HOME=" + workDir,
		"USERPROFILE=" + workDir,
		"TMPDIR=" + workDir,
		"TEMP=" + workDir,
		"TMP=" + workDir,
		"APPDATA=" + workDir,
		"LOCALAPPDATA=" + workDir,
		"XDG_CONFIG_HOME=" + workDir,
		"XDG_CACHE_HOME=" + workDir,
		"XDG_DATA_HOME=" + workDir,
		"PATH=" + os.Getenv("PATH"),
		"LANG=C",
		"LC_ALL=C",
		"TZ=UTC",
		"NO_COLOR=1",
	}
	if runtime.GOOS == "windows" {
		for _, key := range []string{"SYSTEMROOT", "WINDIR", "SYSTEMDRIVE", "PATHEXT", "COMSPEC"} {
			if value := os.Getenv(key); value != "" {
				env = append(env, key+"="+value)
			}
		}
	}
	return env
}

type readinessClient struct{}

var (
	_ acp.Client = readinessClient{}

	errReadinessCallbackDisabled = errors.New("acp readiness: client callbacks are disabled")
)

func (readinessClient) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, errReadinessCallbackDisabled
}

func (readinessClient) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, errReadinessCallbackDisabled
}

func (readinessClient) RequestPermission(context.Context, acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	return acp.RequestPermissionResponse{}, errReadinessCallbackDisabled
}

func (readinessClient) SessionUpdate(context.Context, acp.SessionNotification) error {
	return nil
}

func (readinessClient) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, errReadinessCallbackDisabled
}

func (readinessClient) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, errReadinessCallbackDisabled
}

func (readinessClient) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, errReadinessCallbackDisabled
}

func (readinessClient) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, errReadinessCallbackDisabled
}

func (readinessClient) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, errReadinessCallbackDisabled
}
