//go:build windows

package proc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func openCount(t *testing.T) int {
	var count uint32
	get := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount")
	ok, _, err := get.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&count)))
	if ok == 0 {
		t.Fatal(err)
	}
	return int(count)
}

const hostDeathFlag = "-test.run=^TestHostDeathHelper$"

type readiness struct {
	Grandchild uint32
	Address    string
	Scope      string
}

func lockByte(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}

func TestHostDeathHelper(t *testing.T) {
	args := os.Args
	if len(args) < 4 || args[len(args)-3] != "--" {
		return
	}
	role, path := args[len(args)-2], args[len(args)-1]
	expire := time.AfterFunc(20*time.Second, func() { os.Exit(11) })
	defer expire.Stop()
	var ready readiness
	switch role {
	case "host":
		s := NewSupervisor()
		defer func() { _ = s.Close() }()
		streams, err := s.Start(t.Context(), domain.ProcSpec{Executable: args[0], Args: []string{hostDeathFlag, "--", "child", path}})
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(streams.Stdout).Decode(&ready); err != nil {
			t.Fatal(err)
		}
		ready.Scope = s.(*Supervisor).ScopeJSON()
		if err := json.NewEncoder(os.Stdout).Encode(ready); err != nil {
			t.Fatal(err)
		}
		_, _ = s.WaitQuiescent(t.Context())
	case "child":
		// #nosec G204 -- re-exec this test with a fixed role and the fixture path.
		grandchild := exec.Command(args[0], hostDeathFlag, "--", "grandchild", path)
		grandchild.Stdout, grandchild.Stderr = os.Stdout, os.Stderr
		if err := grandchild.Run(); err != nil {
			t.Fatal(err)
		}
	case "grandchild":
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := lockByte(f); err != nil {
			t.Fatal(err)
		}
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = listener.Close() }()
		if _, err := os.Stderr.WriteString("grandchild ready\n"); err != nil {
			t.Fatal(err)
		}
		ready.Grandchild = windows.GetCurrentProcessId()
		ready.Address = listener.Addr().String()
		if err := json.NewEncoder(os.Stdout).Encode(ready); err != nil {
			t.Fatal(err)
		}
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}
}

func TestHostDeathReclaimsGrandchildPortAndLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "held.lock")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	// #nosec G204 -- re-exec this test binary, with a test-owned temporary file.
	host := exec.CommandContext(ctx, os.Args[0], hostDeathFlag, "--", "host", path)
	host.Stderr = os.Stderr
	output, err := host.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if host.ProcessState == nil {
			_ = host.Process.Kill()
			_ = host.Wait()
		}
	}()
	var ready readiness
	if err := json.NewDecoder(output).Decode(&ready); err != nil {
		t.Fatalf("host readiness: %v", err)
	}
	grandchild, err := windows.OpenProcess(windows.SYNCHRONIZE, false, ready.Grandchild)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(grandchild) }()
	if state, err := windows.WaitForSingleObject(grandchild, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("grandchild not alive: %d %v", state, err)
	}
	if listener, err := net.Listen("tcp4", ready.Address); err == nil {
		_ = listener.Close()
		t.Fatal("grandchild did not hold port")
	}
	if err := lockByte(f); !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		t.Fatalf("expected conflicting lock: %v", err)
	}
	inspector := NewInspector()
	proof, err := inspector.InspectAndDrain(ctx, ready.Scope)
	if err != nil || proof.Empty || proof.ReasonCode != domain.ErrCodeProcessTreeUnconfirmed {
		t.Fatalf("live scope %+v: %v", proof, err)
	}

	start := time.Now()
	deadline, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	pid := strconv.Itoa(host.Process.Pid)
	// #nosec G204 -- target only the host created above, without /T.
	kill := exec.CommandContext(deadline, "taskkill.exe", "/F", "/PID", pid)
	if msg, err := kill.CombinedOutput(); err != nil {
		t.Fatalf("taskkill: %s: %v", msg, err)
	}
	if err := host.Wait(); err == nil {
		t.Fatal("host exited successfully before taskkill")
	}
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		state, err := windows.WaitForSingleObject(grandchild, 0)
		if err != nil {
			t.Fatal(err)
		}
		proof, err = inspector.InspectAndDrain(deadline, ready.Scope)
		if err != nil {
			t.Fatal(err)
		}
		if state == windows.WAIT_OBJECT_0 && proof.Empty {
			listener, err := net.Listen("tcp4", ready.Address)
			if err == nil {
				_ = listener.Close()
				if lockByte(f) == nil {
					if deadline.Err() != nil {
						t.Fatal(deadline.Err())
					}
					t.Logf("taskkill /F /PID %s: grandchild %d exited, %s rebound, lock reacquired, scope empty in %s", pid, ready.Grandchild, ready.Address, time.Since(start))
					return
				}
			}
		}
		select {
		case <-deadline.Done():
			t.Fatalf("host death exceeded 5s: grandchild state=%d scope=%+v", state, proof)
		case <-poll.C:
		}
	}
}
