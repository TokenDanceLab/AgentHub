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
	sessions sync.Map // RunIdentity -> cancel notification
}

var _ domain.HarnessDriver = (*Driver)(nil)

func NewDriver(factory domain.SupervisorFactory, env harness.EnvBuilder) *Driver {
	return &Driver{runtime: harness.Runtime{Factory: factory, EnvBuilder: env}}
}
func (*Driver) Protocol() string { return "acp" }

func (d *Driver) Cancel(ctx context.Context, owner domain.RunIdentity) error {
	if notify, ok := d.sessions.Load(owner); ok {
		// A stuck peer must not prevent OS-level cancellation.
		done := make(chan struct{})
		go func() { notify.(func(context.Context))(ctx); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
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
	conn := sdk.NewClientSideConnection(h, s.Stdin, io.TeeReader(reader, &editObserver{client: h}))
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
		return domain.NewError(domain.ErrCodeHarnessAuthUnavailable, "ACP authentication required")
	}
	return domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP "+message)
}

func canResume(p domain.HarnessProfile, init sdk.InitializeResponse) bool {
	return p.Capabilities.SessionResume && init.AgentCapabilities.LoadSession
}

func (d *Driver) Probe(ctx context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result := domain.ProbeResult{HarnessID: p.ID, Protocol: d.Protocol()}
	req := domain.TurnRequest{Owner: domain.RunIdentity{RunID: domain.NewUUIDv7()}, WorktreeRoot: os.TempDir()}
	p.AuthEnvKeys = nil
	var resumable bool
	_, err := d.runtime.Run(ctx, p, req, func(ctx context.Context, s domain.ProcStreams) (domain.TurnResult, error) {
		_, resp, err := initialize(ctx, &client{}, s)
		resumable = canResume(p, resp)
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
	result.SessionResume = result.Available && resumable
	if err != nil {
		result.Reason = err.Error()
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
		h := &client{req: req, sink: sink, ctx: ctx, abort: abort}
		conn, init, err := initialize(ctx, h, s)
		if err != nil {
			return result, err
		}
		resumable := canResume(p, init)
		id := sdk.SessionId(req.ResumeSessionID)
		if id != "" {
			if !resumable {
				return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP session loading unavailable")
			}
			_, err = conn.LoadSession(ctx, sdk.LoadSessionRequest{Cwd: req.WorktreeRoot, SessionId: id, McpServers: []sdk.McpServer{}})
		} else {
			var sess sdk.NewSessionResponse
			sess, err = conn.NewSession(ctx, sdk.NewSessionRequest{Cwd: req.WorktreeRoot, McpServers: []sdk.McpServer{}})
			id = sess.SessionId
		}
		if err != nil || id == "" {
			return result, protocolError("session binding failed", err)
		}
		result.SessionID = string(id)
		result.SessionResume = resumable
		d.sessions.Store(req.Owner, func(ctx context.Context) { _ = conn.Cancel(ctx, sdk.CancelNotification{SessionId: id}) })
		defer d.sessions.Delete(req.Owner)
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "session_bound", SessionID: result.SessionID}); err != nil {
			return result, err
		}
		// LoadSession drains replay notifications before returning. Only forward
		// updates for the new prompt after that barrier and session_bound.
		h.session.Store(&id)
		prompt, err := conn.Prompt(ctx, sdk.PromptRequest{SessionId: id, Prompt: []sdk.ContentBlock{sdk.TextBlock(req.Instruction)}})
		if ctx.Err() != nil {
			return result, context.Cause(ctx)
		}
		if err != nil {
			return result, protocolError("prompt failed", err)
		}
		result.StopReason = string(prompt.StopReason)
		return result, nil
	})
	if err == nil && res.StopReason == string(sdk.StopReasonCancelled) {
		err = context.Canceled
	}
	return res, err
}
