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
	"github.com/TokenDanceLab/AgentHub/engine/internal/eventbus"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness/acp"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness/cli"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
	"github.com/TokenDanceLab/AgentHub/engine/internal/reconcile"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
	"github.com/TokenDanceLab/AgentHub/engine/internal/workspace"
)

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

// ProjectInfo summarizes a host-registered project without exposing internal domain types.
type ProjectInfo struct {
	ProjectID     string `json:"project_id"`
	Name          string `json:"name"`
	WorkspaceRoot string `json:"workspace_root"`
	VcsKind       string `json:"vcs_kind"`
	DefaultBranch string `json:"default_branch,omitempty"`
	State         string `json:"state"`
}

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

func DefaultDataDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return ".agenthub"
	}
	return filepath.Join(base, "agenthub")
}

func UIFS() fs.FS {
	return server.EmbeddedUIFS()
}

func hasDemoProfile(profiles []domain.HarnessProfile) bool {
	for _, p := range profiles {
		if p.ID == "demo" || p.Protocol == "demo" {
			return true
		}
	}
	return false
}

func Start(ctx context.Context, opts Options) (*Instance, error) {
	return startInternal(ctx, opts, nil, nil, nil, true)
}

func startInternal(
	ctx context.Context,
	opts Options,
	profiles []domain.HarnessProfile,
	extraDrivers []domain.HarnessDriver,
	cleanup func(),
	persistentSession bool,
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

	scratchRoot := filepath.Join(dataDir, "scratch")
	_ = os.MkdirAll(scratchRoot, 0700)

	allow := append([]string(nil), opts.AllowRoots...)
	if len(allow) == 0 {
		if projects, err := st.ListProjects(ctx); err == nil {
			for _, p := range projects {
				allow = append(allow, p.WorkspaceRoot)
			}
		}
	}
	allow = append(allow, scratchRoot)

	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:           allow,
		SnapshotRoot:        filepath.Join(dataDir, "snapshots"),
		DefaultWorktreeRoot: filepath.Join(dataDir, "worktrees"),
	})

	// Restore any user-configured custom worktree roots from persisted settings.
	if envMeta, err := st.GetEnvironment(ctx); err == nil && filepath.IsAbs(envMeta.Settings.WorktreeRoot) {
		_, _ = adapter.AddManagedWorktreeRoot(envMeta.Settings.WorktreeRoot)
	}
	if projects, err := st.ListProjects(ctx); err == nil {
		for _, p := range projects {
			if filepath.IsAbs(p.Settings.WorktreeRoot) {
				_, _ = adapter.AddManagedWorktreeRoot(p.Settings.WorktreeRoot)
			}
		}
	}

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

	ws := workspace.New(workspace.Config{
		AttachmentRoot: filepath.Join(dataDir, "attachments"),
	})
	probeCachePath := ""
	if !hasDemoProfile(profiles) {
		probeCachePath = filepath.Join(dataDir, harness.ProbeCacheFile)
	}
	svc, err := app.NewService(app.ServiceOptions{
		Store:          st,
		Adapter:        adapter,
		Workspace:      ws,
		Events:         eventbus.New(),
		Profiles:       profiles,
		ProbeCachePath: probeCachePath,
		DriverFactories: []app.DriverFactory{
			func(sup domain.SupervisorFactory, env harness.EnvBuilder) domain.HarnessDriver {
				return acp.NewDriver(sup, env)
			},
			func(sup domain.SupervisorFactory, env harness.EnvBuilder) domain.HarnessDriver {
				return cli.NewDriver(sup, env)
			},
		},
		ExtraDrivers: extraDrivers,
		Supervisors:  proc.NewSupervisor,
		ScratchRoot:  scratchRoot,
		DataDir:      dataDir,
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
	sessionKeyPath := ""
	if persistentSession {
		sessionKeyPath = filepath.Join(dataDir, "session.key")
	}
	srv, err := server.New(svc, server.Options{
		Addr:           addr,
		StaticHandler:  staticHandler,
		AllowedOrigins: opts.AllowedOrigins,
		SessionKeyPath: sessionKeyPath,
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

func (i *Instance) Addr() string        { return i.srv.Addr() }
func (i *Instance) URL() string         { return "http://" + i.srv.Addr() }
func (i *Instance) BearerToken() string { return i.srv.BearerToken() }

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

func (i *Instance) IssuePairCode() (code, loginURL string, expires time.Time, err error) {
	code, expires = i.srv.IssuePairCode()
	if code == "" {
		return "", "", time.Time{}, errors.New("pair code rate limit exceeded")
	}
	return code, i.URL() + "/auth/callback?code=" + code, expires, nil
}

// AllowAndRegisterProject authorizes any host-selected directory (plain folder,
// multi-repo parent, or Git repository) and registers it as a managed project.
func (i *Instance) AllowAndRegisterProject(ctx context.Context, rootPath string) (ProjectInfo, error) {
	real, err := i.adapter.AddAllowRoot(ctx, rootPath)
	if err != nil {
		return ProjectInfo{}, err
	}
	p, err := i.svc.RegisterProject(ctx, domain.RegisterProjectInput{
		WorkspaceRoot: real,
	})
	if err != nil {
		return ProjectInfo{}, err
	}
	return ProjectInfo{
		ProjectID:     p.ProjectID,
		Name:          p.Name,
		WorkspaceRoot: p.WorkspaceRoot,
		VcsKind:       string(p.Vcs.Kind),
		DefaultBranch: p.Vcs.DefaultBranch,
		State:         string(p.State),
	}, nil
}

// IsAuthorizedPath reports whether path lies within an authorized project or
// managed worktree directory.
func (i *Instance) IsAuthorizedPath(path string) bool {
	return i.adapter.IsAuthorizedPath(path)
}

func (i *Instance) Err() <-chan error { return i.errCh }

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
