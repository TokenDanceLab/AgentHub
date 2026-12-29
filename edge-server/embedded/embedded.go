// Package embedded exposes the AgentHub Edge server as an in-process,
// embeddable Go module. A host binary (for example the pure-Go Desktop
// desktop-shell) can Start Edge in the same process and talk to it over a
// loopback listener without managing a sidecar process.
//
// The interface is intentionally small: Options configures the server,
// Start binds synchronously and returns a ready *Server, and Close performs an
// idempotent graceful shutdown (HTTP, hooks, event bus, and store WAL/file
// close).
package embedded

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/agenthub/edge-server/internal/adapters"
	"github.com/agenthub/edge-server/internal/adapters/claude"
	"github.com/agenthub/edge-server/internal/adapters/codex"
	"github.com/agenthub/edge-server/internal/adapters/opencode"
	"github.com/agenthub/edge-server/internal/adapters/orchestrator"
	"github.com/agenthub/edge-server/internal/httpserver"
	"github.com/agenthub/edge-server/internal/store"
)

const (
	// DefaultAddr binds an OS-assigned loopback port. Callers discover the
	// concrete address through Server.Addr / Server.BaseURL.
	DefaultAddr = "127.0.0.1:0"

	// DefaultShutdownTimeout is the graceful-shutdown budget used when
	// Options.ShutdownTimeout is not positive.
	DefaultShutdownTimeout = 10 * time.Second
)

// Options configures an embedded Edge server.
//
// Fail-closed notes:
//   - When Dev is false and LocalAuthToken is empty, Start generates a
//     cryptographically random "aght_<64 hex>" token and exposes it through
//     Server.AuthToken; every API other than /v1/health requires it.
//   - WorkspaceAllowlist is passed through unchanged; an empty allowlist
//     rejects every non-empty workDir.
//   - StoreBackend must be explicitly "memory" or "sqlite"; "sqlite" requires
//     StoreDBPath and "memory" forbids it.
type Options struct {
	// Addr is the loopback listen address ("127.0.0.1:0" by default).
	Addr string
	// StoreBackend is "memory" or "sqlite". Empty defaults to "memory".
	StoreBackend string
	// StoreDBPath is the SQLite database path; required for "sqlite".
	StoreDBPath string
	// LocalAuthToken overrides the auto-generated local bearer token.
	LocalAuthToken string
	// WorkspaceAllowlist lists roots allowed for request workDir values.
	WorkspaceAllowlist []string
	// DefaultAgent selects the default agent adapter ID (e.g. "claude-acp").
	// Empty keeps the built-in mock executor so the Edge is usable without any
	// external agent CLI.
	DefaultAgent string
	// Dev disables the auto-generated local auth token. Local development only.
	Dev bool
	// AllowedOrigins lists browser origins allowed by CORS in remote mode.
	AllowedOrigins []string
	// ShutdownTimeout bounds graceful shutdown; <= 0 uses DefaultShutdownTimeout.
	ShutdownTimeout time.Duration
}

// Server is a running in-process Edge server.
type Server struct {
	inner *httpserver.Server
}

// Start binds the loopback listener synchronously, builds the Edge handler
// chain, and begins serving before returning. On success the returned Server
// is immediately reachable at BaseURL. If ctx is already done Start fails; if
// ctx is cancelled later the server shuts down gracefully (equivalent to
// Close with the configured ShutdownTimeout).
func Start(ctx context.Context, opts Options) (*Server, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cfg, repository, err := buildConfig(opts)
	if err != nil {
		return nil, err
	}

	inner, err := httpserver.Start(cfg)
	if err != nil {
		// Start failed before serving; the shutdown hooks did not
		// necessarily run (e.g. handler construction failed), so release the
		// store here. Close is idempotent for all backends.
		repository.Close()
		return nil, err
	}

	s := &Server{inner: inner}
	if ctx.Done() != nil {
		go s.watchContext(ctx)
	}
	return s, nil
}

func (s *Server) watchContext(ctx context.Context) {
	select {
	case <-ctx.Done():
		budget := s.inner.ShutdownTimeout()
		if budget <= 0 {
			budget = DefaultShutdownTimeout
		}
		closeCtx, cancel := context.WithTimeout(context.Background(), budget)
		defer cancel()
		_ = s.inner.Close(closeCtx)
	case <-s.inner.Done():
	}
}

// Addr returns the actual bound listen address (host:port).
func (s *Server) Addr() string { return s.inner.Addr() }

// BaseURL returns "http://<addr>" for the bound loopback listener.
func (s *Server) BaseURL() string { return s.inner.BaseURL() }

// AuthToken returns the local bearer token required on non-health API
// endpoints. It is empty only in dev mode (or when no local token is in use).
func (s *Server) AuthToken() string { return s.inner.AuthToken() }

// Wait blocks until the HTTP serving loop has stopped and returns its
// terminal error (nil after a graceful Close).
func (s *Server) Wait() error { return s.inner.Wait() }

// Close gracefully shuts down the HTTP server, runs shutdown hooks (store
// WAL checkpoint + close, event log flush, process cancellation), and closes
// the event bus. It is idempotent. When ctx is nil the configured
// ShutdownTimeout is applied.
func (s *Server) Close(ctx context.Context) error {
	if ctx == nil {
		budget := s.inner.ShutdownTimeout()
		if budget <= 0 {
			budget = DefaultShutdownTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), budget)
		defer cancel()
	}
	return s.inner.Close(ctx)
}

// ShutdownTimeout exposes the effective shutdown budget the server was
// started with.
func (s *Server) ShutdownTimeout() time.Duration { return s.inner.ShutdownTimeout() }

func buildConfig(opts Options) (httpserver.Config, store.Repository, error) {
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = DefaultAddr
	}
	backend := strings.ToLower(strings.TrimSpace(opts.StoreBackend))
	dbPath := strings.TrimSpace(opts.StoreDBPath)

	var (
		repository store.Repository
		err        error
	)
	switch backend {
	case "", "memory":
		if dbPath != "" {
			return httpserver.Config{}, nil, errors.New("embedded: StoreDBPath requires StoreBackend \"sqlite\"")
		}
		repository = store.New()
	case "sqlite":
		if dbPath == "" {
			return httpserver.Config{}, nil, errors.New("embedded: StoreBackend \"sqlite\" requires StoreDBPath")
		}
		repository, err = store.NewSQLite(dbPath)
		if err != nil {
			return httpserver.Config{}, nil, fmt.Errorf("embedded: open sqlite store %q: %w", dbPath, err)
		}
	default:
		return httpserver.Config{}, nil, fmt.Errorf("embedded: unknown StoreBackend %q (want \"memory\" or \"sqlite\")", opts.StoreBackend)
	}

	if !opts.Dev && strings.TrimSpace(opts.LocalAuthToken) == "" {
		// httpserver.Start generates a cryptographically random aght_<64hex>
		// token when none is configured; embedded has no Hub JWT secret, so
		// the generated token is always observable via Server.AuthToken().
		slog.Debug("embedded edge: local auth token auto-generated at Start")
	}

	shutdownTimeout := opts.ShutdownTimeout
	if shutdownTimeout <= 0 {
		shutdownTimeout = DefaultShutdownTimeout
	}

	cfg := httpserver.Config{
		Addr:               addr,
		Store:              repository,
		AdapterRegistry:    buildAdapterRegistry(),
		AgentDefault:       strings.TrimSpace(opts.DefaultAgent),
		LocalAuthToken:     strings.TrimSpace(opts.LocalAuthToken),
		Dev:                opts.Dev,
		WorkspaceAllowlist: append([]string(nil), opts.WorkspaceAllowlist...),
		AllowedOrigins:     append([]string(nil), opts.AllowedOrigins...),
		ShutdownTimeout:    shutdownTimeout,
		// Store teardown: sqlite/file backends flush WAL and close handles on
		// shutdown instead of relying on process exit (#2129).
		ShutdownHooks: []func(){repository.Close},
	}
	return cfg, repository, nil
}

// buildAdapterRegistry mirrors the standalone CLI defaults (adapter_registry.go
// with an empty config): the legacy claude-code adapter, the three ACP
// adapters, and the orchestrator wired to claude-code. Availability is
// resolved lazily at run time, so missing binaries do not fail startup.
func buildAdapterRegistry() *adapters.Registry {
	reg := adapters.NewRegistry()

	if a := claude.NewClaudeCodeAdapter("claude", "", ""); a != nil {
		if err := reg.Register(a); err != nil {
			slog.Warn("embedded edge: failed to register claude-code adapter", "err", err)
		}
	}
	if a := codex.NewCodexACPadapter(""); a != nil {
		if err := reg.Register(a); err != nil {
			slog.Warn("embedded edge: failed to register codex-acp adapter", "err", err)
		}
	}
	if a := opencode.NewOpenCodeACPAdapter(""); a != nil {
		if err := reg.Register(a); err != nil {
			slog.Warn("embedded edge: failed to register opencode-acp adapter", "err", err)
		}
	}
	if a := claude.NewClaudeACPAdapter("", ""); a != nil {
		if err := reg.Register(a); err != nil {
			slog.Warn("embedded edge: failed to register claude-acp adapter", "err", err)
		}
	}

	inner := claude.NewClaudeCodeAdapter("claude", "", "")
	if inner != nil {
		children := registeredChildAgentIDs(reg)
		if a := orchestrator.NewOrchestratorAdapter(inner, orchestrator.DefaultOrchestratorPrompt(children)); a != nil {
			if err := reg.Register(a); err != nil {
				slog.Warn("embedded edge: failed to register orchestrator adapter", "err", err)
			} else {
				reg.SetDefault("orchestrator", a.Metadata().ID)
			}
		}
	}
	return reg
}

func registeredChildAgentIDs(reg *adapters.Registry) []string {
	ids := make([]string, 0, 5)
	for _, id := range []string{"claude-code", "codex-acp", "opencode-acp", "anthropic-sdk", "openai-sdk"} {
		if _, ok := reg.Get(id); ok {
			ids = append(ids, id)
		}
	}
	return ids
}
