//go:build unix

package proc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func openCount(t *testing.T) int {
	files, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

func TestInspectorUnixDrainsOnlyMatchingGroup(t *testing.T) {
	s, _ := startHelper(t, "grace", 0)
	raw := s.(*Supervisor).ScopeJSON()
	var scope processScope
	if err := json.Unmarshal([]byte(raw), &scope); err != nil {
		t.Fatal(err)
	}
	scope.Identity = "stale"
	stale, err := json.Marshal(scope)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := NewInspector().InspectAndDrain(t.Context(), string(stale))
	if err != nil || proof.Empty || proof.ReasonCode != domain.ErrCodeProcessTreeUnconfirmed {
		t.Fatalf("stale %+v: %v", proof, err)
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return
	}
	proof, err = NewInspector().InspectAndDrain(t.Context(), raw)
	if err != nil || !proof.Empty {
		t.Fatalf("matching %+v: %v", proof, err)
	}
	exit, err := s.WaitQuiescent(t.Context())
	if err != nil || exit.Signal != "killed" {
		t.Fatalf("escalation %+v: %v", exit, err)
	}
}

const groupFlag = "-test.run=^TestGroupHelper$"

func TestGroupHelper(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "--" {
		return
	}
	switch os.Args[len(os.Args)-1] {
	case "leader":
		signal.Ignore(syscall.SIGTERM)
		// #nosec G204 -- re-exec the test binary with a fixed helper role.
		child := exec.Command(os.Args[0], groupFlag, "--", "member")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
	case "member":
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		defer signal.Stop(term)
		_, _ = fmt.Fprintln(os.Stdout, "ready")
		select {
		case <-term:
			_, _ = fmt.Fprintln(os.Stderr, "member received TERM")
		case <-time.After(10 * time.Second):
			t.Fatal("no group signal")
		}
	}
}

func TestCancelSignalsGroupMember(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s := NewSupervisor()
	defer func() { _ = s.Close() }()
	streams, err := s.Start(ctx, domain.ProcSpec{Executable: os.Args[0], Args: []string{groupFlag, "--", "leader"}, Grace: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(streams.Stdout).ReadString('\n')
	if err != nil || line != "ready\n" {
		t.Fatalf("member readiness %q: %v", line, err)
	}
	if err := s.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	exit, err := s.WaitQuiescent(ctx)
	if err != nil || exit.Code != 0 || exit.Forced || exit.StderrTail != "member received TERM\n" {
		t.Fatalf("group exit %+v: %v", exit, err)
	}
}
