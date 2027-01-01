package harness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type EnvBuilder func(authKeys []string) ([]string, error)

// PromptInstruction prepends the engine-injected skill context for drivers
// that do not declare native skill support. Native-skill runners receive the
// original instruction with its $skill tokens untouched.
func PromptInstruction(caps domain.HarnessCapabilities, req domain.TurnRequest) string {
	if caps.NativeSkills || req.Session == nil || req.Session.SkillPromptPrefix == "" {
		return req.Instruction
	}
	return req.Session.SkillPromptPrefix + "\n\n" + req.Instruction
}

// Runtime handles ownership and cleanup identically for all stdio protocols.
// Only the injected supervisor starts processes and proves tree quiescence.
type Runtime struct {
	Factory    domain.SupervisorFactory
	EnvBuilder EnvBuilder
	active     sync.Map // RunIdentity -> context.CancelFunc
}

func (r *Runtime) Cancel(_ context.Context, owner domain.RunIdentity) error {
	if value, ok := r.active.Load(owner); ok {
		value.(context.CancelFunc)()
	}
	return nil
}

type Exchange func(context.Context, domain.ProcStreams) (domain.TurnResult, error)

func (r *Runtime) Run(ctx context.Context, p domain.HarnessProfile, req domain.TurnRequest, exchange Exchange) (domain.TurnResult, error) {
	result := domain.TurnResult{Quiescent: true}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	exe, args, err := ResolveCommand(p.Executable, p.Args)
	if err != nil {
		return result, err
	}
	if r.Factory == nil || r.EnvBuilder == nil {
		return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "missing process supervisor or environment builder")
	}
	env, err := r.EnvBuilder(p.AuthEnvKeys)
	if err != nil {
		return result, err
	}
	// A nil exec.Cmd.Env would inherit host credentials.
	if env == nil {
		env = []string{}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if _, busy := r.active.LoadOrStore(req.Owner, cancel); busy {
		// Another turn owns this identity; do not claim the owner is quiescent.
		return domain.TurnResult{Quiescent: false}, domain.NewError(domain.ErrCodeThreadBusy, "turn already active")
	}
	defer r.active.Delete(req.Owner)
	supervisor := r.Factory()
	if supervisor == nil {
		return result, domain.NewError(domain.ErrCodeHarnessUnavailable, "missing process supervisor")
	}
	defer func() { _ = supervisor.Close() }()
	// ACP discovery owns a supervisor but has no persisted work/run to attach to.
	scopeID := req.Owner.RunID
	if req.Owner.ThreadID == "" {
		scopeID = ""
	}
	streams, err := supervisor.Start(ctx, domain.ProcSpec{ScopeID: scopeID, Dir: req.WorkspacePath, Executable: exe, Args: args, Env: env, Grace: 2 * time.Second})
	if err != nil {
		if domain.HasCode(err, domain.ErrCodeProcessTreeUnconfirmed) {
			return domain.TurnResult{Quiescent: false}, err
		}
		return result, domain.WrapError(domain.ErrCodeHarnessUnavailable, "harness startup failed", err)
	}
	result.Quiescent = false
	if streams.Stderr != nil {
		defer func() { _ = streams.Stderr.Close() }()
		go func() { _, _ = io.Copy(io.Discard, streams.Stderr) }()
	}
	var closeStdoutOnce sync.Once
	closeStdout := func() {
		closeStdoutOnce.Do(func() {
			if streams.Stdout != nil {
				_ = streams.Stdout.Close()
			}
		})
	}
	defer closeStdout()
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		cleanup, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		if err := supervisor.Cancel(cleanup); err != nil {
			_ = supervisor.ForceKill()
		}
		// After finite cancellation budget, unblock stdout readers if a detached
		// descendant kept the pipe open so execution still reaches WaitQuiescent.
		closeStdout()
	})
	result, err = exchange(ctx, streams)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		cancel()
	}
	_ = streams.Stdin.Close()

	// The turn's cancellation is a reason to drain, not a proof of exit.
	drain, done := context.WithTimeout(context.Background(), 7*time.Second)
	defer done()
	exit, waitErr := supervisor.WaitQuiescent(drain)
	if !stop() {
		<-stopped
	}
	result.ExitCode = exit.Code
	result.Quiescent = waitErr == nil
	if waitErr != nil {
		_ = supervisor.ForceKill()
		return result, errors.Join(domain.WrapError(domain.ErrCodeProcessTreeUnconfirmed, "harness tree not quiescent", waitErr), err)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && (exit.Code != 0 || exit.Signal != "" || exit.Forced) {
		err = fmt.Errorf("harness exited abnormally (code %d)", exit.Code)
	}
	return result, err
}
