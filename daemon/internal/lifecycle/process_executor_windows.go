//go:build windows

package lifecycle

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// managedProcess keeps the process and Job Object handles paired for the
// lifetime of one subprocess tree. The job is configured with
// KILL_ON_JOB_CLOSE as an abrupt-close safety net; normal and cancelled exits
// also wait for the job's active-process count to reach zero before closing it.
type managedProcess struct {
	process       *os.Process
	processHandle windows.Handle
	job           windows.Handle

	mu           sync.Mutex
	treeReleased chan struct{}
}

const (
	jobActiveProcessDrainTimeout = 5 * time.Second
	jobActiveProcessPollInterval = 10 * time.Millisecond
)

// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION from winnt.h. x/sys/windows exposes
// the information class but not this struct.
type jobObjectBasicAccountingInformation struct {
	Times                    [4]int64
	TotalPageFaultCount      uint32
	TotalProcesses           uint32
	ActiveProcesses          uint32
	TotalTerminatedProcesses uint32
}

func (p *managedProcess) osProcess() *os.Process {
	if p == nil {
		return nil
	}
	return p.process
}

// waitProcessTreeReleased waits until the exit watcher observes zero active
// job processes and closes all owned kernel handles. Callers still own process
// reaping through exec.Cmd.Wait.
func (p *managedProcess) waitProcessTreeReleased() {
	if p == nil || p.treeReleased == nil {
		return
	}
	<-p.treeReleased
}

// waitAfterForceKill waits for the exit watcher without issuing a second
// os.Process.Wait that could steal the run goroutine's Cmd.Wait.
func (p *managedProcess) waitAfterForceKill() error {
	p.waitProcessTreeReleased()
	return nil
}

// startManagedProcess starts the command suspended, assigns it to a
// kill-on-close Job Object before any instruction runs, and only then resumes
// its primary thread. Suspending the process closes the startup race in which
// the child could spawn a grandchild before Job assignment.
func startManagedProcess(cmd *exec.Cmd) (*managedProcess, error) {
	job, err := newKillOnCloseJob()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}

	processHandle, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		cause := fmt.Errorf("open suspended process %d for job assignment: %w", cmd.Process.Pid, err)
		return nil, errors.Join(cause, abortSuspendedStart(cmd, job, 0, false))
	}
	if err := windows.AssignProcessToJobObject(job, processHandle); err != nil {
		cause := fmt.Errorf("assign process %d to job object: %w", cmd.Process.Pid, err)
		return nil, errors.Join(cause, abortSuspendedStart(cmd, job, processHandle, false))
	}
	if err := resumeProcessThreads(cmd.Process.Pid); err != nil {
		cause := fmt.Errorf("resume process %d after job assignment: %w", cmd.Process.Pid, err)
		return nil, errors.Join(cause, abortSuspendedStart(cmd, job, processHandle, true))
	}

	proc := &managedProcess{
		process:       cmd.Process,
		processHandle: processHandle,
		job:           job,
		treeReleased:  make(chan struct{}),
	}
	go proc.watchTreeExit()
	return proc, nil
}

func newKillOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}

	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("configure kill-on-close job object: %w", err)
	}
	return job, nil
}

func abortSuspendedStart(cmd *exec.Cmd, job, processHandle windows.Handle, assigned bool) error {
	var cleanupErr error
	if assigned {
		if err := windows.TerminateJobObject(job, 1); err != nil {
			cleanupErr = fmt.Errorf("terminate job during aborted start: %w", err)
			if processHandle != 0 {
				_ = windows.TerminateProcess(processHandle, 1)
			} else if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		} else if err := waitForJobActiveProcessZero(job); err != nil {
			cleanupErr = err
		}
	} else if processHandle != 0 {
		if err := windows.TerminateProcess(processHandle, 1); err != nil {
			cleanupErr = fmt.Errorf("terminate suspended process: %w", err)
		}
	} else if cmd.Process != nil {
		if err := cmd.Process.Kill(); err != nil {
			cleanupErr = fmt.Errorf("kill suspended process: %w", err)
		}
	}
	if processHandle != 0 {
		_ = windows.CloseHandle(processHandle)
	}
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
	if cmd.Process != nil {
		_ = cmd.Wait()
	}
	return cleanupErr
}

func resumeProcessThreads(pid int) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)

	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	err = windows.Thread32First(snapshot, &entry)
	resumed := 0
	for err == nil {
		if entry.OwnerProcessID == uint32(pid) {
			thread, openErr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
			if openErr != nil {
				return fmt.Errorf("open thread %d: %w", entry.ThreadID, openErr)
			}
			_, resumeErr := windows.ResumeThread(thread)
			closeErr := windows.CloseHandle(thread)
			if resumeErr != nil {
				return fmt.Errorf("resume thread %d: %w", entry.ThreadID, resumeErr)
			}
			if closeErr != nil {
				return fmt.Errorf("close thread handle %d: %w", entry.ThreadID, closeErr)
			}
			resumed++
		}
		err = windows.Thread32Next(snapshot, &entry)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return fmt.Errorf("enumerate process threads: %w", err)
	}
	if resumed == 0 {
		return fmt.Errorf("no suspended threads found for process %d", pid)
	}
	return nil
}

// watchTreeExit terminates descendants after the direct child exits, waits
// until the job reports zero active processes, and only then closes the job
// handle and releases waiters. This is also what unblocks output readers when
// a grandchild inherited stdout or stderr after its parent exited normally.
func (p *managedProcess) watchTreeExit() {
	event, waitErr := windows.WaitForSingleObject(p.processHandle, windows.INFINITE)

	p.mu.Lock()
	var terminateErr error
	if p.job != 0 {
		terminateErr = windows.TerminateJobObject(p.job, 1)
	}
	p.mu.Unlock()

	var zeroErr error
	if terminateErr == nil {
		zeroErr = waitForJobActiveProcessZero(p.job)
	}

	p.mu.Lock()
	if p.processHandle != 0 {
		if err := windows.CloseHandle(p.processHandle); err != nil {
			slog.Debug("process: close process handle failed", "pid", p.process.Pid, "error", err)
		}
		p.processHandle = 0
	}
	jobErr := p.closeJobLocked()
	p.mu.Unlock()

	if waitErr != nil {
		slog.Debug("process: wait for child exit failed", "pid", p.process.Pid, "event", event, "error", waitErr)
	}
	if terminateErr != nil {
		slog.Warn("process: terminate job failed", "pid", p.process.Pid, "error", terminateErr)
	}
	if zeroErr != nil {
		slog.Warn("process: wait for job processes to exit failed", "pid", p.process.Pid, "error", zeroErr)
	}
	if jobErr != nil {
		slog.Debug("process: close job object failed", "pid", p.process.Pid, "error", jobErr)
	}
	close(p.treeReleased)
}

func waitForJobActiveProcessZero(job windows.Handle) error {
	deadline := time.NewTimer(jobActiveProcessDrainTimeout)
	defer deadline.Stop()
	poll := time.NewTicker(jobActiveProcessPollInterval)
	defer poll.Stop()
	var active uint32
	for {
		if err := queryJobActiveProcesses(job, &active); err != nil {
			return err
		}
		if active == 0 {
			return nil
		}
		select {
		case <-deadline.C:
			return fmt.Errorf(
				"job still has %d active processes after %s",
				active,
				jobActiveProcessDrainTimeout,
			)
		case <-poll.C:
		}
	}
}

func queryJobActiveProcesses(job windows.Handle, active *uint32) error {
	var info jobObjectBasicAccountingInformation
	if err := windows.QueryInformationJobObject(
		job,
		windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		nil,
	); err != nil {
		return fmt.Errorf("query job accounting: %w", err)
	}
	*active = info.ActiveProcesses
	return nil
}

func (p *managedProcess) closeJobLocked() error {
	if p.job == 0 {
		return nil
	}
	err := windows.CloseHandle(p.job)
	p.job = 0
	return err
}

// killProcessTree terminates every process assigned to the job. The exit
// watcher owns closing the job handle and waits for active-process-zero before
// releasing the tree.
func killProcessTree(proc *managedProcess) error {
	if proc == nil {
		return nil
	}
	proc.mu.Lock()
	defer proc.mu.Unlock()
	if proc.job == 0 {
		return nil
	}
	if err := windows.TerminateJobObject(proc.job, 1); err != nil {
		if killErr := proc.process.Kill(); killErr != nil {
			return errors.Join(err, killErr)
		}
		return err
	}
	return nil
}

// setResourceLimits applies OS-level resource limits to a child process.
// On Windows, the child starts suspended in its own process group. The job
// assignment and thread resume happen in startManagedProcess before the child
// can execute or spawn descendants.
func setResourceLimits(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_SUSPENDED
}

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
