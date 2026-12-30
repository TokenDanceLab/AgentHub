//go:build unix

package proc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

type processTree struct{ pgid int }

func startTree(cmd *exec.Cmd) (*processTree, error) {
	cmd.SysProcAttr = processAttrs()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &processTree{pgid: cmd.Process.Pid}, nil
}

func (p *processTree) signal(sig syscall.Signal) error {
	err := syscall.Kill(-p.pgid, sig)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func (p *processTree) terminate() error { return p.signal(syscall.SIGTERM) }
func (p *processTree) kill() error      { return p.signal(syscall.SIGKILL) }

func (p *processTree) wait() error {
	ctx, cancel := context.WithTimeout(context.Background(), drainBudget)
	defer cancel()
	return p.waitEmpty(ctx)
}

func (p *processTree) waitEmpty(ctx context.Context) error {
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		err := syscall.Kill(-p.pgid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-poll.C:
		}
	}
}

func exitSignal(state *os.ProcessState) string {
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return status.Signal().String()
	}
	return ""
}
