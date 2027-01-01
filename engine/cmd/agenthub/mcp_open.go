package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/mcp"
)

func runOpenCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("open", "open [--data-dir <dir>] [--print-only]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	printOnly := fs.Bool("print-only", false, "print one-time login URL without launching a browser")
	if code, ok := parseFlags(fs, args, stdout, stderr); !ok {
		return code
	}
	if code := rejectPositional("open", fs, stderr); code != 0 {
		return code
	}
	rt, err := loadRuntime(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	pairURL, err := requestPairURL(ctx, rt)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "request pair URL: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, pairURL)
	if !*printOnly {
		if err := openBrowserURL(pairURL); err != nil {
			_, _ = fmt.Fprintf(stderr, "could not launch browser automatically (%v); open the URL above manually\n", err)
		}
	}
	return 0
}

func requestPairURL(ctx context.Context, rt runtimeInfo) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+rt.Addr+"/api/v1/pair-code", bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+rt.Token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req) // #nosec G704 -- loopback engine address from private runtime.json.
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", fmt.Errorf("read pair-code response: %w", err)
	}
	if resp.StatusCode != http.StatusCreated {
		return "", decodeHTTPError(resp.StatusCode, raw)
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || !strings.HasPrefix(out.URL, "http://"+rt.Addr+"/auth/callback?code=") {
		return "", errors.New("unexpected pair-code response from local engine")
	}
	return out.URL, nil
}

func openBrowserURL(target string) error {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" {
		return errors.New("refusing to open non-loopback URL")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		// #nosec G204 -- target is validated as http://127.0.0.1:<port>/auth/callback?code=...; no shell.
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	case "darwin":
		// #nosec G204 -- validated loopback URL; no shell.
		cmd = exec.Command("open", target)
	default:
		// #nosec G204 -- validated loopback URL; no shell.
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}

func runMCPCLI(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("mcp", "mcp --thread <thread-id> [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	threadID := fs.String("thread", "", "bound thread ID (required)")
	if code, ok := parseFlags(fs, args, stdout, stderr); !ok {
		return code
	}
	if code := rejectPositional("mcp", fs, stderr); code != 0 {
		return code
	}
	thread := strings.TrimSpace(*threadID)
	if thread == "" {
		_, _ = fmt.Fprintln(stderr, "mcp requires --thread <thread-id>")
		return 2
	}
	rt, err := loadRuntime(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	srv, err := mcp.NewServer(thread, newHTTPMCPClient(rt))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "init mcp: %v\n", err)
		return 1
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.Serve(sigCtx, stdin, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "mcp serve: %v\n", err)
		return 1
	}
	return 0
}

type httpMCPClient struct {
	rt     runtimeInfo
	client *http.Client
}

var _ mcp.Client = (*httpMCPClient)(nil)

func newHTTPMCPClient(rt runtimeInfo) *httpMCPClient {
	return &httpMCPClient{
		rt: rt,
		client: &http.Client{
			Timeout: 60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *httpMCPClient) do(ctx context.Context, method, path string, body any, dst any) error {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.rt.Addr+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.rt.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req) // #nosec G704 -- loopback engine address from private runtime.json.
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	const maxMCPResponseBytes = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxMCPResponseBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxMCPResponseBytes {
		return domain.NewError(domain.ErrCodeRequestTooLarge, "engine response exceeded 8 MiB limit")
	}
	if resp.StatusCode >= 400 {
		return decodeHTTPError(resp.StatusCode, raw)
	}
	if dst != nil {
		return json.Unmarshal(raw, dst)
	}
	return nil
}

func decodeHTTPError(status int, raw []byte) error {
	var prob struct {
		Code    domain.ErrorCode `json:"code"`
		Message string           `json:"message"`
		Details map[string]any   `json:"details"`
	}
	if json.Unmarshal(raw, &prob) == nil && prob.Code != "" {
		return &domain.Error{Code: prob.Code, Message: prob.Message, Details: prob.Details}
	}
	return fmt.Errorf("engine returned HTTP %d", status)
}

func (c *httpMCPClient) GetSnapshot(ctx context.Context, selectedThreadID string) (domain.EngineSnapshot, error) {
	var out domain.EngineSnapshot
	q := url.Values{}
	if selectedThreadID != "" {
		q.Set("thread_id", selectedThreadID)
	}
	path := "/api/v1/snapshot"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *httpMCPClient) CaptureRevision(ctx context.Context, threadID string) (domain.Revision, error) {
	var out domain.Revision
	err := c.do(ctx, http.MethodPost, "/api/v1/threads/"+url.PathEscape(threadID)+"/revisions", map[string]any{}, &out)
	return out, err
}

func (c *httpMCPClient) StartCheck(ctx context.Context, in domain.StartCheckInput) (domain.Check, error) {
	var out domain.Check
	err := c.do(ctx, http.MethodPost, "/api/v1/checks", in, &out)
	return out, err
}

func (c *httpMCPClient) GetRevisionDiff(ctx context.Context, req domain.DiffRequest) (domain.RevisionDiff, error) {
	var out domain.RevisionDiff
	q := url.Values{}
	if req.ThreadID != "" {
		q.Set("thread_id", req.ThreadID)
	}
	if req.ContentDigest != "" {
		q.Set("content_digest", req.ContentDigest)
	}
	if req.Cursor != "" {
		q.Set("cursor", req.Cursor)
	}
	path := "/api/v1/revisions/" + url.PathEscape(req.RevisionID) + "/diff"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}
