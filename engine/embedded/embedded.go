// Package embedded exposes an in-process AgentHub engine facade for both the
// CLI binary and thin desktop hosts such as the MyGo shell.
package embedded

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/app"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
	"github.com/TokenDanceLab/AgentHub/engine/internal/reconcile"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

// Options configures an in-process AgentHub engine instance.
type Options struct {
	DataDir          string
	Addr             string
	AllowRoots       []string
	AllowedOrigins   []string
	HarnessConfig    string
	UIDir            string
	StaticHandler    http.Handler
	WriteRuntimeFile bool
}

// BindHostFlags registers the two local paths shared by serve and the desktop.
// Validate each occurrence while parsing: a missing path must not consume
// a later option, even if the same flag appears again.
func (o *Options) BindHostFlags(fs *flag.FlagSet) {
	bind := func(name, usage string, dest *string) {
		fs.Func(name, usage, func(value string) error {
			if v := strings.TrimSpace(value); v == "" || strings.HasPrefix(v, "-") {
				return fmt.Errorf("--%s requires a path", name)
			}
			*dest = value
			return nil
		})
	}
	bind("data-dir", "engine data directory", &o.DataDir)
	bind("harnesses", "JSON harness profiles file", &o.HarnessConfig)
}

// RepoInfo summarizes a host-registered repository without exposing internal domain types.
type RepoInfo struct {
	RepoID        string `json:"repo_id"`
	RootPath      string `json:"root_path"`
	DefaultBranch string `json:"default_branch"`
	State         string `json:"state"`
}

// DemoOptions configures an explicit isolated local demonstration sandbox.
type DemoOptions struct {
	Addr             string
	AllowedOrigins   []string
	UIDir            string
	StaticHandler    http.Handler
	WriteRuntimeFile bool
	KeepTemp         bool
}

type runtimeInfo struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

// Instance manages the lifecycle of a running embedded AgentHub engine.
type Instance struct {
	store   *store.Store
	adapter *gitadapter.Adapter
	svc     *app.Service
	srv     *server.Server
	rtPath  string
	errCh   chan error
	cleanup func()

	closeOnce sync.Once
	closeErr  error
}

// DefaultDataDir returns the default per-user AgentHub engine data directory.
func DefaultDataDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return ".agenthub"
	}
	return filepath.Join(base, "agenthub")
}

// UIFS returns the embedded compiled review cockpit filesystem.
func UIFS() fs.FS {
	return server.EmbeddedUIFS()
}

// Start opens the SQLite store, runs crash reconciliation, starts the loopback
// HTTP/SSE server in the background, and returns a ready Instance.
func Start(ctx context.Context, opts Options) (*Instance, error) {
	return startInternal(ctx, opts, nil, nil, nil)
}

func startInternal(
	ctx context.Context,
	opts Options,
	profiles []domain.HarnessProfile,
	extraDrivers []domain.HarnessDriver,
	cleanup func(),
) (*Instance, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = "127.0.0.1:0"
	}

	if profiles == nil {
		var err error
		profiles, err = harness.LoadProfiles(opts.HarnessConfig)
		if err != nil {
			// Both hosts display this error. Never include profile contents.
			var syntax *json.SyntaxError
			var pathErr *os.PathError
			switch {
			case errors.As(err, &syntax):
				return nil, fmt.Errorf("invalid --harnesses JSON at byte %d", syntax.Offset)
			case errors.As(err, &pathErr):
				return nil, fmt.Errorf("cannot read --harnesses file: %w", pathErr.Err)
			default:
				return nil, errors.New("invalid --harnesses file: expected a JSON list of harness profiles")
			}
		}
	}

	st, err := store.Open(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}

	allow := append([]string(nil), opts.AllowRoots...)
	if len(allow) == 0 {
		if repos, err := st.ListRepos(ctx); err == nil {
			for _, r := range repos {
				allow = append(allow, r.RootPath)
			}
		}
	}
	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    allow,
		SnapshotRoot: filepath.Join(dataDir, "snapshots"),
	})

	rec, err := reconcile.New(st, reconcile.Options{
		Inspector: proc.NewInspector(),
		Probe:     adapter,
	})
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("init reconciler: %w", err)
	}
	if _, err := rec.Run(ctx); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("startup reconcile: %w", err)
	}

	svc, err := app.NewService(app.ServiceOptions{
		Store:        st,
		Adapter:      adapter,
		Profiles:     profiles,
		ExtraDrivers: extraDrivers,
		Supervisors:  proc.NewSupervisor,
	})
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("init engine service: %w", err)
	}

	staticHandler := opts.StaticHandler
	if staticHandler == nil {
		if strings.TrimSpace(opts.UIDir) != "" {
			staticHandler = server.NewStaticHandler(os.DirFS(opts.UIDir))
		} else {
			staticHandler = server.EmbeddedStaticHandler()
		}
	}
	srv, err := server.New(svc, server.Options{
		Addr:           addr,
		StaticHandler:  staticHandler,
		AllowedOrigins: opts.AllowedOrigins,
	})
	if err != nil {
		svc.Shutdown()
		_ = st.Close()
		return nil, fmt.Errorf("start server: %w", err)
	}

	var rtPath string
	if opts.WriteRuntimeFile {
		rtPath = filepath.Join(dataDir, "runtime.json")
		rtBytes, err := json.Marshal(runtimeInfo{
			Addr:  srv.Addr(),
			Token: srv.BearerToken(),
			PID:   os.Getpid(),
		})
		if err != nil {
			_ = srv.Shutdown(context.Background())
			svc.Shutdown()
			_ = st.Close()
			return nil, fmt.Errorf("encode runtime info: %w", err)
		}
		if err := os.WriteFile(rtPath, rtBytes, 0o600); err != nil {
			_ = srv.Shutdown(context.Background())
			svc.Shutdown()
			_ = st.Close()
			return nil, fmt.Errorf("write runtime info: %w", err)
		}
	}

	inst := &Instance{
		store:   st,
		adapter: adapter,
		svc:     svc,
		srv:     srv,
		rtPath:  rtPath,
		errCh:   make(chan error, 1),
		cleanup: cleanup,
	}
	go func() {
		inst.errCh <- srv.Serve()
	}()
	return inst, nil
}

// Addr returns the bound loopback host:port (e.g. "127.0.0.1:54321").
func (i *Instance) Addr() string { return i.srv.Addr() }

// URL returns the loopback HTTP base URL (e.g. "http://127.0.0.1:54321").
func (i *Instance) URL() string { return "http://" + i.srv.Addr() }

// BearerToken returns the per-process loopback bearer token.
func (i *Instance) BearerToken() string { return i.srv.BearerToken() }

// HarnessIDs returns the runner IDs configured for this instance, without
// exposing commands, arguments or environment settings to the host.
func (i *Instance) HarnessIDs(ctx context.Context) ([]string, error) {
	profiles, err := i.svc.ListHarnesses(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(profiles))
	for n, profile := range profiles {
		ids[n] = profile.ID
	}
	return ids, nil
}

// IssuePairCode mints a single-use browser login code and callback URL.
func (i *Instance) IssuePairCode() (code, loginURL string, expires time.Time, err error) {
	code, expires = i.srv.IssuePairCode()
	if code == "" {
		return "", "", time.Time{}, errors.New("pair code rate limit exceeded")
	}
	return code, i.URL() + "/auth/callback?code=" + code, expires, nil
}

// AllowAndRegisterRepo authorizes a host-selected directory in the in-process
// Git adapter allowlist and registers it as a managed repository. Must only be
// invoked by trusted host actions such as a native OS folder picker.
func (i *Instance) AllowAndRegisterRepo(ctx context.Context, rootPath, defaultBranch string) (RepoInfo, error) {
	real, err := i.adapter.AddAllowRoot(ctx, rootPath)
	if err != nil {
		return RepoInfo{}, err
	}
	repo, err := i.svc.RegisterRepo(ctx, domain.RegisterRepoInput{
		RootPath:      real,
		DefaultBranch: defaultBranch,
	})
	if err != nil {
		return RepoInfo{}, err
	}
	return RepoInfo{
		RepoID:        repo.RepoID,
		RootPath:      repo.RootPath,
		DefaultBranch: repo.DefaultBranch,
		State:         string(repo.State),
	}, nil
}

// Err returns a channel that receives the HTTP server exit error (or nil on graceful shutdown).
func (i *Instance) Err() <-chan error { return i.errCh }

// Shutdown gracefully stops the HTTP server, cancels active runs, closes the
// SQLite store, and releases temporary demo artifacts when present.
func (i *Instance) Shutdown(ctx context.Context) error {
	i.closeOnce.Do(func() {
		if ctx == nil {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
		}
		if i.rtPath != "" {
			_ = os.Remove(i.rtPath)
		}
		srvErr := i.srv.Shutdown(ctx)
		i.svc.Shutdown()
		stErr := i.store.Close()
		if i.cleanup != nil {
			i.cleanup()
		}
		i.closeErr = errors.Join(srvErr, stErr)
	})
	return i.closeErr
}
