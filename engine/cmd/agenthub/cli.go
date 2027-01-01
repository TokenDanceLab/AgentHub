package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

func runServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("serve", "serve [--data-dir <dir>] [--addr <host:port>] [--allow <folder>...] [--harnesses <file>] [--ui-dir <dir>]")
	opts := embedded.Options{WriteRuntimeFile: true}
	opts.BindHostFlags(fs)
	value := func(set func(string)) func(string) error {
		return func(v string) error {
			if text := strings.TrimSpace(v); text == "" || strings.HasPrefix(text, "-") {
				return errors.New("expected a value")
			}
			set(v)
			return nil
		}
	}
	fs.Func("addr", "loopback listen address (default 127.0.0.1:0)", value(func(v string) { opts.Addr = v }))
	fs.Func("ui-dir", "optional local ui/dist directory", value(func(v string) { opts.UIDir = v }))
	fs.Func("allow", "allowlisted repository root (repeatable)", value(func(v string) { opts.AllowRoots = append(opts.AllowRoots, v) }))
	if code, ok := parseFlags(fs, args, stdout, stderr); !ok {
		return code
	}
	if code := rejectPositional("serve", fs, stderr); code != 0 {
		return code
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	inst, err := embedded.Start(sigCtx, opts)
	if err != nil {
		if sigCtx.Err() != nil {
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	}
	return serveUntilStopped(sigCtx, inst, false, stdout, stderr)
}

func runDemo(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("demo", "demo [--print-only] [--keep-temp]")
	printOnly := fs.Bool("print-only", false, "print a one-time URL without opening the browser")
	keep := fs.Bool("keep-temp", false, "retain the demo repository and engine state after exit")
	if code, ok := parseFlags(fs, args, stdout, stderr); !ok {
		return code
	}
	if code := rejectPositional("demo", fs, stderr); code != 0 {
		return code
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	demo, err := embedded.StartDemo(sigCtx, embedded.DemoOptions{KeepTemp: *keep})
	if err != nil {
		if sigCtx.Err() != nil {
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "demo: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Demo repository: %s\nPress Ctrl+C to stop.\n", demo.RepoPath)
	return serveUntilStopped(sigCtx, demo.Instance, !*printOnly, stdout, stderr)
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

	select {
	case <-ctx.Done():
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
		if errors.Is(err, os.ErrNotExist) {
			return runtimeInfo{}, fmt.Errorf("engine not running: %s not found; start it with `agenthub serve --data-dir <dir>`", path)
		}
		return runtimeInfo{}, fmt.Errorf("read %s: %w", path, err)
	}
	var rt runtimeInfo
	if err := json.Unmarshal(raw, &rt); err != nil || rt.Addr == "" || rt.Token == "" {
		return runtimeInfo{}, fmt.Errorf("corrupt runtime file %s; restart the engine", path)
	}
	return rt, nil
}

const maxCLIResponseBytes = 4 << 20

func writeEngineHTTPError(w io.Writer, status int, raw []byte) {
	err := decodeHTTPError(status, raw)
	var de *domain.Error
	if errors.As(err, &de) && de != nil {
		message := string(de.Code)
		if de.Message != "" {
			message += ": " + de.Message
		}
		if len(de.Details) > 0 {
			if details, marshalErr := json.Marshal(de.Details); marshalErr == nil {
				message += " " + string(details)
			}
		}
		_, _ = fmt.Fprintf(w, "engine error (HTTP %d): %s\n", status, message)
		return
	}
	_, _ = fmt.Fprintf(w, "HTTP %d: %s\n", status, strings.TrimSpace(string(raw)))
}

func callEngine(ctx context.Context, dataDir, method, path string, body any, stdout, stderr io.Writer) int {
	client, err := loadEngineClient(dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	defer client.close()
	resp, err := client.do(ctx, method, path, body)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if !resp.ok() {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	writeResponseBody(stdout, resp.body)
	return 0
}

func checkChoice(flagName, value string, allowed ...string) error {
	for _, option := range allowed {
		if value == option {
			return nil
		}
	}
	return fmt.Errorf("--%s must be one of %s (got %q)", flagName, strings.Join(allowed, ", "), value)
}

func runSubmit(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("submit", "submit --thread <thread-id> [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	threadID := fs.String("thread", "", "thread ID (required)")
	if code, ok := parseFlags(fs, args, stdout, stderr); !ok {
		return code
	}
	if code := rejectPositional("submit", fs, stderr); code != 0 {
		return code
	}
	thread := strings.TrimSpace(*threadID)
	if thread == "" {
		_, _ = fmt.Fprintln(stderr, "submit requires --thread <thread-id>")
		return 2
	}
	return callEngine(ctx, *dataDir, http.MethodPost, "/api/v1/threads/"+url.PathEscape(thread)+"/revisions", map[string]any{}, stdout, stderr)
}

func printHarnessUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "usage: agenthub harness <list|probe> [flags]")
	_, _ = fmt.Fprintln(w, "  list   list harness profiles")
	_, _ = fmt.Fprintln(w, "  probe  probe one harness for availability and models (--id <harness-id>)")
}

func runHarnessCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printHarnessUsage(stderr)
		return 2
	}
	switch args[0] {
	case "list":
		fs := newFlagSet("harness list", "harness list [--data-dir <dir>]")
		dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
		if code, ok := parseFlags(fs, args[1:], stdout, stderr); !ok {
			return code
		}
		if code := rejectPositional("harness list", fs, stderr); code != 0 {
			return code
		}
		return callEngine(ctx, *dataDir, http.MethodGet, "/api/v1/harnesses", nil, stdout, stderr)
	case "probe":
		fs := newFlagSet("harness probe", "harness probe --id <harness-id> [--data-dir <dir>]")
		dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
		id := fs.String("id", "", "harness ID (required)")
		if code, ok := parseFlags(fs, args[1:], stdout, stderr); !ok {
			return code
		}
		if code := rejectPositional("harness probe", fs, stderr); code != 0 {
			return code
		}
		harnessID := strings.TrimSpace(*id)
		if harnessID == "" {
			_, _ = fmt.Fprintln(stderr, "harness probe requires --id <harness-id>")
			return 2
		}
		return callEngine(ctx, *dataDir, http.MethodPost, "/api/v1/harnesses/"+url.PathEscape(harnessID)+"/probe", map[string]any{}, stdout, stderr)
	case "-h", "--help", "help":
		printHarnessUsage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown harness subcommand %q\n", args[0])
		printHarnessUsage(stderr)
		return 2
	}
}

func printThreadUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "usage: agenthub thread <list|show|create|send|cancel|approve> [flags]")
	_, _ = fmt.Fprintln(w, "  list     list threads in a table (--json prints the engine snapshot)")
	_, _ = fmt.Fprintln(w, "  show     show one thread summary (thread show <id> [--json])")
	_, _ = fmt.Fprintln(w, "  create   create a thread (see `agenthub thread create --help`)")
	_, _ = fmt.Fprintln(w, "  send     start or queue a follow-up turn (thread send <id> \"<message>\" [--wait])")
	_, _ = fmt.Fprintln(w, "  cancel   cancel the active run on a thread (thread cancel <id>)")
	_, _ = fmt.Fprintln(w, "  approve  resolve a pending interaction (thread approve <interaction-id> --run <run-id> [--allow|--allow-run|--deny])")
}

func runThreadCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printThreadUsage(stderr)
		return 2
	}
	switch args[0] {
	case "list":
		fs := newFlagSet("thread list", "thread list [--json] [--data-dir <dir>]")
		dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
		jsonOut := fs.Bool("json", false, "print the raw engine snapshot JSON")
		if code, ok := parseFlags(fs, args[1:], stdout, stderr); !ok {
			return code
		}
		if code := rejectPositional("thread list", fs, stderr); code != 0 {
			return code
		}
		if *jsonOut {
			return callEngine(ctx, *dataDir, http.MethodGet, "/api/v1/snapshot", nil, stdout, stderr)
		}
		client, err := loadEngineClient(*dataDir)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		defer client.close()
		resp, err := client.do(ctx, http.MethodGet, "/api/v1/snapshot", nil)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		if !resp.ok() {
			writeEngineHTTPError(stderr, resp.status, resp.body)
			return 1
		}
		var snap domain.EngineSnapshot
		if err := json.Unmarshal(resp.body, &snap); err != nil {
			_, _ = fmt.Fprintf(stderr, "thread list: decode snapshot: %v\n", err)
			return 1
		}
		printThreadTable(stdout, snap)
		return 0
	case "show":
		return runThreadShowCLI(ctx, args[1:], stdout, stderr)
	case "send":
		return runThreadSendCLI(ctx, args[1:], stdout, stderr)
	case "cancel":
		return runThreadCancelCLI(ctx, args[1:], stdout, stderr)
	case "approve":
		return runThreadApproveCLI(ctx, args[1:], stdout, stderr)
	case "create":
		fs := newFlagSet("thread create", "thread create [--project <id>] [--title <text>] [--goal <text>] [--instruction <text>] [--env-mode local|worktree] [--runtime-mode supervised|auto_edit|full_access] [--target <branch>] [--model <id>] [--reasoning-effort <level>] [--harness <id>] [--start] [--data-dir <dir>]")
		dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
		projectID := fs.String("project", "", "project ID (empty uses Scratch)")
		title := fs.String("title", "", "thread title")
		goal := fs.String("goal", "", "thread goal")
		instruction := fs.String("instruction", "", "initial instruction for the run")
		envMode := fs.String("env-mode", "", "local or worktree (default inherits project/environment)")
		runtimeMode := fs.String("runtime-mode", "", "supervised, auto_edit, or full_access")
		target := fs.String("target", "", "target branch")
		model := fs.String("model", "", "model ID")
		reasoningEffort := fs.String("reasoning-effort", "", "reasoning effort level")
		startRun := fs.Bool("start", false, "immediately start run (requires --harness)")
		harnessID := fs.String("harness", "", "harness ID")
		if code, ok := parseFlags(fs, args[1:], stdout, stderr); !ok {
			return code
		}
		if code := rejectPositional("thread create", fs, stderr); code != 0 {
			return code
		}
		envModeValue := strings.TrimSpace(*envMode)
		if envModeValue != "" {
			if err := checkChoice("env-mode", envModeValue, string(domain.EnvModeLocal), string(domain.EnvModeWorktree)); err != nil {
				_, _ = fmt.Fprintf(stderr, "thread create: %v\n", err)
				return 2
			}
		}
		runtimeModeValue := strings.TrimSpace(*runtimeMode)
		if runtimeModeValue != "" {
			if err := checkChoice("runtime-mode", runtimeModeValue, string(domain.RuntimeModeSupervised), string(domain.RuntimeModeAutoEdit), string(domain.RuntimeModeFullAccess)); err != nil {
				_, _ = fmt.Fprintf(stderr, "thread create: %v\n", err)
				return 2
			}
		}
		harnessValue := strings.TrimSpace(*harnessID)
		if *startRun && harnessValue == "" {
			_, _ = fmt.Fprintln(stderr, "thread create --start requires --harness <harness-id>")
			return 2
		}
		return callEngine(ctx, *dataDir, http.MethodPost, "/api/v1/threads", domain.CreateThreadInput{
			ProjectID:       strings.TrimSpace(*projectID),
			Title:           *title,
			Goal:            *goal,
			Instruction:     *instruction,
			EnvMode:         domain.EnvMode(envModeValue),
			RuntimeMode:     domain.RuntimeMode(runtimeModeValue),
			Model:           strings.TrimSpace(*model),
			ReasoningEffort: strings.TrimSpace(*reasoningEffort),
			TargetBranch:    *target,
			StartRun:        *startRun,
			HarnessID:       harnessValue,
		}, stdout, stderr)
	case "-h", "--help", "help":
		printThreadUsage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown thread subcommand %q\n", args[0])
		printThreadUsage(stderr)
		return 2
	}
}

func runDeliverCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("deliver", "deliver --thread <thread-id> [--revision <id>] [--digest <sha256>] [--decision <id>] [--mode branch|local_apply] [--delivery-branch <branch>] [--idempotency-key <key>] [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	threadID := fs.String("thread", "", "thread ID (required)")
	revID := fs.String("revision", "", "revision ID")
	digest := fs.String("digest", "", "expected revision digest (64 lowercase hex characters)")
	decisionID := fs.String("decision", "", "decision ID")
	mode := fs.String("mode", string(domain.DeliveryModeBranch), "branch or local_apply")
	deliveryBranch := fs.String("delivery-branch", "", "custom delivery branch name for branch mode")
	idem := fs.String("idempotency-key", "", "stable idempotency key")
	if code, ok := parseFlags(fs, args, stdout, stderr); !ok {
		return code
	}
	if code := rejectPositional("deliver", fs, stderr); code != 0 {
		return code
	}
	thread := strings.TrimSpace(*threadID)
	if thread == "" {
		_, _ = fmt.Fprintln(stderr, "deliver requires --thread <thread-id>")
		return 2
	}
	modeValue := strings.TrimSpace(*mode)
	if err := checkChoice("mode", modeValue, string(domain.DeliveryModeBranch), string(domain.DeliveryModeLocalApply)); err != nil {
		_, _ = fmt.Fprintf(stderr, "deliver: %v\n", err)
		return 2
	}
	digestValue := strings.TrimSpace(*digest)
	if digestValue != "" && !domain.IsValidDigest(digestValue) {
		_, _ = fmt.Fprintln(stderr, "deliver: --digest must be a 64-character lowercase hex digest")
		return 2
	}
	return callEngine(ctx, *dataDir, http.MethodPost, "/api/v1/deliveries", domain.DeliverInput{
		Op:                     "deliver",
		Mode:                   domain.DeliveryMode(modeValue),
		ThreadID:               thread,
		RevisionID:             strings.TrimSpace(*revID),
		ExpectedRevisionDigest: digestValue,
		DecisionID:             strings.TrimSpace(*decisionID),
		DeliveryBranch:         strings.TrimSpace(*deliveryBranch),
		IdempotencyKey:         strings.TrimSpace(*idem),
	}, stdout, stderr)
}
