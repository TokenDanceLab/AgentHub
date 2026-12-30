package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
	"github.com/TokenDanceLab/AgentHub/engine/internal/reconcile"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type runtimeInfo struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func runServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	addr := fs.String("addr", "127.0.0.1:0", "loopback listen address")
	harnessCfg := fs.String("harnesses", "", "optional JSON harness profiles file")
	uiDir := fs.String("ui-dir", "", "optional local ui/dist directory (defaults to embedded cockpit)")
	var allow multiFlag
	fs.Var(&allow, "allow", "allowlisted repository root (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	st, err := store.Open(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "open store: %v\n", err)
		return 1
	}
	defer func() { _ = st.Close() }()

	if len(allow) == 0 {
		if repos, err := st.ListRepos(ctx); err == nil {
			for _, r := range repos {
				allow = append(allow, r.RootPath)
			}
		}
	}
	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    allow,
		SnapshotRoot: filepath.Join(*dataDir, "snapshots"),
	})

	rec, err := reconcile.New(st, reconcile.Options{
		Inspector: proc.NewInspector(),
		Probe:     adapter,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "init reconciler: %v\n", err)
		return 1
	}
	if _, err := rec.Run(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "startup reconcile: %v\n", err)
		return 1
	}

	profiles, err := harness.LoadProfiles(*harnessCfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "load harnesses: %v\n", err)
		return 1
	}
	svc, err := newEngineService(engineServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Profiles:    profiles,
		Supervisors: proc.NewSupervisor,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "init engine service: %v\n", err)
		return 1
	}
	defer svc.Shutdown()

	staticHandler := server.EmbeddedStaticHandler()
	if strings.TrimSpace(*uiDir) != "" {
		staticHandler = server.NewStaticHandler(os.DirFS(*uiDir))
	}
	srv, err := server.New(svc, server.Options{Addr: *addr, StaticHandler: staticHandler})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "start server: %v\n", err)
		return 1
	}
	rtPath := filepath.Join(*dataDir, "runtime.json")
	rtBytes, err := json.Marshal(runtimeInfo{Addr: srv.Addr(), Token: srv.BearerToken(), PID: os.Getpid()})
	if err != nil {
		_ = srv.Shutdown(context.Background())
		return 1
	}
	if err := os.WriteFile(rtPath, rtBytes, 0o600); err != nil {
		_, _ = fmt.Fprintf(stderr, "write runtime info: %v\n", err)
		_ = srv.Shutdown(context.Background())
		return 1
	}
	defer func() { _ = os.Remove(rtPath) }()

	code, _ := srv.IssuePairCode()
	_, _ = fmt.Fprintf(stdout, "agenthub listening on http://%s\nopen: http://%s/auth/callback?code=%s\n", srv.Addr(), srv.Addr(), code)

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve() }()

	select {
	case <-sigCtx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return 0
	case err := <-errCh:
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "serve: %v\n", err)
			return 1
		}
		return 0
	}
}

func loadRuntime(dataDir string) (runtimeInfo, error) {
	path := filepath.Join(dataDir, "runtime.json")
	raw, err := os.ReadFile(path) // #nosec G304 -- local engine data-dir configured by operator.
	if err != nil {
		return runtimeInfo{}, fmt.Errorf("engine not running (missing %s): %w", path, err)
	}
	var rt runtimeInfo
	if err := json.Unmarshal(raw, &rt); err != nil || rt.Addr == "" || rt.Token == "" {
		return runtimeInfo{}, errors.New("corrupt runtime.json")
	}
	return rt, nil
}

func callEngine(ctx context.Context, dataDir, method, path string, body any, stdout, stderr io.Writer) int {
	rt, err := loadRuntime(dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "encode request: %v\n", err)
			return 1
		}
		reqBody = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+rt.Addr+path, reqBody)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "build request: %v\n", err)
		return 1
	}
	req.Header.Set("Authorization", "Bearer "+rt.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req) // #nosec G704 -- loopback engine address from private runtime.json.
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "request failed: %v\n", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		_, _ = fmt.Fprintf(stderr, "HTTP %d: %s\n", resp.StatusCode, strings.TrimSpace(string(respBytes)))
		return 1
	}
	_, _ = stdout.Write(respBytes)
	if len(respBytes) > 0 && respBytes[len(respBytes)-1] != '\n' {
		_, _ = stdout.Write([]byte{'\n'})
	}
	return 0
}

func runSubmit(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("submit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	workID := fs.String("work", "", "work ID")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*workID) == "" {
		_, _ = fmt.Fprintln(stderr, "submit requires --work <work-id>")
		return 2
	}
	return callEngine(ctx, *dataDir, http.MethodPost, "/v2/works/"+*workID+"/revisions", map[string]any{}, stdout, stderr)
}

func runHarnessCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: agenthub harness <list|probe> [flags]")
		return 2
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("harness list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		return callEngine(ctx, *dataDir, http.MethodGet, "/v2/harnesses", nil, stdout, stderr)
	case "probe":
		fs := flag.NewFlagSet("harness probe", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
		id := fs.String("id", "", "harness ID")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if strings.TrimSpace(*id) == "" {
			_, _ = fmt.Fprintln(stderr, "harness probe requires --id <harness-id>")
			return 2
		}
		return callEngine(ctx, *dataDir, http.MethodPost, "/v2/harnesses/"+*id+"/probe", map[string]any{}, stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "unknown harness subcommand %q\n", args[0])
		return 2
	}
}

func runWorkCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: agenthub work <create|list> [flags]")
		return 2
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("work list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		return callEngine(ctx, *dataDir, http.MethodGet, "/v2/snapshot", nil, stdout, stderr)
	case "create":
		fs := flag.NewFlagSet("work create", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
		repoID := fs.String("repo", "", "repo ID")
		title := fs.String("title", "", "work title")
		goal := fs.String("goal", "", "work goal")
		target := fs.String("target", "", "target branch")
		startRun := fs.Bool("start", false, "immediately start run")
		harnessID := fs.String("harness", "", "harness ID")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		return callEngine(ctx, *dataDir, http.MethodPost, "/v2/works", domain.CreateWorkInput{
			RepoID:       *repoID,
			Title:        *title,
			Goal:         *goal,
			TargetBranch: *target,
			StartRun:     *startRun,
			HarnessID:    *harnessID,
		}, stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "unknown work subcommand %q\n", args[0])
		return 2
	}
}

func runDeliverCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("deliver", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	workID := fs.String("work", "", "work ID")
	revID := fs.String("revision", "", "revision ID")
	digest := fs.String("digest", "", "expected revision digest")
	decisionID := fs.String("decision", "", "decision ID")
	mode := fs.String("mode", string(domain.DeliveryModeBranch), "branch or local_apply")
	idem := fs.String("idempotency-key", "", "stable idempotency key")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	return callEngine(ctx, *dataDir, http.MethodPost, "/v2/deliveries", domain.DeliverInput{
		Op:                     "deliver",
		Mode:                   domain.DeliveryMode(*mode),
		WorkID:                 *workID,
		RevisionID:             *revID,
		ExpectedRevisionDigest: *digest,
		DecisionID:             *decisionID,
		IdempotencyKey:         *idem,
	}, stdout, stderr)
}
