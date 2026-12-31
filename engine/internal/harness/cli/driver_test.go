package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// The test supervisor launches only this test binary. Tests check the stdio
// contract, not platform process-tree containment.
type testSupervisor struct {
	cmd       *exec.Cmd
	cancelled atomic.Bool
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

func TestMain(m *testing.M) {
	if os.Getenv("TEST_CLI_CHILD") != "1" {
		os.Exit(m.Run())
	}
	switch os.Args[1] {
	case "arg":
		if len(os.Args) != 3 {
			os.Exit(4)
		}
		fmt.Print(os.Args[2])
	case "stdin":
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			os.Exit(5)
		}
		fmt.Print(string(b))
	case "json":
		fmt.Println(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"nested"}}`)
		fmt.Println(`{"delta":"delta"}`)
		fmt.Println(`{"type":"tool_execution_start","toolCallId":"42","toolName":"edit"}`)
		fmt.Println(`{"type":"tool_result","tool_call_id":"42","result":"ok"}`)
		fmt.Print("plain fallback")
	case "stream":
		fmt.Print(os.Args[2])
	case "cancel":
		fmt.Println("ready")
		<-time.After(time.Minute)
	case "fail":
		os.Exit(7)
	}
	os.Exit(0)
}

type recordingSink struct {
	domain.TurnSink
	events []domain.TurnEvent
	ready  chan struct{}
}

func (s *recordingSink) Emit(_ context.Context, e domain.TurnEvent) error {
	s.events = append(s.events, e)
	if s.ready != nil {
		close(s.ready)
	}
	return nil
}

func fixture(t *testing.T, mode string) (*Driver, domain.HarnessProfile, domain.TurnRequest, *testSupervisor) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	supervisor := &testSupervisor{}
	d := NewDriver(func() domain.ProcessSupervisor { return supervisor }, func(keys []string) ([]string, error) {
		if !slices.Equal(keys, []string{"CLI_KEY"}) {
			return nil, errors.New("unexpected auth keys")
		}
		return []string{"TEST_CLI_CHILD=1"}, nil
	})
	p := domain.HarnessProfile{ID: "fixture", Protocol: "cli", Executable: exe, Args: []string{mode}, PromptMode: "arg", OutputFormat: "text", AuthEnvKeys: []string{"CLI_KEY"}}
	req := domain.TurnRequest{Owner: domain.RunIdentity{RunID: "run"}, Instruction: "hello & echo \"a b\"; $(exit 1)\nline 2", WorkspacePath: t.TempDir()}
	return d, p, req, supervisor
}

func TestPromptModes(t *testing.T) {
	for _, mode := range []string{"arg", "placeholder", "stdin"} {
		t.Run(mode, func(t *testing.T) {
			d, p, req, _ := fixture(t, "arg")
			if mode == "placeholder" {
				p.Args = append(p.Args, "{{prompt}}")
			}
			if mode == "stdin" {
				p.PromptMode = "stdin"
				p.Args[0] = "stdin"
				req.Instruction = strings.Repeat(req.Instruction, 4096)
			}
			if result, err := d.Probe(t.Context(), p); err != nil || !result.Available {
				t.Fatal(result, err)
			}
			sink := &recordingSink{}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			result, err := d.RunTurn(ctx, p, req, sink)
			if err != nil || !result.Quiescent || result.ExitCode != 0 {
				t.Fatal(result, err)
			}
			var text strings.Builder
			for _, e := range sink.events {
				if e.Kind != "text_delta" {
					t.Fatal(e)
				}
				text.WriteString(e.Delta)
			}
			if text.String() != req.Instruction {
				t.Fatalf("prompt changed: %d bytes", text.Len())
			}
			if mode == "placeholder" && p.Args[1] != "{{prompt}}" {
				t.Fatal("mutated shared profile")
			}
		})
	}
}
func TestJSONStream(t *testing.T) {
	d, p, req, _ := fixture(t, "json")
	p.OutputFormat = "stream-json"
	sink := &recordingSink{}
	if _, err := d.RunTurn(t.Context(), p, req, sink); err != nil {
		t.Fatal(err)
	}
	want := []domain.TurnEvent{{Kind: "text_delta", Delta: "nested"}, {Kind: "text_delta", Delta: "delta"}, {Kind: "tool_call", CallID: "42", Summary: "edit"}, {Kind: "tool_result", CallID: "42", Summary: "ok"}, {Kind: "text_delta", Delta: "plain fallback"}}
	if !reflect.DeepEqual(sink.events, want) {
		t.Fatalf("%+v", sink.events)
	}
}
func TestStreamReportsTerminalFailureEvenOnExitZero(t *testing.T) {
	const failed = `{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"private response"},"text":"private response"}`
	const complete = `{"type":"turn_end","message":{"role":"assistant","stopReason":"stop"}}`
	for _, tc := range []struct {
		name, terminal string
		want           string
	}{
		{"error", failed + "\n" + `{"type":"agent_settled","aborted":false}`, "error"},
		{"final summary", `{"type":"agent_end","messages":[{"role":"assistant","stopReason":"error","errorMessage":"private response"}],"willRetry":false}`, "error"},
		{"aborted", complete + "\n" + `{"type":"agent_settled","aborted":true}`, "aborted"},
		{"retry", failed + "\n" + complete, "end_turn"},
		{"tool result", complete + "\n" + `{"type":"message_end","message":{"role":"toolResult","stopReason":"error"}}`, "end_turn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, p, req, _ := fixture(t, "stream")
			p.OutputFormat = "stream-json"
			req.Instruction = `{"delta":"partial"}` + "\n" + tc.terminal
			sink := &recordingSink{}
			result, err := d.RunTurn(t.Context(), p, req, sink)
			if !result.Quiescent || result.ExitCode != 0 || result.StopReason != tc.want ||
				(tc.want == "end_turn" && err != nil) || (tc.want == "aborted" && !errors.Is(err, context.Canceled)) ||
				(tc.want == "error" && !domain.HasCode(err, domain.ErrCodeHarnessUnavailable)) || strings.Contains(fmt.Sprint(err), "private response") {
				t.Fatalf("result=%+v, err=%v", result, err)
			}
			if len(sink.events) != 1 || sink.events[0].Delta != "partial" {
				t.Fatalf("output=%+v", sink.events)
			}
		})
	}
}

func TestCustomStreamPreservesTerminalText(t *testing.T) {
	d, p, req, _ := fixture(t, "stream")
	p.OutputFormat = "stream-json"
	req.Instruction = `{"type":"message_end","delta":"A"}
{"type":"turn_end","text":"B"}
{"type":"agent_end","content":"C"}
{"type":"agent_settled","text":"D"}
{"type":"turn_end","text":"E","message":{"role":"assistant","stopReason":"stop"}}
{"type":"agent_end","text":"F","messages":[{"role":"assistant","stopReason":"stop"}]}`
	sink := &recordingSink{}
	if _, err := d.RunTurn(t.Context(), p, req, sink); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	for _, ev := range sink.events {
		output.WriteString(ev.Delta)
	}
	if output.String() != "ABCDEF" {
		t.Fatalf("custom stream: %q", output.String())
	}
}

func TestStreamKeepsRetryTextAfterTerminalFailure(t *testing.T) {
	for _, tc := range []struct{ reason, final string }{
		{"error", "error"}, {"aborted", "aborted"}, {"error", "end_turn"},
	} {
		t.Run(tc.final, func(t *testing.T) {
			d, p, req, _ := fixture(t, "stream")
			p.OutputFormat = "stream-json"
			req.Instruction = `{"type":"message_end","message":{"role":"assistant","stopReason":"` + tc.reason + `"},"text":"private response"}
{"type":"turn_end","text":"retry progress"}
{"type":"agent_end","messages":[{"role":"user","stopReason":"stop"}],"content":"still retrying"}`
			if tc.final == "end_turn" {
				req.Instruction += "\n" + `{"type":"agent_end","messages":[{"role":"assistant","stopReason":"stop"}]}`
			}
			sink := &recordingSink{}
			result, err := d.RunTurn(t.Context(), p, req, sink)
			if !result.Quiescent || result.StopReason != tc.final || (err == nil) != (tc.final == "end_turn") {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			want := []domain.TurnEvent{{Kind: "text_delta", Delta: "retry progress"}, {Kind: "text_delta", Delta: "still retrying"}}
			if !reflect.DeepEqual(sink.events, want) {
				t.Fatalf("output=%+v", sink.events)
			}
		})
	}
}

func TestCancel(t *testing.T) {
	d, p, req, s := fixture(t, "cancel")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	sink := &recordingSink{ready: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		result, err := d.RunTurn(ctx, p, req, sink)
		if !result.Quiescent {
			err = errors.New("not quiescent")
		}
		done <- err
	}()
	select {
	case <-sink.ready:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := d.Cancel(ctx, req.Owner); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) || !s.cancelled.Load() {
		t.Fatalf("cancel: %v", err)
	}
}

type unconfirmed struct{ *testSupervisor }

func (s unconfirmed) WaitQuiescent(ctx context.Context) (domain.ProcExit, error) {
	exit, err := s.testSupervisor.WaitQuiescent(ctx)
	if err != nil {
		return exit, err
	}
	return exit, errors.New("tree still active")
}

func TestUnconfirmedExit(t *testing.T) {
	d, p, req, s := fixture(t, "arg")
	d.runtime.Factory = func() domain.ProcessSupervisor { return unconfirmed{s} }
	result, err := d.RunTurn(t.Context(), p, req, &recordingSink{})
	if result.Quiescent || !domain.HasCode(err, domain.ErrCodeProcessTreeUnconfirmed) {
		t.Fatal(result, err)
	}
}

func TestUnavailableAndExitCode(t *testing.T) {
	d, p, req, _ := fixture(t, "fail")
	result, err := d.RunTurn(t.Context(), p, req, &recordingSink{})
	if err == nil || result.ExitCode != 7 || !result.Quiescent {
		t.Fatal(result, err)
	}
	p.Executable = "missing-agenthub-cli-test-binary"
	if probe, err := d.Probe(t.Context(), p); probe.Available || !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
		t.Fatal(probe, err)
	}
	if _, err := d.RunTurn(t.Context(), p, req, &recordingSink{}); !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
		t.Fatal(err)
	}
}
