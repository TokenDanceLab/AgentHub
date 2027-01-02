package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

const (
	baselineHugeSuffix     = "TAIL-END-MARKER ✓\n"
	baselineMaxRunOutput   = 256 << 10
	baselineRoleHuge       = "role-baseline-huge-output"
	baselineRoleCLICrash   = "role-baseline-cli-crash"
	baselineRoleACPCrash   = "role-baseline-acp-crash"
	baselineRoleACPPeer    = "role-baseline-acp-peer"
	baselinePeerModeDeny   = "peer-mode-baseline-deny"
	baselinePeerPermission = "baseline-peer-permission"
)

var baselineHelperMarker = flag.String("baseline-helper-marker", "", "record this process's pid and parent pid in the file, then block until killed")

// TestBaselineHelperProcess is invoked as a subprocess by the hardening tests.
func TestBaselineHelperProcess(t *testing.T) {
	if marker := *baselineHelperMarker; marker != "" {
		_ = os.WriteFile(marker, []byte(fmt.Sprintf("%d %d\n", os.Getpid(), os.Getppid())), 0o600)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	role := os.Getenv("AH_BASELINE_ROLE")
	if role == "" {
		return
	}
	switch role {
	case baselineRoleHuge:
		var b strings.Builder
		for i := 0; i < 1200; i++ {
			b.WriteString(strings.Repeat("界", 101))
			b.WriteString(strings.Repeat("🙂", 17))
			b.WriteString("\n")
		}
		b.WriteString(baselineHugeSuffix)
		_, _ = io.WriteString(os.Stdout, b.String())
		os.Exit(0)
	case baselineRoleCLICrash:
		_, _ = fmt.Fprintln(os.Stderr, "tokendance: missing configuration: set TOKENDANCE_API_KEY and pass --base-url (TOKENDANCE_BASE_URL)")
		os.Exit(17)
	case baselineRoleACPCrash:
		_, _ = fmt.Fprintln(os.Stderr, "baseline-acp: TOKENDANCE_API_KEY is not configured; set it and --base-url before retrying")
		os.Exit(23)
	case baselineRoleACPPeer:
		baselineRunACPPeer(os.Getenv("AH_BASELINE_PEER_MODE"))
		os.Exit(0)
	}
}

// baselineRunACPPeer is a minimal ACP agent used for permission tests that must
// run without the sibling tokendance-code checkout.
func baselineRunACPPeer(mode string) {
	dec := json.NewDecoder(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	write := func(value any) { _ = enc.Encode(value) }
	var cwd string
	for {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if err := dec.Decode(&msg); err != nil {
			return
		}
		switch msg.Method {
		case "initialize":
			write(map[string]any{
				"jsonrpc": "2.0", "id": msg.ID,
				"result": map[string]any{
					"protocolVersion":   1,
					"agentCapabilities": map[string]any{"loadSession": false},
					"agentInfo":         map[string]any{"name": "baseline-peer", "version": "1"},
					"authMethods":       []any{},
				},
			})
		case "session/new":
			var p struct {
				CWD string `json:"cwd"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			cwd = p.CWD
			write(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "baseline-session"}})
		case "session/load", "session/resume":
			write(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{}})
		case "session/prompt":
			allowOption := "baseline-allow-once"
			write(map[string]any{
				"jsonrpc": "2.0", "id": baselinePeerPermission,
				"method": "session/request_permission",
				"params": map[string]any{
					"sessionId": "baseline-session",
					"toolCall": map[string]any{
						"toolCallId": "baseline-call-1",
						"kind":       "edit",
						"title":      "Create created-by-peer.txt",
						"status":     "pending",
						"locations":  []any{map[string]any{"path": "created-by-peer.txt"}},
						"content": []any{map[string]any{
							"type": "diff", "path": "created-by-peer.txt", "oldText": nil, "newText": "peer-approved\n",
						}},
					},
					"options": []any{
						map[string]any{"kind": "allow_once", "name": "Approve", "optionId": allowOption},
						map[string]any{"kind": "reject_once", "name": "Reject", "optionId": "baseline-reject-once"},
					},
				},
			})
			allowed := false
			for {
				var reply struct {
					ID     json.RawMessage `json:"id"`
					Method string          `json:"method"`
					Result json.RawMessage `json:"result"`
				}
				if err := dec.Decode(&reply); err != nil {
					return
				}
				if reply.Method != "" {
					continue
				}
				var id string
				if json.Unmarshal(reply.ID, &id) != nil || id != baselinePeerPermission {
					continue
				}
				var outcome struct {
					Outcome struct {
						Kind   string `json:"outcome"`
						Option string `json:"optionId"`
					} `json:"outcome"`
				}
				if len(reply.Result) > 0 && json.Unmarshal(reply.Result, &outcome) == nil {
					allowed = outcome.Outcome.Kind == "selected" && outcome.Outcome.Option == allowOption
				}
				break
			}
			if allowed && mode != baselinePeerModeDeny {
				_ = os.WriteFile(filepath.Join(cwd, "created-by-peer.txt"), []byte("peer-approved\n"), 0o600)
			}
			write(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
		}
	}
}

// baselineEnvBuilder injects the helper role into the sanitized child environment
// while keeping the profile's explicit auth-key allowlist.
func baselineEnvBuilder(extra map[string]string) harness.EnvBuilder {
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return func(authKeys []string) ([]string, error) {
		base := os.Environ()
		for _, k := range keys {
			base = append(base, k+"="+extra[k])
		}
		allowed := append(slices.Clone(authKeys), keys...)
		return proc.SanitizeEnv(base, allowed, nil)
	}
}

func newBaselineService(t *testing.T, dataDir, workspace string, profiles []domain.HarnessProfile, env harness.EnvBuilder) *engineService {
	t.Helper()
	st, err := store.Open(dataDir)
	requireOK(t, err)
	t.Cleanup(func() { _ = st.Close() })
	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    []string{workspace},
		SnapshotRoot: filepath.Join(dataDir, "snapshots"),
	})
	svc, err := newEngineService(engineServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Profiles:    profiles,
		EnvBuilder:  env,
		Supervisors: proc.NewSupervisor,
	}, dataDir)
	requireOK(t, err)
	t.Cleanup(svc.Shutdown)
	return svc
}

func baselineLocalThread(t *testing.T, ctx context.Context, svc *engineService, workspace, harnessID string, mode domain.RuntimeMode) domain.Thread {
	t.Helper()
	project, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: workspace})
	requireOK(t, err)
	thread, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{
		ProjectID: project.ProjectID, Title: "Baseline hardening", EnvMode: domain.EnvModeLocal, RuntimeMode: mode,
	})
	requireOK(t, err)
	return thread
}

func TestBaselineHardeningSelfContained(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("HugeOutputBurstTruncatesSafely", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		workspace, dataDir := t.TempDir(), t.TempDir()
		profiles := []domain.HarnessProfile{{
			ID: "baseline-huge", DisplayName: "Baseline Huge", Protocol: "cli", Executable: self,
			Args: []string{"-test.run=^TestBaselineHelperProcess$"}, PromptMode: "stdin", OutputFormat: "text",
			AuthEnvKeys: []string{"AH_BASELINE_ROLE"},
		}}
		svc := newBaselineService(t, dataDir, workspace, profiles, baselineEnvBuilder(map[string]string{"AH_BASELINE_ROLE": baselineRoleHuge}))
		thread := baselineLocalThread(t, ctx, svc, workspace, "baseline-huge", domain.RuntimeModeAutoEdit)
		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "baseline-huge", Instruction: "emit a huge burst"})
		requireOK(t, err)
		waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateCompleted)

		page, err := svc.GetRunOutput(ctx, run.RunID, "")
		requireOK(t, err)
		if !page.Truncated {
			t.Fatal("huge output did not set truncated=true")
		}
		if !utf8.ValidString(page.Content) {
			t.Fatal("truncated output is not valid UTF-8")
		}
		if len(page.Content) > baselineMaxRunOutput || len(page.Content) < baselineMaxRunOutput-8 {
			t.Fatalf("truncated output length = %d, want tail window <= %d", len(page.Content), baselineMaxRunOutput)
		}
		if !strings.HasSuffix(page.Content, baselineHugeSuffix) {
			t.Fatalf("truncated output lost tail marker: %q", page.Content[len(page.Content)-min(len(page.Content), 64):])
		}
		for _, item := range page.Items {
			if !utf8.ValidString(item.Text) || len(item.Text) > baselineMaxRunOutput {
				t.Errorf("item %s text not bounded/valid UTF-8: len=%d valid=%v", item.ItemID, len(item.Text), utf8.ValidString(item.Text))
			}
		}
	})

	t.Run("CLIAndACPCrashSurfaceStderr", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			protocol   string
			promptMode string
			outputFmt  string
			role       string
		}{
			{"cli", "cli", "arg", "text", baselineRoleCLICrash},
			{"acp", "acp", "acp", "acp", baselineRoleACPCrash},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
				defer cancel()
				workspace, dataDir := t.TempDir(), t.TempDir()
				profiles := []domain.HarnessProfile{{
					ID: "baseline-" + tc.name + "-crash", DisplayName: "Baseline " + tc.name + " Crash",
					Protocol: tc.protocol, Executable: self,
					Args: []string{"-test.run=^TestBaselineHelperProcess$"}, PromptMode: tc.promptMode, OutputFormat: tc.outputFmt,
					AuthEnvKeys:  []string{"AH_BASELINE_ROLE"},
					Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true},
				}}
				svc := newBaselineService(t, dataDir, workspace, profiles, baselineEnvBuilder(map[string]string{"AH_BASELINE_ROLE": tc.role}))
				thread := baselineLocalThread(t, ctx, svc, workspace, profiles[0].ID, domain.RuntimeModeAutoEdit)
				run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: profiles[0].ID, Instruction: "crash now"})
				requireOK(t, err)
				failed := waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateFailed)
				if failed.ErrorMessage == nil {
					t.Fatal("failed run has no error_message")
				}
				if !strings.Contains(*failed.ErrorMessage, "TOKENDANCE_API_KEY") || !strings.Contains(*failed.ErrorMessage, "base-url") {
					t.Fatalf("error_message did not surface stderr diagnostic: %q", *failed.ErrorMessage)
				}
				if failed.ErrorCode == nil || *failed.ErrorCode != string(domain.ErrCodeHarnessUnavailable) {
					t.Fatalf("error_code = %v, want %s", failed.ErrorCode, domain.ErrCodeHarnessUnavailable)
				}
			})
		}
	})

	t.Run("SupervisedPermissionDenyLeavesWorkspaceUntouched", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		workspace, dataDir := t.TempDir(), t.TempDir()
		profiles := []domain.HarnessProfile{{
			ID: "baseline-acp-peer", DisplayName: "Baseline ACP Peer", Protocol: "acp", Executable: self,
			Args: []string{"-test.run=^TestBaselineHelperProcess$"}, PromptMode: "stdin", OutputFormat: "text",
			AuthEnvKeys:  []string{"AH_BASELINE_ROLE", "AH_BASELINE_PEER_MODE"},
			Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true},
		}}
		svc := newBaselineService(t, dataDir, workspace, profiles, baselineEnvBuilder(map[string]string{
			"AH_BASELINE_ROLE":      baselineRoleACPPeer,
			"AH_BASELINE_PEER_MODE": baselinePeerModeDeny,
		}))
		thread := baselineLocalThread(t, ctx, svc, workspace, "baseline-acp-peer", domain.RuntimeModeSupervised)
		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "baseline-acp-peer", Instruction: "create the file"})
		requireOK(t, err)
		interaction := waitTokenDanceCodePendingInteraction(t, ctx, svc, thread.ThreadID, run.RunID)
		if interaction.Tier != domain.PermissionTierT1 || interaction.ScopeKey != "file:write" || !strings.Contains(interaction.PayloadJSON, "created-by-peer.txt") {
			t.Fatalf("unexpected permission interaction: %+v", interaction)
		}
		requireOK(t, svc.DecideInteraction(ctx, domain.DecideInteractionInput{
			InteractionID: interaction.InteractionID, RunID: run.RunID, Decision: domain.InteractionStateRejected,
		}))
		waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateCompleted)
		entries, err := os.ReadDir(workspace)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			t.Fatalf("denied permission still modified workspace: %v", names)
		}
		detail, err := svc.GetThreadDetail(ctx, thread.ThreadID)
		requireOK(t, err)
		for _, got := range detail.Interactions {
			if got.InteractionID == interaction.InteractionID && got.State != domain.InteractionStateRejected {
				t.Fatalf("interaction state = %q, want rejected", got.State)
			}
		}
	})
}

func baselineText(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func waitBaselineHelperPIDs(t *testing.T, marker string) (helper, runner int) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(marker) // #nosec G304 -- test-owned marker file.
		if err == nil {
			fields := strings.Fields(string(raw))
			if len(fields) == 2 {
				helper, err1 := strconv.Atoi(fields[0])
				runner, err2 := strconv.Atoi(fields[1])
				if err1 == nil && err2 == nil && helper > 1 && runner > 1 {
					return helper, runner
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("exec helper never recorded its pids in %s", marker)
	return 0, 0
}

// waitBaselineRunnerDead waits for the runner to exit before another engine
// opens the same session journal. A grandchild can outlive a killed runner on
// operating systems without a process group kill, so it is only cleaned up.
func waitBaselineRunnerDead(t *testing.T, runner, helper int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for processAlive(runner) && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if processAlive(runner) {
		t.Fatalf("runner process %d survived the engine crash", runner)
	}
	if processAlive(helper) {
		t.Logf("exec helper %d outlived the runner; killing it", helper)
		if proc, err := os.FindProcess(helper); err == nil {
			_ = proc.Kill()
		}
	}
}

func resolveBaselineTokenDanceSource(t *testing.T) (src, head string) {
	t.Helper()
	envOverride := strings.TrimSpace(os.Getenv("AGENTHUB_TOKENDANCE_SRC"))
	var candidates []string
	if envOverride != "" {
		candidates = append(candidates, envOverride)
	} else if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "..", "..", "..", "tokendance-code"))
		for dir := wd; ; dir = filepath.Dir(dir) {
			candidates = append(candidates, filepath.Join(dir, "tokendance-code"))
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
		}
	}
	for _, candidate := range candidates {
		mod, err := os.ReadFile(filepath.Join(candidate, "go.mod"))
		if err != nil || !strings.Contains(string(mod), "module github.com/TokenDanceLab/tokendance-code") {
			continue
		}
		if abs, err := filepath.Abs(candidate); err == nil {
			src = abs
		} else {
			src = filepath.Clean(candidate)
		}
		break
	}
	if src == "" {
		if envOverride != "" {
			t.Fatalf("AGENTHUB_TOKENDANCE_SRC=%q is not a tokendance-code checkout", envOverride)
		}
		t.Skip("sibling tokendance-code repo not present; set AGENTHUB_TOKENDANCE_SRC to a clean tokendance-code worktree")
	}
	status, err := baselineGit(src, "status", "--porcelain")
	if err != nil {
		if envOverride != "" {
			t.Fatalf("AGENTHUB_TOKENDANCE_SRC=%q: cannot verify token dance worktree is clean: %v", envOverride, err)
		}
		t.Skipf("tokendance-code checkout %s is not a readable git worktree; set AGENTHUB_TOKENDANCE_SRC to a clean worktree (e.g. git worktree add --detach .worktrees/e2e-pin-<sha> <sha>): %v", src, err)
	}
	if strings.TrimSpace(status) != "" {
		t.Skipf("tokendance source %s is dirty; set AGENTHUB_TOKENDANCE_SRC to a clean worktree (git worktree add --detach .worktrees/e2e-pin-<sha> <sha>):\n%s", src, status)
	}
	head, err = baselineGit(src, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse tokendance source HEAD: %v", err)
	}
	head = strings.TrimSpace(head)
	t.Logf("tokendance-code source: %s HEAD=%s", src, head)
	return src, head
}

func baselineGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %v\n%s", args, err, out)
	}
	return string(out), nil
}

func baselineBuildAgentHub(t *testing.T) string {
	t.Helper()
	name := "agenthub"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(t.TempDir(), name)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", out, ".")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build agenthub: %v\n%s", err, output)
	}
	return out
}

func TestDualBinaryAgentHubAndTokenDanceCode(t *testing.T) {
	src, head := resolveBaselineTokenDanceSource(t)
	tdBinary := buildTokenDanceCode(t, src)
	ahBinary := baselineBuildAgentHub(t)
	t.Logf("dual-binary E2E: agenthub=%s tokendance=%s source=%s HEAD=%s", ahBinary, tdBinary, src, head)

	t.Run("StreamingMultiTurnTranscript", func(t *testing.T) {
		mock, recorder := newBaselineMock(t, func(w http.ResponseWriter, req baselineChatRequest) {
			prompt := baselineLastUserText(req)
			stream := newBaselineChatStream(w, "chat-stream", req.Model)
			switch {
			case strings.Contains(prompt, "turn one"):
				if baselineHasToolResult(req) {
					stream.send(map[string]any{"reasoning_content": "tool finished"}, "")
					stream.send(map[string]any{"content": "## Result\n"}, "")
					stream.send(map[string]any{"content": "Created `stream-note.md` ✓\n"}, "")
					stream.send(map[string]any{}, "stop")
				} else {
					stream.send(map[string]any{"reasoning_content": "planning the file", "content": "Writing the file."}, "")
					argsRaw, _ := json.Marshal(map[string]string{"path": "stream-note.md", "content": "streamed note\n"})
					stream.send(map[string]any{"tool_calls": []any{map[string]any{
						"index": 0, "id": "call_stream_1", "type": "function",
						"function": map[string]any{"name": "create", "arguments": string(argsRaw)},
					}}}, "")
					stream.send(map[string]any{}, "tool_calls")
				}
			default:
				stream.send(map[string]any{"reasoning_content": "second turn thinking"}, "")
				stream.send(map[string]any{"content": "Second turn "}, "")
				stream.send(map[string]any{"content": "**complete** ✓"}, "")
				stream.send(map[string]any{}, "stop")
			}
			stream.done()
		})
		dataDir, workspace := t.TempDir(), t.TempDir()
		harnessFile := writeBaselineHarnessFile(t, tdBinary, mock.URL, "chat")
		p := startBaselineServe(t, ahBinary, dataDir, []string{workspace}, harnessFile)
		assertBaselinePairingFlow(t, p)
		project := p.client.registerProject(t, workspace)
		thread := p.client.createThread(t, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "Streaming multi-turn", EnvMode: domain.EnvModeLocal,
			RuntimeMode: domain.RuntimeModeAutoEdit, Model: "mock-model",
		})

		sseCtx, sseCancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer sseCancel()
		resp := openBaselineSSE(t, sseCtx, p.client.base+"/api/v1/events?since=0", p.token)
		defer func() { _ = resp.Body.Close() }()
		run1 := p.client.startRun(t, thread.ThreadID, "turn one: create the note", false)
		var deltaText strings.Builder
		sawTextDelta, sawToolDelta, sawStarted, sawCompleted := false, false, false, false
		frames := scanBaselineSSE(t, resp.Body, func(frame baselineSSEFrame, ev domain.LiveEvent) bool {
			switch ev.Kind {
			case "delta":
				if ev.RunID != run1.RunID {
					return false
				}
				if ev.EventType == "run.text_delta" && ev.Delta != "" {
					sawTextDelta = true
					deltaText.WriteString(ev.Delta)
				}
				if ev.Item != nil && ev.Item.Kind == domain.RunItemKindTool {
					sawToolDelta = true
				}
			case "change":
				if ev.RunID == run1.RunID && ev.ThreadID == thread.ThreadID {
					if ev.EventType == "run.started" {
						sawStarted = true
					}
					if ev.EventType == "run.completed" {
						sawCompleted = true
						return true
					}
				}
			}
			return false
		})
		if len(frames) == 0 || !sawStarted || !sawCompleted {
			t.Fatalf("missing SSE change frames: started=%v completed=%v frames=%d", sawStarted, sawCompleted, len(frames))
		}
		if !sawTextDelta || !sawToolDelta {
			t.Fatalf("missing SSE delta frames: text=%v tool=%v", sawTextDelta, sawToolDelta)
		}
		if got := deltaText.String(); !strings.Contains(got, "## Result") || !strings.Contains(got, "Created `stream-note.md`") {
			t.Fatalf("streamed markdown missing from SSE deltas: %q", got)
		}
		done1 := p.client.waitTerminal(t, thread.ThreadID, run1.RunID)
		if done1.State != domain.RunStateCompleted || done1.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("turn 1 run = %+v", done1)
		}
		content, err := os.ReadFile(filepath.Join(workspace, "stream-note.md"))
		if err != nil || string(content) != "streamed note\n" {
			t.Fatalf("stream-note.md = %q err=%v", string(content), err)
		}

		run2 := p.client.startRun(t, thread.ThreadID, "turn two: summarize", true)
		done2 := p.client.waitTerminal(t, thread.ThreadID, run2.RunID)
		if done2.State != domain.RunStateCompleted || done2.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("turn 2 run = %+v", done2)
		}
		page := p.client.runOutput(t, run2.RunID)
		if !strings.Contains(page.Content, "Second turn") || !strings.Contains(page.Content, "**complete**") {
			t.Fatalf("turn 2 output = %q", page.Content)
		}
		var transcript domain.ThreadTranscript
		p.client.expect(t, http.MethodGet, "/api/v1/threads/"+thread.ThreadID+"/transcript", nil, http.StatusOK, &transcript)
		if transcript.TotalRuns != 2 || len(transcript.Turns) != 2 {
			t.Fatalf("transcript turns = %d total=%d", len(transcript.Turns), transcript.TotalRuns)
		}
		if transcript.Turns[0].Run.RunID != run1.RunID || transcript.Turns[1].Run.RunID != run2.RunID {
			t.Fatalf("transcript run order unexpected: %+v", transcript.Turns)
		}
		hasTool, hasResult, hasSecond := false, false, false
		for _, item := range transcript.Turns[0].Items {
			if item.Kind == domain.RunItemKindTool {
				hasTool = true
			}
			if item.Kind == domain.RunItemKindMessage && strings.Contains(item.Text, "## Result") {
				hasResult = true
			}
		}
		for _, item := range transcript.Turns[1].Items {
			if item.Kind == domain.RunItemKindMessage && strings.Contains(item.Text, "Second turn") {
				hasSecond = true
			}
		}
		if !hasTool || !hasResult || !hasSecond {
			t.Fatalf("transcript items incomplete: tool=%v result=%v second=%v", hasTool, hasResult, hasSecond)
		}
		if !recorder.hasBodyContaining("stream-note.md") {
			t.Fatal("mock never observed the tool result for stream-note.md")
		}
	})

	t.Run("PermissionDenyAndApprove", func(t *testing.T) {
		mock, _ := newBaselineMock(t, func(w http.ResponseWriter, req baselineChatRequest) {
			prompt := baselineLastUserText(req)
			stream := newBaselineChatStream(w, "chat-permission", req.Model)
			if baselineHasToolResult(req) {
				if strings.Contains(prompt, "approved") {
					stream.send(map[string]any{"content": "Created approved.txt."}, "")
				} else {
					stream.send(map[string]any{"content": "Deny handled."}, "")
				}
				stream.send(map[string]any{}, "stop")
				stream.done()
				return
			}
			target, body := "denied.txt", "should not exist\n"
			if strings.Contains(prompt, "approved") {
				target, body = "approved.txt", "approved content\n"
			}
			stream.send(map[string]any{"reasoning_content": "about to write"}, "")
			argsRaw, _ := json.Marshal(map[string]string{"path": target, "content": body})
			stream.send(map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "call_perm_1", "type": "function",
				"function": map[string]any{"name": "create", "arguments": string(argsRaw)},
			}}}, "")
			stream.send(map[string]any{}, "tool_calls")
			stream.done()
		})
		dataDir, workspace := t.TempDir(), t.TempDir()
		harnessFile := writeBaselineHarnessFile(t, tdBinary, mock.URL, "chat")
		p := startBaselineServe(t, ahBinary, dataDir, []string{workspace}, harnessFile)
		project := p.client.registerProject(t, workspace)
		thread := p.client.createThread(t, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "Supervised permissions", EnvMode: domain.EnvModeLocal,
			RuntimeMode: domain.RuntimeModeSupervised, Model: "mock-model",
		})

		denyRun := p.client.startRun(t, thread.ThreadID, "create the denied file", false)
		denyInteraction := p.client.waitPendingInteraction(t, thread.ThreadID, denyRun.RunID)
		if denyInteraction.Tier != domain.PermissionTierT1 || denyInteraction.ScopeKey != "file:write" || !strings.Contains(denyInteraction.PayloadJSON, "denied.txt") {
			t.Fatalf("unexpected deny interaction: %+v", denyInteraction)
		}
		p.client.decide(t, denyInteraction.InteractionID, denyRun.RunID, domain.InteractionStateRejected)
		deniedDone := p.client.waitTerminal(t, thread.ThreadID, denyRun.RunID)
		if deniedDone.State != domain.RunStateCompleted || deniedDone.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("deny run did not settle cleanly: %+v", deniedDone)
		}
		if _, err := os.Stat(filepath.Join(workspace, "denied.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("denied.txt must not exist after deny: %v", err)
		}

		approveRun := p.client.startRun(t, thread.ThreadID, "create the approved file", false)
		approveInteraction := p.client.waitPendingInteraction(t, thread.ThreadID, approveRun.RunID)
		if approveInteraction.Tier != domain.PermissionTierT1 || !strings.Contains(approveInteraction.PayloadJSON, "approved.txt") {
			t.Fatalf("unexpected approve interaction: %+v", approveInteraction)
		}
		p.client.decide(t, approveInteraction.InteractionID, approveRun.RunID, domain.InteractionStateApprovedOnce)
		approvedDone := p.client.waitTerminal(t, thread.ThreadID, approveRun.RunID)
		if approvedDone.State != domain.RunStateCompleted || approvedDone.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("approve run did not complete: %+v", approvedDone)
		}
		content, err := os.ReadFile(filepath.Join(workspace, "approved.txt"))
		if err != nil || string(content) != "approved content\n" {
			t.Fatalf("approved.txt = %q err=%v", string(content), err)
		}
		detail := p.client.threadDetail(t, thread.ThreadID)
		if len(detail.Interactions) != 0 {
			t.Fatalf("decided interactions still pending: %+v", detail.Interactions)
		}
	})

	t.Run("CancelRunKillsSubprocessTree", func(t *testing.T) {
		slow, started, requestCancelled := newTokenDanceCodeSlowServer(t)
		dataDir, workspace := t.TempDir(), t.TempDir()
		harnessFile := writeBaselineHarnessFile(t, tdBinary, slow.URL, "chat")
		p := startBaselineServe(t, ahBinary, dataDir, []string{workspace}, harnessFile)
		project := p.client.registerProject(t, workspace)
		thread := p.client.createThread(t, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "Cancel streaming", EnvMode: domain.EnvModeLocal,
			RuntimeMode: domain.RuntimeModeAutoEdit, Model: "mock-model",
		})
		run := p.client.startRun(t, thread.ThreadID, "stream slowly", false)
		select {
		case <-started:
		case <-time.After(30 * time.Second):
			t.Fatalf("mock model never received the streaming request; serve stderr=%s", p.stderr.String())
		}
		deadline := time.Now().Add(20 * time.Second)
		streamed := false
		for time.Now().Before(deadline) {
			page := p.client.runOutput(t, run.RunID)
			if strings.Contains(page.Content, "partial") {
				streamed = true
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !streamed {
			t.Fatal("streamed partial text never reached run output")
		}
		status, raw := p.client.do(t, http.MethodPost, "/api/v1/runs/"+run.RunID+"/cancel", map[string]any{})
		if status != http.StatusAccepted {
			t.Fatalf("cancel HTTP %d: %s", status, raw)
		}
		done := p.client.waitTerminal(t, thread.ThreadID, run.RunID)
		if done.State != domain.RunStateCancelled || done.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("cancelled run = %+v", done)
		}
		select {
		case <-requestCancelled:
		case <-time.After(15 * time.Second):
			t.Fatal("in-flight mock LLM request was not cancelled")
		}
		if done.ProcessScopeJSON == nil {
			t.Fatal("cancelled run did not persist process_scope_json")
		}
		var scope struct {
			PID int `json:"pid"`
		}
		if err := json.Unmarshal([]byte(*done.ProcessScopeJSON), &scope); err != nil || scope.PID <= 1 {
			t.Fatalf("invalid process scope %q: %v", *done.ProcessScopeJSON, err)
		}
		deadline = time.Now().Add(15 * time.Second)
		for processAlive(scope.PID) && time.Now().Before(deadline) {
			time.Sleep(25 * time.Millisecond)
		}
		if processAlive(scope.PID) {
			t.Fatalf("tokendance subprocess pid %d still alive after cancel", scope.PID)
		}
	})

	t.Run("RestartResumeAndSSECatchUp", func(t *testing.T) {
		mock, recorder := newBaselineMock(t, func(w http.ResponseWriter, req baselineChatRequest) {
			prompt := baselineLastUserText(req)
			stream := newBaselineChatStream(w, "chat-restart", req.Model)
			stream.send(map[string]any{"reasoning_content": "answering"}, "")
			if strings.Contains(prompt, "second turn") {
				stream.send(map[string]any{"content": "BETA-ACK"}, "")
			} else {
				stream.send(map[string]any{"content": "ALPHA-ACK"}, "")
			}
			stream.send(map[string]any{}, "stop")
			stream.done()
		})
		dataDir, workspace := t.TempDir(), t.TempDir()
		harnessFile := writeBaselineHarnessFile(t, tdBinary, mock.URL, "chat")
		first := startBaselineServe(t, ahBinary, dataDir, []string{workspace}, harnessFile)
		project := first.client.registerProject(t, workspace)
		thread := first.client.createThread(t, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "Restart resume", EnvMode: domain.EnvModeLocal,
			RuntimeMode: domain.RuntimeModeAutoEdit, Model: "mock-model",
		})
		run1 := first.client.startRun(t, thread.ThreadID, "remember alpha token", false)
		done1 := first.client.waitTerminal(t, thread.ThreadID, run1.RunID)
		if done1.State != domain.RunStateCompleted || done1.HarnessSessionRef == nil || strings.TrimSpace(*done1.HarnessSessionRef) == "" {
			t.Fatalf("turn 1 did not persist session ref: %+v", done1)
		}
		sessionRef := *done1.HarnessSessionRef
		if page := first.client.runOutput(t, run1.RunID); !strings.Contains(page.Content, "ALPHA-ACK") {
			t.Fatalf("turn 1 output = %q", page.Content)
		}
		journal := filepath.Join(dataDir, "harness-sessions", "tokendance-code", sessionRef+".db")
		if info, err := os.Stat(journal); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("session journal %s missing: %v", journal, err)
		}
		lastSeq := first.client.health(t).Seq
		first.stop()

		second := startBaselineServe(t, ahBinary, dataDir, []string{workspace}, harnessFile)
		run2 := second.client.startRun(t, thread.ThreadID, "second turn after restart", true)
		done2 := second.client.waitTerminal(t, thread.ThreadID, run2.RunID)
		if done2.State != domain.RunStateCompleted || done2.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("turn 2 after restart = %+v", done2)
		}
		if done2.HarnessSessionRef == nil || *done2.HarnessSessionRef != sessionRef {
			t.Fatalf("turn 2 session ref = %v, want %s", done2.HarnessSessionRef, sessionRef)
		}
		if page := second.client.runOutput(t, run2.RunID); !strings.Contains(page.Content, "BETA-ACK") {
			t.Fatalf("turn 2 output = %q", page.Content)
		}
		if !recorder.hasBodyContaining("remember alpha token") {
			t.Fatal("resumed session request did not carry turn 1 history")
		}
		finalSeq := second.client.health(t).Seq
		if finalSeq <= lastSeq {
			t.Fatalf("expected new persisted events after restart: last=%d final=%d", lastSeq, finalSeq)
		}

		catchCtx, catchCancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer catchCancel()
		resp := openBaselineSSE(t, catchCtx, second.client.base+"/api/v1/events?since="+strconv.FormatInt(lastSeq, 10), second.token)
		defer func() { _ = resp.Body.Close() }()
		frames := scanBaselineSSE(t, resp.Body, func(frame baselineSSEFrame, ev domain.LiveEvent) bool {
			return ev.Kind == "change" && ev.Seq >= finalSeq
		})
		if len(frames) == 0 {
			t.Fatal("SSE catch-up returned no frames")
		}
		prevSeq := lastSeq
		sawCreated, sawCompleted := false, false
		for _, frame := range frames {
			var ev domain.LiveEvent
			if err := json.Unmarshal([]byte(frame.Data), &ev); err != nil {
				t.Fatalf("decode catch-up frame: %v (%s)", err, frame.Data)
			}
			if ev.Kind != "change" {
				t.Fatalf("catch-up frame kind = %q, want change", ev.Kind)
			}
			if ev.Seq <= prevSeq || ev.Seq > finalSeq {
				t.Fatalf("catch-up seq out of order: prev=%d seq=%d final=%d", prevSeq, ev.Seq, finalSeq)
			}
			if frame.ID != strconv.FormatInt(ev.Seq, 10) {
				t.Fatalf("SSE id %q != event seq %d", frame.ID, ev.Seq)
			}
			prevSeq = ev.Seq
			if ev.RunID == run2.RunID && ev.EventType == "run.created" {
				sawCreated = true
			}
			if ev.RunID == run2.RunID && ev.EventType == "run.completed" {
				sawCompleted = true
			}
		}
		if !sawCreated || !sawCompleted {
			t.Fatalf("catch-up frames missing run lifecycle events: created=%v completed=%v", sawCreated, sawCompleted)
		}
		if prevSeq != finalSeq {
			t.Fatalf("catch-up replay ended at seq %d, want %d", prevSeq, finalSeq)
		}
	})

	t.Run("UnfinishedTurnRecoveryAfterEngineCrash", func(t *testing.T) {
		helperExe, err := os.Executable()
		requireOK(t, err)
		marker := filepath.Join(t.TempDir(), "helper-pids.txt")
		mock, recorder := newBaselineMock(t, func(w http.ResponseWriter, req baselineChatRequest) {
			prompt := baselineLastUserText(req)
			stream := newBaselineChatStream(w, "chat-unfinished", req.Model)
			if strings.Contains(prompt, "start the helper") {
				argsRaw, _ := json.Marshal(map[string]any{
					"command": helperExe,
					"args":    []string{"-test.run=^TestBaselineHelperProcess$", "-baseline-helper-marker=" + marker},
				})
				stream.send(map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": "call_exec_1", "type": "function",
					"function": map[string]any{"name": "exec", "arguments": string(argsRaw)},
				}}}, "")
				stream.send(map[string]any{}, "tool_calls")
				stream.done()
				return
			}
			stream.send(map[string]any{"content": "RECOVERED-ACK"}, "")
			stream.send(map[string]any{}, "stop")
			stream.done()
		})
		dataDir, workspace := t.TempDir(), t.TempDir()
		harnessFile := writeBaselineHarnessFile(t, tdBinary, mock.URL, "chat")
		first := startBaselineServe(t, ahBinary, dataDir, []string{workspace}, harnessFile)
		project := first.client.registerProject(t, workspace)
		thread := first.client.createThread(t, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "Unfinished turn", EnvMode: domain.EnvModeLocal,
			RuntimeMode: domain.RuntimeModeSupervised, Model: "mock-model",
		})

		run1 := first.client.startRun(t, thread.ThreadID, "start the helper", false)
		interaction := first.client.waitPendingInteraction(t, thread.ThreadID, run1.RunID)
		first.client.decide(t, interaction.InteractionID, run1.RunID, domain.InteractionStateApprovedOnce)
		helperPID, runnerPID := waitBaselineHelperPIDs(t, marker)
		first.crash()
		waitBaselineRunnerDead(t, runnerPID, helperPID)

		second := startBaselineServe(t, ahBinary, dataDir, []string{workspace}, harnessFile)
		run2 := second.client.startRun(t, thread.ThreadID, "continue after the crash", true)
		done2 := second.client.waitTerminal(t, thread.ThreadID, run2.RunID)
		if done2.State != domain.RunStateFailed || done2.ResourceState != domain.ResourceStateQuiescent ||
			done2.ErrorCode == nil || *done2.ErrorCode != string(domain.ErrCodeHarnessUnfinishedTurn) ||
			done2.ErrorMessage == nil || !strings.Contains(*done2.ErrorMessage, "unfinished tool calls (exec)") {
			t.Fatalf("retry without discard: state=%s code=%v message=%v", done2.State, baselineText(done2.ErrorCode), baselineText(done2.ErrorMessage))
		}
		if recorder.hasBodyContaining("continue after the crash") {
			t.Fatal("refused prompt reached the model")
		}

		run3 := second.client.startRunDiscardingUnfinishedTurn(t, thread.ThreadID, "continue after the crash")
		done3 := second.client.waitTerminal(t, thread.ThreadID, run3.RunID)
		if done3.State != domain.RunStateCompleted || done3.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("discard retry = %+v", done3)
		}
		if done2.HarnessSessionRef == nil || done3.HarnessSessionRef == nil || *done3.HarnessSessionRef != *done2.HarnessSessionRef {
			t.Fatalf("discard retry changed the session: %v -> %v", baselineText(done2.HarnessSessionRef), baselineText(done3.HarnessSessionRef))
		}
		if page := second.client.runOutput(t, run3.RunID); !strings.Contains(page.Content, "RECOVERED-ACK") {
			t.Fatalf("discard retry output = %q", page.Content)
		}
		if !recorder.hasBodyContaining("continue after the crash") {
			t.Fatal("discarded prompt never reached the model")
		}
	})

	t.Run("WorktreeLiveDiffCheckAndBranchDelivery", func(t *testing.T) {
		mock, _ := newBaselineMock(t, func(w http.ResponseWriter, req baselineChatRequest) {
			stream := newBaselineChatStream(w, "chat-worktree", req.Model)
			if baselineHasToolResult(req) {
				stream.send(map[string]any{"content": "Created added.txt."}, "")
				stream.send(map[string]any{}, "stop")
				stream.done()
				return
			}
			stream.send(map[string]any{"reasoning_content": "creating added.txt"}, "")
			argsRaw, _ := json.Marshal(map[string]string{"path": "added.txt", "content": "created by tokendance\n"})
			stream.send(map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "call_wt_1", "type": "function",
				"function": map[string]any{"name": "create", "arguments": string(argsRaw)},
			}}}, "")
			stream.send(map[string]any{}, "tool_calls")
			stream.done()
		})
		repoDir := initBaselineGitRepo(t)
		dataDir := t.TempDir()
		harnessFile := writeBaselineHarnessFile(t, tdBinary, mock.URL, "chat")
		p := startBaselineServe(t, ahBinary, dataDir, []string{repoDir}, harnessFile)
		project := p.client.registerProject(t, repoDir)
		if project.Vcs.Kind != domain.VcsKindGit {
			t.Fatalf("project vcs = %+v, want git", project.Vcs)
		}
		var approved domain.Project
		p.client.expect(t, http.MethodPost, "/api/v1/projects/"+project.ProjectID+"/approve-command", domain.ApproveCommandInput{
			CommandParts: []string{"go", "version"},
		}, http.StatusOK, &approved)
		thread := p.client.createThread(t, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "Worktree delivery", EnvMode: domain.EnvModeWorktree,
			RuntimeMode: domain.RuntimeModeSupervised, Model: "mock-model",
		})
		if thread.WorkspacePath == "" || thread.BaseCommit == "" {
			t.Fatalf("worktree thread missing workspace/base: %+v", thread)
		}
		run := p.client.startRun(t, thread.ThreadID, "create added.txt", false)
		interaction := p.client.waitPendingInteraction(t, thread.ThreadID, run.RunID)
		p.client.decide(t, interaction.InteractionID, run.RunID, domain.InteractionStateApprovedOnce)
		done := p.client.waitTerminal(t, thread.ThreadID, run.RunID)
		if done.State != domain.RunStateCompleted || done.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("worktree run = %+v", done)
		}
		created, err := os.ReadFile(filepath.Join(thread.WorkspacePath, "added.txt"))
		if err != nil || string(created) != "created by tokendance\n" {
			t.Fatalf("worktree added.txt = %q err=%v", string(created), err)
		}

		var diff domain.LiveDiffResult
		p.client.expect(t, http.MethodGet, "/api/v1/threads/"+thread.ThreadID+"/diff", nil, http.StatusOK, &diff)
		foundDiff := false
		for _, file := range diff.Files {
			if file.Path == "added.txt" {
				foundDiff = true
				if file.Change != "added" || file.Additions <= 0 {
					t.Fatalf("live diff for added.txt = %+v", file)
				}
			}
		}
		if !foundDiff {
			t.Fatalf("live diff missing added.txt: %+v", diff)
		}

		detail := p.client.threadDetail(t, thread.ThreadID)
		if len(detail.Revisions) == 0 {
			t.Fatalf("worktree run did not capture a revision: %+v", detail)
		}
		rev := detail.Revisions[len(detail.Revisions)-1]
		var check domain.Check
		p.client.expect(t, http.MethodPost, "/api/v1/checks", domain.StartCheckInput{
			ThreadID: thread.ThreadID, RevisionID: rev.RevisionID,
			ExpectedRevisionDigest: rev.ContentDigest, CheckName: "version",
		}, http.StatusAccepted, &check)
		deadline := time.Now().Add(60 * time.Second)
		verified := false
		for time.Now().Before(deadline) {
			detail = p.client.threadDetail(t, thread.ThreadID)
			for _, got := range detail.Checks {
				if got.CheckID == check.CheckID && got.Status == domain.CheckStatusPassed && !got.Stale {
					verified = true
				}
			}
			if verified {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !verified {
			t.Fatalf("check did not pass: %+v (checks=%+v)", check, detail.Checks)
		}

		var decision domain.Decision
		p.client.expect(t, http.MethodPost, "/api/v1/decisions", domain.RecordDecisionInput{
			ThreadID: thread.ThreadID, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest,
			Mode: domain.DeliveryModeBranch, Verdict: domain.DecisionVerdictAccept, Comment: "baseline e2e",
		}, http.StatusCreated, &decision)
		const deliveryBranch = "e2e/baseline-ship"
		var delivery domain.Delivery
		p.client.expect(t, http.MethodPost, "/api/v1/deliveries", domain.DeliverInput{
			Op: "deliver", Mode: domain.DeliveryModeBranch, ThreadID: thread.ThreadID,
			RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest,
			DecisionID: decision.DecisionID, DeliveryBranch: deliveryBranch, IdempotencyKey: "baseline-ship-1",
		}, http.StatusAccepted, &delivery)
		if delivery.State != domain.DeliveryStateCommitted || delivery.ReceiptJSON == nil {
			t.Fatalf("delivery = %+v", delivery)
		}
		if _, err := baselineGit(repoDir, "show-ref", "--verify", "refs/heads/"+deliveryBranch); err != nil {
			t.Fatalf("delivered branch missing: %v", err)
		}
		shipped, err := baselineGit(repoDir, "show", "refs/heads/"+deliveryBranch+":added.txt")
		if err != nil || shipped != "created by tokendance\n" {
			t.Fatalf("delivered branch file = %q err=%v", shipped, err)
		}
		if _, err := os.Stat(filepath.Join(repoDir, "added.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("main checkout unexpectedly modified by branch delivery: %v", err)
		}
	})
}

func initBaselineGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgSign=false"}, args...)
		cmd := exec.Command("git", full...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	config := `{"checks":[{"name":"version","command":["go","version"],"timeout_seconds":30}]}`
	if err := os.WriteFile(filepath.Join(dir, "agenthub.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("baseline\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "agenthub.json", "README.md")
	runGit("commit", "-m", "initial")
	return dir
}

func writeBaselineHarnessFile(t *testing.T, tokendanceBinary, mockURL, protocol string) string {
	t.Helper()
	profile := map[string]any{
		"profiles": []any{map[string]any{
			"id": "tokendance-code", "display_name": "TokenDance Code", "protocol": "acp",
			"executable":  tokendanceBinary,
			"args":        []string{"acp", "--protocol", protocol, "--base-url", mockURL + "/v1", "--model", "mock-model"},
			"prompt_mode": "acp", "output_format": "acp",
			"capabilities": map[string]any{
				"streaming": true, "session_resume": true, "interactive_permissions": true, "mcp_stdio": true,
				"discard_unfinished_turn": true,
			},
		}},
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "harnesses.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type baselineLockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *baselineLockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *baselineLockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type baselineServeProcess struct {
	t       *testing.T
	cmd     *exec.Cmd
	dataDir string
	addr    string
	token   string
	stdout  *baselineLockedBuffer
	stderr  *baselineLockedBuffer
	done    chan struct{}
	waitErr error
	stopOne sync.Once
	client  *baselineClient
}

type baselineRuntime struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

func startBaselineServe(t *testing.T, binary, dataDir string, allowRoots []string, harnessFile string) *baselineServeProcess {
	t.Helper()
	args := []string{"serve", "--data-dir", dataDir, "--addr", "127.0.0.1:0"}
	for _, root := range allowRoots {
		args = append(args, "--allow", root)
	}
	if harnessFile != "" {
		args = append(args, "--harnesses", harnessFile)
	}
	cmd := exec.Command(binary, args...)
	stdout, stderr := &baselineLockedBuffer{}, &baselineLockedBuffer{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start agenthub serve: %v", err)
	}
	p := &baselineServeProcess{t: t, cmd: cmd, dataDir: dataDir, stdout: stdout, stderr: stderr, done: make(chan struct{})}
	go func() {
		p.waitErr = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(p.stop)
	runtimeFile := filepath.Join(dataDir, "runtime.json")
	deadline := time.Now().Add(20 * time.Second)
	var rt baselineRuntime
	for {
		raw, err := os.ReadFile(runtimeFile) // #nosec G304 -- test-owned data directory.
		if err == nil && json.Unmarshal(raw, &rt) == nil && rt.Addr != "" && rt.Token != "" && rt.PID == cmd.Process.Pid {
			break
		}
		select {
		case <-p.done:
			t.Fatalf("agenthub serve exited early: %v\nstdout=%s\nstderr=%s", p.waitErr, stdout.String(), stderr.String())
		case <-time.After(25 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for runtime.json (pid %d)\nstdout=%s\nstderr=%s", cmd.Process.Pid, stdout.String(), stderr.String())
		}
	}
	p.addr, p.token = rt.Addr, rt.Token
	p.client = &baselineClient{t: t, base: "http://" + rt.Addr, token: rt.Token, hc: &http.Client{Timeout: 20 * time.Second}}
	return p
}

func (p *baselineServeProcess) stop() {
	p.stopOne.Do(func() {
		select {
		case <-p.done:
		default:
			if runtime.GOOS != "windows" {
				_ = p.cmd.Process.Signal(os.Interrupt)
			} else {
				_ = p.cmd.Process.Kill()
			}
			select {
			case <-p.done:
			case <-time.After(8 * time.Second):
				_ = p.cmd.Process.Kill()
				select {
				case <-p.done:
				case <-time.After(5 * time.Second):
				}
			}
		}
		_ = os.Remove(filepath.Join(p.dataDir, "runtime.json"))
	})
}

// crash kills the engine outright, so its runs are interrupted without the
// explicit cancel that would let the runner close them cleanly.
func (p *baselineServeProcess) crash() {
	p.stopOne.Do(func() {
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-time.After(8 * time.Second):
		}
		_ = os.Remove(filepath.Join(p.dataDir, "runtime.json"))
	})
}

type baselineClient struct {
	t     *testing.T
	base  string
	token string
	hc    *http.Client
}

func (c *baselineClient) do(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		requireOK(t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, c.base+path, reader)
	requireOK(t, err)
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	requireOK(t, err)
	return resp.StatusCode, out
}

func (c *baselineClient) expect(t *testing.T, method, path string, body any, want int, out any) []byte {
	t.Helper()
	status, raw := c.do(t, method, path, body)
	if status != want {
		t.Fatalf("%s %s: HTTP %d want %d: %s", method, path, status, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: decode %v: %s", method, path, err, raw)
		}
	}
	return raw
}

func (c *baselineClient) registerProject(t *testing.T, root string) domain.Project {
	t.Helper()
	var project domain.Project
	c.expect(t, http.MethodPost, "/api/v1/projects", domain.RegisterProjectInput{WorkspaceRoot: root}, http.StatusCreated, &project)
	return project
}

func (c *baselineClient) createThread(t *testing.T, in domain.CreateThreadInput) domain.Thread {
	t.Helper()
	raw := c.expect(t, http.MethodPost, "/api/v1/threads", in, http.StatusCreated, nil)
	var created struct {
		Thread domain.Thread `json:"thread"`
	}
	requireOK(t, json.Unmarshal(raw, &created))
	return created.Thread
}

func (c *baselineClient) startRun(t *testing.T, threadID, instruction string, resume bool) domain.Run {
	t.Helper()
	var run domain.Run
	c.expect(t, http.MethodPost, "/api/v1/threads/"+threadID+"/runs", domain.StartRunInput{
		HarnessID: "tokendance-code", Instruction: instruction, ResumeSession: resume,
	}, http.StatusAccepted, &run)
	return run
}

func (c *baselineClient) startRunDiscardingUnfinishedTurn(t *testing.T, threadID, instruction string) domain.Run {
	t.Helper()
	var run domain.Run
	c.expect(t, http.MethodPost, "/api/v1/threads/"+threadID+"/runs", domain.StartRunInput{
		HarnessID: "tokendance-code", Instruction: instruction, ResumeSession: true, DiscardUnfinishedTurn: true,
	}, http.StatusAccepted, &run)
	return run
}

func (c *baselineClient) threadDetail(t *testing.T, threadID string) domain.ThreadDetail {
	t.Helper()
	var detail domain.ThreadDetail
	c.expect(t, http.MethodGet, "/api/v1/threads/"+threadID, nil, http.StatusOK, &detail)
	return detail
}

func (c *baselineClient) waitTerminal(t *testing.T, threadID, runID string) domain.Run {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	var last domain.Run
	for time.Now().Before(deadline) {
		detail := c.threadDetail(t, threadID)
		for _, run := range detail.Runs {
			if run.RunID != runID {
				continue
			}
			last = run
			if run.State.IsTerminal() {
				return run
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for run %s to become terminal (last=%+v)", runID, last)
	return domain.Run{}
}

func (c *baselineClient) waitPendingInteraction(t *testing.T, threadID, runID string) domain.Interaction {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	var last domain.Run
	for time.Now().Before(deadline) {
		detail := c.threadDetail(t, threadID)
		for _, inter := range detail.Interactions {
			if inter.RunID == runID && inter.State == domain.InteractionStatePending {
				return inter
			}
		}
		for _, run := range detail.Runs {
			if run.RunID == runID {
				last = run
				if run.State.IsTerminal() {
					errMsg := ""
					if run.ErrorMessage != nil {
						errMsg = *run.ErrorMessage
					}
					t.Fatalf("run %s ended in %s before requesting approval: %s", runID, run.State, errMsg)
				}
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for pending interaction on run %s (last=%+v)", runID, last)
	return domain.Interaction{}
}

func (c *baselineClient) decide(t *testing.T, interactionID, runID string, decision domain.InteractionState) {
	t.Helper()
	status, raw := c.do(t, http.MethodPost, "/api/v1/interactions/"+interactionID+"/decide", map[string]any{
		"run_id": runID, "decision": string(decision),
	})
	if status != http.StatusOK {
		t.Fatalf("decide interaction HTTP %d: %s", status, raw)
	}
}

func (c *baselineClient) runOutput(t *testing.T, runID string) domain.RunOutputPage {
	t.Helper()
	var page domain.RunOutputPage
	c.expect(t, http.MethodGet, "/api/v1/runs/"+runID+"/output", nil, http.StatusOK, &page)
	return page
}

func (c *baselineClient) health(t *testing.T) domain.HealthStatus {
	t.Helper()
	var health domain.HealthStatus
	c.expect(t, http.MethodGet, "/api/v1/health", nil, http.StatusOK, &health)
	return health
}

func assertBaselinePairingFlow(t *testing.T, p *baselineServeProcess) {
	t.Helper()
	var pair struct {
		URL string `json:"url"`
	}
	p.client.expect(t, http.MethodPost, "/api/v1/pair-code", map[string]any{}, http.StatusCreated, &pair)
	if !strings.HasPrefix(pair.URL, "http://"+p.addr+"/auth/callback?code=") {
		t.Fatalf("unexpected pair URL %q", pair.URL)
	}
	noRedirect := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer noRedirect.CloseIdleConnections()
	resp, err := noRedirect.Get(pair.URL)
	if err != nil {
		t.Fatalf("open pair URL: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("pair callback status = %d, want 302", resp.StatusCode)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "ah_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("pair callback did not set ah_session cookie")
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, p.client.base+"/api/v1/health", nil)
	requireOK(t, err)
	req.AddCookie(cookie)
	healthResp, err := noRedirect.Do(req)
	requireOK(t, err)
	_, _ = io.Copy(io.Discard, healthResp.Body)
	_ = healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("cookie auth health status = %d", healthResp.StatusCode)
	}
	csrfReq, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, p.client.base+"/api/v1/environment/settings", strings.NewReader("{}"))
	requireOK(t, err)
	csrfReq.Header.Set("Content-Type", "application/json")
	csrfReq.Header.Set("Origin", "http://"+p.addr)
	csrfReq.Header.Set("X-AgentHub-CSRF", "1")
	csrfReq.AddCookie(cookie)
	csrfResp, err := noRedirect.Do(csrfReq)
	requireOK(t, err)
	csrfBody, _ := io.ReadAll(csrfResp.Body)
	_ = csrfResp.Body.Close()
	if csrfResp.StatusCode != http.StatusOK {
		t.Fatalf("cookie + CSRF mutation status = %d, want 200: %s", csrfResp.StatusCode, csrfBody)
	}
	noCSRF, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, p.client.base+"/api/v1/environment/settings", strings.NewReader("{}"))
	requireOK(t, err)
	noCSRF.Header.Set("Content-Type", "application/json")
	noCSRF.Header.Set("Origin", "http://"+p.addr)
	noCSRF.AddCookie(cookie)
	noCSRFResp, err := noRedirect.Do(noCSRF)
	requireOK(t, err)
	_, _ = io.Copy(io.Discard, noCSRFResp.Body)
	_ = noCSRFResp.Body.Close()
	if noCSRFResp.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie mutation without CSRF status = %d, want 403", noCSRFResp.StatusCode)
	}
}

type baselineSSEFrame struct {
	ID    string
	Event string
	Data  string
}

func openBaselineSSE(t *testing.T, ctx context.Context, url, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	requireOK(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("open SSE %s: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("SSE %s HTTP %d: %s", url, resp.StatusCode, raw)
	}
	return resp
}

func scanBaselineSSE(t *testing.T, body io.Reader, stop func(baselineSSEFrame, domain.LiveEvent) bool) []baselineSSEFrame {
	t.Helper()
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	var frames []baselineSSEFrame
	current := baselineSSEFrame{}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if current.Event != "" || current.Data != "" || current.ID != "" {
				var ev domain.LiveEvent
				if err := json.Unmarshal([]byte(current.Data), &ev); err != nil {
					t.Fatalf("decode SSE frame %q: %v", current.Data, err)
				}
				frames = append(frames, current)
				if stop != nil && stop(current, ev) {
					return frames
				}
			}
			current = baselineSSEFrame{}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			current.ID = value
		case "event":
			current.Event = value
		case "data":
			current.Data = value
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read SSE stream: %v", err)
	}
	return frames
}

type baselineChatMessage struct {
	Role       string            `json:"role"`
	Content    json.RawMessage   `json:"content"`
	ToolCallID string            `json:"tool_call_id"`
	ToolCalls  []json.RawMessage `json:"tool_calls"`
}

type baselineChatRequest struct {
	Model    string                `json:"model"`
	Messages []baselineChatMessage `json:"messages"`
	Tools    []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
}

func baselineMessageText(msg baselineChatMessage) string {
	if len(msg.Content) == 0 || string(msg.Content) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(msg.Content, &text) == nil {
		return text
	}
	return string(msg.Content)
}

func baselineLastUserText(req baselineChatRequest) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			return baselineMessageText(req.Messages[i])
		}
	}
	return ""
}

func baselineHasToolResult(req baselineChatRequest) bool {
	for _, msg := range req.Messages {
		if msg.Role == "tool" {
			return true
		}
	}
	return false
}

type baselineMock struct {
	mu      sync.Mutex
	bodies  []string
	auths   []string
	handler func(http.ResponseWriter, baselineChatRequest)
}

func newBaselineMock(t *testing.T, handler func(http.ResponseWriter, baselineChatRequest)) (*httptest.Server, *baselineMock) {
	t.Helper()
	m := &baselineMock{handler: handler}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			http.Error(w, "read failed", http.StatusBadRequest)
			return
		}
		var req baselineChatRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.bodies = append(m.bodies, string(raw))
		m.auths = append(m.auths, r.Header.Get("Authorization"))
		m.mu.Unlock()
		m.handler(w, req)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server, m
}

func (m *baselineMock) lastAuth() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.auths) == 0 {
		return ""
	}
	return m.auths[len(m.auths)-1]
}

func (m *baselineMock) bodyCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.bodies)
}

func (m *baselineMock) hasBodyContaining(substr string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, body := range m.bodies {
		if strings.Contains(body, substr) {
			return true
		}
	}
	return false
}

type baselineChatStream struct {
	w       http.ResponseWriter
	flusher http.Flusher
	id      string
	model   string
	created int64
	started bool
}

func newBaselineChatStream(w http.ResponseWriter, id, model string) *baselineChatStream {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if model == "" {
		model = "mock-model"
	}
	return &baselineChatStream{w: w, flusher: flusher, id: id, model: model, created: time.Now().Unix()}
}

func (s *baselineChatStream) send(delta map[string]any, finish string) {
	if !s.started {
		if _, ok := delta["role"]; !ok {
			delta["role"] = "assistant"
		}
		s.started = true
	}
	choice := map[string]any{"index": 0, "delta": delta}
	if finish != "" {
		choice["finish_reason"] = finish
	}
	frame := map[string]any{
		"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.model,
		"choices": []any{choice},
	}
	raw, err := json.Marshal(frame)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(s.w, "data: %s\n\n", raw)
	if s.flusher != nil {
		s.flusher.Flush()
	}
}

func (s *baselineChatStream) done() {
	_, _ = io.WriteString(s.w, "data: [DONE]\n\n")
	if s.flusher != nil {
		s.flusher.Flush()
	}
}
