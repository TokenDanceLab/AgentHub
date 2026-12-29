//go:build windows

package lifecycle

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
	"github.com/TokenDanceLab/AgentHub/pkg/testkit"
)

const (
	windowsJobHelperRoleEnv  = "AGENTHUB_WINDOWS_JOB_TEST_ROLE"
	windowsJobHelperReadyEnv = "AGENTHUB_WINDOWS_JOB_TEST_READY"
	windowsJobHelperModeEnv  = "AGENTHUB_WINDOWS_JOB_TEST_MODE"
	windowsJobHelperRunFlag  = "-test.run=^TestWindowsProcessJobTreeHelper$"
	windowsJobTestTimeout    = 10 * time.Second
	windowsJobHelperTTL      = 15 * time.Second
)

// TestWindowsProcessJobTreeHelper is the direct child/grandchild executable
// used by the regression tests. The listener self-exits after a bounded TTL so
// a failing test can never leave helper processes behind.
func TestWindowsProcessJobTreeHelper(t *testing.T) {
	switch os.Getenv(windowsJobHelperRoleEnv) {
	case "":
		return
	case "spawn":
		runWindowsJobTestParent(t)
	case "listen":
		runWindowsJobTestListener(t)
	default:
		t.Fatalf("unknown helper role %q", os.Getenv(windowsJobHelperRoleEnv))
	}
}

func runWindowsJobTestParent(t *testing.T) {
	t.Helper()
	readEnd, writeEnd, err := os.Pipe()
	if err != nil {
		t.Fatalf("create address pipe: %v", err)
	}
	defer readEnd.Close()

	childEnv := withoutEnvKey(os.Environ(), windowsJobHelperRoleEnv)
	childEnv = append(childEnv, windowsJobHelperRoleEnv+"=listen")
	grandchild := exec.Command(os.Args[0], windowsJobHelperRunFlag)
	grandchild.Env = childEnv
	grandchild.Stdout = writeEnd
	// The grandchild inherits the executor's stderr pipe. Surviving normal
	// parent exit therefore keeps ProcessExecutor.collectAndWaitOutput blocked
	// unless normal exit closes the Job Object and reclaims the tree.
	grandchild.Stderr = os.Stderr
	if err := grandchild.Start(); err != nil {
		_ = writeEnd.Close()
		t.Fatalf("start grandchild listener: %v", err)
	}
	_ = writeEnd.Close()

	address, err := readWindowsJobAddress(readEnd)
	if err != nil {
		t.Fatalf("read grandchild listener address: %v", err)
	}
	if err := os.WriteFile(os.Getenv(windowsJobHelperReadyEnv), []byte(address+"\n"), 0o600); err != nil {
		t.Fatalf("write readiness address: %v", err)
	}

	if os.Getenv(windowsJobHelperModeEnv) == "wait" {
		_ = grandchild.Wait()
	}
}

func runWindowsJobTestListener(t *testing.T) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen on loopback: %v", err)
	}
	defer listener.Close()

	expire := time.AfterFunc(windowsJobHelperTTL, func() { _ = listener.Close() })
	defer expire.Stop()
	if _, err := fmt.Fprintln(os.Stdout, listener.Addr().String()); err != nil {
		t.Fatalf("publish listener address: %v", err)
	}
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
	}
}

func readWindowsJobAddress(reader *os.File) (string, error) {
	type result struct {
		address string
		err     error
	}
	resultCh := make(chan result, 1)
	go func() {
		line, err := bufio.NewReader(reader).ReadString('\n')
		resultCh <- result{address: strings.TrimSpace(line), err: err}
	}()
	select {
	case result := <-resultCh:
		return result.address, result.err
	case <-time.After(windowsJobTestTimeout):
		return "", fmt.Errorf("timed out after %s", windowsJobTestTimeout)
	}
}

func TestProcessExecutorWindowsCancelTerminatesTreeAndReleasesPort(t *testing.T) {
	executor, run, readyPath, eventsCh := newWindowsJobTreeExecutor(t, "wait")
	if err := executor.Start(run, RunProcessContext{}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	address := waitWindowsJobReadyAddress(t, readyPath)

	if windowsJobLoopbackBindable(address) {
		t.Fatalf("grandchild listener %s should be holding the loopback port before cancellation", address)
	}
	result := executor.Cancel(run.ID)
	if !result.Found || result.Status != "cancelling" {
		t.Fatalf("Cancel result = %#v, want found with cancelling status", result)
	}
	waitWindowsJobTerminalEvent(t, eventsCh, run.ID, "run.cancelled")
	testkit.Eventually(t, windowsJobTestTimeout, func() bool {
		return windowsJobLoopbackBindable(address)
	}, "cancellation should reclaim the grandchild and release its loopback port", func() string {
		return fmt.Sprintf("listener address %s is still occupied", address)
	})
}

func TestProcessExecutorWindowsNormalExitReclaimsDescendants(t *testing.T) {
	executor, run, readyPath, eventsCh := newWindowsJobTreeExecutor(t, "exit")
	if err := executor.Start(run, RunProcessContext{}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	address := waitWindowsJobReadyAddress(t, readyPath)

	waitWindowsJobTerminalEvent(t, eventsCh, run.ID, "run.finished")
	stored, ok := executor.store.GetRun(run.ID)
	if !ok || stored.Status != "finished" {
		t.Fatalf("stored run = %#v, found=%v; want finished", stored, ok)
	}
	testkit.Eventually(t, windowsJobTestTimeout, func() bool {
		return windowsJobLoopbackBindable(address)
	}, "normal child exit should close the job and release the grandchild loopback port", func() string {
		return fmt.Sprintf("listener address %s is still occupied", address)
	})
}

func newWindowsJobTreeExecutor(t *testing.T, mode string) (*ProcessExecutor, store.Run, string, <-chan events.EventEnvelope) {
	t.Helper()
	bus := events.NewBus(100)
	runStore := store.New()
	run := newExecutorTestRun(t, runStore)
	_, eventsCh, _ := bus.Subscribe(100)
	readyPath := filepath.Join(t.TempDir(), "listener-address.txt")

	env := withoutEnvKey(os.Environ(), windowsJobHelperRoleEnv)
	env = append(env,
		windowsJobHelperRoleEnv+"=spawn",
		windowsJobHelperReadyEnv+"="+readyPath,
		windowsJobHelperModeEnv+"="+mode,
	)
	executor, err := NewProcessExecutor(bus, runStore, ProcessExecutorConfig{
		Command:              os.Args[0],
		Args:                 []string{windowsJobHelperRunFlag},
		Env:                  env,
		RunTimeout:           30 * time.Second,
		ShutdownGracePeriod:  100 * time.Millisecond,
		ShutdownForceTimeout: 100 * time.Millisecond,
	}, nil, nil)
	if err != nil {
		t.Fatalf("NewProcessExecutor: %v", err)
	}
	executor.faultEscalationCfg = FaultEscalationConfig{Enabled: false}
	cleanupTestExecutor(t, executor)
	return executor, run, readyPath, eventsCh
}

func waitWindowsJobReadyAddress(t *testing.T, path string) string {
	t.Helper()
	var address string
	var lastErr error
	testkit.Eventually(t, windowsJobTestTimeout, func() bool {
		data, err := os.ReadFile(path)
		if err != nil {
			lastErr = err
			return false
		}
		address = strings.TrimSpace(string(data))
		if _, _, err := net.SplitHostPort(address); err != nil {
			lastErr = err
			return false
		}
		return true
	}, "grandchild loopback listener should publish its address", func() string {
		return fmt.Sprintf("readyPath=%s lastError=%v", path, lastErr)
	})
	return address
}

func waitWindowsJobTerminalEvent(
	t *testing.T,
	eventsCh <-chan events.EventEnvelope,
	runID string,
	wantType string,
) {
	t.Helper()
	var gotType string
	testkit.Eventually(t, windowsJobTestTimeout, func() bool {
		for {
			select {
			case evt, ok := <-eventsCh:
				if !ok {
					return false
				}
				if evt.Scope["runId"] != runID {
					continue
				}
				switch evt.Type {
				case "run.finished", "run.failed", "run.cancelled":
					gotType = evt.Type
					return true
				}
			default:
				return false
			}
		}
	}, "run should reach a terminal event", func() string {
		return fmt.Sprintf("last terminal event=%q, want %q", gotType, wantType)
	})
	if gotType != wantType {
		t.Fatalf("terminal event = %q, want %q", gotType, wantType)
	}
}

func windowsJobLoopbackBindable(address string) bool {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}
