package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/reconcile"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

var version = "dev"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "version", "--version":
		_, _ = fmt.Fprintf(stdout, "agenthub %s\n", version)
		return 0
	case "recover":
		return runRecover(ctx, args[1:], stdout, stderr)
	case "demo":
		return runDemo(ctx, args[1:], stdout, stderr)
	case "serve":
		return runServe(ctx, args[1:], stdout, stderr)
	case "submit":
		return runSubmit(ctx, args[1:], stdout, stderr)
	case "harness":
		return runHarnessCLI(ctx, args[1:], stdout, stderr)
	case "thread":
		return runThreadCLI(ctx, args[1:], stdout, stderr)
	case "run":
		return runRunCLI(ctx, args[1:], stdout, stderr)
	case "deliver":
		return runDeliverCLI(ctx, args[1:], stdout, stderr)
	case "open":
		return runOpenCLI(ctx, args[1:], stdout, stderr)
	case "mcp":
		return runMCPCLI(ctx, args[1:], os.Stdin, stdout, stderr)
	case "-h", "--help", "help":
		if args[0] == "help" && len(args) > 1 {
			return run(ctx, append(append([]string{}, args[1:]...), "--help"), stdout, stderr)
		}
		printUsage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func newFlagSet(name, synopsis string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(fs.Output(), "usage: agenthub %s\n", synopsis)
		fs.PrintDefaults()
	}
	return fs
}

// parseFlags sends help to stdout with exit 0 and flag errors to stderr with exit 2.
func parseFlags(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) (int, bool) {
	var buf bytes.Buffer
	fs.SetOutput(&buf)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = stdout.Write(buf.Bytes())
			return 0, false
		}
		_, _ = stderr.Write(buf.Bytes())
		return 2, false
	}
	return 0, true
}

func rejectPositional(command string, fs *flag.FlagSet, stderr io.Writer) int {
	if fs.NArg() == 0 {
		return 0
	}
	_, _ = fmt.Fprintf(stderr, "%s: unexpected argument %q\n", command, fs.Arg(0))
	return 2
}

func runRecover(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("recover", "recover [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	if code, ok := parseFlags(fs, args, stdout, stderr); !ok {
		return code
	}
	if code := rejectPositional("recover", fs, stderr); code != 0 {
		return code
	}

	report, err := recoverDir(ctx, *dataDir, reconcile.Options{})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "recover failed: %v\n", err)
		return 1
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		_, _ = fmt.Fprintf(stderr, "encode report: %v\n", err)
		return 1
	}
	return 0
}

func recoverDir(ctx context.Context, dataDir string, opts reconcile.Options) (domain.ReconcileReport, error) {
	st, err := store.Open(dataDir)
	if err != nil {
		return domain.ReconcileReport{}, err
	}
	defer func() {
		_ = st.Close()
	}()

	rec, err := reconcile.New(st, opts)
	if err != nil {
		return domain.ReconcileReport{}, err
	}
	report, err := rec.Run(ctx)
	if err != nil {
		return report, err
	}
	if err := st.Close(); err != nil {
		return report, err
	}
	return report, nil
}

func defaultDataDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return ".agenthub"
	}
	return filepath.Join(base, "agenthub")
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "usage: agenthub <command> [flags]")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "Commands:")
	_, _ = fmt.Fprintln(w, "  demo     run an isolated offline demo and open a one-time login URL")
	_, _ = fmt.Fprintln(w, "  serve    start the local engine and web UI until interrupted")
	_, _ = fmt.Fprintln(w, "  open     print or open a one-time login URL for a running engine")
	_, _ = fmt.Fprintln(w, "  run      start a new thread with a prompt and wait for its result")
	_, _ = fmt.Fprintln(w, "  mcp      serve scoped MCP tools for one thread over stdio")
	_, _ = fmt.Fprintln(w, "  submit   capture a revision of a thread's worktree")
	_, _ = fmt.Fprintln(w, "  deliver  deliver a checked revision to a branch or the local target")
	_, _ = fmt.Fprintln(w, "  thread   list, show, create, message, cancel or approve threads")
	_, _ = fmt.Fprintln(w, "  harness  list or probe harnesses (harness <list|probe>)")
	_, _ = fmt.Fprintln(w, "  recover  reconcile a stopped engine data directory and print a JSON report")
	_, _ = fmt.Fprintln(w, "  version  print engine version")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, `Run "agenthub <command> --help" for command flags.`)
}
