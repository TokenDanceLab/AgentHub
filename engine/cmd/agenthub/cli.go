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

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type runtimeInfo struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	if !validServeValue(v) {
		return errors.New("expected a repository path")
	}
	*m = append(*m, v)
	return nil
}

func validServeValue(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && !strings.HasPrefix(value, "-")
}

func runServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	addr := fs.String("addr", "127.0.0.1:0", "loopback listen address")
	harnessCfg := fs.String("harnesses", "", "JSON harness profiles file")
	uiDir := fs.String("ui-dir", "", "optional local ui/dist directory (defaults to embedded cockpit)")
	var allow multiFlag
	fs.Var(&allow, "allow", "allowlisted repository root (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "serve: unexpected positional argument")
		return 2
	}

	// flag accepts the next option as a string value. A missing path must
	// not silently swallow the requested profile or repository allowlist.
	var invalid string
	fs.Visit(func(f *flag.Flag) {
		if !validServeValue(f.Value.String()) {
			invalid = f.Name
		}
	})
	if invalid != "" {
		_, _ = fmt.Fprintf(stderr, "serve: --%s requires a value\n", invalid)
		return 2
	}

	inst, err := embedded.Start(ctx, embedded.Options{
		DataDir:          *dataDir,
		Addr:             *addr,
		AllowRoots:       allow,
		HarnessConfig:    *harnessCfg,
		UIDir:            *uiDir,
		WriteRuntimeFile: true,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	}
	return serveUntilStopped(ctx, inst, false, stdout, stderr)
}

func runDemo(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.SetOutput(stderr)
	printOnly := fs.Bool("print-only", false, "print a one-time URL without opening the browser")
	keep := fs.Bool("keep-temp", false, "retain the demo repository and engine state after exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "demo takes no positional arguments")
		return 2
	}
	demo, err := embedded.StartDemo(ctx, embedded.DemoOptions{KeepTemp: *keep})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "demo: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Demo repository: %s\nPress Ctrl+C to stop.\n", demo.RepoPath)
	return serveUntilStopped(ctx, demo.Instance, !*printOnly, stdout, stderr)
}

func serveUntilStopped(ctx context.Context, inst *embedded.Instance, launch bool, stdout, stderr io.Writer) (status int) {
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := inst.Shutdown(shutCtx); err != nil {
			_, _ = fmt.Fprintf(stderr, "shutdown: %v\n", err)
			status = 1
		}
	}()

	_, loginURL, _, err := inst.IssuePairCode()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "issue pair code: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "agenthub listening on %s\nopen: %s\n", inst.URL(), loginURL)

	if launch {
		if err := openBrowserURL(loginURL); err != nil {
			_, _ = fmt.Fprintf(stderr, "Could not open browser (%v). Open the URL above manually.\n", err)
		}
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case <-sigCtx.Done():
		return 0
	case err := <-inst.Err():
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
