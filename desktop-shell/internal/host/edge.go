package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Local Edge constants. These mirror the historical Tauri host surface so the
// renderer readiness/diagnostics adapters keep their contract.
const (
	EdgePort                           = 3210
	EdgeSidecarName                    = "agenthub-edge"
	LocalEdgeTargetID                  = "local-edge"
	LocalEdgeRoute                     = "local-edge-api"
	DefaultRunnerProfile               = "claude-code"
	EdgeStoreDBFileName                = "agenthub-edge.sqlite"
	EdgeAuthTokenFileName              = "edge-auth-token"
	EdgeStoreBackend                   = "sqlite"
	EdgeStoreReadinessManifestSchema   = "agenthub-edge-sqlite-readiness-v1"
	EdgeStoreExpectedMigrationVersion  = 4
	ReadinessStoreDBPlaceholder        = "<app-data>/agenthub-edge.sqlite"
	EdgeMaxRestarts                    = 5
)

// EdgeOptions configures an EdgeService. Zero values select production
// defaults; tests override specific seams.
type EdgeOptions struct {
	// EdgePath is the fallback agenthub-edge executable path.
	EdgePath string
	// StorePath is the SQLite store path used when AppDataDir is empty.
	StorePath string
	// AppDataDir, when set, relocates the store db and logs under it the same
	// way the packaged app does: <app-data>/agenthub-edge.sqlite and
	// <app-data>/edge-logs/local-edge.{stdout,stderr}.log.
	AppDataDir string
	// Port is the loopback port for Local Edge (default 3210).
	Port int
	// Token overrides local auth token generation (tests).
	Token string
	// TokenGenerator overrides crypto/rand token generation (tests).
	TokenGenerator func() (string, error)
	// Emit receives host events (default BroadcastEvent).
	Emit EventSink
	// Getenv reads environment variables (default os.Getenv).
	Getenv func(string) string
	// LookPath resolves a CLI on PATH (default exec.LookPath).
	LookPath func(string) (string, error)
	// PersistTokenFile writes the auth token to <store-dir>/edge-auth-token in
	// development builds so the Vite dev server can pick it up.
	PersistTokenFile bool
	// HealthPollInterval is the health poll cadence (default 5s).
	HealthPollInterval time.Duration
	// RestartMax caps automatic restarts after crashes/zombies (default 5).
	RestartMax int
	// RestartBackoff overrides the exponential backoff schedule (tests).
	RestartBackoff func(attempt int) time.Duration
	// PackagedLogin supplies the diagnostics login readiness (default computed
	// from loopback port availability and a healthy credential store).
	PackagedLogin func() PackagedLoginReadiness
	// PortProbe overrides the port-occupied check (tests).
	PortProbe func(port int) bool
	// VersionProbeTimeout caps CLI --version probes (default 2s).
	VersionProbeTimeout time.Duration
}

type edgeChild struct {
	cmd        *exec.Cmd
	pid        int
	done       chan struct{}
	intentional bool
}

// EdgeService manages the Local Edge sidecar process for the MyGo desktop
// shell: auth token, launch args, logs, health polling and bounded restarts.
type EdgeService struct {
	mu sync.Mutex

	edgePath         string
	storePath        string
	appDataDir       string
	port             int
	localAuthToken   *string
	lastError        *string
	logPaths         EdgeLogPaths
	child            *edgeChild
	restartCount     int
	maxRestarts      int
	stopping         bool
	restarting       bool
	emit             EventSink
	getenv           func(string) string
	lookPath         func(string) (string, error)
	persistTokenFile bool
	healthInterval   time.Duration
	restartBackoff   func(attempt int) time.Duration
	packagedLogin    func() PackagedLoginReadiness
	portProbe        func(port int) bool
	versionTimeout   time.Duration
}

// NewEdgeService constructs an EdgeService. When token generation fails the
// service is returned in an unavailable state: diagnostics still work but
// StartEdge fails closed until a real token can be generated.
func NewEdgeService(opts EdgeOptions) *EdgeService {
	s := &EdgeService{
		edgePath:         opts.EdgePath,
		storePath:        opts.StorePath,
		appDataDir:       opts.AppDataDir,
		port:             opts.Port,
		logPaths:         placeholderEdgeLogPaths(),
		emit:             opts.Emit,
		getenv:           opts.Getenv,
		lookPath:         opts.LookPath,
		persistTokenFile: opts.PersistTokenFile,
		healthInterval:   opts.HealthPollInterval,
		restartBackoff:   opts.RestartBackoff,
		packagedLogin:    opts.PackagedLogin,
		portProbe:        opts.PortProbe,
		versionTimeout:   opts.VersionProbeTimeout,
	}
	if s.port == 0 {
		s.port = EdgePort
	}
	if s.edgePath == "" {
		s.edgePath = "edge-server/" + edgeBinaryName()
	}
	if s.storePath == "" {
		s.storePath = EdgeStoreDBFileName
	}
	if s.emit == nil {
		s.emit = BroadcastEvent
	}
	if s.getenv == nil {
		s.getenv = os.Getenv
	}
	if s.lookPath == nil {
		s.lookPath = exec.LookPath
	}
	if s.healthInterval <= 0 {
		s.healthInterval = 5 * time.Second
	}
	if s.maxRestarts <= 0 {
		s.maxRestarts = opts.RestartMax
	}
	if s.maxRestarts <= 0 {
		s.maxRestarts = EdgeMaxRestarts
	}
	if s.restartBackoff == nil {
		s.restartBackoff = edgeRestartBackoff
	}
	if s.portProbe == nil {
		s.portProbe = isEdgePortOccupied
	}
	if s.versionTimeout <= 0 {
		s.versionTimeout = 2 * time.Second
	}

	switch {
	case opts.Token != "":
		token := opts.Token
		s.localAuthToken = &token
	case opts.TokenGenerator != nil:
		token, err := opts.TokenGenerator()
		if err != nil {
			s.markTokenUnavailable(err)
		} else {
			s.localAuthToken = &token
		}
	default:
		token, err := generateLocalAuthToken()
		if err != nil {
			s.markTokenUnavailable(err)
		} else {
			s.localAuthToken = &token
		}
	}
	return s
}

func (s *EdgeService) markTokenUnavailable(err error) {
	msg := fmt.Sprintf("Local Edge auth token is unavailable; refusing to start Local Edge: %v", err)
	s.lastError = &msg
	s.localAuthToken = nil
}

// generateLocalAuthToken creates a 32-byte random bearer token with the
// aght_ prefix.
func generateLocalAuthToken() (string, error) {
	return generateLocalAuthTokenFrom(rand.Reader)
}

func generateLocalAuthTokenFrom(r io.Reader) (string, error) {
	buf := make([]byte, 32)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", fmt.Errorf("Failed to generate Edge auth token: %w", err)
	}
	return "aght_" + hex.EncodeToString(buf), nil
}

// edgeBinaryName returns the platform executable name of Local Edge.
func edgeBinaryName() string {
	if runtime.GOOS == "windows" {
		return "agenthub-edge.exe"
	}
	return "agenthub-edge"
}

// edgeBinaryCandidates lists dev/bundle locations for the Local Edge binary.
func edgeBinaryCandidates() []string {
	name := edgeBinaryName()
	var candidates []string
	add := func(p string) {
		if p == "" {
			return
		}
		candidates = append(candidates, filepath.Clean(p))
	}
	add(filepath.Join("edge-server", name))
	add(name)
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		add(filepath.Join(dir, name))
		add(filepath.Join(dir, "edge-server", name))
		add(filepath.Join(dir, "resources", name))
	}
	if wd, err := os.Getwd(); err == nil {
		add(filepath.Join(wd, name))
		add(filepath.Join(wd, "edge-server", name))
		dir := wd
		for range 5 {
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
			add(filepath.Join(dir, "edge-server", name))
			add(filepath.Join(dir, name))
		}
	}
	return candidates
}

// ResolveEdgePath finds the Local Edge executable: EDGE_BINARY env override,
// then known dev/bundle locations, else the conventional dev path.
func ResolveEdgePath() string {
	if envPath := strings.TrimSpace(os.Getenv("EDGE_BINARY")); envPath != "" {
		if fileExists(envPath) {
			return envPath
		}
	}
	candidates := edgeBinaryCandidates()
	for _, candidate := range candidates {
		if fileExists(candidate) {
			return candidate
		}
	}
	for _, candidate := range candidates {
		if strings.Contains(filepath.ToSlash(candidate), "/edge-server/") {
			return candidate
		}
	}
	return filepath.Join("edge-server", edgeBinaryName())
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// edgeLaunchArgs builds the Local Edge argv. The workspace allowlist is
// optional; readiness snapshots omit it so no user home path is advertised.
func edgeLaunchArgs(storePath, addr string, workspaceAllowlist *string) []string {
	args := []string{
		"--store-backend", EdgeStoreBackend,
		"--store-db", storePath,
		"--addr", addr,
		"--runner-profile", DefaultRunnerProfile,
	}
	if workspaceAllowlist != nil {
		args = append(args, "--workspace-allowlist", *workspaceAllowlist)
	}
	return args
}

func edgeBindAddr(port int) string {
	return fmt.Sprintf("127.0.0.1:%d", port)
}

func edgeHealthURL(port int) string {
	return fmt.Sprintf("http://%s/v1/health", edgeBindAddr(port))
}

// edgeStoreDBPath returns <app-data>/agenthub-edge.sqlite.
func edgeStoreDBPath(appDataDir string) string {
	return filepath.Join(appDataDir, EdgeStoreDBFileName)
}

// edgeLogPaths returns the Local Edge log paths under <app-data>/edge-logs.
func edgeLogPaths(appDataDir string) EdgeLogPaths {
	dir := filepath.Join(appDataDir, "edge-logs")
	return EdgeLogPaths{
		Directory: dir,
		Stdout:    filepath.Join(dir, "local-edge.stdout.log"),
		Stderr:    filepath.Join(dir, "local-edge.stderr.log"),
	}
}

func placeholderEdgeLogPaths() EdgeLogPaths {
	return EdgeLogPaths{
		Directory: "<app-data>/edge-logs",
		Stdout:    "<app-data>/edge-logs/local-edge.stdout.log",
		Stderr:    "<app-data>/edge-logs/local-edge.stderr.log",
	}
}

// edgeRestartBackoff returns the exponential backoff for the Nth restart
// attempt (1-indexed): 2s, 4s, 8s, 16s, 32s, capped at 60s.
func edgeRestartBackoff(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	secs := 1 << attempt
	if attempt >= 6 || secs > 60 {
		secs = 60
	}
	return time.Duration(secs) * time.Second
}

func isEdgePortOccupied(port int) bool {
	conn, err := net.DialTimeout("tcp", edgeBindAddr(port), 500*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func (s *EdgeService) emitEvent(name string, payload any) {
	if s.emit != nil {
		s.emit(name, payload)
	}
}

func appendEdgeLogLine(path, line string) {
	if path == "" || strings.HasPrefix(path, "<app-data>") {
		return
	}
	if dir := filepath.Dir(path); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

func readLogTail(path string, maxLines int) []string {
	tail := []string{}
	if maxLines <= 0 || strings.HasPrefix(path, "<app-data>") {
		return tail
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return tail
	}
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return append(tail, lines...)
}

func (s *EdgeService) currentAppDataDir() string {
	return s.appDataDir
}

// effectiveStoreAndLogs resolves the store path and log paths used by a start
// or readiness snapshot.
func (s *EdgeService) effectivePaths() (string, EdgeLogPaths) {
	if dir := s.currentAppDataDir(); dir != "" {
		return edgeStoreDBPath(dir), edgeLogPaths(dir)
	}
	return s.storePath, s.logPaths
}

// StartEdge launches the Local Edge process.
func (s *EdgeService) StartEdge(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.child != nil {
		return errors.New("Edge Server is already running")
	}
	if s.portProbe(s.port) {
		return fmt.Errorf("Port %d is already in use by another process. Stop the existing Edge server first.", s.port)
	}
	if s.localAuthToken == nil {
		if s.lastError != nil {
			return errors.New(*s.lastError)
		}
		return errors.New("Local Edge auth token is unavailable; refusing to start Local Edge")
	}
	token := *s.localAuthToken

	var storePath string
	var logs EdgeLogPaths
	if dir := s.currentAppDataDir(); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("Failed to create app data dir: %w", err)
		}
		logs = edgeLogPaths(dir)
		if err := os.MkdirAll(logs.Directory, 0o755); err != nil {
			return fmt.Errorf("Failed to create Local Edge log dir: %w", err)
		}
		storePath = edgeStoreDBPath(dir)
	} else {
		storePath = s.storePath
		logs = s.logPaths
	}
	s.logPaths = logs

	addr := edgeBindAddr(s.port)
	home := s.getenv("USERPROFILE")
	if home == "" {
		home = s.getenv("HOME")
	}
	var allowlist *string
	if home != "" {
		allowlist = &home
	}
	args := edgeLaunchArgs(storePath, addr, allowlist)

	if s.persistTokenFile {
		tokenPath := filepath.Join(filepath.Dir(storePath), EdgeAuthTokenFileName)
		if err := os.WriteFile(tokenPath, []byte(token), 0o600); err == nil {
			_ = os.Chmod(tokenPath, 0o600)
		}
	}

	if !fileExists(s.edgePath) {
		errMsg := fmt.Sprintf("Local Edge sidecar is not bundled and fallback executable is missing: %s", s.edgePath)
		s.lastError = &errMsg
		appendEdgeLogLine(logs.Stderr, errMsg)
		return errors.New(errMsg)
	}

	stdoutFile, err := os.OpenFile(logs.Stdout, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("Failed to open Local Edge stdout log: %w", err)
	}
	stderrFile, err := os.OpenFile(logs.Stderr, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		_ = stdoutFile.Close()
		return fmt.Errorf("Failed to open Local Edge stderr log: %w", err)
	}

	cmd := exec.Command(s.edgePath, args...)
	// AGENTHUB_EDGE_AUTH_TOKEN is the only credential handed to the child.
	// We never set AGENTHUB_DEV: the Edge keeps its fail-closed auth model
	// even when launched by Desktop.
	cmd.Env = append(os.Environ(), "AGENTHUB_EDGE_AUTH_TOKEN="+token)
	cmd.Stdout = stdoutFile
	cmd.Stderr = stderrFile
	cmd.Stdin = nil
	hideConsoleWindow(cmd)

	if err := cmd.Start(); err != nil {
		_ = stdoutFile.Close()
		_ = stderrFile.Close()
		errMsg := fmt.Sprintf("Failed to start Edge Server: %v", err)
		appendEdgeLogLine(logs.Stderr, errMsg)
		s.lastError = &errMsg
		return errors.New(errMsg)
	}

	child := &edgeChild{
		cmd:  cmd,
		pid:  cmd.Process.Pid,
		done: make(chan struct{}),
	}
	s.child = child
	s.lastError = nil
	s.stopping = false

	go func() {
		waitErr := cmd.Wait()
		_ = stdoutFile.Close()
		_ = stderrFile.Close()
		if waitErr != nil {
			appendEdgeLogLine(logs.Stderr, fmt.Sprintf("edge process exited: %v", waitErr))
		}
		s.mu.Lock()
		intentional := child.intentional
		stopping := s.stopping
		if s.child == child {
			s.child = nil
		}
		s.mu.Unlock()
		close(child.done)
		if !intentional && !stopping {
			s.scheduleRestart()
		}
	}()
	return nil
}

// StopEdge stops the Local Edge process if running.
func (s *EdgeService) StopEdge() error {
	storePath, _ := s.effectivePaths()
	tokenPath := filepath.Join(filepath.Dir(storePath), EdgeAuthTokenFileName)
	_ = os.Remove(tokenPath)

	s.mu.Lock()
	s.stopping = true
	child := s.child
	if child == nil {
		s.mu.Unlock()
		return errors.New("Edge Server is not running")
	}
	child.intentional = true
	s.mu.Unlock()

	if child.cmd.Process != nil {
		_ = child.cmd.Process.Kill()
	}
	<-child.done

	s.mu.Lock()
	if s.child == child {
		s.child = nil
	}
	s.mu.Unlock()
	return nil
}

// killZombie clears a child handle whose health probe went offline and kills
// the process without triggering the exit-driven restart (the health loop
// schedules the restart itself).
func (s *EdgeService) killZombie() bool {
	s.mu.Lock()
	child := s.child
	if child == nil {
		s.mu.Unlock()
		return false
	}
	child.intentional = true
	s.child = nil
	s.mu.Unlock()
	if child.cmd.Process != nil {
		_ = child.cmd.Process.Kill()
	}
	<-child.done
	return true
}

func (s *EdgeService) status() EdgeStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *EdgeService) statusLocked() EdgeStatus {
	var pid *int
	running := s.child != nil
	if s.child != nil {
		p := s.child.pid
		pid = &p
	}
	return EdgeStatus{
		Running:   running,
		PID:       pid,
		Port:      s.port,
		HealthURL: edgeHealthURL(s.port),
		LastError: cloneStringPtr(s.lastError),
		LogPaths:  s.logPaths,
	}
}

func cloneStringPtr(v *string) *string {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func (s *EdgeService) isRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.child != nil
}

// GetAuthToken returns the Local Edge bearer token. Callers are already
// gated by MyGo's trusted-origin IPC guard before this method runs.
func (s *EdgeService) GetAuthToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.localAuthToken != nil {
		return *s.localAuthToken, nil
	}
	if s.lastError != nil {
		return "", errors.New(*s.lastError)
	}
	return "", errors.New("Local Edge auth token is unavailable; refusing to start Local Edge")
}

// GetHostReadiness returns the preflight/readiness snapshot.
func (s *EdgeService) GetHostReadiness(ctx context.Context) EdgeHostReadiness {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hostReadinessLocked()
}

func (s *EdgeService) hostReadinessLocked() EdgeHostReadiness {
	status := s.statusLocked()
	authTokenReady := s.localAuthToken != nil
	fallbackAvailable := fileExists(s.edgePath)
	sidecarAvailable := false

	var logs EdgeLogPaths
	if dir := s.currentAppDataDir(); dir != "" {
		logs = edgeLogPaths(dir)
	} else if s.logPaths.Directory != "<app-data>/edge-logs" {
		logs = s.logPaths
	} else {
		logs = placeholderEdgeLogPaths()
	}

	return EdgeHostReadiness{
		Running:                       status.Running,
		PID:                           status.PID,
		Port:                          status.Port,
		SidecarName:                   EdgeSidecarName,
		TargetID:                      LocalEdgeTargetID,
		Route:                         LocalEdgeRoute,
		BindAddr:                      edgeBindAddr(status.Port),
		HealthURL:                     edgeHealthURL(status.Port),
		StoreBackend:                  EdgeStoreBackend,
		StoreDBPolicy:                 ReadinessStoreDBPlaceholder,
		StoreReadinessManifestSchema:  EdgeStoreReadinessManifestSchema,
		ExpectedStoreMigrationVersion: EdgeStoreExpectedMigrationVersion,
		LogPaths:                      logs,
		SidecarArgs:                   edgeLaunchArgs(ReadinessStoreDBPlaceholder, edgeBindAddr(status.Port), nil),
		Preflight: edgePreflight(
			sidecarAvailable,
			fallbackAvailable,
			authTokenReady,
			s.lastError,
		),
		DirectCLISpawn: false,
	}
}

func edgePreflight(sidecarAvailable, fallbackAvailable, tokenReady bool, lastError *string) EdgePreflight {
	var blocker *string
	switch {
	case !tokenReady:
		if lastError != nil {
			blocker = cloneStringPtr(lastError)
		} else {
			msg := "Local Edge auth token is unavailable; refusing to start Local Edge"
			blocker = &msg
		}
	case !sidecarAvailable && !fallbackAvailable:
		msg := "Local Edge sidecar is not bundled and fallback executable is missing"
		blocker = &msg
	}
	status := "ready"
	if blocker != nil {
		status = "blocked"
	}
	return EdgePreflight{
		SidecarAvailable:            sidecarAvailable,
		FallbackExecutableAvailable: fallbackAvailable,
		AuthTokenReady:              tokenReady,
		Status:                      status,
		Blocker:                     blocker,
	}
}

// SetPackagedLoginProvider overrides the packaged_login readiness builder used
// by GetLocalEdgeDiagnostics. cmd/agenthub-desktop wires the real credential
// store readiness here after constructing AuthStoreService.
func (s *EdgeService) SetPackagedLoginProvider(fn func() PackagedLoginReadiness) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.packagedLogin = fn
}

// GetLocalEdgeDiagnostics returns readiness, process status, login readiness,
// log tails and CLI discovery in one read-only snapshot.
func (s *EdgeService) GetLocalEdgeDiagnostics(ctx context.Context) LocalEdgeDiagnostics {
	s.mu.Lock()
	readiness := s.hostReadinessLocked()
	status := s.statusLocked()
	loginFn := s.packagedLogin
	logs := readiness.LogPaths
	s.mu.Unlock()

	packagedLogin := s.defaultPackagedLogin()
	if loginFn != nil {
		packagedLogin = loginFn()
	}

	return LocalEdgeDiagnostics{
		Readiness:        readiness,
		Status:           status,
		LocalCLIDiscovery: s.GetLocalCLIDiscovery(ctx),
		PackagedLogin:    packagedLogin,
		LogTail: LocalEdgeLogTail{
			Stdout: readLogTail(logs.Stdout, 20),
			Stderr: readLogTail(logs.Stderr, 20),
		},
	}
}

func (s *EdgeService) defaultPackagedLogin() PackagedLoginReadiness {
	return BuildPackagedLoginReadiness(
		CheckLoopbackReadiness(DefaultOidcBindAddr),
		CredentialStoreReadiness{Available: true, Service: DefaultSecretService},
	)
}

// BuildPackagedLoginReadiness aggregates the loopback and credential store
// readiness with the honest real-E2E evidence gate.
func BuildPackagedLoginReadiness(loopback LoopbackReadiness, cred CredentialStoreReadiness) PackagedLoginReadiness {
	return PackagedLoginReadiness{
		Loopback:        loopback,
		CredentialStore: cred,
		RealE2E: PackagedLoginRealE2EGate{
			Status: "proposal_only",
			Reason: "Real packaged login E2E requires an explicit TokenDance Account/browser gate.",
		},
	}
}

// GetLocalCLIDiscovery probes installed agent CLIs without spending tokens.
func (s *EdgeService) GetLocalCLIDiscovery(ctx context.Context) LocalCliDiscoveryManifest {
	return s.buildLocalCLIDiscovery(ctx)
}

func (s *EdgeService) buildLocalCLIDiscovery(ctx context.Context) LocalCliDiscoveryManifest {
	return LocalCliDiscoveryManifest{
		Mode:         "no-spend-discovery",
		ReadinessDoc: "docs/developer-quickstart.md",
		GeneratedAt:  nil,
		Items: []LocalCliDiscoveryItem{
			s.discoverCLI(ctx, "codex", "Codex CLI", "codex", "AGENTHUB_CODEX_PATH"),
			s.discoverCLI(ctx, "claude-code", "Claude Code", "claude", "AGENTHUB_CLAUDE_CODE_PATH"),
			s.discoverCLI(ctx, "opencode", "OpenCode", "opencode", "AGENTHUB_OPENCODE_PATH"),
		},
	}
}

func (s *EdgeService) discoverCLI(ctx context.Context, id, name, command, envVar string) LocalCliDiscoveryItem {
	configured := strings.TrimSpace(s.getenv(envVar))
	if configured == "" {
		configured = command
	}
	resolved, ok := s.resolveCLIPath(configured)
	installed := ok
	path := configured
	if installed {
		path = resolved
	}
	var version *string
	if installed {
		version = s.readCLIVersion(ctx, path)
	}
	return LocalCliDiscoveryItem{
		ID:        id,
		Name:      name,
		Installed: installed,
		Version:   version,
		Path:      path,
		NoSpend:   true,
	}
}

func (s *EdgeService) resolveCLIPath(command string) (string, bool) {
	if filepath.IsAbs(command) || strings.ContainsAny(command, `/\`) {
		if fileExists(command) {
			return command, true
		}
		return "", false
	}
	if s.lookPath == nil {
		return "", false
	}
	resolved, err := s.lookPath(command)
	if err != nil || resolved == "" {
		return "", false
	}
	return resolved, true
}

// readCLIVersion runs `<path> --version` with a bounded timeout and returns
// the first non-empty stdout (else stderr) line, truncated to 120 chars.
func (s *EdgeService) readCLIVersion(ctx context.Context, path string) *string {
	probeCtx, cancel := context.WithTimeout(ctx, s.versionTimeout)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, path, "--version")
	cmd.Stdin = nil
	hideConsoleWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if probeCtx.Err() == context.DeadlineExceeded {
		msg := "version probe timed out"
		return &msg
	}
	text := stdout.String()
	if strings.TrimSpace(text) == "" {
		text = stderr.String()
	}
	if text == "" && runErr != nil {
		return nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		runes := []rune(trimmed)
		if len(runes) > 120 {
			trimmed = string(runes[:120])
		}
		return &trimmed
	}
	return nil
}

// restartBudgetIncrementLocked increments the restart counter and reports
// whether another attempt is allowed.
func (s *EdgeService) restartBudgetIncrementLocked() bool {
	s.restartCount++
	return s.restartCount <= s.maxRestarts
}

func (s *EdgeService) resetRestartCount() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restartCount = 0
}

// scheduleRestart starts a single bounded auto-restart loop: each attempt
// waits the exponential backoff for its ordinal, then calls StartEdge. The
// loop stops when StartEdge succeeds, the service is stopping, or the retry
// budget (maxRestarts) is exhausted. Only one restart loop runs at a time.
func (s *EdgeService) scheduleRestart() {
	s.mu.Lock()
	if s.restarting || s.stopping {
		s.mu.Unlock()
		return
	}
	s.restarting = true
	s.mu.Unlock()

	go func() {
		for {
			s.mu.Lock()
			if s.stopping || s.child != nil {
				s.restarting = false
				s.mu.Unlock()
				return
			}
			if !s.restartBudgetIncrementLocked() {
				s.restarting = false
				s.mu.Unlock()
				return
			}
			attempt := s.restartCount
			backoff := s.restartBackoff(attempt)
			s.mu.Unlock()

			time.Sleep(backoff)

			s.mu.Lock()
			if s.stopping || s.child != nil {
				s.restarting = false
				s.mu.Unlock()
				return
			}
			// Release the loop guard before spawning so a child that exits
			// immediately can schedule its own restart.
			s.restarting = false
			s.mu.Unlock()

			if err := s.StartEdge(context.Background()); err == nil {
				return
			}

			// Start failed: take the guard again to retry within budget.
			s.mu.Lock()
			if s.restarting || s.stopping {
				s.mu.Unlock()
				return
			}
			s.restarting = true
			s.mu.Unlock()
		}
	}()
}

// RunHealthLoop polls Local Edge health at the configured interval until ctx
// is canceled.
func (s *EdgeService) RunHealthLoop(ctx context.Context) {
	ticker := time.NewTicker(s.healthInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.pollHealthOnce(ctx)
		}
	}
}

// pollHealthOnce performs one health probe, resets the restart budget on
// success, detects zombies (child present but health offline) and emits the
// edge-health event.
func (s *EdgeService) pollHealthOnce(ctx context.Context) EdgeHealthPayload {
	s.mu.Lock()
	running := s.child != nil
	port := s.port
	s.mu.Unlock()

	health := EdgeHealthPayload{Online: false}
	if running {
		health = checkHTTPHealth(ctx, port)
	}

	if health.Online {
		s.resetRestartCount()
	} else if running {
		if s.killZombie() {
			s.scheduleRestart()
		}
	}
	s.emitEvent(EdgeHealthEvent.Name(), health)
	return health
}

func checkHTTPHealth(ctx context.Context, port int) EdgeHealthPayload {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, edgeHealthURL(port), nil)
	if err != nil {
		return EdgeHealthPayload{Online: false}
	}
	resp, err := client.Do(req)
	if err != nil {
		return EdgeHealthPayload{Online: false}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return EdgeHealthPayload{Online: false}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return EdgeHealthPayload{Online: true}
	}
	return parseEdgeHealthPayload(body)
}

// parseEdgeHealthPayload accepts the legacy raw health object and the unified
// `{code:"OK", data:{...}}` envelope.
func parseEdgeHealthPayload(body []byte) EdgeHealthPayload {
	payload := EdgeHealthPayload{Online: true}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return payload
	}
	data := raw
	if code, _ := raw["code"].(string); code == "OK" {
		if inner, ok := raw["data"].(map[string]any); ok {
			data = inner
		}
	}
	if v, ok := data["version"].(string); ok {
		payload.Version = &v
	}
	if id, ok := data["edgeId"].(string); ok {
		payload.EdgeID = &id
	} else if id, ok := data["edge_id"].(string); ok {
		payload.EdgeID = &id
	}
	return payload
}
