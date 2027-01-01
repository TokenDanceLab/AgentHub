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
	"net/url"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type engineResponse struct {
	status int
	body   []byte
}

func (r engineResponse) ok() bool { return r.status < http.StatusBadRequest }

func (r engineResponse) errorCode() domain.ErrorCode {
	err := decodeHTTPError(r.status, r.body)
	var de *domain.Error
	if errors.As(err, &de) && de != nil {
		return de.Code
	}
	return ""
}

type engineClient struct {
	rt     runtimeInfo
	client *http.Client
}

func loadEngineClient(dataDir string) (*engineClient, error) {
	rt, err := loadRuntime(dataDir)
	if err != nil {
		return nil, err
	}
	return &engineClient{
		rt: rt,
		client: &http.Client{
			Timeout: 60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *engineClient) close() { c.client.CloseIdleConnections() }

func (c *engineClient) do(ctx context.Context, method, path string, body any) (engineResponse, error) {
	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return engineResponse{}, fmt.Errorf("encode request: %w", err)
		}
		reqBody = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.rt.Addr+path, reqBody)
	if err != nil {
		return engineResponse{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.rt.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req) // #nosec G704 -- loopback engine address from private runtime.json.
	if err != nil {
		return engineResponse{}, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxCLIResponseBytes+1))
	if err != nil {
		return engineResponse{}, fmt.Errorf("read response: %w", err)
	}
	if len(respBytes) > maxCLIResponseBytes {
		return engineResponse{}, fmt.Errorf("engine response exceeded %d MiB", maxCLIResponseBytes>>20)
	}
	return engineResponse{status: resp.StatusCode, body: respBytes}, nil
}

func (c *engineClient) snapshot(ctx context.Context, threadID string) (domain.EngineSnapshot, engineResponse, error) {
	path := "/api/v1/snapshot"
	if threadID != "" {
		query := url.Values{}
		query.Set("thread_id", threadID)
		path += "?" + query.Encode()
	}
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil || !resp.ok() {
		return domain.EngineSnapshot{}, resp, err
	}
	var snap domain.EngineSnapshot
	if err := json.Unmarshal(resp.body, &snap); err != nil {
		return domain.EngineSnapshot{}, resp, fmt.Errorf("decode snapshot: %w", err)
	}
	return snap, resp, nil
}

func (c *engineClient) runOutput(ctx context.Context, runID, cursor string) (domain.RunOutputPage, error) {
	path := "/api/v1/runs/" + url.PathEscape(runID) + "/output"
	if cursor != "" {
		path += "?cursor=" + url.QueryEscape(cursor)
	}
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return domain.RunOutputPage{}, err
	}
	if !resp.ok() {
		return domain.RunOutputPage{}, decodeHTTPError(resp.status, resp.body)
	}
	var page domain.RunOutputPage
	if err := json.Unmarshal(resp.body, &page); err != nil {
		return domain.RunOutputPage{}, fmt.Errorf("decode run output: %w", err)
	}
	return page, nil
}

func writeResponseBody(stdout io.Writer, raw []byte) {
	_, _ = stdout.Write(raw)
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		_, _ = stdout.Write([]byte{'\n'})
	}
}

func writeJSONOutput(stdout io.Writer, v any) {
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// parseFlagsWithArgs allows flags after positional arguments, matching the
// ergonomics of `agenthub run <dir> "<prompt>" --wait --json`.
func parseFlagsWithArgs(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) (int, bool) {
	flags := make([]string, 0, len(args))
	positionals := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positionals = append(positionals, arg)
			continue
		}
		flags = append(flags, arg)
		if strings.Contains(arg, "=") {
			continue
		}
		f := fs.Lookup(strings.TrimLeft(arg, "-"))
		if f == nil {
			continue
		}
		if boolFlag, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && boolFlag.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return parseFlags(fs, append(flags, positionals...), stdout, stderr)
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func formatUpdated(ms int64) string {
	if ms <= 0 {
		return "-"
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05Z")
}

func defaultHarness(snap domain.EngineSnapshot) string {
	for _, profile := range snap.Harnesses {
		if snap.HarnessInstalled[profile.ID] {
			return profile.ID
		}
	}
	if len(snap.HarnessInstalled) == 0 && len(snap.Harnesses) > 0 {
		return snap.Harnesses[0].ID
	}
	return ""
}

func latestAgentRun(runs []domain.Run) (domain.Run, bool) {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Kind != domain.RunKindCheck {
			return runs[i], true
		}
	}
	return domain.Run{}, false
}

func activeAgentRun(runs []domain.Run) (domain.Run, bool) {
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Kind != domain.RunKindCheck && !r.State.IsTerminal() {
			return r, true
		}
	}
	return domain.Run{}, false
}

type createThreadResponse struct {
	Thread domain.Thread `json:"thread"`
	Run    *domain.Run   `json:"run"`
}

func writeProjectRegistrationError(w io.Writer, resp engineResponse, dir string) {
	writeEngineHTTPError(w, resp.status, resp.body)
	if resp.status != http.StatusForbidden || resp.errorCode() != domain.ErrCodePathDenied {
		return
	}
	_, _ = fmt.Fprintf(w,
		"hint: the engine has not authorized %q. Start it with `agenthub serve --allow <dir>` (repeat --allow for each folder), or open the folder once in AgentHub Desktop, then retry.\n",
		dir)
}

func runRunCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("run", "run <dir> \"<prompt>\" [flags] | run --project <id> \"<prompt>\" [flags]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	projectID := fs.String("project", "", "registered project ID (alternative to a directory path)")
	promptFlag := fs.String("prompt", "", "prompt text (alternative to the positional prompt)")
	title := fs.String("title", "", "thread title")
	harnessID := fs.String("harness", "", "harness ID (defaults to the first installed harness)")
	model := fs.String("model", "", "model ID")
	effort := fs.String("effort", "", "reasoning effort level")
	envMode := fs.String("env-mode", "", "local or worktree (default inherits project/environment)")
	runtimeMode := fs.String("runtime-mode", "", "supervised, auto_edit, or full_access")
	wait := fs.Bool("wait", false, "wait for the run to settle and print assistant output")
	jsonOut := fs.Bool("json", false, "print JSON output")
	if code, ok := parseFlagsWithArgs(fs, args, stdout, stderr); !ok {
		return code
	}

	projectValue := strings.TrimSpace(*projectID)
	promptValue := *promptFlag
	positionals := fs.Args()
	dir := ""
	if projectValue != "" {
		switch len(positionals) {
		case 0:
		case 1:
			if strings.TrimSpace(promptValue) != "" {
				_, _ = fmt.Fprintln(stderr, "run: pass the prompt either positionally or with --prompt, not both")
				return 2
			}
			promptValue = positionals[0]
		default:
			_, _ = fmt.Fprintf(stderr, "run: unexpected argument %q\n", positionals[1])
			return 2
		}
	} else if strings.TrimSpace(promptValue) != "" {
		switch len(positionals) {
		case 0:
			_, _ = fmt.Fprintln(stderr, "run requires a directory path or --project <id>")
			return 2
		case 1:
			dir = strings.TrimSpace(positionals[0])
		default:
			_, _ = fmt.Fprintf(stderr, "run: unexpected argument %q\n", positionals[1])
			return 2
		}
	} else {
		switch len(positionals) {
		case 0:
			_, _ = fmt.Fprintln(stderr, "run requires a directory path or --project <id>")
			return 2
		case 1:
			_, _ = fmt.Fprintln(stderr, "run requires a prompt")
			return 2
		case 2:
			dir = strings.TrimSpace(positionals[0])
			promptValue = positionals[1]
		default:
			_, _ = fmt.Fprintf(stderr, "run: unexpected argument %q\n", positionals[2])
			return 2
		}
	}
	if dir == "" && projectValue == "" {
		_, _ = fmt.Fprintln(stderr, "run: directory path cannot be empty")
		return 2
	}
	if strings.TrimSpace(promptValue) == "" {
		_, _ = fmt.Fprintln(stderr, "run requires a prompt")
		return 2
	}
	envModeValue := strings.TrimSpace(*envMode)
	if envModeValue != "" {
		if err := checkChoice("env-mode", envModeValue, string(domain.EnvModeLocal), string(domain.EnvModeWorktree)); err != nil {
			_, _ = fmt.Fprintf(stderr, "run: %v\n", err)
			return 2
		}
	}
	runtimeModeValue := strings.TrimSpace(*runtimeMode)
	if runtimeModeValue != "" {
		if err := checkChoice("runtime-mode", runtimeModeValue, string(domain.RuntimeModeSupervised), string(domain.RuntimeModeAutoEdit), string(domain.RuntimeModeFullAccess)); err != nil {
			_, _ = fmt.Fprintf(stderr, "run: %v\n", err)
			return 2
		}
	}

	client, err := loadEngineClient(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	defer client.close()

	if dir != "" {
		resp, err := client.do(ctx, http.MethodPost, "/api/v1/projects", domain.RegisterProjectInput{WorkspaceRoot: dir})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		if !resp.ok() {
			writeProjectRegistrationError(stderr, resp, dir)
			return 1
		}
		var project domain.Project
		if err := json.Unmarshal(resp.body, &project); err != nil || project.ProjectID == "" {
			_, _ = fmt.Fprintln(stderr, "run: unexpected project response from engine")
			return 1
		}
		projectValue = project.ProjectID
	}
	harnessValue := strings.TrimSpace(*harnessID)
	if harnessValue == "" {
		snap, resp, err := client.snapshot(ctx, "")
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		if !resp.ok() {
			writeEngineHTTPError(stderr, resp.status, resp.body)
			return 1
		}
		harnessValue = defaultHarness(snap)
		if harnessValue == "" {
			_, _ = fmt.Fprintln(stderr, "run requires --harness <harness-id> (no installed harness found)")
			return 2
		}
	}
	resp, err := client.do(ctx, http.MethodPost, "/api/v1/threads", domain.CreateThreadInput{
		ProjectID:       projectValue,
		Title:           *title,
		Instruction:     promptValue,
		EnvMode:         domain.EnvMode(envModeValue),
		RuntimeMode:     domain.RuntimeMode(runtimeModeValue),
		Model:           strings.TrimSpace(*model),
		ReasoningEffort: strings.TrimSpace(*effort),
		HarnessID:       harnessValue,
		StartRun:        true,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if !resp.ok() {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	var created createThreadResponse
	if err := json.Unmarshal(resp.body, &created); err != nil || created.Thread.ThreadID == "" {
		_, _ = fmt.Fprintln(stderr, "run: unexpected thread response from engine")
		return 1
	}
	if !*wait {
		if *jsonOut {
			writeResponseBody(stdout, resp.body)
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "thread: %s\n", created.Thread.ThreadID)
		if created.Run != nil {
			_, _ = fmt.Fprintf(stdout, "run: %s\nstate: %s\n", created.Run.RunID, created.Run.State)
		}
		return 0
	}
	if created.Run == nil || created.Run.RunID == "" {
		_, _ = fmt.Fprintln(stderr, "run: engine did not start a run")
		return 1
	}
	res, waitErr := waitForThreadRun(ctx, client, waitOptions{
		threadID: created.Thread.ThreadID, runID: created.Run.RunID, jsonOut: *jsonOut, stdout: stdout,
	})
	return completeWait(res, waitErr, *jsonOut, stdout, stderr)
}

func runThreadSendCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("thread send", "thread send <thread-id> <message> [--harness <id>] [--model <id>] [--effort <level>] [--wait] [--json] [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	promptFlag := fs.String("prompt", "", "message text (alternative to the positional message)")
	harnessID := fs.String("harness", "", "harness ID (defaults to the thread's latest harness)")
	model := fs.String("model", "", "model ID")
	effort := fs.String("effort", "", "reasoning effort level")
	wait := fs.Bool("wait", false, "wait for the run to settle and print assistant output")
	jsonOut := fs.Bool("json", false, "print JSON output")
	if code, ok := parseFlagsWithArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	positionals := fs.Args()
	var threadID, message string
	if strings.TrimSpace(*promptFlag) != "" {
		switch len(positionals) {
		case 0:
			_, _ = fmt.Fprintln(stderr, "thread send requires <thread-id> <message>")
			return 2
		case 1:
			threadID = strings.TrimSpace(positionals[0])
			message = *promptFlag
		default:
			_, _ = fmt.Fprintf(stderr, "thread send: unexpected argument %q\n", positionals[1])
			return 2
		}
	} else {
		switch len(positionals) {
		case 0:
			_, _ = fmt.Fprintln(stderr, "thread send requires <thread-id> <message>")
			return 2
		case 1:
			_, _ = fmt.Fprintln(stderr, "thread send requires a message")
			return 2
		case 2:
			threadID = strings.TrimSpace(positionals[0])
			message = positionals[1]
		default:
			_, _ = fmt.Fprintf(stderr, "thread send: unexpected argument %q\n", positionals[2])
			return 2
		}
	}
	if threadID == "" {
		_, _ = fmt.Fprintln(stderr, "thread send requires a thread ID")
		return 2
	}
	if strings.TrimSpace(message) == "" {
		_, _ = fmt.Fprintln(stderr, "thread send requires a message")
		return 2
	}
	client, err := loadEngineClient(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	defer client.close()
	snap, resp, err := client.snapshot(ctx, threadID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if !resp.ok() {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	detail := snap.Selected
	if detail == nil {
		_, _ = fmt.Fprintf(stderr, "thread send: thread %s not found\n", threadID)
		return 1
	}
	baseline := make(map[string]bool, len(detail.Runs))
	for _, run := range detail.Runs {
		baseline[run.RunID] = true
	}
	harnessValue := strings.TrimSpace(*harnessID)
	if harnessValue == "" {
		if run, ok := latestAgentRun(detail.Runs); ok && run.HarnessID != "" {
			harnessValue = run.HarnessID
		}
	}
	if harnessValue == "" {
		if summary, ok := snap.ThreadSummaries[threadID]; ok && summary.HarnessID != "" {
			harnessValue = summary.HarnessID
		}
	}
	if harnessValue == "" {
		harnessValue = defaultHarness(snap)
	}
	if harnessValue == "" {
		_, _ = fmt.Fprintln(stderr, "thread send requires --harness <harness-id>")
		return 2
	}
	modelValue, effortValue := strings.TrimSpace(*model), strings.TrimSpace(*effort)
	resp, err = client.do(ctx, http.MethodPost, "/api/v1/threads/"+url.PathEscape(threadID)+"/runs", domain.StartRunInput{
		HarnessID: harnessValue, Model: modelValue, ReasoningEffort: effortValue, Instruction: message,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if resp.ok() {
		var run domain.Run
		if err := json.Unmarshal(resp.body, &run); err != nil || run.RunID == "" {
			_, _ = fmt.Fprintln(stderr, "thread send: unexpected run response from engine")
			return 1
		}
		if !*wait {
			if *jsonOut {
				writeResponseBody(stdout, resp.body)
				return 0
			}
			_, _ = fmt.Fprintf(stdout, "thread: %s\nrun: %s\nstate: %s\n", threadID, run.RunID, run.State)
			return 0
		}
		res, waitErr := waitForThreadRun(ctx, client, waitOptions{
			threadID: threadID, runID: run.RunID, jsonOut: *jsonOut, stdout: stdout,
		})
		return completeWait(res, waitErr, *jsonOut, stdout, stderr)
	}
	if resp.status != http.StatusConflict || resp.errorCode() != domain.ErrCodeThreadBusy {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	resp, err = client.do(ctx, http.MethodPost, "/api/v1/threads/"+url.PathEscape(threadID)+"/queue", domain.EnqueueTurnInput{
		HarnessID: harnessValue, Model: modelValue, ReasoningEffort: effortValue, Instruction: message,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if !resp.ok() {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	var queued domain.QueuedTurn
	if err := json.Unmarshal(resp.body, &queued); err != nil || queued.QueueID == "" {
		_, _ = fmt.Fprintln(stderr, "thread send: unexpected queue response from engine")
		return 1
	}
	if !*wait {
		if *jsonOut {
			writeResponseBody(stdout, resp.body)
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "thread: %s\nqueued: %s\nposition: %d\n", threadID, queued.QueueID, queued.Position)
		return 0
	}
	res, waitErr := waitForThreadRun(ctx, client, waitOptions{
		threadID: threadID, baseline: baseline, jsonOut: *jsonOut, stdout: stdout,
	})
	return completeWait(res, waitErr, *jsonOut, stdout, stderr)
}

func runThreadShowCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("thread show", "thread show <thread-id> [--json] [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	jsonOut := fs.Bool("json", false, "print the raw thread detail JSON")
	if code, ok := parseFlagsWithArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	positionals := fs.Args()
	if len(positionals) == 0 {
		_, _ = fmt.Fprintln(stderr, "thread show requires <thread-id>")
		return 2
	}
	if len(positionals) > 1 {
		_, _ = fmt.Fprintf(stderr, "thread show: unexpected argument %q\n", positionals[1])
		return 2
	}
	threadID := strings.TrimSpace(positionals[0])
	if threadID == "" {
		_, _ = fmt.Fprintln(stderr, "thread show requires <thread-id>")
		return 2
	}
	client, err := loadEngineClient(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	defer client.close()
	query := url.Values{}
	query.Set("thread_id", threadID)
	resp, err := client.do(ctx, http.MethodGet, "/api/v1/snapshot?"+query.Encode(), nil)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if !resp.ok() {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	if *jsonOut {
		var envelope struct {
			Selected json.RawMessage `json:"selected"`
		}
		if err := json.Unmarshal(resp.body, &envelope); err != nil || len(envelope.Selected) == 0 || string(envelope.Selected) == "null" {
			_, _ = fmt.Fprintf(stderr, "thread show: thread %s not found\n", threadID)
			return 1
		}
		writeResponseBody(stdout, envelope.Selected)
		return 0
	}
	var snap domain.EngineSnapshot
	if err := json.Unmarshal(resp.body, &snap); err != nil {
		_, _ = fmt.Fprintf(stderr, "thread show: decode snapshot: %v\n", err)
		return 1
	}
	if snap.Selected == nil {
		_, _ = fmt.Fprintf(stderr, "thread show: thread %s not found\n", threadID)
		return 1
	}
	changed, diffKnown := 0, false
	diffResp, err := client.do(ctx, http.MethodGet, "/api/v1/threads/"+url.PathEscape(threadID)+"/diff", nil)
	if err == nil && diffResp.ok() {
		var live domain.LiveDiffResult
		if json.Unmarshal(diffResp.body, &live) == nil {
			changed = live.Summary.FilesChanged
			if changed == 0 && len(live.Files) > 0 {
				changed = len(live.Files)
			}
			diffKnown = true
		}
	}
	printThreadDetail(stdout, snap, snap.Selected, changed, diffKnown)
	return 0
}

func printThreadDetail(stdout io.Writer, snap domain.EngineSnapshot, detail *domain.ThreadDetail, changed int, diffKnown bool) {
	thread := detail.Thread
	const width = 21
	line := func(label, value string) {
		_, _ = fmt.Fprintf(stdout, "%-*s %s\n", width, label+":", value)
	}
	line("Thread", thread.ThreadID)
	line("Title", oneLine(thread.Title))
	project := thread.ProjectID
	for _, p := range snap.Projects {
		if p.ProjectID == thread.ProjectID && p.Name != "" {
			project = p.Name + " (" + thread.ProjectID + ")"
			break
		}
	}
	line("Project", project)
	state := string(thread.State)
	if badge := snap.ThreadSummaries[thread.ThreadID].Badge; badge != "" && badge != state {
		state += " (" + badge + ")"
	}
	line("State", state)
	line("Mode", string(thread.EnvMode)+" / "+string(thread.RuntimeMode))
	if thread.Model != "" || thread.ReasoningEffort != "" {
		value := thread.Model
		if thread.ReasoningEffort != "" {
			if value != "" {
				value += " / "
			}
			value += thread.ReasoningEffort
		}
		line("Model", value)
	}
	if thread.WorkspacePath != "" {
		line("Workspace", thread.WorkspacePath)
	}
	if run, ok := latestAgentRun(detail.Runs); ok {
		status := string(run.State)
		if run.ErrorCode != nil && *run.ErrorCode != "" {
			status += " (" + *run.ErrorCode + ")"
		}
		detailText := run.RunID
		if run.HarnessID != "" {
			detailText += ", " + run.HarnessID
		}
		line("Latest run", status+" ("+detailText+")")
	} else {
		line("Latest run", "none")
	}
	line("Pending interactions", fmt.Sprintf("%d", len(detail.Interactions)))
	for _, interaction := range detail.Interactions {
		label := string(interaction.Kind)
		if interaction.Tier != "" {
			label += "/" + string(interaction.Tier)
		}
		_, _ = fmt.Fprintf(stdout, "  - %s %s: %s (run %s)\n", interaction.InteractionID, label, oneLine(interaction.ActionSummary), interaction.RunID)
	}
	if diffKnown {
		line("Changed files", fmt.Sprintf("%d", changed))
	} else {
		line("Changed files", "n/a")
	}
}

func printThreadTable(stdout io.Writer, snap domain.EngineSnapshot) {
	projects := make(map[string]string, len(snap.Projects))
	for _, p := range snap.Projects {
		name := p.Name
		if name == "" {
			name = p.ProjectID
		}
		projects[p.ProjectID] = name
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tSTATE\tPROJECT\tTITLE\tUPDATED")
	for _, thread := range snap.Threads {
		state := snap.ThreadSummaries[thread.ThreadID].Badge
		if state == "" {
			state = string(thread.State)
		}
		project := projects[thread.ProjectID]
		if project == "" {
			project = thread.ProjectID
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			thread.ThreadID, state, project, oneLine(thread.Title), formatUpdated(thread.UpdatedAt))
	}
	_ = tw.Flush()
}

func runThreadCancelCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("thread cancel", "thread cancel <thread-id> [--json] [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	jsonOut := fs.Bool("json", false, "print JSON output")
	if code, ok := parseFlagsWithArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	positionals := fs.Args()
	if len(positionals) == 0 {
		_, _ = fmt.Fprintln(stderr, "thread cancel requires <thread-id>")
		return 2
	}
	if len(positionals) > 1 {
		_, _ = fmt.Fprintf(stderr, "thread cancel: unexpected argument %q\n", positionals[1])
		return 2
	}
	threadID := strings.TrimSpace(positionals[0])
	if threadID == "" {
		_, _ = fmt.Fprintln(stderr, "thread cancel requires <thread-id>")
		return 2
	}
	client, err := loadEngineClient(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	defer client.close()
	snap, resp, err := client.snapshot(ctx, threadID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if !resp.ok() {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	if snap.Selected == nil {
		_, _ = fmt.Fprintf(stderr, "thread cancel: thread %s not found\n", threadID)
		return 1
	}
	run, ok := activeAgentRun(snap.Selected.Runs)
	if !ok {
		_, _ = fmt.Fprintf(stderr, "thread cancel: thread %s has no active run\n", threadID)
		return 1
	}
	resp, err = client.do(ctx, http.MethodPost, "/api/v1/runs/"+url.PathEscape(run.RunID)+"/cancel", map[string]any{})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if !resp.ok() {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	if *jsonOut {
		writeJSONOutput(stdout, struct {
			OK       bool   `json:"ok"`
			ThreadID string `json:"thread_id"`
			RunID    string `json:"run_id"`
		}{OK: true, ThreadID: threadID, RunID: run.RunID})
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "cancel requested for run %s (thread %s)\n", run.RunID, threadID)
	return 0
}

func runThreadApproveCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("thread approve", "thread approve <interaction-id> --run <run-id> [--allow|--allow-run|--deny] [--comment <text>] [--answer <text>] [--remember-project] [--json] [--data-dir <dir>]")
	dataDir := fs.String("data-dir", defaultDataDir(), "engine data directory")
	runID := fs.String("run", "", "run ID that owns the interaction (required)")
	allow := fs.Bool("allow", false, "approve once (default)")
	allowRun := fs.Bool("allow-run", false, "approve for the rest of the run")
	deny := fs.Bool("deny", false, "reject the request")
	comment := fs.String("comment", "", "optional note sent with the decision (on --deny, queued as redirection feedback)")
	answer := fs.String("answer", "", "answer text for a clarification prompt")
	rememberProject := fs.Bool("remember-project", false, "remember an approved T1 command for the project")
	jsonOut := fs.Bool("json", false, "print JSON output")
	if code, ok := parseFlagsWithArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	positionals := fs.Args()
	if len(positionals) == 0 {
		_, _ = fmt.Fprintln(stderr, "thread approve requires <interaction-id>")
		return 2
	}
	if len(positionals) > 1 {
		_, _ = fmt.Fprintf(stderr, "thread approve: unexpected argument %q\n", positionals[1])
		return 2
	}
	interactionID := strings.TrimSpace(positionals[0])
	if interactionID == "" {
		_, _ = fmt.Fprintln(stderr, "thread approve requires <interaction-id>")
		return 2
	}
	runValue := strings.TrimSpace(*runID)
	if runValue == "" {
		_, _ = fmt.Fprintln(stderr, "thread approve requires --run <run-id>")
		return 2
	}
	selected := 0
	for _, set := range []bool{*allow, *allowRun, *deny} {
		if set {
			selected++
		}
	}
	if selected > 1 {
		_, _ = fmt.Fprintln(stderr, "thread approve: choose only one of --allow, --allow-run, --deny")
		return 2
	}
	if *rememberProject && *deny {
		_, _ = fmt.Fprintln(stderr, "thread approve: --remember-project can only be used with an approval, not with --deny")
		return 2
	}
	decision := domain.InteractionStateApprovedOnce
	switch {
	case *allowRun:
		decision = domain.InteractionStateApprovedForRun
	case *deny:
		decision = domain.InteractionStateRejected
	}
	client, err := loadEngineClient(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	defer client.close()
	resp, err := client.do(ctx, http.MethodPost, "/api/v1/interactions/"+url.PathEscape(interactionID)+"/decide", domain.DecideInteractionInput{
		InteractionID:      interactionID,
		RunID:              runValue,
		Decision:           decision,
		Answer:             *answer,
		Comment:            *comment,
		RememberForProject: *rememberProject,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if !resp.ok() {
		writeEngineHTTPError(stderr, resp.status, resp.body)
		return 1
	}
	if *jsonOut {
		writeJSONOutput(stdout, struct {
			OK            bool                    `json:"ok"`
			InteractionID string                  `json:"interaction_id"`
			RunID         string                  `json:"run_id"`
			Decision      domain.InteractionState `json:"decision"`
		}{OK: true, InteractionID: interactionID, RunID: runValue, Decision: decision})
		return 0
	}
	switch decision {
	case domain.InteractionStateApprovedForRun:
		_, _ = fmt.Fprintf(stdout, "approved %s for this run\n", interactionID)
	case domain.InteractionStateRejected:
		_, _ = fmt.Fprintf(stdout, "denied %s\n", interactionID)
	default:
		_, _ = fmt.Fprintf(stdout, "approved %s once\n", interactionID)
	}
	return 0
}

type waitOptions struct {
	threadID string
	runID    string
	baseline map[string]bool
	jsonOut  bool
	stdout   io.Writer
}

type waitResult struct {
	ThreadID     string               `json:"thread_id"`
	RunID        string               `json:"run_id"`
	State        string               `json:"state"`
	Output       string               `json:"output"`
	ErrorCode    string               `json:"error_code,omitempty"`
	ErrorMessage string               `json:"error_message,omitempty"`
	Interactions []domain.Interaction `json:"interactions,omitempty"`
}

func findWaitTarget(detail *domain.ThreadDetail, runID string, baseline map[string]bool) (domain.Run, bool) {
	if runID != "" {
		for _, run := range detail.Runs {
			if run.RunID == runID {
				return run, true
			}
		}
		return domain.Run{}, false
	}
	for i := len(detail.Runs) - 1; i >= 0; i-- {
		run := detail.Runs[i]
		if run.Kind != domain.RunKindCheck && !baseline[run.RunID] {
			return run, true
		}
	}
	return domain.Run{}, false
}

func streamDelta(printed, content string) (string, string) {
	if strings.HasPrefix(content, printed) {
		return content[len(printed):], content
	}
	// The output window shifted (truncation or reset); keep the longest overlap.
	limit := min(len(printed), len(content))
	for overlap := limit; overlap > 0; overlap-- {
		if strings.HasSuffix(printed, content[:overlap]) {
			return content[overlap:], content
		}
	}
	return content, content
}

func streamOutput(ctx context.Context, client *engineClient, runID, cursor, printed string, stdout io.Writer) (string, string, error) {
	page, err := client.runOutput(ctx, runID, cursor)
	if err != nil {
		return printed, cursor, err
	}
	if page.Unavailable {
		return printed, cursor, nil
	}
	var delta string
	if cursor == "" || page.Reset {
		delta, printed = streamDelta(printed, page.Content)
	} else {
		delta = page.Content
		printed += delta
	}
	if page.NextCursor != "" {
		cursor = page.NextCursor
	}
	if delta != "" {
		if _, err := io.WriteString(stdout, delta); err != nil {
			return printed, cursor, err
		}
	}
	return printed, cursor, nil
}

func pointerString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func waitForThreadRun(ctx context.Context, client *engineClient, opts waitOptions) (waitResult, error) {
	result := waitResult{ThreadID: opts.threadID}
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	runID := opts.runID
	printed, cursor := "", ""
	for {
		snap, resp, err := client.snapshot(ctx, opts.threadID)
		if err != nil {
			return result, err
		}
		if !resp.ok() {
			return result, decodeHTTPError(resp.status, resp.body)
		}
		if snap.Selected == nil {
			return result, fmt.Errorf("thread %s not found", opts.threadID)
		}
		target, found := findWaitTarget(snap.Selected, runID, opts.baseline)
		if !found && runID == "" && len(snap.Selected.Interactions) > 0 {
			if active, ok := activeAgentRun(snap.Selected.Runs); ok {
				target, found = active, true
			}
		}
		if found {
			runID = target.RunID
			result.RunID = runID
			result.State = string(target.State)
			if !opts.jsonOut {
				printed, cursor, err = streamOutput(ctx, client, runID, cursor, printed, opts.stdout)
				if err != nil {
					return result, err
				}
			}
			if target.State.IsTerminal() || target.State == domain.RunStateWaitingInteraction {
				result.ErrorCode = pointerString(target.ErrorCode)
				result.ErrorMessage = pointerString(target.ErrorMessage)
				result.Interactions = snap.Selected.Interactions
				page, outErr := client.runOutput(ctx, runID, "")
				if outErr != nil {
					return result, outErr
				}
				if !page.Unavailable {
					result.Output = page.Content
					if !opts.jsonOut {
						delta, next := streamDelta(printed, page.Content)
						printed = next
						if delta != "" {
							if _, err := io.WriteString(opts.stdout, delta); err != nil {
								return result, err
							}
						}
					}
				}
				if !opts.jsonOut && printed != "" && !strings.HasSuffix(printed, "\n") {
					if _, err := io.WriteString(opts.stdout, "\n"); err != nil {
						return result, err
					}
				}
				return result, nil
			}
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-ticker.C:
		}
	}
}

func runStateExitCode(state domain.RunState) int {
	switch state {
	case domain.RunStateCompleted:
		return 0
	case domain.RunStateWaitingInteraction:
		return 2
	default:
		return 1
	}
}

func completeWait(result waitResult, waitErr error, jsonOut bool, stdout, stderr io.Writer) int {
	if waitErr != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", waitErr)
		return 1
	}
	code := runStateExitCode(domain.RunState(result.State))
	if jsonOut {
		writeJSONOutput(stdout, result)
		if code == 1 {
			if result.ErrorMessage != "" {
				_, _ = fmt.Fprintf(stderr, "run %s %s: %s\n", result.RunID, result.State, result.ErrorMessage)
			} else {
				_, _ = fmt.Fprintf(stderr, "run %s %s\n", result.RunID, result.State)
			}
		}
		return code
	}
	switch domain.RunState(result.State) {
	case domain.RunStateCompleted:
		return 0
	case domain.RunStateWaitingInteraction:
		if len(result.Interactions) == 0 {
			_, _ = fmt.Fprintf(stderr, "run %s is waiting for interaction\n", result.RunID)
		}
		for _, interaction := range result.Interactions {
			label := string(interaction.Kind)
			if interaction.Tier != "" {
				label += " " + string(interaction.Tier)
			}
			_, _ = fmt.Fprintf(stderr, "waiting for interaction %s (%s): %s (run %s)\n",
				interaction.InteractionID, label, oneLine(interaction.ActionSummary), interaction.RunID)
			_, _ = fmt.Fprintf(stderr, "resolve with: agenthub thread approve %s --run %s --allow\n",
				interaction.InteractionID, interaction.RunID)
		}
		return 2
	default:
		if result.ErrorMessage != "" {
			_, _ = fmt.Fprintf(stderr, "run %s %s: %s\n", result.RunID, result.State, result.ErrorMessage)
		} else {
			_, _ = fmt.Fprintf(stderr, "run %s %s\n", result.RunID, result.State)
		}
		return 1
	}
}
