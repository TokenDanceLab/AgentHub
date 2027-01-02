package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	sdk "github.com/coder/acp-go-sdk"
)

func TestSessionResumeNegotiation(t *testing.T) {
	for _, tc := range []struct {
		name, profile, peer, method string
		disabled                    bool
	}{
		{"load only without agent info", "codex-acp", "no-info", "load", false},
		{"resume only", "claude-acp", "resume-only", "resume", false},
		{"both", "codex-acp", "both", "resume", false},
		{"profile disabled", "codex-acp", "both", "", true},
		{"read-only peer", "read-only-acp", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := tc.profile
			if profile == "read-only-acp" {
				profile = "codex-acp"
			}
			d, p, req, s, supervisor := fixture(t, profile, "hello")
			if tc.profile == "read-only-acp" {
				p.ID = tc.profile
				p.Args = []string{"acp"}
				p.Capabilities.InteractivePermissions = false
			}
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
			if len(s.events) == 0 || !reflect.DeepEqual(s.events[0], bound) {
				t.Fatalf("unexpected binding: %+v", s.events)
			}
			if !slices.Equal(supervisor.requests, []string{"initialize", "session/new", "initialize", "session/new", "session/prompt"}) {
				t.Fatal(supervisor.requests)
			}
			if tc.profile == "read-only-acp" && (len(s.requests) != 0 || len(s.events) != 2 || s.events[1].Delta != req.Instruction) {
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
			want := []string{"initialize", "session/new", "initialize"}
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

func TestCancelledInputDropsLatePromptOnly(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var wire bytes.Buffer
	input := sessionInput{&client{ctx: ctx}, &wire}
	cancel()
	notification := []byte("{\"method\":\"session/cancel\",\"params\":{\"sessionId\":\"session\"}}\n")
	if _, err := input.Write(notification); err != nil {
		t.Fatal(err)
	}
	frame, err := json.Marshal(map[string]any{
		"id": 3, "method": sdk.AgentMethodSessionPrompt,
		"params": sdk.PromptRequest{SessionId: "session", Prompt: []sdk.ContentBlock{sdk.TextBlock(strings.Repeat("x", 512<<10))}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := input.Write(append(frame, '\n')); n != 0 || !errors.Is(err, context.Canceled) || !bytes.Equal(wire.Bytes(), notification) {
		t.Fatalf("prompt reached cancelled peer: wrote %d bytes, error %v", n, err)
	}
}

func TestRestoreRequiresAnExplicitResult(t *testing.T) {
	for _, mode := range []string{"load", "resume"} {
		for _, shape := range []string{"missing", "null", "duplicate"} {
			t.Run(mode+"/"+shape, func(t *testing.T) {
				d, p, req, s, supervisor := fixture(t, "codex-acp", "do not send")
				p.Args = []string{"invalid-binding", mode + "-" + shape}
				req.ResumeSessionID = "session"
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				res, err := d.RunTurn(ctx, p, req, s)
				if !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) || res.SessionID != "" || !res.Quiescent ||
					len(s.events) != 0 || !slices.Equal(supervisor.requests, []string{"initialize", "session/" + mode}) {
					t.Fatalf("unconfirmed binding: result=%+v err=%v events=%v requests=%v", res, err, s.events, supervisor.requests)
				}
			})
		}
	}
}

func TestRestoreUsesSDKRequestIdentity(t *testing.T) {
	for _, mode := range []string{"load-decimal", "resume-exponent"} {
		t.Run(mode, func(t *testing.T) {
			d, p, req, s, _ := fixture(t, "codex-acp", "continue")
			p.Args = []string{"invalid-binding", mode}
			req.ResumeSessionID = "session"
			res, err := d.RunTurn(t.Context(), p, req, s)
			if err != nil || res.StopReason != "end_turn" || !res.Quiescent || res.SessionID != "session" {
				t.Fatalf("valid reply: result=%+v err=%v", res, err)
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
			// Cancellation after a successful write keeps the reference, a failed write does not.
			wantID := ""
			if tc.wantErr == context.Canceled {
				wantID = tc.id
			}
			if !errors.Is(err, tc.wantErr) || res.SessionID != wantID || res.SessionResume != (wantID != "") ||
				!res.Quiescent || !reflect.DeepEqual(s.events, want) ||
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
