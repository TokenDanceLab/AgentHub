package main

import (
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
	case "version":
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
	case "deliver":
		return runDeliverCLI(ctx, args[1:], stdout, stderr)
	case "open":
		return runOpenCLI(ctx, args[1:], stdout, stderr)
	case "mcp":
		return runMCPCLI(ctx, args[1:], os.Stdin, stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func runRecover(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("recover", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "recover takes no positional arguments")
		return 2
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
	_, _ = fmt.Fprintln(w, "usage: agenthub <demo|serve|open|mcp|recover|thread|submit|deliver|harness|version> [flags]")
	_, _ = fmt.Fprintln(w, "  demo     [--print-only] [--keep-temp]")
	_, _ = fmt.Fprintln(w, "  serve    [--data-dir <dir>] [--addr 127.0.0.1:0] [--allow <folder>...] [--harnesses <file>]")
	_, _ = fmt.Fprintln(w, "  open     --data-dir <dir> [--print-only]")
	_, _ = fmt.Fprintln(w, "  mcp      --thread <thread-id> [--data-dir <dir>]")
	_, _ = fmt.Fprintln(w, "  recover  --data-dir <dir>")
	_, _ = fmt.Fprintln(w, "  thread   <create|list> [flags]")
	_, _ = fmt.Fprintln(w, "  submit   --thread <thread-id>")
	_, _ = fmt.Fprintln(w, "  deliver  --thread <id> [--revision <id> --digest <sha>] [--mode branch|local_apply]")
	_, _ = fmt.Fprintln(w, "  harness  <list|probe> [flags]")
	_, _ = fmt.Fprintln(w, "  version  print engine version")
}
