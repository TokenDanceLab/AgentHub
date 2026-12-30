//go:build !windows

package lifecycle

import (
	"os"
	"os/exec"
	"syscall"
)

// managedProcess owns the OS resources associated with a started process tree.
// Unix tracks the process group through pid, so no extra kernel handle is
// required.
type managedProcess struct {
	process *os.Process
}

func (p *managedProcess) osProcess() *os.Process {
	if p == nil {
		return nil
	}
	return p.process
}

func startManagedProcess(cmd *exec.Cmd) (*managedProcess, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &managedProcess{process: cmd.Process}, nil
}

// waitProcessTreeReleased is a no-op on Unix because the process group has no
// owned kernel handle that must be closed after the root exits.
func (p *managedProcess) waitProcessTreeReleased() {}

// waitAfterForceKill preserves the Unix cancel path's best-effort wait after
// SIGKILL. The run goroutine still owns Cmd.Wait for normal completion.
func (p *managedProcess) waitAfterForceKill() error {
	_, err := p.process.Wait()
	return err
}

// setResourceLimits applies OS-level resource limits to a child process.
// On Unix, this sets process group isolation so the child and its descendants
// share a process group that can be terminated together via negative PID.
func setResourceLimits(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// signalProcessGraceful sends SIGTERM to the child's process group so
// grandchildren started by the agent also receive the signal. Falls back
// to signaling the direct child if group delivery fails.
func signalProcessGraceful(proc *managedProcess) error {
	process := proc.osProcess()
	if process == nil {
		return nil
	}
	if err := syscall.Kill(-process.Pid, syscall.SIGTERM); err != nil {
		return process.Signal(syscall.SIGTERM)
	}
	return nil
}

// killProcessTree sends SIGKILL to the child's process group so orphaned
// grandchildren cannot outlive the run. Falls back to killing the direct
// child if group delivery fails.
func killProcessTree(proc *managedProcess) error {
	process := proc.osProcess()
	if process == nil {
		return nil
	}
	if err := syscall.Kill(-process.Pid, syscall.SIGKILL); err != nil {
		return process.Kill()
	}
	return nil
}
