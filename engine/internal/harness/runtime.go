package harness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type EnvBuilder func(authKeys []string) ([]string, error)

var runnerEnvKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// withRunnerEnv merges the fixed environment an adapter declares for its
// runner. Keys must be plain identifiers and values come from built-in code,
// never from user input.
func withRunnerEnv(env []string, harnessID string) []string {
	a := AdapterFor(harnessID)
	provider, ok := a.(RunnerEnvProvider)
	if !ok {
		return env
	}
	extra := provider.RunnerEnv()
	if len(extra) == 0 {
		return env
	}
	out := slices.Clone(env)
	for _, key := range slices.Sorted(maps.Keys(extra)) {
		if !runnerEnvKey.MatchString(key) {
			continue
		}
		kept := out[:0]
		for _, item := range out {
			name, _, found := strings.Cut(item, "=")
			if found && strings.EqualFold(name, key) {
				continue
			}
			kept = append(kept, item)
		}
		out = append(kept, key+"="+extra[key])
	}
	return out
}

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

// Run executes a turn whose runner may not be resolved from the workspace.
func (r *Runtime) Run(ctx context.Context, p domain.HarnessProfile, req domain.TurnRequest, exchange Exchange) (domain.TurnResult, error) {
	return r.run(ctx, p, req, req.WorkspacePath, exchange)
}

// Probe executes a discovery exchange that belongs to no workspace, so only the
// process working directory is excluded from the executable lookup.
func (r *Runtime) Probe(ctx context.Context, p domain.HarnessProfile, req domain.TurnRequest, exchange Exchange) (domain.TurnResult, error) {
	return r.run(ctx, p, req, "", exchange)
}

func (r *Runtime) run(ctx context.Context, p domain.HarnessProfile, req domain.TurnRequest, workspace string, exchange Exchange) (domain.TurnResult, error) {
	result := domain.TurnResult{Quiescent: true}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	exe, args, err := ResolveProfileCommand(p, workspace)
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
	env = withRunnerEnv(env, p.ID)
	parentCtx := ctx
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
	// Runner stderr already passed through the per-process secret filter. Surface
	// it on failure so a crash or invalid launcher configuration reports the
	// actionable diagnostic instead of only a generic protocol error or EOF.
	stderrTail := strings.TrimSpace(strings.ToValidUTF8(exit.StderrTail, "\uFFFD"))
	abnormal := exit.Code != 0 || exit.Signal != "" || exit.Forced
	if err == nil && abnormal {
		if stderrTail != "" {
			err = fmt.Errorf("harness exited abnormally (code %d): %s", exit.Code, stderrTail)
		} else {
			err = fmt.Errorf("harness exited abnormally (code %d)", exit.Code)
		}
	} else if err != nil && parentCtx.Err() == nil && stderrTail != "" {
		if exit.Code != 0 {
			err = fmt.Errorf("%w (exit code %d, stderr: %s)", err, exit.Code, stderrTail)
		} else {
			err = fmt.Errorf("%w (stderr: %s)", err, stderrTail)
		}
	}
	return result, err
}

const maxCapturedOutputBytes = 64 << 10

// CaptureOutput runs a read-only runner subcommand in an empty temporary
// directory with the profile's sanitized environment and returns its bounded
// stdout. A timeout, an abnormal exit or oversized output yields an error, and
// nothing the runner wrote beyond those bytes is surfaced.
func (r *Runtime) CaptureOutput(ctx context.Context, p domain.HarnessProfile, args []string) ([]byte, error) {
	failed := domain.NewError(domain.ErrCodeHarnessUnavailable, "runner configuration discovery failed")
	if r.Factory == nil || r.EnvBuilder == nil {
		return nil, failed
	}
	exe, _, err := ResolveProfileCommand(p, "")
	if err != nil {
		return nil, err
	}
	env, err := r.EnvBuilder(p.AuthEnvKeys)
	if err != nil {
		return nil, err
	}
	if env == nil {
		env = []string{}
	}
	env = withRunnerEnv(env, p.ID)
	dir, err := os.MkdirTemp("", "agenthub-runner-")
	if err != nil {
		return nil, failed
	}
	defer func() { _ = os.RemoveAll(dir) }()
	supervisor := r.Factory()
	if supervisor == nil {
		return nil, failed
	}
	defer func() { _ = supervisor.Close() }()
	streams, err := supervisor.Start(ctx, domain.ProcSpec{Dir: dir, Executable: exe, Args: slices.Clone(args), Env: env, Grace: 2 * time.Second})
	if err != nil {
		return nil, failed
	}
	if streams.Stderr != nil {
		defer func() { _ = streams.Stderr.Close() }()
		go func() { _, _ = io.Copy(io.Discard, streams.Stderr) }()
	}
	if streams.Stdin != nil {
		_ = streams.Stdin.Close()
	}
	var out []byte
	var readErr error
	if streams.Stdout != nil {
		out, readErr = io.ReadAll(io.LimitReader(streams.Stdout, maxCapturedOutputBytes+1))
		_ = streams.Stdout.Close()
	}
	wait, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	exit, waitErr := supervisor.WaitQuiescent(wait)
	if ctx.Err() != nil || readErr != nil || waitErr != nil || len(out) > maxCapturedOutputBytes || exit.Code != 0 || exit.Signal != "" || exit.Forced {
		return nil, failed
	}
	return out, nil
}
