// Package acp implements ACP over supervised stdio.
package acp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	sdk "github.com/coder/acp-go-sdk"
)

type Driver struct {
	runtime  harness.Runtime
	sessions sync.Map // RunIdentity -> *activePrompt
}

var _ domain.HarnessDriver = (*Driver)(nil)

func NewDriver(factory domain.SupervisorFactory, env harness.EnvBuilder) *Driver {
	return &Driver{runtime: harness.Runtime{Factory: factory, EnvBuilder: env}}
}
func (*Driver) Protocol() string { return "acp" }

type activePrompt struct {
	stopEvents context.CancelFunc
	notify     func(context.Context) error
	done       chan struct{}
}

func (d *Driver) Cancel(ctx context.Context, owner domain.RunIdentity) error {
	if value, ok := d.sessions.Load(owner); ok {
		prompt := value.(*activePrompt)
		// Stop approvals immediately. A successful pipe write alone doesn't
		// mean the peer consumed session/cancel. Give the in-flight prompt
		// the rest of the same budget to finish before stopping the tree.
		prompt.stopEvents()
		grace, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
		failed := make(chan struct{})
		go func() {
			if prompt.notify(grace) != nil {
				close(failed)
			}
		}()
		select {
		case <-prompt.done:
		case <-failed:
		case <-grace.Done():
		}
	}
	return d.runtime.Cancel(ctx, owner)
}

type gatedReader struct {
	ready <-chan struct{}
	inner io.Reader
}

func (g *gatedReader) Read(p []byte) (int, error) {
	<-g.ready
	return g.inner.Read(p)
}

func initialize(ctx context.Context, h *client, s domain.ProcStreams) (*sdk.ClientSideConnection, sdk.InitializeResponse, error) {
	// acp-go-sdk spawns its receive goroutine inside NewClientSideConnection before
	// SetLogger can run. Gate the first Read until SetLogger finishes so shutdown
	// logging cannot race with SetLogger.
	ready := make(chan struct{})
	reader := &gatedReader{ready: ready, inner: s.Stdout}
	conn := sdk.NewClientSideConnection(h, sessionInput{h, s.Stdin}, io.TeeReader(reader, &editObserver{client: h}))
	conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	close(ready)
	resp, err := conn.Initialize(ctx, sdk.InitializeRequest{ProtocolVersion: sdk.ProtocolVersionNumber, ClientInfo: &sdk.Implementation{Name: "agenthub", Version: "1"}})
	if err != nil {
		return nil, resp, protocolError("initialize failed", err)
	}
	if resp.ProtocolVersion != sdk.ProtocolVersionNumber {
		return nil, resp, domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP protocol version mismatch")
	}
	return conn, resp, nil
}

// Avoid propagating peer-controlled JSON-RPC data (which may contain secrets).
func protocolError(message string, err error) error {
	var rpc *sdk.RequestError
	if errors.As(err, &rpc) && rpc.Code == -32000 {
		return domain.NewError(domain.ErrCodeHarnessAuthUnavailable, "ACP authentication required. Sign in to the runner before continuing.")
	}
	return domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP "+message)
}

const (
	methodResume = "resume"
	methodLoad   = "load"
)

func sessionResumeMethod(p domain.HarnessProfile, caps sdk.AgentCapabilities) string {
	if !p.Capabilities.SessionResume {
		return ""
	}
	// The workbench already has the history. Prefer binding without replay.
	if caps.SessionCapabilities.Resume != nil {
		return methodResume
	}
	if caps.LoadSession {
		return methodLoad
	}
	return ""
}

func (d *Driver) Probe(ctx context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result := domain.ProbeResult{HarnessID: p.ID, Protocol: d.Protocol()}
	req := domain.TurnRequest{Owner: domain.RunIdentity{RunID: domain.NewUUIDv7()}, WorktreeRoot: os.TempDir()}
	p.AuthEnvKeys = nil
	var method string
	_, err := d.runtime.Run(ctx, p, req, func(ctx context.Context, s domain.ProcStreams) (domain.TurnResult, error) {
		_, resp, err := initialize(ctx, &client{ctx: ctx}, s)
		method = sessionResumeMethod(p, resp.AgentCapabilities)
		if err == nil && resp.AgentInfo != nil {
			result.Version = resp.AgentInfo.Version
		}
		return domain.TurnResult{}, err
	})
	if errors.Is(err, context.DeadlineExceeded) && !domain.HasCode(err, domain.ErrCodeProcessTreeUnconfirmed) {
		err = domain.WrapError(domain.ErrCodeHarnessUnavailable, "ACP initialization timed out. Retry or check the launcher.", err)
	} else if err != nil && domain.CodeOf(err) == "" {
		err = domain.WrapError(domain.ErrCodeHarnessUnavailable, "ACP probe failed. Check that the launcher supports ACP.", err)
	}
	result.Available = err == nil
	if err != nil {
		result.Reason = err.Error()
	} else {
		result.SessionResume = method != ""
		result.SessionResumeMethod = method
	}
	return result, err
}

func (d *Driver) RunTurn(ctx context.Context, p domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	if sink == nil || !filepath.IsAbs(req.WorktreeRoot) {
		return domain.TurnResult{Quiescent: true}, domain.NewError(domain.ErrCodeInvalidRequest, "ACP requires an absolute worktree path and sink")
	}
	res, err := d.runtime.Run(ctx, p, req, func(ctx context.Context, s domain.ProcStreams) (domain.TurnResult, error) {
		var result domain.TurnResult
		ctx, abort := context.WithCancelCause(ctx)
		defer abort(nil)
		events, stopEvents := context.WithCancel(ctx)
		defer stopEvents()
		h := &client{req: req, sink: sink, ctx: events, abort: abort}
		conn, init, err := initialize(ctx, h, s)
		if err != nil {
			return result, err
		}
		method := sessionResumeMethod(p, init.AgentCapabilities)
		id := sdk.SessionId(req.ResumeSessionID)
		switch {
		case id == "":
			sess, err := conn.NewSession(ctx, sdk.NewSessionRequest{Cwd: req.WorktreeRoot, McpServers: []sdk.McpServer{}})
			if err != nil || sess.SessionId == "" {
				return result, protocolError("could not start a session. Check the runner configuration. No prompt was sent.", err)
			}
			id = sess.SessionId
		case method == methodResume:
			_, err = conn.ResumeSession(ctx, sdk.ResumeSessionRequest{Cwd: req.WorktreeRoot, SessionId: id})
		case method == methodLoad:
			_, err = conn.LoadSession(ctx, sdk.LoadSessionRequest{Cwd: req.WorktreeRoot, SessionId: id, McpServers: []sdk.McpServer{}})
		case !p.Capabilities.SessionResume:
			return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP session continuation is disabled. Enable it in the runner profile or start a new session. No prompt was sent.")
		default:
			return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP runner advertised neither session/resume nor session/load. Check the runner configuration or start a new session. No prompt was sent.")
		}
		if err != nil || (req.ResumeSessionID != "" && !h.restored.Load()) {
			return result, protocolError("could not restore the session. Check the runner's session storage or start a new session. No prompt was sent.", err)
		}
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "session_bound", SessionID: string(id), SessionResume: method != ""}); err != nil {
			return result, err
		}
		result.SessionID = string(id)
		result.SessionResume = method != ""
		active := &activePrompt{
			stopEvents: stopEvents,
			notify:     func(ctx context.Context) error { return conn.Cancel(ctx, sdk.CancelNotification{SessionId: id}) },
			done:       make(chan struct{}),
		}
		d.sessions.Store(req.Owner, active)
		defer d.sessions.Delete(req.Owner)
		defer close(active.done)
		// The SDK writes a request before checking its context. Recording the
		// binding can take long enough for the user to cancel the turn.
		if err := context.Cause(events); err != nil {
			return result, err
		}
		// LoadSession drains replay notifications before returning. Only forward
		// updates for the new prompt after that barrier and session_bound.
		h.session.Store(&id)
		prompt, err := conn.Prompt(ctx, sdk.PromptRequest{SessionId: id, Prompt: []sdk.ContentBlock{sdk.TextBlock(req.Instruction)}})
		if ctx.Err() != nil {
			return result, context.Cause(ctx)
		}
		result.StopReason = string(prompt.StopReason)
		if events.Err() != nil {
			return result, context.Canceled
		}
		if err != nil {
			return result, protocolError("prompt failed", err)
		}
		return result, nil
	})
	if err == nil && res.StopReason == string(sdk.StopReasonCancelled) {
		err = context.Canceled
	}
	return res, err
}
