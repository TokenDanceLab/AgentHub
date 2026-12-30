// Package proc owns process lifetime, stdio and the child environment boundary.
package proc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const (
	defaultGrace = 2 * time.Second
	drainBudget  = 5 * time.Second
)

var _ domain.ProcessSupervisor = (*Supervisor)(nil)
var _ domain.SupervisorFactory = NewSupervisor

// Supervisor owns one process tree. The waiter starts at handoff so callers
// can time out, cancel and wait again without ever reaping the root twice.
type Supervisor struct {
	mu             sync.Mutex
	tree           *processTree
	scope          string
	grace          time.Duration
	stdin, stdout  *os.File
	stderr         *stderrLog
	done           chan struct{}
	closed, forced bool
	exit           domain.ProcExit
	err            error
}

func NewSupervisor() domain.ProcessSupervisor { return &Supervisor{} }

func (s *Supervisor) ScopeJSON() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scope
}

func (s *Supervisor) Start(ctx context.Context, spec domain.ProcSpec) (domain.ProcStreams, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var streams domain.ProcStreams
	if s.closed || s.tree != nil {
		return streams, errors.New("supervisor already used")
	}
	if err := ctx.Err(); err != nil {
		return streams, err
	}
	if spec.Env == nil {
		env, err := SanitizeEnv(os.Environ(), nil, nil)
		if err != nil {
			return streams, err
		}
		spec.Env = env
	}
	secrets, err := processSecrets(spec.Env)
	if err != nil {
		return streams, err
	}

	var pipes [3][2]*os.File
	defer func() {
		for _, pair := range pipes {
			for _, file := range pair {
				if file != nil {
					_ = file.Close()
				}
			}
		}
	}()
	for i := range pipes {
		pipes[i][0], pipes[i][1], err = os.Pipe()
		if err != nil {
			return streams, err
		}
	}
	// #nosec G204 -- executable and argv come from the selected profile or check, without shell interpolation.
	cmd := exec.Command(spec.Executable, spec.Args...)
	cmd.Dir, cmd.Env = spec.Dir, spec.Env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = pipes[0][0], pipes[1][1], pipes[2][1]
	started := time.Now().UnixMilli()
	tree, err := startTree(cmd)
	if err != nil {
		return streams, err
	}
	s.tree = tree
	s.stdin, s.stdout = pipes[0][1], pipes[1][0]
	stderrPipe := pipes[2][0]
	pipes[0][1], pipes[1][0], pipes[2][0] = nil, nil, nil
	s.stderr = drainStderr(stderrPipe, secrets)
	s.grace = spec.Grace
	if s.grace <= 0 {
		s.grace = defaultGrace
	}
	pid := cmd.Process.Pid
	scope := processScope{Platform: runtime.GOOS, PID: pid, PGID: pid, StartedAt: started, Identity: processIdentity(pid)}
	data, _ := json.Marshal(scope)
	s.scope = string(data)
	s.done = make(chan struct{})
	go s.reap(cmd, stderrPipe)
	if ctx.Done() != nil {
		go func() {
			select {
			case <-ctx.Done():
				_ = s.Cancel(context.WithoutCancel(ctx))
			case <-s.done:
			}
		}()
	}
	return domain.ProcStreams{Stdin: s.stdin, Stdout: s.stdout, Stderr: s.stderr}, nil
}

func unconfirmed(err error) error {
	return domain.WrapError(domain.ErrCodeProcessTreeUnconfirmed, "process tree drain unconfirmed", err)
}

func (s *Supervisor) reap(cmd *exec.Cmd, stderrPipe *os.File) {
	err := cmd.Wait()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		err = nil // Nonzero status is a result.
	}
	exit := domain.ProcExit{Code: -1}
	if state := cmd.ProcessState; state != nil {
		exit.Code = state.ExitCode()
		exit.Signal = exitSignal(state)
	}
	treeErr := s.tree.wait()
	if treeErr != nil {
		// Make one last cleanup attempt while this scope is still current.
		// A successful signal cannot replace the missing drain proof.
		treeErr = errors.Join(treeErr, s.ForceKill())
	}
	err = errors.Join(err, treeErr)
	if err != nil {
		_ = stderrPipe.Close()
		err = unconfirmed(err)
	}
	// Detached processes outside a Unix group may still hold the write end.
	timer := time.AfterFunc(drainBudget, func() { _ = stderrPipe.Close() })
	exit.StderrTail = s.stderr.tail()
	if !timer.Stop() && err == nil {
		err = unconfirmed(errors.New("stderr still open after tree exit"))
	}
	_ = s.stdin.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	exit.Forced = s.forced
	s.exit, s.err = exit, err
	close(s.done)
}

func (s *Supervisor) finished() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *Supervisor) Cancel(ctx context.Context) error {
	s.mu.Lock()
	if s.tree == nil || s.finished() {
		s.mu.Unlock()
		return nil
	}
	err := s.tree.terminate()
	s.mu.Unlock()
	_ = s.stdin.Close()
	if err != nil {
		return errors.Join(err, s.ForceKill())
	}
	timer := time.NewTimer(s.grace)
	defer timer.Stop()
	select {
	case <-s.done:
		return s.err
	case <-ctx.Done():
		return errors.Join(ctx.Err(), s.ForceKill())
	case <-timer.C:
		return s.ForceKill()
	}
}

func (s *Supervisor) ForceKill() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tree == nil || s.finished() || s.forced {
		return nil
	}
	if err := s.tree.kill(); err != nil {
		return unconfirmed(err)
	}
	s.forced = true
	return nil
}

func (s *Supervisor) WaitQuiescent(ctx context.Context) (domain.ProcExit, error) {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done == nil {
		return domain.ProcExit{}, unconfirmed(errors.New("process not started"))
	}
	select {
	case <-ctx.Done():
		return domain.ProcExit{}, unconfirmed(ctx.Err())
	case <-done:
		return s.exit, s.err
	}
}

func (s *Supervisor) Close() error {
	s.mu.Lock()
	s.closed = true
	started := s.tree != nil
	s.mu.Unlock()
	if !started {
		return nil
	}
	err := s.ForceKill()
	_ = s.stdin.Close()
	_ = s.stdout.Close()
	_ = s.stderr.Close()
	ctx, cancel := context.WithTimeout(context.Background(), drainBudget)
	defer cancel()
	_, waitErr := s.WaitQuiescent(ctx)
	return errors.Join(err, waitErr)
}
