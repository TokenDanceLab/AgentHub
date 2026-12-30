//go:build windows

package lifecycle

import (
	"os"
	"os/exec"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/winjob"
)

// managedProcess keeps the ProcessExecutor's Windows process-tree operations
// thin while sharing the Job Object lifecycle with other Windows callers.
type managedProcess struct {
	*winjob.Process
}

func (p *managedProcess) osProcess() *os.Process {
	if p == nil || p.Process == nil {
		return nil
	}
	return p.Process.OSProcess()
}

// waitProcessTreeReleased waits until the exit watcher observes zero active
// job processes and closes all owned kernel handles. Callers still own process
// reaping through exec.Cmd.Wait.
func (p *managedProcess) waitProcessTreeReleased() {
	if p == nil || p.Process == nil {
		return
	}
	p.Process.WaitReleased()
}

// waitAfterForceKill waits for the exit watcher without issuing a second
// os.Process.Wait that could steal the run goroutine's Cmd.Wait.
func (p *managedProcess) waitAfterForceKill() error {
	p.waitProcessTreeReleased()
	return nil
}

func startManagedProcess(cmd *exec.Cmd) (*managedProcess, error) {
	process, err := winjob.Start(cmd)
	if err != nil {
		return nil, err
	}
	return &managedProcess{Process: process}, nil
}

// setResourceLimits is intentionally a no-op on Windows: winjob.Start owns
// the suspended-start and process-group creation flags so every caller assigns
// the process to its Job Object before the primary thread can execute.
func setResourceLimits(_ *exec.Cmd) {}

// signalProcessGraceful requests a cooperative shutdown. On Windows,
// Process.Signal(os.Interrupt) is not fully supported for arbitrary
// processes and may return an error; the force path then terminates the job.
func signalProcessGraceful(proc *managedProcess) error {
	process := proc.osProcess()
	if process == nil {
		return nil
	}
	return process.Signal(os.Interrupt)
}

// killProcessTree terminates every process assigned to the job. The exit
// watcher owns closing the job handle and waits for active-process-zero before
// releasing the tree.
func killProcessTree(proc *managedProcess) error {
	if proc == nil || proc.Process == nil {
		return nil
	}
	return proc.Process.Kill()
}
