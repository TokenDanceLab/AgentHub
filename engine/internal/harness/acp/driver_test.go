package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	sdk "github.com/coder/acp-go-sdk"
)

// The test supervisor launches only this test binary. Tests check the stdio
// contract, not platform process-tree containment.
type testSupervisor struct {
	cmd       *exec.Cmd
	requests  []string
	cancelled atomic.Bool
	notified  atomic.Bool
}

func (s *testSupervisor) Start(_ context.Context, p domain.ProcSpec) (domain.ProcStreams, error) {
	var streams domain.ProcStreams
	self, err := os.Executable()
	if err != nil || !strings.EqualFold(p.Executable, self) {
		return streams, errors.New("expected test executable")
	}
	cmd := exec.Command(p.Executable, p.Args...) // #nosec G204 -- restricted to this test executable.
	cmd.Dir, cmd.Env = p.Dir, p.Env
	s.cmd = cmd
	if streams.Stdin, err = cmd.StdinPipe(); err != nil {
		return streams, err
	}
	if streams.Stdout, err = cmd.StdoutPipe(); err != nil {
		_ = streams.Stdin.Close()
		return streams, err
	}
	if err = cmd.Start(); err != nil {
		_ = streams.Stdin.Close()
		_ = streams.Stdout.Close()
	}
	if err == nil {
		streams.Stdin = &watchRequests{streams.Stdin, s}
	}
	return streams, err
}
func (s *testSupervisor) Cancel(context.Context) error { s.cancelled.Store(true); return s.ForceKill() }
func (s *testSupervisor) ForceKill() error             { return s.cmd.Process.Kill() }
func (s *testSupervisor) WaitQuiescent(ctx context.Context) (domain.ProcExit, error) {
	stop := context.AfterFunc(ctx, func() { _ = s.ForceKill() })
	defer stop()
	err := s.cmd.Wait()
	if s.cmd.ProcessState == nil {
		return domain.ProcExit{}, err
	}
	return domain.ProcExit{Code: s.cmd.ProcessState.ExitCode()}, ctx.Err()
}
func (*testSupervisor) Close() error { return nil }

type watchRequests struct {
	io.WriteCloser
	supervisor *testSupervisor
}

func (w *watchRequests) Write(b []byte) (int, error) {
	var msg struct {
		ID     json.RawMessage
		Method string
		Params struct{ SessionID string }
	}
	if json.Unmarshal(b, &msg) == nil {
		if msg.ID != nil && msg.Method != "" {
			w.supervisor.requests = append(w.supervisor.requests, msg.Method)
		}
		if msg.Method == "session/cancel" && msg.Params.SessionID == "session" {
			w.supervisor.notified.Store(true)
		}
	}
	return w.WriteCloser.Write(b)
}

// TestMain runs the other side of the real SDK connection in a subprocess.
func TestMain(m *testing.M) {
	if os.Getenv("TEST_ACP_CHILD") == "" {
		os.Exit(m.Run())
	}
	if os.Getenv("TEST_ACP_CHILD") == "stall" {
		<-time.After(time.Minute)
		os.Exit(12)
	}
	peer := &agent{ready: make(chan struct{}), cancelled: make(chan struct{}, 1)}
	if len(os.Args) > 1 {
		peer.mode = os.Args[1]
	}
	peer.conn = sdk.NewAgentSideConnection(peer, os.Stdout, os.Stdin)
	close(peer.ready)
	<-peer.conn.Done()
	if peer.mode == "exit-error" {
		os.Exit(13)
	}
	os.Exit(0)
}

type agent struct {
	sdk.Agent
	mode      string
	ready     chan struct{}
	cancelled chan struct{}
	conn      *sdk.AgentSideConnection
}

func (a *agent) Initialize(_ context.Context, p sdk.InitializeRequest) (sdk.InitializeResponse, error) {
	<-a.ready
	if p.ProtocolVersion != sdk.ProtocolVersionNumber {
		return sdk.InitializeResponse{}, errors.New("wrong version")
	}
	caps := sdk.AgentCapabilities{LoadSession: a.mode != "acp" && a.mode != "resume-only"}
	if a.mode == "resume-only" || a.mode == "both" {
		caps.SessionCapabilities.Resume = &sdk.SessionResumeCapabilities{}
	}
	resp := sdk.InitializeResponse{ProtocolVersion: sdk.ProtocolVersionNumber, AgentCapabilities: caps}
	if a.mode != "no-info" {
		resp.AgentInfo = &sdk.Implementation{Name: "fixture", Version: "1.2"}
	}
	return resp, nil
}

func checkSession(cwd string, servers []sdk.McpServer, requireList bool) {
	dir, err := os.Getwd()
	if err != nil || os.Getenv("TEST_ACP_CHILD") != "run" || !filepath.IsAbs(cwd) || !strings.EqualFold(dir, cwd) || (requireList && servers == nil) || len(servers) > 0 {
		os.Exit(6)
	}
}

func (a *agent) NewSession(_ context.Context, p sdk.NewSessionRequest) (sdk.NewSessionResponse, error) {
	checkSession(p.Cwd, p.McpServers, true)
	return sdk.NewSessionResponse{SessionId: "session"}, nil
}
func (a *agent) ResumeSession(_ context.Context, p sdk.ResumeSessionRequest) (sdk.ResumeSessionResponse, error) {
	checkSession(p.Cwd, p.McpServers, false) // mcpServers is optional for session/resume.
	switch p.SessionId {
	case "session":
		return sdk.ResumeSessionResponse{}, nil
	case "auth":
		return sdk.ResumeSessionResponse{}, sdk.NewAuthRequired("private session details")
	default:
		return sdk.ResumeSessionResponse{}, &sdk.RequestError{Code: -32601, Message: "private session details", Data: "fixture-secret"}
	}
}
func (a *agent) LoadSession(ctx context.Context, p sdk.LoadSessionRequest) (sdk.LoadSessionResponse, error) {
	checkSession(p.Cwd, p.McpServers, true)
	if p.SessionId != "session" {
		return sdk.LoadSessionResponse{}, errors.New("private session details")
	}
	for _, u := range []sdk.SessionUpdate{sdk.UpdateAgentMessageText("earlier answer"), sdk.StartToolCall("old", "earlier tool")} {
		if err := a.conn.SessionUpdate(ctx, sdk.SessionNotification{SessionId: p.SessionId, Update: u}); err != nil {
			return sdk.LoadSessionResponse{}, err
		}
	}
	return sdk.LoadSessionResponse{}, nil
}
func (a *agent) Cancel(_ context.Context, req sdk.CancelNotification) error {
	if req.SessionId == "session" {
		a.cancelled <- struct{}{}
	}
	return nil
}
func (a *agent) Prompt(ctx context.Context, p sdk.PromptRequest) (sdk.PromptResponse, error) {
	if p.SessionId != "session" || len(p.Prompt) != 1 || p.Prompt[0].Text == nil {
		os.Exit(7)
	}
	mode := p.Prompt[0].Text.Text
	if mode == "prompt-failed" {
		return sdk.PromptResponse{}, sdk.NewInternalError("private prompt details")
	}
	if mode == "peer-cancel" {
		return sdk.PromptResponse{StopReason: sdk.StopReasonCancelled}, nil
	}
	if a.mode == "resume-only" {
		if err := a.conn.SessionUpdate(ctx, sdk.SessionNotification{SessionId: "other", Update: sdk.UpdateAgentMessageText("unrelated output")}); err != nil {
			return sdk.PromptResponse{}, err
		}
	}
	send := func(update sdk.SessionUpdate) {
		if err := a.conn.SessionUpdate(ctx, sdk.SessionNotification{SessionId: p.SessionId, Update: update}); err != nil {
			os.Exit(8)
		}
	}
	send(sdk.UpdateAgentMessageText(mode))
	if mode == "cooperative" || mode == "ignore-cancel" {
		if mode == "cooperative" {
			<-a.cancelled
		} else {
			select {} // Only the supervisor can end this subprocess.
		}
		return sdk.PromptResponse{StopReason: sdk.StopReasonCancelled}, nil
	}
	if a.mode == "acp" {
		return sdk.PromptResponse{StopReason: sdk.StopReasonEndTurn}, nil
	}
	send(sdk.StartToolCall("call", "edit", sdk.WithStartKind(sdk.ToolKindEdit)))
	permission := sdk.RequestPermissionRequest{SessionId: p.SessionId, ToolCall: sdk.ToolCallUpdate{
		ToolCallId: "call", Kind: sdk.Ptr(sdk.ToolKindEdit), Title: sdk.Ptr("edit"), RawInput: map[string]any{"file_path": "src/new.txt"}},
		Options: []sdk.PermissionOption{{Kind: sdk.PermissionOptionKindAllowAlways, Name: "Always", OptionId: "always"}, {Kind: sdk.PermissionOptionKindAllowOnce, Name: "Once", OptionId: "once"}}}
	switch mode {
	case "metadata":
		permission.ToolCall.ToolCallId = "call-fixture-secret"
		permission.ToolCall.Title = sdk.Ptr("show fixture-secret")
		permission.ToolCall.Kind = sdk.Ptr(sdk.ToolKindExecute)
		permission.ToolCall.RawInput = map[string]any{"file_path": "src/fixture-secret.go", "command": "echo fixture-secret"}
	case "escape":
		permission.ToolCall.RawInput = map[string]any{"path": "../escape"}
	case "second-path":
		permission.ToolCall.Locations = []sdk.ToolCallLocation{{Path: "../escape"}}
	case "no-once":
		permission.Options = permission.Options[:1]
	case "mismatch":
		permission.SessionId = "other"
	case "unlink":
		permission.ToolCall.Kind = sdk.Ptr(sdk.ToolKindDelete)
	}
	reply, err := a.conn.RequestPermission(ctx, permission)
	if err != nil {
		return sdk.PromptResponse{}, err
	}
	switch {
	case reply.Outcome.Selected != nil:
		send(sdk.UpdateAgentMessageText(string(reply.Outcome.Selected.OptionId)))
	case reply.Outcome.Cancelled != nil:
		send(sdk.UpdateAgentMessageText("cancelled"))
	}
	if mode == "allow" {
		target, err := filepath.Abs("must-not-exist")
		if err != nil {
			os.Exit(10)
		}
		_, fsErr := a.conn.WriteTextFile(ctx, sdk.WriteTextFileRequest{SessionId: p.SessionId, Path: target, Content: "bad"})
		_, termErr := a.conn.CreateTerminal(ctx, sdk.CreateTerminalRequest{SessionId: p.SessionId, Command: "disabled"})
		for _, err := range []error{fsErr, termErr} {
			var rpc *sdk.RequestError
			if !errors.As(err, &rpc) || rpc.Code != -32601 {
				os.Exit(11)
			}
		}
	}
	send(sdk.UpdateToolCall("call", sdk.WithUpdateStatus(sdk.ToolCallStatusCompleted)))
	return sdk.PromptResponse{StopReason: sdk.StopReasonEndTurn}, nil
}

type sink struct {
	events   []domain.TurnEvent
	onBound  func() error
	started  chan struct{}
	requests chan domain.PermissionRequest
	mode     string
}

func (*sink) Redact(text string) string {
	return strings.ReplaceAll(text, "fixture-secret", "[REDACTED]")
}

func (s *sink) Emit(_ context.Context, e domain.TurnEvent) error {
	s.events = append(s.events, e)
	if s.started != nil && e.Kind == "text_delta" {
		close(s.started)
	}
	if e.Kind == "session_bound" && s.onBound != nil {
		return s.onBound()
	}
	return nil
}
func (s *sink) RequestPermission(ctx context.Context, r domain.PermissionRequest) (domain.InteractionOutcome, error) {
	s.requests <- r
	switch s.mode {
	case "reject":
		return domain.InteractionOutcome{}, nil
	case "error":
		return domain.InteractionOutcome{Allow: true}, errors.New("decision failed")
	case "cancel":
		<-ctx.Done()
		return domain.InteractionOutcome{}, ctx.Err()
	}
	return domain.InteractionOutcome{Allow: true}, nil
}

func fixture(t *testing.T, profile, mode string) (*Driver, domain.HarnessProfile, domain.TurnRequest, *sink, *testSupervisor) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	supervisor := &testSupervisor{}
	d := NewDriver(func() domain.ProcessSupervisor { return supervisor }, func(keys []string) ([]string, error) {
		if len(keys) == 0 {
			return []string{"TEST_ACP_CHILD=probe"}, nil
		}
		return []string{"TEST_ACP_CHILD=run"}, nil
	})
	p, ok := harness.NewRegistry(harness.BuiltInProfiles()).Get(profile)
	if !ok {
		t.Fatalf("missing profile %s", profile)
	}
	p.Executable = exe // Use the offline stdio peer with the built-in argv.
	req := domain.TurnRequest{Owner: domain.RunIdentity{RunID: "run"}, Instruction: mode, WorktreeRoot: t.TempDir()}
	return d, p, req, &sink{requests: make(chan domain.PermissionRequest, 2), mode: mode}, supervisor
}

func TestProbeAndMissingExecutable(t *testing.T) {
	d, p, req, s, supervisor := fixture(t, "codex-acp", "allow")
	probe, err := d.Probe(t.Context(), p)
	if err != nil || !probe.Available || probe.Version != "1.2" || !probe.SessionResume {
		t.Fatal(probe, err)
	}
	if !slices.Equal(supervisor.requests, []string{"initialize"}) || !slices.Equal(supervisor.cmd.Env, []string{"TEST_ACP_CHILD=probe"}) || supervisor.cmd.Dir != os.TempDir() {
		t.Fatalf("probe must only initialize without profile credentials: %v %v %s", supervisor.requests, supervisor.cmd.Env, supervisor.cmd.Dir)
	}
	p.Executable = filepath.Join(req.WorktreeRoot, "missing")
	if probe, err := d.Probe(t.Context(), p); probe.Available || probe.SessionResume || !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
		t.Fatal(probe, err)
	}
	if _, err := d.RunTurn(t.Context(), p, req, s); !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
		t.Fatal(err)
	}
}

func TestProbeDeadline(t *testing.T) {
	d, p, _, _, s := fixture(t, "codex-acp", "stall")
	d.runtime.EnvBuilder = func([]string) ([]string, error) { return []string{"TEST_ACP_CHILD=stall"}, nil }
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	probe, err := d.Probe(ctx, p)
	if probe.Available || !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) || !errors.Is(err, context.DeadlineExceeded) || !s.cancelled.Load() {
		t.Fatal(probe, err, s.cancelled.Load())
	}
}

func TestSessionResumeNegotiation(t *testing.T) {
	for _, tc := range []struct {
		name, profile, peer, method string
		disabled                    bool
	}{
		{"load only without agent info", "codex-acp", "no-info", "load", false},
		{"resume only", "claude-acp", "resume-only", "resume", false},
		{"both", "codex-acp", "both", "resume", false},
		{"profile disabled", "codex-acp", "both", "", true},
		{"read-only peer", "tdagent-acp", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, p, req, s, supervisor := fixture(t, tc.profile, "hello")
			if tc.peer != "" {
				p.Args = []string{tc.peer}
			}
			if tc.disabled {
				p.Capabilities.SessionResume = false
			}
			want := tc.method != ""
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			probe, err := d.Probe(ctx, p)
			if err != nil || !probe.Available || probe.SessionResume != want {
				t.Fatal(probe, err)
			}
			raw, err := json.Marshal(probe)
			var fields map[string]any
			if err != nil || json.Unmarshal(raw, &fields) != nil {
				t.Fatal(string(raw), err)
			}
			if value, present := fields["session_resume"]; present != want || (present && value != true) {
				t.Fatalf("unexpected probe JSON: %s", raw)
			}
			if method, present := fields["session_resume_method"]; present != want || (present && method != tc.method) {
				t.Fatalf("unexpected probe JSON: %s", raw)
			}
			res, err := d.RunTurn(ctx, p, req, s)
			if err != nil || !res.Quiescent || res.SessionID != "session" || res.SessionResume != want {
				t.Fatal(res, err)
			}
			bound := domain.TurnEvent{Kind: "session_bound", SessionID: res.SessionID, SessionResume: want}
			if len(s.events) == 0 || s.events[0] != bound {
				t.Fatalf("unexpected binding: %+v", s.events)
			}
			if !slices.Equal(supervisor.requests, []string{"initialize", "initialize", "session/new", "session/prompt"}) {
				t.Fatal(supervisor.requests)
			}
			if tc.profile == "tdagent-acp" && (len(s.requests) != 0 || len(s.events) != 2 || s.events[1].Delta != req.Instruction) {
				t.Fatalf("unexpected read-only turn: %+v", s.events)
			}
		})
	}
}

func TestResumeNeverFallsBackToNew(t *testing.T) {
	for _, tc := range []struct {
		name, peer, id, bind string
		code                 domain.ErrorCode
	}{
		{"profile-disabled", "both", "session", "", domain.ErrCodeHarnessUnavailable},
		{"capability-lost", "acp", "session", "", domain.ErrCodeHarnessUnavailable},
		{"load-failed", "load-only", "missing", "session/load", domain.ErrCodeHarnessUnavailable},
		{"resume-rejected", "both", "missing", "session/resume", domain.ErrCodeHarnessUnavailable},
		{"resume-auth", "resume-only", "auth", "session/resume", domain.ErrCodeHarnessAuthUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, p, req, s, supervisor := fixture(t, "codex-acp", "resume")
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if probe, err := d.Probe(ctx, p); err != nil || !probe.SessionResume {
				t.Fatal(probe, err)
			}
			// The new process can advertise different capabilities than the probe.
			p.Args = []string{tc.peer}
			p.Capabilities.SessionResume = tc.name != "profile-disabled"
			req.ResumeSessionID = tc.id
			want := []string{"initialize", "initialize"}
			if tc.bind != "" {
				want = append(want, tc.bind)
			}
			res, err := d.RunTurn(ctx, p, req, s)
			if !domain.HasCode(err, tc.code) || strings.Contains(err.Error(), "private session details") || strings.Contains(err.Error(), "fixture-secret") ||
				!res.Quiescent || res.SessionID != "" || res.SessionResume || len(s.events) != 0 || len(s.requests) != 0 || !slices.Equal(supervisor.requests, want) {
				t.Fatalf("result=%+v err=%v events=%+v requests=%v", res, err, s.events, supervisor.requests)
			}
		})
	}
}

func TestSessionBindingMustBeRecordedBeforePrompt(t *testing.T) {
	writeErr := errors.New("could not record binding")
	for _, tc := range []struct {
		name, id, bind string
		wantErr        error
	}{
		{"new", "", "session/new", writeErr},
		{"resume", "session", "session/resume", writeErr},
		{"cancelled while recording", "session", "session/resume", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, p, req, s, supervisor := fixture(t, "codex-acp", "hello")
			p.Args = []string{"resume-only"}
			req.ResumeSessionID = tc.id
			s.onBound = func() error {
				if tc.wantErr == context.Canceled {
					return d.Cancel(t.Context(), req.Owner)
				}
				return writeErr
			}
			res, err := d.RunTurn(t.Context(), p, req, s)
			want := []domain.TurnEvent{{Kind: "session_bound", SessionID: "session", SessionResume: true}}
			if !errors.Is(err, tc.wantErr) || !res.Quiescent || !slices.Equal(s.events, want) ||
				!slices.Equal(supervisor.requests, []string{"initialize", tc.bind}) {
				t.Fatalf("result=%+v err=%v events=%+v requests=%v", res, err, s.events, supervisor.requests)
			}
		})
	}
}

func TestPromptFailureAfterResumeIsNotRetried(t *testing.T) {
	d, p, req, s, supervisor := fixture(t, "codex-acp", "prompt-failed")
	p.Args = []string{"both"}
	req.ResumeSessionID = "session"
	res, err := d.RunTurn(t.Context(), p, req, s)
	if !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) || strings.Contains(err.Error(), "private prompt details") ||
		!res.Quiescent || res.SessionID != req.ResumeSessionID || !res.SessionResume ||
		!slices.Equal(supervisor.requests, []string{"initialize", "session/resume", "session/prompt"}) {
		t.Fatalf("result=%+v err=%v requests=%v", res, err, supervisor.requests)
	}
}

func TestAbnormalExitAfterReply(t *testing.T) {
	d, p, req, s, _ := fixture(t, "codex-acp", "hello")
	p.Args = []string{"exit-error"}
	if probe, err := d.Probe(t.Context(), p); !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) || probe.Available || probe.SessionResume || probe.SessionResumeMethod != "" {
		t.Fatal(probe, err)
	}
	res, err := d.RunTurn(t.Context(), p, req, s)
	if err == nil || !res.Quiescent || res.ExitCode != 13 || res.StopReason != "end_turn" {
		t.Fatal(res, err)
	}
}

func TestRejectRelativeCwd(t *testing.T) {
	d, p, req, s, supervisor := fixture(t, "codex-acp", "hello")
	req.WorktreeRoot = "."
	if res, err := d.RunTurn(t.Context(), p, req, s); !domain.HasCode(err, domain.ErrCodeInvalidRequest) || !res.Quiescent || supervisor.cmd != nil {
		t.Fatal(res, err)
	}
}

func TestPeerCancelledTurn(t *testing.T) {
	d, p, req, s, supervisor := fixture(t, "codex-acp", "peer-cancel")
	req.ResumeSessionID = "session"
	res, err := d.RunTurn(t.Context(), p, req, s)
	if !errors.Is(err, context.Canceled) || !res.Quiescent || res.ExitCode != 0 || res.StopReason != "cancelled" || !res.SessionResume || res.SessionID != req.ResumeSessionID {
		t.Fatal(res, err)
	}
	p.Args = []string{"resume-only"}
	req.Owner.RunID = "next"
	req.ResumeSessionID, req.Instruction = res.SessionID, "next"
	res, err = d.RunTurn(t.Context(), p, req, s)
	want := []string{"initialize", "session/load", "session/prompt", "initialize", "session/resume", "session/prompt"}
	if err != nil || !res.Quiescent || res.StopReason != "end_turn" || res.SessionID != req.ResumeSessionID || !slices.Equal(supervisor.requests, want) {
		t.Fatal(res, err, supervisor.requests)
	}
}

func TestACPTurn(t *testing.T) {
	for _, tc := range []struct {
		mode, reply string
		tier        domain.PermissionTier
	}{
		{"allow", "once", domain.PermissionTierT1}, {"reject", "cancelled", domain.PermissionTierT1},
		{"error", "cancelled", domain.PermissionTierT1}, {"unlink", "once", domain.PermissionTierT2},
		{"escape", "cancelled", ""}, {"second-path", "cancelled", ""}, {"no-once", "cancelled", ""}, {"mismatch", "cancelled", ""},
		{"load-only", "once", domain.PermissionTierT1}, {"resume-only", "once", domain.PermissionTierT1}, {"both", "once", domain.PermissionTierT1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			d, p, req, s, supervisor := fixture(t, "codex-acp", tc.mode)
			bind := "session/new"
			switch tc.mode {
			case "load-only":
				bind = "session/load"
				req.ResumeSessionID = "session"
			case "resume-only", "both":
				p.Args = []string{tc.mode}
				bind = "session/resume"
				req.ResumeSessionID = "session"
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			result, err := d.RunTurn(ctx, p, req, s)
			if err != nil || !result.Quiescent || result.StopReason != "end_turn" || result.SessionID != "session" || !result.SessionResume {
				t.Fatal(result, err)
			}
			if !slices.Equal(supervisor.requests, []string{"initialize", bind, "session/prompt"}) {
				t.Fatal(supervisor.requests)
			}
			want := []domain.TurnEvent{
				{Kind: "session_bound", SessionID: "session", SessionResume: true},
				{Kind: "text_delta", SessionID: "session", Delta: tc.mode},
				{Kind: "tool_call", SessionID: "session", CallID: "call", Summary: "edit"},
				{Kind: "text_delta", SessionID: "session", Delta: tc.reply},
				{Kind: "tool_result", SessionID: "session", CallID: "call", Summary: "completed"},
			}
			if !slices.Equal(s.events, want) {
				t.Fatalf("unexpected events: %+v", s.events)
			}
			if tc.tier == "" {
				if len(s.requests) != 0 {
					t.Fatal("unsafe request reached sink")
				}
			} else {
				if len(s.requests) != 1 {
					t.Fatal("missing permission request")
				}
				r := <-s.requests
				if r.Owner != req.Owner || r.Tier != tc.tier || !filepath.IsAbs(r.TargetPath) || r.RequestID == "" {
					t.Fatalf("bad permission: %+v", r)
				}
			}
			if _, err := os.Stat(filepath.Join(req.WorktreeRoot, "must-not-exist")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("fs callback: %v", err)
			}
		})
	}
}

func TestPermissionMasksDisplayFieldsAfterClassification(t *testing.T) {
	d, p, req, s, _ := fixture(t, "codex-acp", "metadata")
	if _, err := d.RunTurn(t.Context(), p, req, s); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-s.requests:
		if r.Tier != domain.PermissionTierT2 || filepath.Base(r.TargetPath) != "fixture-secret.go" {
			t.Fatalf("classification or target was altered: %+v", r)
		}
		var payload struct {
			Command string
			Paths   []string
		}
		if json.Unmarshal([]byte(r.PayloadJSON), &payload) != nil || payload.Command != "echo [REDACTED]" ||
			!slices.Equal(payload.Paths, []string{"src/[REDACTED].go"}) || strings.Contains(r.ActionSummary+r.PayloadJSON, "fixture-secret") {
			t.Fatalf("unmasked permission: %s / %s", r.ActionSummary, r.PayloadJSON)
		}
	default:
		t.Fatal("missing permission request")
	}
}

func TestCancelAllowsPeerToFinishPrompt(t *testing.T) {
	for _, mode := range []string{"cooperative", "ignore-cancel"} {
		t.Run(mode, func(t *testing.T) {
			d, p, req, s, supervisor := fixture(t, "codex-acp", mode)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			s.started = make(chan struct{})
			var res domain.TurnResult
			var err error
			done := make(chan struct{})
			go func() {
				res, err = d.RunTurn(ctx, p, req, s)
				close(done)
			}()
			select {
			case <-s.started:
			case <-done:
				t.Fatalf("early exit: %+v %v", res, err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if err := d.Cancel(ctx, req.Owner); err != nil {
				t.Fatal(err)
			}
			<-done
			if !errors.Is(err, context.Canceled) || !res.Quiescent || !supervisor.notified.Load() || ctx.Err() != nil {
				t.Fatalf("cancel: %+v, err=%v, notified=%v", res, err, supervisor.notified.Load())
			}
			if mode == "cooperative" && res.StopReason != "cancelled" {
				t.Fatalf("lost peer response: %+v", res)
			}
			if mode == "ignore-cancel" && !supervisor.cancelled.Load() {
				t.Fatal("unresponsive peer was not stopped")
			}
		})
	}
}

func TestCancelPendingPermission(t *testing.T) {
	d, p, req, s, supervisor := fixture(t, "codex-acp", "cancel")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := d.RunTurn(ctx, p, req, s); done <- err }()
	select {
	case <-s.requests:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := d.Cancel(ctx, req.Owner); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) || !supervisor.notified.Load() || !supervisor.cancelled.Load() {
		t.Fatalf("cancel: %v, notified %v, stopped %v", err, supervisor.notified.Load(), supervisor.cancelled.Load())
	}
}

func TestSanitizeCommandForApproval(t *testing.T) {
	got := sanitizeCommandForApproval("curl -H 'Authorization: Bearer supersecret' API_KEY=topsecret --token mytok https://example.com")
	if strings.Contains(got, "supersecret") || strings.Contains(got, "topsecret") || strings.Contains(got, "mytok") {
		t.Fatalf("secret leaked in command display: %q", got)
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("expected redaction marker: %q", got)
	}
}

func TestPreStartFailureReturnsQuiescent(t *testing.T) {
	d, p, req, s, _ := fixture(t, "codex-acp", "allow")
	p.Executable = filepath.Join(req.WorktreeRoot, "missing-bin")
	res, err := d.RunTurn(t.Context(), p, req, s)
	if !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) || !res.Quiescent {
		t.Fatalf("expected quiescent=true on missing executable, got res=%+v err=%v", res, err)
	}
}

func TestPendingEditContextNeverExpandsPermission(t *testing.T) {
	const initial = `{"sessionUpdate":"tool_call","toolCallId":"edit","kind":"edit","content":[{"type":"diff","path":"fixture-secret.go","newText":"private body"}]}`
	const change = `{"sessionUpdate":"tool_call_update","toolCallId":"edit","content":[{"type":"diff","path":"new.go","newText":"private body"}]}`
	const outside = `{"sessionUpdate":"tool_call_update","toolCallId":"edit","content":[{"type":"diff","path":"one.go"},{"type":"diff","path":"../outside"}]}`
	const request = `{"id":1,"method":"session/request_permission","params":{"sessionId":"session","toolCall":{"toolCallId":"edit","kind":"edit"}}}` + "\n"
	for _, tc := range []struct {
		name, update, expected string
		clear                  bool
	}{
		{"announced", "", "[REDACTED].go", false},
		{"new diff", change, "new.go", false},
		{"content cleared", `{"sessionUpdate":"tool_call_update","toolCallId":"edit","content":[]}`, "", false},
		{"request cleared", "", "", true},
		{"status only", `{"sessionUpdate":"tool_call_update","toolCallId":"edit","status":"in_progress"}`, "[REDACTED].go", false},
		{"kind changed", `{"sessionUpdate":"tool_call_update","toolCallId":"edit","kind":"read"}`, "", false},
		{"outside", outside, "", false},
		{"completed", `{"sessionUpdate":"tool_call_update","toolCallId":"edit","status":"completed"}`, "", false},
		{"wrong session", "", "", false},
		{"wrong call", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, req, s, _ := fixture(t, "codex-acp", "allow")
			c := &client{req: req, sink: s, ctx: t.Context()}
			c.session.Store(new(sdk.SessionId("session")))
			update := func(body string) string {
				return `{"method":"session/update","params":{"sessionId":"session","update":` + body + "}}\n"
			}
			lines := update(initial)
			if tc.name == "wrong session" {
				lines = strings.Replace(lines, `"session"`, `"other"`, 1)
			}
			if tc.name == "wrong call" {
				lines = strings.Replace(lines, `"edit"`, `"other"`, 1)
			}
			if tc.update != "" {
				lines += update(tc.update)
			}
			// Even a newer notification already in the same read cannot change the
			// approval that came before it. Leave SDK callbacks queued until later.
			lines += request + update(outside)
			observer := &editObserver{client: c}
			for _, chunk := range []string{lines[:6], lines[6:17], lines[17:]} {
				if _, err := io.WriteString(observer, chunk); err != nil {
					t.Fatal(err)
				}
			}
			p := sdk.RequestPermissionRequest{SessionId: "session", ToolCall: sdk.ToolCallUpdate{ToolCallId: "edit", Kind: sdk.Ptr(sdk.ToolKindEdit)},
				Options: []sdk.PermissionOption{{Kind: sdk.PermissionOptionKindAllowOnce, Name: "Once", OptionId: "once"}}}
			if tc.clear {
				p.ToolCall.Content = []sdk.ToolCallContent{}
			}
			got, err := c.RequestPermission(t.Context(), p)
			if err != nil {
				t.Fatal(err)
			}
			if tc.update == outside {
				if got.Outcome.Cancelled == nil || len(s.requests) != 0 {
					t.Fatal("untrusted paths reached approval")
				}
				return
			}
			if len(s.requests) != 1 {
				t.Fatal("missing permission")
			}
			r := <-s.requests
			var meta struct{ Paths []string }
			if err := json.Unmarshal([]byte(r.PayloadJSON), &meta); err != nil {
				t.Fatal(err)
			}
			var want []string
			if tc.expected != "" {
				want = []string{tc.expected}
			}
			if r.Tier != domain.PermissionTierT2 || r.ScopeKey != "" || !slices.Equal(meta.Paths, want) || strings.Contains(r.PayloadJSON, "private body") || strings.Contains(r.PayloadJSON, "fixture-secret") {
				t.Fatalf("unexpected permission context: %+v", r)
			}
		})
	}
}

func TestOverlappingEditApprovalsOmitAmbiguousPaths(t *testing.T) {
	ctx := t.Context()
	_, _, req, s, _ := fixture(t, "codex-acp", "allow")
	c := &client{req: req, sink: s, ctx: ctx}
	c.session.Store(new(sdk.SessionId("session")))
	observer := &editObserver{client: c}
	arrive := func(id, path string) {
		t.Helper()
		if path != "" {
			_, err := io.WriteString(observer, `{"method":"session/update","params":{"sessionId":"session","update":{"sessionUpdate":"tool_call","toolCallId":"edit","kind":"edit","content":[{"type":"diff","path":"`+path+`"}]}}}`+"\n")
			if err != nil {
				t.Fatal(err)
			}
		}
		_, err := io.WriteString(observer, `{"id":"`+id+`","method":"session/request_permission","params":{"sessionId":"session","toolCall":{"toolCallId":"edit","kind":"edit"}}}`+"\n")
		if err != nil {
			t.Fatal(err)
		}
	}
	callback := func(want ...string) {
		t.Helper()
		p := sdk.RequestPermissionRequest{SessionId: "session", ToolCall: sdk.ToolCallUpdate{ToolCallId: "edit", Kind: sdk.Ptr(sdk.ToolKindEdit)},
			Options: []sdk.PermissionOption{{Kind: sdk.PermissionOptionKindAllowOnce, Name: "Once", OptionId: "once"}}}
		if _, err := c.RequestPermission(ctx, p); err != nil {
			t.Fatal(err)
		}
		if len(s.requests) != 1 {
			t.Fatal("expected one permission request")
		}
		r := <-s.requests
		var meta struct{ Paths []string }
		if err := json.Unmarshal([]byte(r.PayloadJSON), &meta); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(meta.Paths, want) || r.Tier != domain.PermissionTierT2 || r.ScopeKey != "" {
			t.Fatalf("displayed %v, want %v with single-use approval", meta.Paths, want)
		}
	}
	// The SDK can schedule several callbacks after the entire batch was read.
	arrive("empty", "")
	arrive("next", "next.go")
	callback()
	callback()
	arrive("1", "a.go")
	arrive("2", "b.go")
	arrive("3", "c.go")
	callback()
	arrive("4", "d.go")
	callback()
	callback()
	callback()
	arrive("5", "fresh.go")
	callback("fresh.go")
}
