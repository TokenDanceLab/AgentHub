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

func initialize(ctx context.Context, h *client, s domain.ProcStreams) (*sdk.Connection, sdk.InitializeResponse, error) {
	// acp-go-sdk spawns its receive goroutine inside NewConnection before
	// SetLogger can run. Gate the first Read until SetLogger finishes so shutdown
	// logging cannot race with SetLogger.
	ready := make(chan struct{})
	reader := &gatedReader{ready: ready, inner: s.Stdout}
	conn := sdk.NewConnection(h.handle, sessionInput{h, s.Stdin}, io.TeeReader(reader, &editObserver{client: h}))
	conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	close(ready)
	resp, err := sdk.SendRequest[sdk.InitializeResponse](conn, ctx, sdk.AgentMethodInitialize, sdk.InitializeRequest{
		ProtocolVersion: sdk.ProtocolVersionNumber, ClientInfo: &sdk.Implementation{Name: "agenthub", Version: "1"},
	})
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
	req := domain.TurnRequest{Owner: domain.RunIdentity{RunID: domain.NewUUIDv7()}, WorkspacePath: os.TempDir()}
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
	if sink == nil || !filepath.IsAbs(req.WorkspacePath) {
		return domain.TurnResult{Quiescent: true}, domain.NewError(domain.ErrCodeInvalidRequest, "ACP requires an absolute workspace path and sink")
	}
	// On cooperative cancellation, close stdin and give the peer time to
	// consume its last replies and exit within the notification budget.
	var cancelled bool
	done := make(chan struct{})
	defer close(done)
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
		confirmed := id == ""
		switch {
		case id == "":
			sess, err := sdk.SendRequest[sdk.NewSessionResponse](conn, ctx, sdk.AgentMethodSessionNew, sdk.NewSessionRequest{
				Cwd: req.WorkspacePath, McpServers: []sdk.McpServer{},
			})
			if err != nil || sess.SessionId == "" {
				return result, protocolError("could not start a session. Check the runner configuration. No prompt was sent.", err)
			}
			id = sess.SessionId
		case method == methodResume:
			var reply *sdk.ResumeSessionResponse
			reply, err = sdk.SendRequest[*sdk.ResumeSessionResponse](conn, ctx, sdk.AgentMethodSessionResume, sdk.ResumeSessionRequest{
				Cwd: req.WorkspacePath, SessionId: id,
			})
			confirmed = reply != nil
		case method == methodLoad:
			var reply *sdk.LoadSessionResponse
			reply, err = sdk.SendRequest[*sdk.LoadSessionResponse](conn, ctx, sdk.AgentMethodSessionLoad, sdk.LoadSessionRequest{
				Cwd: req.WorkspacePath, SessionId: id, McpServers: []sdk.McpServer{},
			})
			confirmed = reply != nil
		case !p.Capabilities.SessionResume:
			return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP session continuation is disabled. Enable it in the runner profile or start a new session. No prompt was sent.")
		default:
			return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP runner advertised neither session/resume nor session/load. Check the runner configuration or start a new session. No prompt was sent.")
		}
		if err != nil || !confirmed {
			return result, protocolError("could not restore the session. Check the runner's session storage or start a new session. No prompt was sent.", err)
		}
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "session_bound", SessionID: string(id), SessionResume: method != ""}); err != nil {
			return result, err
		}
		result.SessionID = string(id)
		result.SessionResume = method != ""
		active := &activePrompt{
			stopEvents: stopEvents,
			notify: func(ctx context.Context) error {
				return conn.SendNotification(ctx, sdk.AgentMethodSessionCancel, sdk.CancelNotification{SessionId: id})
			},
			done: done,
		}
		d.sessions.Store(req.Owner, active)
		defer d.sessions.Delete(req.Owner)
		// The SDK has drained replay notifications. Drain any independently
		// dispatched permission requests before enabling live approvals.
		if err := h.finishReplies(events, conn.Done(), &id); err != nil {
			return result, err
		}
		prompt, err := sdk.SendRequest[sdk.PromptResponse](conn, ctx, sdk.AgentMethodSessionPrompt, sdk.PromptRequest{
			SessionId: id, Prompt: []sdk.ContentBlock{sdk.TextBlock(req.Instruction)},
		})
		if ctx.Err() != nil {
			return result, context.Cause(ctx)
		}
		result.StopReason = string(prompt.StopReason)
		if events.Err() != nil {
			cancelled = true
			return result, h.finishReplies(ctx, conn.Done(), nil)
		}
		if err != nil {
			return result, protocolError("prompt failed", err)
		}
		return result, nil
	})
	if cancelled || res.StopReason == string(sdk.StopReasonCancelled) {
		err = errors.Join(context.Canceled, err)
	}
	return res, err
}
