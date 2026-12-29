// Package adapters — ACP SDK client runtime tests (mock JSON-RPC peer).
//
// These tests run the coder/acp-go-sdk (v0.13.5) client connection against a
// fake ACP agent over real io.Pipe wire: line-delimited JSON-RPC 2.0 with
// the official wire format (sessionUpdate discriminators, typed fields).
// They prove the SDK client can parse session/update notifications, dispatch
// them to acpClientHandler, and that acp_events.go maps them to run.agent.*
// — without spawning a real adapter binary (no npx/keys in this env).
//
// Real-adapter end-to-end run (`npx -y @agentclientprotocol/codex-acp`) is a
// TODO for environment verification (see runACPSession).
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
	"github.com/coder/acp-go-sdk"
)

// TestUnwiredACPEndpointsFailClosed locks the STUB INVENTORY in acp_client.go:
// every deliberately unwired ACP fs/terminal endpoint must answer with an
// error wrapping errACPEndpointNotWired — a JSON-RPC error the agent can
// surface — and must never return a nil error (silent hang from the agent's
// perspective) or a fabricated success response.
//
// This table exercises the frame-gate rejection branch (frame gate): with
// no workspace configured, every path is rejected by the allowlist and
// every terminal frame is malformed (empty requests) — both gate errors
// still wrap errACPEndpointNotWired (unwiredFrameError). When real-run verification
// wires an endpoint, remove it from this table and from the inventory.
func TestUnwiredACPEndpointsFailClosed(t *testing.T) {
	handler := newACPClientHandler(nil, store.Run{ID: "run_test"}, nil, context.Background(), "")
	ctx := context.Background()

	stubs := []struct {
		name string
		call func() error
	}{
		{"fs/read_text_file", func() error {
			_, err := handler.ReadTextFile(ctx, acp.ReadTextFileRequest{})
			return err
		}},
		{"fs/write_text_file", func() error {
			_, err := handler.WriteTextFile(ctx, acp.WriteTextFileRequest{})
			return err
		}},
		{"terminal/create", func() error {
			_, err := handler.CreateTerminal(ctx, acp.CreateTerminalRequest{})
			return err
		}},
		{"terminal/kill", func() error {
			_, err := handler.KillTerminal(ctx, acp.KillTerminalRequest{})
			return err
		}},
		{"terminal/output", func() error {
			_, err := handler.TerminalOutput(ctx, acp.TerminalOutputRequest{})
			return err
		}},
		{"terminal/release", func() error {
			_, err := handler.ReleaseTerminal(ctx, acp.ReleaseTerminalRequest{})
			return err
		}},
		{"terminal/wait_for_exit", func() error {
			_, err := handler.WaitForTerminalExit(ctx, acp.WaitForTerminalExitRequest{})
			return err
		}},
	}

	for _, stub := range stubs {
		t.Run(stub.name, func(t *testing.T) {
			err := stub.call()
			if err == nil {
				t.Fatalf("%s returned nil error — stub must fail closed, not hang", stub.name)
			}
			if !errors.Is(err, errACPEndpointNotWired) {
				t.Fatalf("%s error = %v, want errACPEndpointNotWired", stub.name, err)
			}
		})
	}
}

// TestUnwiredACPEndpointsFailClosedInsideWorkspace covers the second
// fail-closed branch: requests whose frames pass the allowlist gate still
// end in errACPEndpointNotWired because no execution is wired behind the
// gate yet (real-run verification pending). Together with
// TestUnwiredACPEndpointsFailClosed this locks both answers an unwired
// stub can give.
func TestUnwiredACPEndpointsFailClosedInsideWorkspace(t *testing.T) {
	handler := newACPClientHandler(nil, store.Run{ID: "run_test"}, nil, context.Background(), "/workspace")
	ctx := context.Background()

	inWorkspacePath := "/workspace/src/main.go"
	inWorkspaceCwd := "/workspace/scripts"

	stubs := []struct {
		name string
		call func() error
	}{
		{"fs/read_text_file", func() error {
			_, err := handler.ReadTextFile(ctx, acp.ReadTextFileRequest{Path: inWorkspacePath})
			return err
		}},
		{"fs/write_text_file", func() error {
			_, err := handler.WriteTextFile(ctx, acp.WriteTextFileRequest{Path: inWorkspacePath, Content: "data"})
			return err
		}},
		{"terminal/create", func() error {
			_, err := handler.CreateTerminal(ctx, acp.CreateTerminalRequest{Command: "go", Cwd: &inWorkspaceCwd})
			return err
		}},
		{"terminal/kill", func() error {
			_, err := handler.KillTerminal(ctx, acp.KillTerminalRequest{TerminalId: "term-1"})
			return err
		}},
		{"terminal/output", func() error {
			_, err := handler.TerminalOutput(ctx, acp.TerminalOutputRequest{TerminalId: "term-1"})
			return err
		}},
		{"terminal/release", func() error {
			_, err := handler.ReleaseTerminal(ctx, acp.ReleaseTerminalRequest{TerminalId: "term-1"})
			return err
		}},
		{"terminal/wait_for_exit", func() error {
			_, err := handler.WaitForTerminalExit(ctx, acp.WaitForTerminalExitRequest{TerminalId: "term-1"})
			return err
		}},
	}

	for _, stub := range stubs {
		t.Run(stub.name, func(t *testing.T) {
			err := stub.call()
			if err == nil {
				t.Fatalf("%s returned nil error — stub must fail closed, not hang", stub.name)
			}
			if !errors.Is(err, errACPEndpointNotWired) {
				t.Fatalf("%s error = %v, want errACPEndpointNotWired", stub.name, err)
			}
			// The frame passed the gate, so no gate sentinel may leak in.
			if errors.Is(err, errACPPathOutsideWorkspace) || errors.Is(err, errACPMalformedFrame) {
				t.Fatalf("%s error = %v, wraps a gate sentinel despite an in-workspace frame", stub.name, err)
			}
		})
	}
}

// TestFsTerminalStubsEnforceAllowlistGate drives the stubs with a
// configured workspace: paths outside the workspace and malformed frames
// are rejected at the gate with the gate sentinel observable, and the
// answer still wraps errACPEndpointNotWired (nothing executes for unwired
// endpoints, whichever branch fails).
func TestFsTerminalStubsEnforceAllowlistGate(t *testing.T) {
	handler := newACPClientHandler(nil, store.Run{ID: "run_gate"}, nil, context.Background(), "/workspace")
	ctx := context.Background()

	outsideCwd := "/tmp"
	rejections := []struct {
		name         string
		call         func() error
		gateSentinel error
	}{
		{"fs/read_text_file outside workspace", func() error {
			_, err := handler.ReadTextFile(ctx, acp.ReadTextFileRequest{Path: "/etc/passwd"})
			return err
		}, errACPPathOutsideWorkspace},
		{"fs/write_text_file traversal escape", func() error {
			_, err := handler.WriteTextFile(ctx, acp.WriteTextFileRequest{Path: "/workspace/../secret.txt", Content: "x"})
			return err
		}, errACPPathOutsideWorkspace},
		{"terminal/create cwd outside workspace", func() error {
			_, err := handler.CreateTerminal(ctx, acp.CreateTerminalRequest{Command: "sh", Cwd: &outsideCwd})
			return err
		}, errACPPathOutsideWorkspace},
		{"terminal/create without command", func() error {
			_, err := handler.CreateTerminal(ctx, acp.CreateTerminalRequest{})
			return err
		}, errACPMalformedFrame},
		{"terminal/kill without terminalId", func() error {
			_, err := handler.KillTerminal(ctx, acp.KillTerminalRequest{})
			return err
		}, errACPMalformedFrame},
	}

	for _, rejection := range rejections {
		t.Run(rejection.name, func(t *testing.T) {
			err := rejection.call()
			if err == nil {
				t.Fatalf("%s returned nil error — gate rejection must fail closed", rejection.name)
			}
			if !errors.Is(err, rejection.gateSentinel) {
				t.Errorf("%s error = %v, want wrapping %v", rejection.name, err, rejection.gateSentinel)
			}
			if !errors.Is(err, errACPEndpointNotWired) {
				t.Errorf("%s error = %v, must keep wrapping errACPEndpointNotWired (STUB INVENTORY contract)", rejection.name, err)
			}
		})
	}
}

// TestWorkspaceAllowlistValidatePath locks the fail-closed containment
// rules of the frame gate (frame gate): only paths resolving inside the
// workspace root pass; traversal, outside paths, relative paths, empty
// inputs, and adjacent-prefix directories all reject with
// errACPPathOutsideWorkspace.
func TestWorkspaceAllowlistValidatePath(t *testing.T) {
	cases := []struct {
		name    string
		root    string
		path    string
		allowed bool
	}{
		{"nested file", "/workspace", "/workspace/src/main.go", true},
		{"root itself", "/workspace", "/workspace", true},
		{"root with trailing slash", "/workspace/", "/workspace/file.txt", true},
		{"filesystem root allows descendants", "/", "/etc/passwd", true},
		{"filesystem root itself", "/", "/", true},
		{"windows backslashes", `C:\work`, `C:\work\file.txt`, true},
		{"windows drive letter case", `C:\work`, `c:/work/file.txt`, true},
		{"windows directory component case-insensitive", `C:\Work`, `c:\work\File.txt`, true},
		{"windows root itself case-insensitive", `C:\Work`, `c:\WORK`, true},
		{"windows drive root allows descendants", "C:/", "c:/work/file.txt", true},
		{"windows drive root rejects other drive", "C:/", "D:/work/file.txt", false},
		{"windows adjacent prefix stays rejected", `C:\Work`, `C:\Work-evil\file.txt`, false},
		{"path with interior space", "/workspace", "/workspace/my docs/file.txt", true},
		{"file with trailing space inside workspace", "/workspace", "/workspace/readme.txt ", true},
		{"leading space path rejected", "/workspace", " /workspace/file.txt", false},
		{"trailing-space workdir rejects trimmed bypass", "/work ", "/work/secret", false},
		{"traversal escapes root", "/workspace", "/workspace/../etc/passwd", false},
		{"outside absolute path", "/workspace", "/etc/passwd", false},
		{"adjacent prefix directory", "/workspace", "/workspace-evil/file.txt", false},
		{"relative path", "/workspace", "src/main.go", false},
		{"empty path", "/workspace", "", false},
		{"whitespace-only path", "/workspace", "   ", false},
		{"empty root rejects everything", "", "/workspace/file.txt", false},
		{"windows traversal", `C:\work`, `C:\work\..\secret.txt`, false},
		{"different windows drive", `C:\work`, `D:\work\file.txt`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			allowlist := newWorkspaceAllowlist(tc.root)
			err := allowlist.validatePath(tc.path)
			if tc.allowed {
				if err != nil {
					t.Fatalf("validatePath(%q) under root %q = %v, want allowed", tc.path, tc.root, err)
				}
			} else {
				if err == nil {
					t.Fatalf("validatePath(%q) under root %q = nil, want rejection", tc.path, tc.root)
				}
				if !errors.Is(err, errACPPathOutsideWorkspace) {
					t.Fatalf("validatePath(%q) error = %v, want wrapping errACPPathOutsideWorkspace", tc.path, err)
				}
			}
			if got := allowlist.AllowsPath(tc.path); got != tc.allowed {
				t.Errorf("AllowsPath(%q) = %v, want %v", tc.path, got, tc.allowed)
			}
		})
	}

	// An absent allowlist (no workspace at all) rejects too — fail-closed.
	var absentAllowlist *workspaceAllowlist
	if err := absentAllowlist.validatePath("/workspace/file.txt"); !errors.Is(err, errACPPathOutsideWorkspace) {
		t.Errorf("nil allowlist validatePath = %v, want wrapping errACPPathOutsideWorkspace", err)
	}
}

// TestFsTerminalFramesCarryNormalizedFields locks the frame side of the
// design: frames that pass the gate carry normalized fields a future
// executor must use (never the raw request path), with schema optionals
// passed through.
func TestFsTerminalFramesCarryNormalizedFields(t *testing.T) {
	allowlist := newWorkspaceAllowlist(`C:\work`)

	readFrame, err := buildReadTextFileFrame(allowlist, acp.ReadTextFileRequest{Path: `c:\work\src\main.go`})
	if err != nil {
		t.Fatalf("buildReadTextFileFrame: %v", err)
	}
	if readFrame.Method != acpMethodReadTextFile || readFrame.Path != "C:/work/src/main.go" {
		t.Errorf("read frame = %+v, want method %s path C:/work/src/main.go", readFrame, acpMethodReadTextFile)
	}

	line, limit := 3, 25
	windowFrame, err := buildReadTextFileFrame(allowlist, acp.ReadTextFileRequest{Path: `C:\work\notes.md`, Line: &line, Limit: &limit})
	if err != nil {
		t.Fatalf("buildReadTextFileFrame(window): %v", err)
	}
	if windowFrame.Line != &line || windowFrame.Limit != &limit {
		t.Errorf("read window frame = %+v, want Line/Limit passthrough", windowFrame)
	}

	writeFrame, err := buildWriteTextFileFrame(allowlist, acp.WriteTextFileRequest{Path: `C:\work\out.txt`, Content: "data"})
	if err != nil {
		t.Fatalf("buildWriteTextFileFrame: %v", err)
	}
	if writeFrame.Method != acpMethodWriteTextFile || writeFrame.Path != "C:/work/out.txt" || writeFrame.Content != "data" {
		t.Errorf("write frame = %+v, want normalized path and content passthrough", writeFrame)
	}

	createFrame, err := buildCreateTerminalFrame(allowlist, acp.CreateTerminalRequest{
		Command: "go",
		Args:    []string{"test", "./..."},
		Cwd:     stringPointer(`c:\work\scripts`),
		Env:     []acp.EnvVariable{{Name: "GOFLAGS", Value: "-short"}, {Name: "GOFLAGS", Value: "-v"}},
	})
	if err != nil {
		t.Fatalf("buildCreateTerminalFrame: %v", err)
	}
	if createFrame.Cwd != "C:/work/scripts" {
		t.Errorf("create frame cwd = %q, want normalized C:/work/scripts", createFrame.Cwd)
	}
	if len(createFrame.Args) != 2 || createFrame.Args[0] != "test" {
		t.Errorf("create frame args = %v, want [test ./...]", createFrame.Args)
	}
	// Later env entries win (process-env semantics).
	if createFrame.Env["GOFLAGS"] != "-v" {
		t.Errorf("create frame env GOFLAGS = %q, want -v (last entry wins)", createFrame.Env["GOFLAGS"])
	}

	defaultCwdFrame, err := buildCreateTerminalFrame(allowlist, acp.CreateTerminalRequest{Command: "go"})
	if err != nil {
		t.Fatalf("buildCreateTerminalFrame(no cwd): %v", err)
	}
	if defaultCwdFrame.Cwd != "" {
		t.Errorf("create frame cwd = %q, want empty (defaults to the session workdir at execution time)", defaultCwdFrame.Cwd)
	}

	killFrame, err := buildTerminalIDFrame(acpMethodKillTerminal, "term-1")
	if err != nil {
		t.Fatalf("buildTerminalIDFrame: %v", err)
	}
	if killFrame.Method != acpMethodKillTerminal || killFrame.TerminalID != "term-1" {
		t.Errorf("terminal id frame = %+v, want method %s id term-1", killFrame, acpMethodKillTerminal)
	}
}

// stringPointer returns a pointer to s for building optional SDK fields.
func stringPointer(s string) *string { return &s }

// fakeACPAgent simulates an ACP agent over two pipes. It reads client
// requests from reqR (the client's stdin side) and writes responses and
// notifications to respW (the client's stdout side). The wire format is real
// line-delimited JSON-RPC 2.0, so the test exercises the SDK's framing,
// parsing, and dispatch for real.
type fakeACPAgent struct {
	mu      sync.Mutex
	methods []string // client→agent request methods, in order

	// params carries the raw params JSON of every client→agent request,
	// keyed by method (initialize / session/new / session/prompt) — the
	// tests assert the initialize capabilities and the session/new
	// mcpServers shapes.
	params map[string][]string

	// responses carries every JSON-RPC response line the agent receives.
	// Buffered so the agent goroutine never blocks on it.
	responses chan string
}

func newFakeACPAgent() *fakeACPAgent {
	return &fakeACPAgent{params: make(map[string][]string), responses: make(chan string, 8)}
}

func (f *fakeACPAgent) recordRequest(method string, params json.RawMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.methods = append(f.methods, method)
	f.params[method] = append(f.params[method], string(params))
}

func (f *fakeACPAgent) gotMethods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...)
}

// gotParams returns the raw params JSON lines recorded for method.
func (f *fakeACPAgent) gotParams(method string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.params[method]...)
}

// run answers requests until reqR hits EOF. notifications (JSON-RPC lines)
// are injected after a session/prompt request, before its response.
func (f *fakeACPAgent) run(t *testing.T, reqR io.Reader, respW io.Writer, notifications [][]byte) {
	t.Helper()
	scanner := bufio.NewScanner(reqR)
	for scanner.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			t.Errorf("fake agent: unparseable client line: %v", err)
			return
		}

		// Record the request BEFORE answering it: the client returns as
		// soon as it reads our response, so recording afterwards races
		// with the test's gotMethods() assertion and can drop the last
		// method (observed flaky on session/prompt).
		f.recordRequest(msg.Method, msg.Params)

		switch msg.Method {
		case "":
			// JSON-RPC response (e.g. to a session/request_permission request).
			f.responses <- string(scanner.Bytes())

		case "initialize":
			f.write(t, respW, f.result(msg.ID, `{"protocolVersion":1,"agentCapabilities":{},"authMethods":[]}`))

		case "session/new":
			f.write(t, respW, f.result(msg.ID, `{"sessionId":"sess-mock-1"}`))

		case "session/prompt":
			for _, n := range notifications {
				f.write(t, respW, n)
			}
			f.write(t, respW, f.result(msg.ID, `{"stopReason":"end_turn"}`))

		default:
			// session/request_permission and anything else: no result —
			// the response (possibly an error) is written by the SDK.
		}
	}
}

func (f *fakeACPAgent) result(id json.RawMessage, result string) []byte {
	return []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, id, result))
}

func (f *fakeACPAgent) write(t *testing.T, w io.Writer, b []byte) {
	t.Helper()
	if _, err := w.Write(append(append([]byte(nil), b...), '\n')); err != nil {
		t.Errorf("fake agent: write: %v", err)
	}
}

// sessionUpdateLine builds a wire-format session/update notification.
// The update JSON must carry the official "sessionUpdate" discriminator.
func sessionUpdateLine(sessionID, update string) []byte {
	return []byte(fmt.Sprintf(
		`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":%q,"update":%s}}`,
		sessionID, update))
}

// emitterAll returns a copy of every event recorded by a recordingEmitter.
func emitterAll(r *recordingEmitter) []recordedEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedEvent(nil), r.events...)
}

// testACPContext builds a ParseStream-style ctx carrying RunProcessContext.
func testACPContext(prompt, workDir string) context.Context {
	return adapters.SDKAdapterContext(context.Background(), RunProcessContext{
		Prompt:  prompt,
		WorkDir: workDir,
	})
}

// testACPContextWithMCP is testACPContext plus the run-profile MCP config
// string (--mcp-config style).
func testACPContextWithMCP(prompt, workDir, mcpConfig string) context.Context {
	return adapters.SDKAdapterContext(context.Background(), RunProcessContext{
		Prompt:    prompt,
		WorkDir:   workDir,
		MCPConfig: mcpConfig,
	})
}

func TestRunACPSession_MockAgentStreamsTypedUpdates(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-1", ProjectID: "proj-acp", ThreadID: "thread-acp"}

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	notifications := [][]byte{
		sessionUpdateLine("sess-mock-1",
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello"}}`),
		sessionUpdateLine("sess-mock-1",
			`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"reasoning..."}}`),
		sessionUpdateLine("sess-mock-1",
			`{"sessionUpdate":"tool_call","toolCallId":"tc_mock","title":"read file","kind":"read","status":"completed","rawOutput":{"ok":true}}`),
		sessionUpdateLine("sess-mock-1", `{"sessionUpdate":"plan","entries":[{"content":"run tests","status":"pending","priority":"high"}]}`),
		sessionUpdateLine("sess-mock-1", `{"sessionUpdate":"session_info_update","title":"Testing"}`),
		sessionUpdateLine("sess-mock-1", `{"sessionUpdate":"tool_call_update","toolCallId":"tc_update","status":"failed","rawOutput":{"ok":false}}`),
		sessionUpdateLine("sess-mock-1",
			`{"sessionUpdate":"usage_update","size":100000,"used":42}`),
	}

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, notifications)

	err := runACPSession(testACPContext("hello agent", `C:\work`), agentToClientR, clientToAgentW, emitter, run, nil)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	// Handshake sequence: initialize → session/new → session/prompt.
	if got := strings.Join(agent.gotMethods(), ","); got != "initialize,session/new,session/prompt" {
		t.Errorf("request sequence = %q, want initialize,session/new,session/prompt", got)
	}

	// Streamed updates, in order, mapped to run.agent.* events.
	want := []struct {
		typ     string
		payload map[string]any
	}{
		{BusEventTextDelta, map[string]any{"content": "Hello"}},
		{BusEventThinking, map[string]any{"content": "reasoning...", "status": "delta"}},
		{BusEventToolCall, map[string]any{"tool_call_id": "tc_mock", "title": "read file", "kind": "read", "status": "completed"}},
		{BusEventToolResult, map[string]any{"tool_call_id": "tc_mock", "status": "completed", "raw_output": `{"ok":true}`}},
		{BusEventSessionStateChanged, nil},
		{BusEventSessionStateChanged, map[string]any{"title": "Testing"}},
		{BusEventToolResult, map[string]any{"tool_call_id": "tc_update", "status": "failed", "raw_output": `{"ok":false}`}},
		{BusEventContextUsage, map[string]any{"tokens_used": 42, "context_size": 100000}},
		{BusEventResult, map[string]any{"stop_reason": "end_turn"}},
	}
	got := emitterAll(emitter)
	if len(got) != len(want) {
		t.Fatalf("emitted %d events, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].eventType != w.typ {
			t.Errorf("event[%d] type = %q, want %q", i, got[i].eventType, w.typ)
		}
		for k, v := range w.payload {
			if got[i].payload == nil || got[i].payload.(map[string]any)[k] != v {
				t.Errorf("event[%d] (%s) payload[%s] = %v, want %v (payload=%+v)",
					i, w.typ, k, got[i].payload.(map[string]any)[k], v, got[i].payload)
			}
		}
		// Scope mirrors lifecycle.runScope shape.
		for k, v := range map[string]any{
			"projectId": "proj-acp",
			"threadId":  "thread-acp",
			"runId":     "run-acp-1",
		} {
			if got[i].scope[k] != v {
				t.Errorf("event[%d] scope[%s] = %v, want %v", i, k, got[i].scope[k], v)
			}
		}
	}
}

// TestRunACPSession_InitializeAdvertisesNoFsOrTerminal locks the
// capability shrink: fs read/write and terminal are no longer advertised
// during initialize because the client-side endpoints are unwired
// fail-closed stubs — an agent must not be invited to depend on a surface
// whose endpoints can only answer with errors.
func TestRunACPSession_InitializeAdvertisesNoFsOrTerminal(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-cap", ProjectID: "proj-acp", ThreadID: "thread-acp"}

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, nil)

	err := runACPSession(testACPContext("hello agent", `C:\work`), agentToClientR, clientToAgentW, emitter, run, nil)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	params := agent.gotParams("initialize")
	if len(params) != 1 {
		t.Fatalf("initialize params = %v, want exactly one initialize request", params)
	}
	var init struct {
		ClientCapabilities struct {
			Fs       map[string]bool `json:"fs"`
			Terminal *bool           `json:"terminal"`
		} `json:"clientCapabilities"`
	}
	if err := json.Unmarshal([]byte(params[0]), &init); err != nil {
		t.Fatalf("initialize params not JSON: %v (%s)", err, params[0])
	}
	if init.ClientCapabilities.Fs["readTextFile"] || init.ClientCapabilities.Fs["writeTextFile"] {
		t.Errorf("fs capability advertised: %+v, want absent/false ", init.ClientCapabilities.Fs)
	}
	if init.ClientCapabilities.Terminal != nil && *init.ClientCapabilities.Terminal {
		t.Errorf("terminal capability advertised: %+v, want absent/false ", init.ClientCapabilities.Terminal)
	}
}

// TestRunACPSession_WiresMCPConfigIntoSessionNew locks the MCP wiring:
// a valid run-profile MCP config is parsed and passed as session/new
// mcpServers entries, and no degraded status-change event is emitted on the
// successful parse path.
func TestRunACPSession_WiresMCPConfigIntoSessionNew(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-mcp", ProjectID: "proj-acp", ThreadID: "thread-acp"}

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, nil)

	mcpConfig := `{"mcpServers":{"fs":{"name":"filesystem","command":"node",` +
		`"args":["server.js"],"env":{"NODE_ENV":"test"}}}}`
	err := runACPSession(testACPContextWithMCP("hello agent", `C:\work`, mcpConfig),
		agentToClientR, clientToAgentW, emitter, run, nil)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	params := agent.gotParams("session/new")
	if len(params) != 1 {
		t.Fatalf("session/new params = %v, want exactly one request", params)
	}
	var sess struct {
		McpServers []struct {
			Type    string   `json:"type"`
			Name    string   `json:"name"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Env     []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(params[0]), &sess); err != nil {
		t.Fatalf("session/new params not JSON: %v (%s)", err, params[0])
	}
	if len(sess.McpServers) != 1 {
		t.Fatalf("session/new mcpServers = %+v, want 1 entry", sess.McpServers)
	}
	got := sess.McpServers[0]
	// The SDK's McpServer.MarshalJSON emits the "type" discriminator only for
	// the http/sse/acp union variants; stdio is the implicit default and
	// carries no type field.
	if got.Type != "" {
		t.Errorf("mcpServers[0].type = %q, want empty (stdio is the implicit default)", got.Type)
	}
	if got.Name != "filesystem" || got.Command != "node" {
		t.Errorf("mcpServers[0] = %+v, want name=filesystem command=node", got)
	}
	if len(got.Args) != 1 || got.Args[0] != "server.js" {
		t.Errorf("mcpServers[0].args = %v, want [server.js]", got.Args)
	}
	if len(got.Env) != 1 || got.Env[0].Name != "NODE_ENV" || got.Env[0].Value != "test" {
		t.Errorf("mcpServers[0].env = %+v, want [{NODE_ENV test}]", got.Env)
	}

	// A degradation event must not fire on the successful wiring path.
	if evs := emitter.eventsByType(BusEventStatusChange); len(evs) > 0 {
		t.Errorf("status_change events emitted on successful MCP wiring: %+v", evs)
	}
}

// TestRunACPSession_InvalidMCPConfigKeepsDegradedEvent locks the degraded
// baseline: when the MCP config JSON cannot be parsed, the run still
// completes with an empty mcpServers list and the visible degraded
// status-change event (reason acp_mcp_not_wired) is emitted.
func TestRunACPSession_InvalidMCPConfigKeepsDegradedEvent(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-mcp-bad", ProjectID: "proj-acp", ThreadID: "thread-acp"}

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, nil)

	err := runACPSession(testACPContextWithMCP("hello agent", `C:\work`, `{"mcpServers": `),
		agentToClientR, clientToAgentW, emitter, run, nil)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	// session/new still proceeds with an empty (non-nil) mcpServers list.
	params := agent.gotParams("session/new")
	if len(params) != 1 {
		t.Fatalf("session/new params = %v, want exactly one request", params)
	}
	if !strings.Contains(params[0], `"mcpServers":[]`) {
		t.Errorf("session/new params = %s, want empty mcpServers array", params[0])
	}

	// The degraded event must still fire on the parse-failure path.
	evs := emitter.eventsByType(BusEventStatusChange)
	if len(evs) == 0 {
		t.Fatal("missing status_change event for unparseable MCP config")
	}
	payload, ok := evs[0].payload.(map[string]any)
	if !ok {
		t.Fatalf("status_change payload = %#v, want map", evs[0].payload)
	}
	if payload["status"] != "degraded" || payload["reason"] != "acp_mcp_not_wired" {
		t.Errorf("status_change payload = %+v, want status=degraded reason=acp_mcp_not_wired", payload)
	}
}

func TestRunACPSession_RequestPermissionDeniedWithoutBroker(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-2", ProjectID: "proj-acp", ThreadID: "thread-acp"}

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	// The agent asks permission mid-turn (blocking request with an id).
	// Options must be present (RequestPermissionRequest.Validate requires it).
	permReq := permissionRequestLine(900, "sess-mock-1", `[{"kind":"allow_once","name":"Allow","optionId":"opt-allow"}]`,
		`{"toolCallId":"tc_perm","title":"Bash"}`)

	notifications := [][]byte{
		permReq,
		sessionUpdateLine("sess-mock-1",
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"after permission"}}`),
	}

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, notifications)

	err := runACPSession(testACPContext("hello agent", `C:\work`), agentToClientR, clientToAgentW, emitter, run, nil)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	// The agent offers only allow_once. Without an approver we must cancel.
	select {
	case permResp := <-agent.responses:
		if !strings.Contains(permResp, `"outcome":"cancelled"`) || strings.Contains(permResp, "opt-allow") {
			t.Errorf("missing broker must cancel an allow-only request, got: %s", permResp)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fake agent never received a response for session/request_permission")
	}

	// Events: permission_requested, permission_decided (deny), text_delta,
	// result. The permission events are emitted from the SDK's request
	// handler goroutine and the stream events from the notification
	// goroutine, so absolute order across the two pairs is not guaranteed —
	// assert by type instead.
	got := emitterAll(emitter)
	if len(got) != 4 {
		t.Fatalf("emitted %d events, want [permission_requested, permission_decided, text_delta, result]: %+v", len(got), got)
	}
	byType := map[string]recordedEvent{}
	for _, ev := range got {
		byType[ev.eventType] = ev
	}
	for _, typ := range []string{BusEventPermissionRequested, BusEventPermissionDecided, BusEventTextDelta, BusEventResult} {
		if _, ok := byType[typ]; !ok {
			t.Fatalf("missing event %q in emitted: %+v", typ, got)
		}
	}

	permEvt := byType[BusEventPermissionRequested]
	reqPayload := permEvt.payload.(map[string]any)
	if reqPayload["requestId"] == "" || reqPayload["requestId"] == nil {
		t.Errorf("permission_requested payload missing requestId: %+v", reqPayload)
	}
	if reqPayload["toolName"] != "Bash" || reqPayload["toolUseId"] != "tc_perm" {
		t.Errorf("permission_requested tool fields = %q/%q, want Bash/tc_perm", reqPayload["toolName"], reqPayload["toolUseId"])
	}
	if reqPayload["riskLevel"] == nil || reqPayload["riskLevel"] == "" {
		t.Errorf("permission_requested payload missing riskLevel: %+v", reqPayload)
	}
	for k, v := range map[string]any{"projectId": "proj-acp", "threadId": "thread-acp", "runId": "run-acp-2"} {
		if permEvt.scope[k] != v {
			t.Errorf("permission_requested scope[%s] = %v, want %v", k, permEvt.scope[k], v)
		}
	}
	if byType[BusEventPermissionDecided].payload.(map[string]any)["decision"] != "deny" {
		t.Errorf("permission_decided decision = %v, want deny", byType[BusEventPermissionDecided].payload.(map[string]any)["decision"])
	}
	if byType[BusEventTextDelta].payload.(map[string]any)["content"] != "after permission" {
		t.Errorf("text_delta content = %v, want 'after permission'", byType[BusEventTextDelta].payload.(map[string]any)["content"])
	}
}

// permissionRequestLine builds a wire-format session/request_permission
// request from the agent (JSON-RPC request with an id).
func permissionRequestLine(id int, sessionID, optionsJSON, toolCallJSON string) []byte {
	return []byte(fmt.Sprintf(
		`{"jsonrpc":"2.0","id":%d,"method":"session/request_permission",`+
			`"params":{"sessionId":%q,"options":%s,"toolCall":%s}}`,
		id, sessionID, optionsJSON, toolCallJSON))
}

// TestRunACPSession_PermissionBrokerBlocksThenAllows drives the full chain:
// request_permission → broker.Begin parks the request → permission_requested
// event upstream → POST /v1/permissions/decide (broker.Decide) resolves it →
// the agent receives a "selected" outcome with the allow option id.
func TestRunACPSession_PermissionBrokerBlocksThenAllows(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-broker-allow", ProjectID: "proj-acp", ThreadID: "thread-acp"}
	broker := adapters.NewPermissionDecisionBroker()

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	permReq := permissionRequestLine(900, "sess-mock-1",
		`[{"kind":"allow_once","name":"Allow","optionId":"opt-allow"},{"kind":"reject_once","name":"Deny","optionId":"opt-deny"}]`,
		`{"toolCallId":"tc_perm","title":"Bash"}`)

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, [][]byte{permReq})

	err := runACPSession(testACPContext("hello agent", `C:\work`), agentToClientR, clientToAgentW, emitter, run, broker)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	// The request must be parked: permission_requested emitted with the
	// broker request id, and the agent must NOT have received a response yet.
	permEvt := waitForEvent(t, emitter, BusEventPermissionRequested, 5*time.Second)
	requestID := permEvt.payload.(map[string]any)["requestId"].(string)
	waitForBrokerPending(t, broker, run.ID, requestID, 5*time.Second)
	select {
	case resp := <-agent.responses:
		t.Fatalf("agent got a response while the permission was still pending: %s", resp)
	case <-time.After(150 * time.Millisecond):
	}

	// Desktop decides allow → broker resolves the parked request.
	pending, ok := broker.Decide(run.ID, requestID, adapters.PermissionDecision{Behavior: "allow", DecisionClass: "user_approved"})
	if !ok {
		t.Fatal("broker did not find the pending ACP permission request")
	}
	if pending.ProjectID != "proj-acp" || pending.ThreadID != "thread-acp" || pending.RunID != run.ID {
		t.Fatalf("pending scope = %+v, want proj-acp/thread-acp/%s", pending, run.ID)
	}
	if pending.ToolName != "Bash" || pending.ToolUseID != "tc_perm" {
		t.Fatalf("pending tool = %q/%q, want Bash/tc_perm", pending.ToolName, pending.ToolUseID)
	}

	// The handler responds with the allow_once option selected.
	select {
	case resp := <-agent.responses:
		if strings.Contains(resp, `"error"`) {
			t.Fatalf("expected selected outcome, got JSON-RPC error: %s", resp)
		}
		if !strings.Contains(resp, `"outcome":"selected"`) || !strings.Contains(resp, "opt-allow") {
			t.Errorf("allow decision should select opt-allow, got: %s", resp)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fake agent never received a response after broker.Decide")
	}

	// A second Decide must miss (entry consumed).
	if _, ok := broker.Decide(run.ID, requestID, adapters.PermissionDecision{Behavior: "allow"}); ok {
		t.Error("broker still holds the resolved permission request")
	}

	// permission_decided emitted with the allow decision.
	decidedEvt := waitForEvent(t, emitter, BusEventPermissionDecided, 5*time.Second)
	if decidedEvt.payload.(map[string]any)["decision"] != "allow" {
		t.Errorf("permission_decided decision = %v, want allow", decidedEvt.payload.(map[string]any)["decision"])
	}
}

// TestRunACPSession_PermissionBrokerDenyMapsToRejectOption: a deny decision
// selects the agent's reject option when one exists.
func TestRunACPSession_PermissionBrokerDenyMapsToRejectOption(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-broker-deny", ProjectID: "proj-acp", ThreadID: "thread-acp"}
	broker := adapters.NewPermissionDecisionBroker()

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	permReq := permissionRequestLine(900, "sess-mock-1",
		`[{"kind":"allow_always","name":"Allow","optionId":"opt-allow"},{"kind":"reject_always","name":"Deny","optionId":"opt-deny"}]`,
		`{"toolCallId":"tc_perm","title":"Bash"}`)

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, [][]byte{permReq})

	err := runACPSession(testACPContext("hello agent", `C:\work`), agentToClientR, clientToAgentW, emitter, run, broker)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	permEvt := waitForEvent(t, emitter, BusEventPermissionRequested, 5*time.Second)
	requestID := permEvt.payload.(map[string]any)["requestId"].(string)

	if _, ok := broker.Decide(run.ID, requestID, adapters.PermissionDecision{Behavior: "deny", Message: "blocked by test"}); !ok {
		t.Fatal("broker did not find the pending ACP permission request")
	}

	select {
	case resp := <-agent.responses:
		if strings.Contains(resp, `"error"`) {
			t.Fatalf("expected selected outcome, got JSON-RPC error: %s", resp)
		}
		if !strings.Contains(resp, `"outcome":"selected"`) || !strings.Contains(resp, "opt-deny") {
			t.Errorf("deny decision should select opt-deny, got: %s", resp)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fake agent never received a response after broker.Decide")
	}

	decidedEvt := waitForEvent(t, emitter, BusEventPermissionDecided, 5*time.Second)
	if decidedEvt.payload.(map[string]any)["decision"] != "deny" {
		t.Errorf("permission_decided decision = %v, want deny", decidedEvt.payload.(map[string]any)["decision"])
	}
}

// TestRunACPSession_PermissionBrokerDenyWithoutRejectOption: when the agent
// offers no reject option, a deny decision answers 'cancelled' — the closest
// ACP denial signal.
func TestRunACPSession_PermissionBrokerDenyWithoutRejectOption(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-broker-deny-norej", ProjectID: "proj-acp", ThreadID: "thread-acp"}
	broker := adapters.NewPermissionDecisionBroker()

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	permReq := permissionRequestLine(900, "sess-mock-1",
		`[{"kind":"allow_once","name":"Allow","optionId":"opt-allow"}]`,
		`{"toolCallId":"tc_perm","title":"Bash"}`)

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, [][]byte{permReq})

	err := runACPSession(testACPContext("hello agent", `C:\work`), agentToClientR, clientToAgentW, emitter, run, broker)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	permEvt := waitForEvent(t, emitter, BusEventPermissionRequested, 5*time.Second)
	requestID := permEvt.payload.(map[string]any)["requestId"].(string)

	if _, ok := broker.Decide(run.ID, requestID, adapters.PermissionDecision{Behavior: "deny", Message: "blocked by test"}); !ok {
		t.Fatal("broker did not find the pending ACP permission request")
	}

	select {
	case resp := <-agent.responses:
		if strings.Contains(resp, `"error"`) {
			t.Fatalf("expected cancelled outcome, got JSON-RPC error: %s", resp)
		}
		if !strings.Contains(resp, `"outcome":"cancelled"`) {
			t.Errorf("deny without reject option should answer cancelled, got: %s", resp)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fake agent never received a response after broker.Decide")
	}
}

// TestRunACPSession_PermissionBrokerDisconnectRecyclesParked: when the agent
// process exits (stdout EOF), the SDK cancels the dispatch ctx and the parked
// broker entry must be recycled.
func TestRunACPSession_PermissionBrokerDisconnectRecyclesParked(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-broker-disconnect", ProjectID: "proj-acp", ThreadID: "thread-acp"}
	broker := adapters.NewPermissionDecisionBroker()

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	permReq := permissionRequestLine(900, "sess-mock-1",
		`[{"kind":"allow_once","name":"Allow","optionId":"opt-allow"}]`,
		`{"toolCallId":"tc_perm","title":"Bash"}`)

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, [][]byte{permReq})

	err := runACPSession(testACPContext("hello agent", `C:\work`), agentToClientR, clientToAgentW, emitter, run, broker)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	permEvt := waitForEvent(t, emitter, BusEventPermissionRequested, 5*time.Second)
	requestID := permEvt.payload.(map[string]any)["requestId"].(string)

	waitForBrokerPending(t, broker, run.ID, requestID, 5*time.Second)

	// Agent process exit: close its stdout side → SDK receive loop EOF →
	// connection ctx cancelled → waiter recycles the parked entry.
	agentToClientW.Close()

	waitForBrokerMiss(t, broker, run.ID, requestID, 5*time.Second)
}

// TestRunACPSession_PermissionBrokerCancelRequestRecyclesParked: a
// $/cancel_request from the agent (ACP prompt-turn cancellation) cancels the
// in-flight request; the parked entry is recycled and the agent receives the
// 'cancelled' outcome.
func TestRunACPSession_PermissionBrokerCancelRequestRecyclesParked(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-broker-cancel", ProjectID: "proj-acp", ThreadID: "thread-acp"}
	broker := adapters.NewPermissionDecisionBroker()

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	permReq := permissionRequestLine(900, "sess-mock-1",
		`[{"kind":"allow_once","name":"Allow","optionId":"opt-allow"}]`,
		`{"toolCallId":"tc_perm","title":"Bash"}`)
	// ACP prompt-turn cancellation: the agent cancels its own permission
	// request (id 900) after asking.
	cancelReq := []byte(`{"jsonrpc":"2.0","method":"$/cancel_request","params":{"requestId":900}}`)

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, [][]byte{permReq, cancelReq})

	err := runACPSession(testACPContext("hello agent", `C:\work`), agentToClientR, clientToAgentW, emitter, run, broker)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	permEvt := waitForEvent(t, emitter, BusEventPermissionRequested, 5*time.Second)
	requestID := permEvt.payload.(map[string]any)["requestId"].(string)
	// Note: no waitForBrokerPending here — $/cancel_request may be processed
	// before the handler goroutine parks; either ordering ends with the same
	// observable result (cancelled outcome + no parked entry).

	// The agent receives the 'cancelled' outcome for its own request.
	select {
	case resp := <-agent.responses:
		if strings.Contains(resp, `"error"`) {
			t.Fatalf("expected cancelled outcome, got JSON-RPC error: %s", resp)
		}
		if !strings.Contains(resp, `"outcome":"cancelled"`) {
			t.Errorf("cancelled request should answer cancelled, got: %s", resp)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fake agent never received a response after $/cancel_request")
	}

	// And the parked entry is recycled.
	waitForBrokerMiss(t, broker, run.ID, requestID, 5*time.Second)
}

// TestRunACPSession_PermissionBrokerRunCancelRecyclesParked: run teardown
// (ParseStream ctx cancelled before the agent process exits) recycles the
// parked entry via the run ctx wired into the wait.
func TestRunACPSession_PermissionBrokerRunCancelRecyclesParked(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-broker-runcancel", ProjectID: "proj-acp", ThreadID: "thread-acp"}
	broker := adapters.NewPermissionDecisionBroker()

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()
	t.Cleanup(func() {
		clientToAgentR.Close()
		agentToClientW.Close()
	})

	permReq := permissionRequestLine(900, "sess-mock-1",
		`[{"kind":"allow_once","name":"Allow","optionId":"opt-allow"}]`,
		`{"toolCallId":"tc_perm","title":"Bash"}`)

	agent := newFakeACPAgent()
	go agent.run(t, clientToAgentR, agentToClientW, [][]byte{permReq})

	runCtx, cancelRun := context.WithCancel(testACPContext("hello agent", `C:\work`))
	defer cancelRun()

	err := runACPSession(runCtx, agentToClientR, clientToAgentW, emitter, run, broker)
	if err != nil {
		t.Fatalf("runACPSession: %v", err)
	}

	permEvt := waitForEvent(t, emitter, BusEventPermissionRequested, 5*time.Second)
	requestID := permEvt.payload.(map[string]any)["requestId"].(string)

	waitForBrokerPending(t, broker, run.ID, requestID, 5*time.Second)

	cancelRun()

	waitForBrokerMiss(t, broker, run.ID, requestID, 5*time.Second)
}

// waitForEvent polls the recording emitter until an event of the given type
// appears, then returns it.
func waitForEvent(t *testing.T, r *recordingEmitter, eventType string, timeout time.Duration) recordedEvent {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if evs := r.eventsByType(eventType); len(evs) > 0 {
			return evs[0]
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for event %q (emitted: %+v)", eventType, emitterAll(r))
	return recordedEvent{}
}

// waitForBrokerPending polls until the broker holds the given key (the
// handler registers the request before emitting permission_requested, so the
// requestId from the event is authoritative). Read-only via the broker's
// exported PendingPermission peek (never resolves the parked entry).
func waitForBrokerPending(t *testing.T, b *adapters.PermissionDecisionBroker, runID, requestID string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if b.PendingPermission(runID, requestID) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("broker never registered pending key %s/%s", runID, requestID)
}

// waitForBrokerMiss polls until the broker no longer holds the key, i.e. the
// parked entry was recycled. Read-only: it never consumes the entry (a
// Decide probe would resolve the parked request and poison the test).
func waitForBrokerMiss(t *testing.T, b *adapters.PermissionDecisionBroker, runID, requestID string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !b.PendingPermission(runID, requestID) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("broker entry %s/%s was never recycled", runID, requestID)
}

func TestRunACPSession_RequiresPromptAndWorkDir(t *testing.T) {
	emitter := &recordingEmitter{}
	run := store.Run{ID: "run-acp-3"}

	// No RunProcessContext attached → non-recoverable error.
	err := runACPSession(context.Background(), strings.NewReader(""), io.Discard, emitter, run, nil)
	if err == nil || !isNonRecoverable(err) {
		t.Fatalf("missing RunProcessContext: got %v, want non-recoverable adapters.ParseStreamError", err)
	}

	// Empty workdir → non-recoverable error.
	err = runACPSession(testACPContext("prompt", ""), strings.NewReader(""), io.Discard, emitter, run, nil)
	if err == nil || !isNonRecoverable(err) {
		t.Fatalf("empty workdir: got %v, want non-recoverable adapters.ParseStreamError", err)
	}
}

// isNonRecoverable reports whether err wraps a non-recoverable adapters.ParseStreamError.
func isNonRecoverable(err error) bool {
	ps, ok := err.(*adapters.ParseStreamError)
	return ok && !ps.Recoverable()
}

// TestAcpBinaryAvailable 校验根包私有助手 acpBinaryAvailable 的解析规则。
func TestAcpBinaryAvailable(t *testing.T) {
	found := func(string) (string, error) { return "npx.cmd", nil }
	missing := func(string) (string, error) { return "", errors.New("executable file not found") }

	if !acpBinaryAvailable("npx.cmd", found) {
		t.Error("resolvable binary should be available")
	}
	if acpBinaryAvailable("npx.cmd", missing) {
		t.Error("unresolvable binary must be unavailable")
	}
	if acpBinaryAvailable("", found) {
		t.Error("empty binary must be unavailable")
	}
	if acpBinaryAvailable("  ", missing) {
		t.Error("blank binary must be unavailable")
	}
}

// TestAcpAdapterMetadataIsNotEmpty verifies the experimental ACP adapter has
// non-empty metadata。
func TestAcpAdapterMetadataIsNotEmpty(t *testing.T) {
	metadata := NewAcpAdapterConfig(AcpAdapterConfig{ID: "acp", Binary: "acp", DisplayName: "ACP experimental"}).Metadata()
	if metadata.ID == "" {
		t.Fatal("ACP adapter ID is empty")
	}
	if metadata.Name == "" {
		t.Fatal("ACP adapter Name is empty")
	}
	if metadata.Description == "" {
		t.Fatal("ACP adapter Description is empty")
	}
}

// recordingEmitter / recordedEvent 是根包 event_emitter_test.go 测试桩的
// 本地副本：acp 家族归组后根包 _test 符号不可跨包引用，
// 与 claude 包测试内置测试桩副本的既有模式一致。
type recordingEmitter struct {
	mu     sync.Mutex
	events []recordedEvent
}

type recordedEvent struct {
	eventType string
	scope     map[string]any
	payload   any
}

func (r *recordingEmitter) Emit(eventType string, scope map[string]any, payload any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, recordedEvent{eventType, scope, payload})
}

func (r *recordingEmitter) eventsByType(eventType string) []recordedEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var result []recordedEvent
	for _, e := range r.events {
		if e.eventType == eventType {
			result = append(result, e)
		}
	}
	return result
}
