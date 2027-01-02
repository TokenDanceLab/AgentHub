// Package acp implements ACP over supervised stdio.
package acp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
var _ domain.ProbeRequester = (*Driver)(nil)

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
	discardUnfinishedTurnMetaKey = "tokendancelab.com/discardUnfinishedTurn"
	unfinishedTurnCode           = -32003
)

var unfinishedToolName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// A runner refuses to continue a session whose previous turn was interrupted
// with uncertain tool effects. Only the structured, validated fields of that
// refusal reach the workbench; the peer's free text never does.
func promptError(err error) error {
	var rpc *sdk.RequestError
	if errors.As(err, &rpc) && rpc.Code == unfinishedTurnCode {
		if names, ok := unfinishedTurnTools(rpc.Data); ok {
			return domain.NewError(domain.ErrCodeHarnessUnfinishedTurn, unfinishedTurnMessage(names))
		}
	}
	return protocolError("prompt failed", err)
}

func unfinishedTurnTools(data any) ([]string, bool) {
	fields, ok := data.(map[string]any)
	if !ok || fields["kind"] != "unfinished_turn" {
		return nil, false
	}
	entries, _ := fields["unresolved"].([]any)
	var names []string
	for _, entry := range entries {
		tool, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		name, _ := tool["name"].(string)
		if unfinishedToolName.MatchString(name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, true
}

func unfinishedTurnMessage(names []string) string {
	if len(names) == 0 {
		return "The previous turn was interrupted with unfinished work. Discard it and retry to continue this session."
	}
	return "The previous turn was interrupted with unfinished tool calls (" + strings.Join(names, ", ") + "). Discard them and retry to continue this session."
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

func isAuthRequired(err error) bool {
	var rpc *sdk.RequestError
	return errors.As(err, &rpc) && rpc.Code == -32000
}

func authenticateSession(ctx context.Context, conn *sdk.Connection, p domain.HarnessProfile, methods []sdk.AuthMethod) bool {
	methodID, ok := selectAuthMethod(methods, p.AuthEnvKeys)
	if !ok {
		return false
	}
	_, err := sdk.SendRequest[sdk.AuthenticateResponse](conn, ctx, sdk.AgentMethodAuthenticate, sdk.AuthenticateRequest{
		MethodId: methodID,
	})
	return err == nil
}

func openSessionWithAuth(ctx context.Context, conn *sdk.Connection, p domain.HarnessProfile, init sdk.InitializeResponse, cwd string, mcpServers []sdk.McpServer, authBudget time.Duration) (sdk.NewSessionResponse, error) {
	req := sdk.NewSessionRequest{Cwd: cwd, McpServers: nonNilMCPServers(mcpServers)}
	sess, err := sdk.SendRequest[sdk.NewSessionResponse](conn, ctx, sdk.AgentMethodSessionNew, req)
	if err != nil && isAuthRequired(err) && len(init.AuthMethods) > 0 {
		authCtx := ctx
		var cancel context.CancelFunc
		if authBudget > 0 {
			authCtx, cancel = context.WithTimeout(ctx, authBudget)
			defer cancel()
		}
		if authenticateSession(authCtx, conn, p, init.AuthMethods) {
			sess, err = sdk.SendRequest[sdk.NewSessionResponse](conn, ctx, sdk.AgentMethodSessionNew, req)
		}
	}
	return sess, err
}

func closeProbeSession(ctx context.Context, conn *sdk.Connection, caps sdk.AgentCapabilities, id sdk.SessionId) {
	if id == "" || caps.SessionCapabilities.Close == nil {
		return
	}
	closeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_, _ = sdk.SendRequest[sdk.CloseSessionResponse](conn, closeCtx, sdk.AgentMethodSessionClose, sdk.CloseSessionRequest{
		SessionId: id,
	})
}

func applySessionConfig(ctx context.Context, conn *sdk.Connection, id sdk.SessionId, opts []sdk.SessionConfigOption, req domain.TurnRequest) error {
	parsed := parseConfigOptions(opts)
	model := strings.TrimSpace(req.Model)
	// Runners that receive their model through argv advertise no config
	// options and reject session/set_config_option.
	if model != "" && parsed.ModelConfigID != "" && model != parsed.CurrentModel {
		resp, err := sdk.SendRequest[sdk.SetSessionConfigOptionResponse](conn, ctx, sdk.AgentMethodSessionSetConfigOption, sdk.SetSessionConfigOptionRequest{
			ValueId: &sdk.SetSessionConfigOptionValueId{
				SessionId: id,
				ConfigId:  sdk.SessionConfigId(parsed.ModelConfigID),
				Value:     sdk.SessionConfigValueId(model),
			},
		})
		if err != nil {
			return protocolError("could not apply the selected model. Check available models and retry.", err)
		}
		if len(resp.ConfigOptions) > 0 {
			parsed = parseConfigOptions(resp.ConfigOptions)
		}
	}
	effort := strings.TrimSpace(req.ReasoningEffort)
	if effort != "" && parsed.ThoughtLevelConfigID != "" && effort != parsed.CurrentThoughtLevel {
		if _, err := sdk.SendRequest[sdk.SetSessionConfigOptionResponse](conn, ctx, sdk.AgentMethodSessionSetConfigOption, sdk.SetSessionConfigOptionRequest{
			ValueId: &sdk.SetSessionConfigOptionValueId{
				SessionId: id,
				ConfigId:  sdk.SessionConfigId(parsed.ThoughtLevelConfigID),
				Value:     sdk.SessionConfigValueId(effort),
			},
		}); err != nil {
			return protocolError("could not apply the selected thinking level. Check supported levels and retry.", err)
		}
	}
	return nil
}

func (d *Driver) Probe(ctx context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	return d.ProbeWithOptions(ctx, p, domain.ProbeOptions{})
}

func (d *Driver) ProbeWithOptions(ctx context.Context, p domain.HarnessProfile, opts domain.ProbeOptions) (domain.ProbeResult, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	result := domain.ProbeResult{HarnessID: p.ID, Protocol: d.Protocol()}
	req := domain.TurnRequest{Owner: domain.RunIdentity{RunID: domain.NewUUIDv7()}, WorkspacePath: os.TempDir(), SessionDir: opts.SessionDir}
	p.Args = slices.Clone(p.Args)
	harness.ApplyProviderTurnOptions(req, &p)
	if preparer, ok := harness.AdapterFor(p.ID).(harness.ProbePreparer); ok {
		cleanup, prepErr := preparer.PrepareProbe(&p)
		if prepErr != nil {
			result.Reason = "Could not prepare the probe session."
			return result, domain.WrapError(domain.ErrCodeHarnessUnavailable, "could not prepare the probe session", prepErr)
		}
		defer cleanup()
	}
	var method string
	_, err := d.runtime.Probe(probeCtx, p, req, func(ctx context.Context, s domain.ProcStreams) (domain.TurnResult, error) {
		conn, resp, err := initialize(ctx, &client{ctx: ctx}, s)
		if err != nil {
			return domain.TurnResult{}, err
		}
		method = sessionResumeMethod(p, resp.AgentCapabilities)
		result.MCPStdio, result.MCPHTTP, result.MCPSse = agentMCPCapabilities(resp.AgentCapabilities)
		if resp.AgentInfo != nil {
			result.Version = resp.AgentInfo.Version
		}
		result.AuthMethods = parseAuthMethods(resp.AuthMethods)
		// Best-effort session probe to discover live models & thinking levels.
		// Initialize already confirmed the launcher speaks ACP.
		probeCtx, stopProbe := context.WithTimeout(ctx, 6*time.Second)
		defer stopProbe()
		sess, sessErr := openSessionWithAuth(probeCtx, conn, p, resp, req.WorkspacePath, nil, 3*time.Second)
		if sessErr == nil {
			parsed := parseConfigOptions(sess.ConfigOptions)
			result.Models = parsed.Models
			result.CurrentModel = parsed.CurrentModel
			result.ModelConfigID = parsed.ModelConfigID
			result.ThoughtLevels = parsed.ThoughtLevels
			result.CurrentThoughtLevel = parsed.CurrentThoughtLevel
			result.ThoughtLevelConfigID = parsed.ThoughtLevelConfigID
			closeProbeSession(ctx, conn, resp.AgentCapabilities, sess.SessionId)
		} else if isAuthRequired(sessErr) {
			result.AuthRequired = true
			result.Reason = "Sign in to the runner before starting a turn."
		} else {
			result.Reason = "Connected to ACP runner, but could not discover models. Check the runner's local configuration."
		}
		return domain.TurnResult{}, nil
	})
	if errors.Is(err, context.DeadlineExceeded) && !domain.HasCode(err, domain.ErrCodeProcessTreeUnconfirmed) {
		err = domain.WrapError(domain.ErrCodeHarnessUnavailable, "ACP initialization timed out. Retry or check the launcher.", err)
	} else if err != nil && domain.CodeOf(err) == "" {
		err = domain.WrapError(domain.ErrCodeHarnessUnavailable, "ACP probe failed. Check that the launcher supports ACP.", err)
	}
	result.Available = err == nil
	result.ProbedAt = domain.NowMillis()
	if err != nil {
		result.Reason = err.Error()
	} else {
		result.SessionResume = method != ""
		result.SessionResumeMethod = method
	}
	// The runner's own report of its effective configuration fills only what the
	// live session did not advertise. A failure here is not a probe failure.
	if discoverer, ok := harness.AdapterFor(p.ID).(harness.ConfigDiscoverer); ok {
		discoverCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		if raw, captureErr := d.runtime.CaptureOutput(discoverCtx, p, discoverer.ConfigCommand(p)); captureErr == nil {
			harness.FillFromLocalConfig(&result, discoverer.ParseDiscoveredConfig(raw))
		}
		stop()
	}
	return result, err
}

func (d *Driver) RunTurn(ctx context.Context, p domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	if sink == nil || !filepath.IsAbs(req.WorkspacePath) {
		return domain.TurnResult{Quiescent: true}, domain.NewError(domain.ErrCodeInvalidRequest, "ACP requires an absolute workspace path and sink")
	}
	p.Args = slices.Clone(p.Args)
	harness.ApplyProviderTurnOptions(req, &p)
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
		mcpServers, mcpDiagnostics := buildMCPServers(p.Capabilities, init.AgentCapabilities, req.Session)
		for _, diagnostic := range mcpDiagnostics {
			if err := sink.Emit(ctx, domain.TurnEvent{Kind: "notice", Summary: diagnostic}); err != nil {
				return result, err
			}
		}
		id := sdk.SessionId(req.ResumeSessionID)
		confirmed := id == ""
		var configOptions []sdk.SessionConfigOption
		switch {
		case id == "":
			sess, err := openSessionWithAuth(ctx, conn, p, init, req.WorkspacePath, mcpServers, 15*time.Second)
			if err != nil || sess.SessionId == "" {
				return result, protocolError("could not start a session. Check the runner configuration. No prompt was sent.", err)
			}
			id = sess.SessionId
			configOptions = sess.ConfigOptions
		case method == methodResume:
			var reply *sdk.ResumeSessionResponse
			reply, err = sdk.SendRequest[*sdk.ResumeSessionResponse](conn, ctx, sdk.AgentMethodSessionResume, sdk.ResumeSessionRequest{
				Cwd: req.WorkspacePath, SessionId: id, McpServers: mcpServers,
			})
			if err != nil && isAuthRequired(err) && len(init.AuthMethods) > 0 && authenticateSession(ctx, conn, p, init.AuthMethods) {
				reply, err = sdk.SendRequest[*sdk.ResumeSessionResponse](conn, ctx, sdk.AgentMethodSessionResume, sdk.ResumeSessionRequest{
					Cwd: req.WorkspacePath, SessionId: id, McpServers: mcpServers,
				})
			}
			confirmed = reply != nil
			if reply != nil {
				configOptions = reply.ConfigOptions
			}
		case method == methodLoad:
			var reply *sdk.LoadSessionResponse
			reply, err = sdk.SendRequest[*sdk.LoadSessionResponse](conn, ctx, sdk.AgentMethodSessionLoad, sdk.LoadSessionRequest{
				Cwd: req.WorkspacePath, SessionId: id, McpServers: nonNilMCPServers(mcpServers),
			})
			if err != nil && isAuthRequired(err) && len(init.AuthMethods) > 0 && authenticateSession(ctx, conn, p, init.AuthMethods) {
				reply, err = sdk.SendRequest[*sdk.LoadSessionResponse](conn, ctx, sdk.AgentMethodSessionLoad, sdk.LoadSessionRequest{
					Cwd: req.WorkspacePath, SessionId: id, McpServers: nonNilMCPServers(mcpServers),
				})
			}
			confirmed = reply != nil
			if reply != nil {
				configOptions = reply.ConfigOptions
			}
		case !p.Capabilities.SessionResume:
			return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP session continuation is disabled. Enable it in the runner profile or start a new session. No prompt was sent.")
		default:
			return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "ACP runner advertised neither session/resume nor session/load. Check the runner configuration or start a new session. No prompt was sent.")
		}
		if err != nil || !confirmed {
			return result, protocolError("could not restore the session. Check the runner's session storage or start a new session. No prompt was sent.", err)
		}
		if err := applySessionConfig(ctx, conn, id, configOptions, req); err != nil {
			return result, err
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
		promptRequest := sdk.PromptRequest{
			SessionId: id, Prompt: []sdk.ContentBlock{sdk.TextBlock(harness.PromptInstruction(p.Capabilities, req))},
		}
		if req.DiscardUnfinishedTurn && p.Capabilities.DiscardUnfinishedTurn {
			promptRequest.Meta = map[string]any{discardUnfinishedTurnMetaKey: true}
		}
		prompt, err := sdk.SendRequest[sdk.PromptResponse](conn, ctx, sdk.AgentMethodSessionPrompt, promptRequest)
		if ctx.Err() != nil {
			return result, context.Cause(ctx)
		}
		result.StopReason = string(prompt.StopReason)
		if events.Err() != nil {
			cancelled = true
			return result, h.finishReplies(ctx, conn.Done(), nil)
		}
		if err != nil {
			return result, promptError(err)
		}
		return result, nil
	})
	if cancelled || res.StopReason == string(sdk.StopReasonCancelled) {
		err = errors.Join(context.Canceled, err)
	}
	return res, err
}
