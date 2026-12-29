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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/embedded"
)

// Local Edge constants. These mirror the historical Tauri host surface so the
// renderer readiness/diagnostics adapters keep their contract. Local Edge now
// runs in-process inside the desktop binary via
// github.com/TokenDanceLab/AgentHub/daemon/embedded; the sidecar names/paths below are
// retained only as stable contract strings and never refer to a child process.
const (
	EdgePort                          = 3210
	EdgeSidecarName                   = "agenthub-edge"
	LocalEdgeTargetID                 = "local-edge"
	LocalEdgeRoute                    = "local-edge-api"
	EdgeDefaultAgent                  = "claude-code"
	EdgeStoreDBFileName               = "agenthub-edge.sqlite"
	EdgeAuthTokenFileName             = "edge-auth-token"
	EdgeStoreBackend                  = "sqlite"
	EdgeStoreReadinessManifestSchema  = "agenthub-edge-sqlite-readiness-v1"
	EdgeStoreExpectedMigrationVersion = 4
	ReadinessStoreDBPlaceholder       = "<app-data>/agenthub-edge.sqlite"
)

// defaultEdgeAllowedOrigins lists browser origins the in-process Edge should
// trust beyond loopback defaults (MyGo serves the packaged renderer from
// http://mygo.localhost on Windows / mygo://localhost elsewhere).
func defaultEdgeAllowedOrigins() []string {
	return []string{"http://mygo.localhost", "mygo://localhost"}
}

// EdgeOptions configures an EdgeService. Zero values select production
// defaults; tests override specific seams.
type EdgeOptions struct {
	// StorePath is the SQLite store path used when AppDataDir is empty.
	StorePath string
	// AppDataDir, when set, relocates the store db under it the same way the
	// packaged app does: <app-data>/agenthub-edge.sqlite. In development builds
	// the auth token is also mirrored to <app-data>/edge-auth-token.
	AppDataDir string
	// Port is the loopback port for Local Edge (default 3210).
	Port int
	// EphemeralPort binds 127.0.0.1:0 and lets the OS assign a port (tests).
	// When true, Port is ignored.
	EphemeralPort bool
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
	// PackagedLogin supplies the diagnostics login readiness (default computed
	// from loopback port availability and a healthy credential store).
	PackagedLogin func() PackagedLoginReadiness
	// VersionProbeTimeout caps CLI --version probes (default 2s).
	VersionProbeTimeout time.Duration
	// AllowedOrigins overrides the browser origins passed to the embedded Edge
	// CORS configuration (defaults to the MyGo renderer origins).
	AllowedOrigins []string
	// Non-empty overrides take precedence over the environment at StartEdge.
	// Without a key the corresponding Direct SDK adapter stays disabled.
	OpenAIAPIKey     string
	OpenAIBaseURL    string
	AnthropicAPIKey  string
	AnthropicBaseURL string
	AgentModel       string
	DefaultAgent     string
}

// EdgeService manages the in-process Local Edge server for the MyGo desktop
// shell: auth token, SQLite store path, embedded server lifecycle, health
// polling and diagnostics. There is no child process and no log pipe.
type EdgeService struct {
	// opMu serializes StartEdge/StopEdge so a stop always releases the SQLite
	// file lock before a restart opens it again.
	opMu sync.Mutex

	mu               sync.Mutex
	storePath        string
	appDataDir       string
	port             int
	ephemeral        bool
	localAuthToken   *string
	lastError        *string
	srv              *embedded.Server
	runCancel        context.CancelFunc
	boundAddr        string
	boundPort        int
	emit             EventSink
	getenv           func(string) string
	lookPath         func(string) (string, error)
	persistTokenFile bool
	healthInterval   time.Duration
	packagedLogin    func() PackagedLoginReadiness
	versionTimeout   time.Duration
	allowedOrigins   []string
	agentOverrides   embedded.Options
}

// NewEdgeService constructs an EdgeService. When token generation fails the
// service is returned in an unavailable state: diagnostics still work but
// StartEdge fails closed until a real token can be generated.
func NewEdgeService(opts EdgeOptions) *EdgeService {
	s := &EdgeService{
		storePath:        opts.StorePath,
		appDataDir:       opts.AppDataDir,
		port:             opts.Port,
		ephemeral:        opts.EphemeralPort,
		emit:             opts.Emit,
		getenv:           opts.Getenv,
		lookPath:         opts.LookPath,
		persistTokenFile: opts.PersistTokenFile,
		healthInterval:   opts.HealthPollInterval,
		packagedLogin:    opts.PackagedLogin,
		versionTimeout:   opts.VersionProbeTimeout,
		allowedOrigins:   opts.AllowedOrigins,
		agentOverrides: embedded.Options{
			OpenAIAPIKey: opts.OpenAIAPIKey, OpenAIBaseURL: opts.OpenAIBaseURL,
			AnthropicAPIKey: opts.AnthropicAPIKey, AnthropicBaseURL: opts.AnthropicBaseURL,
			AgentModel: opts.AgentModel, DefaultAgent: opts.DefaultAgent,
		},
	}
	if s.port == 0 {
		s.port = EdgePort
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
	if s.versionTimeout <= 0 {
		s.versionTimeout = 2 * time.Second
	}
	if len(s.allowedOrigins) == 0 {
		s.allowedOrigins = defaultEdgeAllowedOrigins()
	}

	switch {
	case opts.Token != "":
		token := opts.Token
		s.localAuthToken = &token
	case opts.TokenGenerator != nil:
		token, err := opts.TokenGenerator()
		if err != nil {
			s.markTokenUnavailable()
		} else {
			s.localAuthToken = &token
		}
	default:
		token, err := generateLocalAuthToken()
		if err != nil {
			s.markTokenUnavailable()
		} else {
			s.localAuthToken = &token
		}
	}
	return s
}

func (s *EdgeService) markTokenUnavailable() {
	// Startup errors are broadcast to the renderer and retained in diagnostics.
	// Never copy a generator or provider error into those surfaces.
	msg := "Local Edge auth token is unavailable; refusing to start Local Edge"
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

func edgeBindAddr(port int) string {
	return fmt.Sprintf("127.0.0.1:%d", port)
}

func edgeHealthURL(addr string) string {
	return "http://" + addr + "/v1/health"
}

// edgeStoreDBPath returns <app-data>/agenthub-edge.sqlite.
func edgeStoreDBPath(appDataDir string) string {
	return filepath.Join(appDataDir, EdgeStoreDBFileName)
}

// edgeLogPaths returns the legacy Local Edge log paths under
// <app-data>/edge-logs. The in-process server writes no log files; the paths
// stay in the diagnostics contract for renderer compatibility.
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

func (s *EdgeService) emitEvent(name string, payload any) {
	if s.emit != nil {
		s.emit(name, payload)
	}
}

// effectiveStorePathLocked resolves the SQLite store path used by a start or
// token-file operation.
func (s *EdgeService) effectiveStorePathLocked() string {
	if s.appDataDir != "" {
		return edgeStoreDBPath(s.appDataDir)
	}
	return s.storePath
}

// logPathsLocked returns the diagnostics log paths for the current config.
func (s *EdgeService) logPathsLocked() EdgeLogPaths {
	if s.appDataDir != "" {
		return edgeLogPaths(s.appDataDir)
	}
	return placeholderEdgeLogPaths()
}

// endpointLocked reports the live bound endpoint once started, else the
// configured pre-start endpoint.
func (s *EdgeService) endpointLocked() (port int, addr string, healthURL string) {
	if s.boundAddr != "" {
		port = s.boundPort
		if port <= 0 {
			port = s.port
		}
		return port, s.boundAddr, edgeHealthURL(s.boundAddr)
	}
	if s.ephemeral {
		return 0, edgeBindAddr(0), edgeHealthURL(edgeBindAddr(0))
	}
	return s.port, edgeBindAddr(s.port), edgeHealthURL(edgeBindAddr(s.port))
}

// listenAddrLocked returns the address passed to embedded.Start.
func (s *EdgeService) listenAddrLocked() string {
	if s.ephemeral {
		return edgeBindAddr(0)
	}
	return edgeBindAddr(s.port)
}

func (s *EdgeService) homeDir() string {
	if s.getenv == nil {
		return ""
	}
	home := s.getenv("USERPROFILE")
	if home == "" {
		home = s.getenv("HOME")
	}
	return strings.TrimSpace(home)
}

// StartEdge starts the in-process embedded Edge server.
//
// The server lifetime is owned by the EdgeService, not by ctx: MyGo cancels
// the context passed to a bound method when the calling page navigates away,
// which must not tear Local Edge down. ctx is only consulted for cancellation
// before startup.
func (s *EdgeService) StartEdge(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.srv != nil {
		return errors.New("Edge Server is already running")
	}
	if s.localAuthToken == nil {
		if s.lastError != nil {
			return errors.New(*s.lastError)
		}
		return errors.New("Local Edge auth token is unavailable; refusing to start Local Edge")
	}
	token := *s.localAuthToken

	if s.appDataDir != "" {
		if err := os.MkdirAll(s.appDataDir, 0o755); err != nil {
			msg := "Failed to create app data dir"
			s.lastError = &msg
			return errors.New(msg)
		}
	}
	storePath := s.effectiveStorePathLocked()

	if s.persistTokenFile {
		tokenPath := filepath.Join(filepath.Dir(storePath), EdgeAuthTokenFileName)
		if err := os.WriteFile(tokenPath, []byte(token), 0o600); err == nil {
			_ = os.Chmod(tokenPath, 0o600)
		}
	}

	allowlist := []string{}
	if home := s.homeDir(); home != "" {
		allowlist = append(allowlist, home)
	}

	setting := func(override, key string) string {
		if override == "" {
			override = s.getenv(key)
		}
		return strings.TrimSpace(override)
	}
	agent := s.agentOverrides
	defaultAgent := setting(agent.DefaultAgent, "AGENTHUB_DEFAULT_AGENT")
	if defaultAgent == "" {
		defaultAgent = EdgeDefaultAgent
	}

	runCtx, cancel := context.WithCancel(context.Background())
	srv, err := embedded.Start(runCtx, embedded.Options{
		Addr:               s.listenAddrLocked(),
		StoreBackend:       EdgeStoreBackend,
		StoreDBPath:        storePath,
		LocalAuthToken:     token,
		WorkspaceAllowlist: allowlist,
		DefaultAgent:       defaultAgent,
		AgentModel:         setting(agent.AgentModel, "AGENTHUB_AGENT_MODEL"),
		OpenAIAPIKey:       setting(agent.OpenAIAPIKey, "OPENAI_API_KEY"),
		OpenAIBaseURL:      setting(agent.OpenAIBaseURL, "OPENAI_BASE_URL"),
		AnthropicAPIKey:    setting(agent.AnthropicAPIKey, "ANTHROPIC_API_KEY"),
		AnthropicBaseURL:   setting(agent.AnthropicBaseURL, "ANTHROPIC_BASE_URL"),
		AllowedOrigins:     append([]string(nil), s.allowedOrigins...),
	})
	if err != nil {
		cancel()
		msg := "Failed to start Edge Server: check the SQLite store and loopback port"
		s.lastError = &msg
		return errors.New(msg)
	}

	s.srv = srv
	s.runCancel = cancel
	s.boundAddr = srv.Addr()
	s.boundPort = portOfAddr(srv.Addr(), s.port)
	s.lastError = nil
	return nil
}

func portOfAddr(addr string, fallback int) int {
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fallback
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		return fallback
	}
	return port
}

// StopEdge gracefully stops the in-process Edge server, flushing and closing
// the SQLite store so its file lock is released. It is idempotent with respect
// to an already stopped service returning an error, matching the host
// contract.
func (s *EdgeService) StopEdge() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.Lock()
	srv := s.srv
	cancel := s.runCancel
	storePath := s.effectiveStorePathLocked()
	s.srv = nil
	s.runCancel = nil
	s.boundAddr = ""
	s.boundPort = 0
	s.mu.Unlock()

	tokenPath := filepath.Join(filepath.Dir(storePath), EdgeAuthTokenFileName)
	_ = os.Remove(tokenPath)

	if srv == nil {
		return errors.New("Edge Server is not running")
	}

	if cancel != nil {
		cancel()
	}
	shutdownCtx, stop := context.WithTimeout(context.Background(), embedded.DefaultShutdownTimeout)
	defer stop()
	if err := srv.Close(shutdownCtx); err != nil {
		return errors.New("Failed to stop Edge Server")
	}
	return nil
}

func (s *EdgeService) statusLocked() EdgeStatus {
	var pid *int
	if s.srv != nil {
		p := os.Getpid()
		pid = &p
	}
	port, _, healthURL := s.endpointLocked()
	return EdgeStatus{
		Running:   s.srv != nil,
		PID:       pid,
		Port:      port,
		HealthURL: healthURL,
		LastError: cloneStringPtr(s.lastError),
		LogPaths:  s.logPathsLocked(),
	}
}

func cloneStringPtr(v *string) *string {
	if v == nil {
		return nil
	}
	c := *v
	return &c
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
	_, addr, _ := s.endpointLocked()

	return EdgeHostReadiness{
		Running:                       status.Running,
		PID:                           status.PID,
		Port:                          status.Port,
		SidecarName:                   EdgeSidecarName,
		TargetID:                      LocalEdgeTargetID,
		Route:                         LocalEdgeRoute,
		BindAddr:                      addr,
		HealthURL:                     status.HealthURL,
		StoreBackend:                  EdgeStoreBackend,
		StoreDBPolicy:                 ReadinessStoreDBPlaceholder,
		StoreReadinessManifestSchema:  EdgeStoreReadinessManifestSchema,
		ExpectedStoreMigrationVersion: EdgeStoreExpectedMigrationVersion,
		LogPaths:                      status.LogPaths,
		// Legacy renderer descriptor only. Never expose SDK settings or the workspace allowlist.
		SidecarArgs: []string{
			"--store-backend", EdgeStoreBackend,
			"--store-db", ReadinessStoreDBPlaceholder,
			"--addr", addr,
			"--runner-profile", EdgeDefaultAgent,
		},
		Preflight:      edgePreflight(authTokenReady, s.lastError),
		DirectCLISpawn: false,
	}
}

func edgePreflight(tokenReady bool, lastError *string) EdgePreflight {
	var blocker *string
	if !tokenReady {
		if lastError != nil {
			blocker = cloneStringPtr(lastError)
		} else {
			msg := "Local Edge auth token is unavailable; refusing to start Local Edge"
			blocker = &msg
		}
	}
	status := "ready"
	if blocker != nil {
		status = "blocked"
	}
	return EdgePreflight{
		// Edge is compiled into the desktop binary (embedded.Start), so there is
		// no external sidecar binary to locate or fall back to.
		SidecarAvailable:            true,
		FallbackExecutableAvailable: false,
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

// GetLocalEdgeDiagnostics returns readiness, server status, login readiness,
// an empty log tail (the in-process server emits no log files) and CLI
// discovery in one read-only snapshot.
func (s *EdgeService) GetLocalEdgeDiagnostics(ctx context.Context) LocalEdgeDiagnostics {
	s.mu.Lock()
	readiness := s.hostReadinessLocked()
	status := s.statusLocked()
	loginFn := s.packagedLogin
	s.mu.Unlock()

	packagedLogin := s.defaultPackagedLogin()
	if loginFn != nil {
		packagedLogin = loginFn()
	}

	return LocalEdgeDiagnostics{
		Readiness:         readiness,
		Status:            status,
		LocalCLIDiscovery: s.GetLocalCLIDiscovery(ctx),
		PackagedLogin:     packagedLogin,
		LogTail: LocalEdgeLogTail{
			Stdout: []string{},
			Stderr: []string{},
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

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// readCLIVersion runs `<path> --version` with a bounded timeout and returns
// the first non-empty stdout (else stderr) line, truncated to 120 chars.
func (s *EdgeService) readCLIVersion(ctx context.Context, path string) *string {
	probeCtx, cancel := context.WithTimeout(ctx, s.versionTimeout)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, path, "--version")
	// Version probes return arbitrary CLI output to diagnostics. They never
	// need credentials, even when the desktop process inherited them.
	cmd.Env = []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "OPENAI_API_KEY", "ANTHROPIC_API_KEY", "AGENTHUB_DAEMON_AUTH_TOKEN":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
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

// pollHealthOnce performs one health probe against the in-process listener
// and emits the edge-health event. An in-process server cannot become a
// zombie child; an unhealthy probe simply reports offline.
func (s *EdgeService) pollHealthOnce(ctx context.Context) EdgeHealthPayload {
	s.mu.Lock()
	running := s.srv != nil
	_, _, healthURL := s.endpointLocked()
	s.mu.Unlock()

	health := EdgeHealthPayload{Online: false}
	if running {
		health = checkHTTPHealth(ctx, healthURL)
	}
	s.emitEvent(EdgeHealthEvent.Name(), health)
	return health
}

func checkHTTPHealth(ctx context.Context, healthURL string) EdgeHealthPayload {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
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
