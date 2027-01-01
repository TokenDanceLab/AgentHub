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
	"strconv"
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
	fs := newFlagSet("mcp", "mcp --thread <thread-id> [--collab] [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	threadID := fs.String("thread", "", "bound thread ID (required)")
	collab := fs.Bool("collab", false, "serve collaboration tools (delegation, task status, thread read and send)")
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
	client := newHTTPMCPClient(rt)
	var serve func(context.Context, io.Reader, io.Writer) error
	if *collab {
		srv, initErr := mcp.NewCollabServer(thread, client)
		if initErr != nil {
			_, _ = fmt.Fprintf(stderr, "init mcp: %v\n", initErr)
			return 1
		}
		serve = srv.Serve
	} else {
		srv, initErr := mcp.NewServer(thread, client)
		if initErr != nil {
			_, _ = fmt.Fprintf(stderr, "init mcp: %v\n", initErr)
			return 1
		}
		serve = srv.Serve
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(sigCtx, stdin, stdout); err != nil {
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
var _ mcp.CollabClient = (*httpMCPClient)(nil)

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

func (c *httpMCPClient) GetThreadDetail(ctx context.Context, threadID string) (domain.ThreadDetail, error) {
	var out domain.ThreadDetail
	err := c.do(ctx, http.MethodGet, "/api/v1/threads/"+url.PathEscape(threadID), nil, &out)
	return out, err
}

func (c *httpMCPClient) GetThreadTranscript(ctx context.Context, threadID string, beforeAttempt, limit int) (domain.ThreadTranscript, error) {
	var out domain.ThreadTranscript
	q := url.Values{}
	if beforeAttempt > 0 {
		q.Set("before_attempt", strconv.Itoa(beforeAttempt))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/v1/threads/" + url.PathEscape(threadID) + "/transcript"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *httpMCPClient) DelegateTask(ctx context.Context, in domain.DelegateTaskInput) (domain.DelegateTaskResult, error) {
	var out domain.DelegateTaskResult
	path := "/api/v1/threads/" + url.PathEscape(in.ParentThreadID) + "/delegate"
	err := c.do(ctx, http.MethodPost, path, in, &out)
	return out, err
}

func (c *httpMCPClient) ListChildDelegations(ctx context.Context, parentThreadID string) ([]domain.DelegationSummary, error) {
	var out struct {
		Children []domain.DelegationSummary `json:"children"`
	}
	path := "/api/v1/threads/" + url.PathEscape(parentThreadID) + "/children"
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	if out.Children == nil {
		out.Children = []domain.DelegationSummary{}
	}
	return out.Children, nil
}

func (c *httpMCPClient) GetDelegationStatus(ctx context.Context, childThreadID string) (domain.DelegationSummary, error) {
	childID := strings.TrimSpace(childThreadID)
	if childID == "" {
		return domain.DelegationSummary{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	var detail domain.ThreadDetail
	if err := c.do(ctx, http.MethodGet, "/api/v1/threads/"+url.PathEscape(childID), nil, &detail); err != nil {
		return domain.DelegationSummary{}, err
	}
	if parentID := strings.TrimSpace(detail.Thread.ParentThreadID); parentID != "" {
		children, err := c.ListChildDelegations(ctx, parentID)
		if err != nil {
			return domain.DelegationSummary{}, err
		}
		for _, child := range children {
			if child.Thread.ThreadID == childID {
				return child, nil
			}
		}
	}
	summary := domain.DelegationSummary{Thread: detail.Thread, WorkState: domain.WorkStateIdle}
	for i := len(detail.Runs) - 1; i >= 0; i-- {
		run := detail.Runs[i]
		if run.Kind != domain.RunKindAgent {
			continue
		}
		latest := run
		summary.LatestRun = &latest
		switch run.State {
		case domain.RunStateQueued, domain.RunStateRunning:
			summary.WorkState = domain.WorkStateWorking
		case domain.RunStateWaitingInteraction:
			summary.WorkState = domain.WorkStateWaitingInteraction
		case domain.RunStateCompleted:
			summary.WorkState = domain.WorkStateResultAvailable
		case domain.RunStateFailed, domain.RunStateInterrupted:
			summary.WorkState = domain.WorkStateFailed
		case domain.RunStateCancelled:
			summary.WorkState = domain.WorkStateCancelled
		}
		break
	}
	return summary, nil
}

func (c *httpMCPClient) SendToThread(ctx context.Context, in domain.SendToThreadInput) (domain.SendToThreadResult, error) {
	var out domain.SendToThreadResult
	path := "/api/v1/threads/" + url.PathEscape(in.ThreadID) + "/send"
	err := c.do(ctx, http.MethodPost, path, in, &out)
	return out, err
}

func (c *httpMCPClient) CancelThreadTree(ctx context.Context, threadID string) (int, error) {
	var out struct {
		CancelledRuns int `json:"cancelled_runs"`
	}
	path := "/api/v1/threads/" + url.PathEscape(threadID) + "/cancel-tree"
	if err := c.do(ctx, http.MethodPost, path, map[string]any{}, &out); err != nil {
		return 0, err
	}
	return out.CancelledRuns, nil
}
