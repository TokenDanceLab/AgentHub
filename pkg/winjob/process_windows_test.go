//go:build windows

package winjob

import (
	"os/exec"
	"testing"
)

func TestStartAndWaitQuiescent(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/C", "exit", "0")
	proc, err := Start(cmd)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if proc.OSProcess() == nil {
		t.Fatal("OSProcess returned nil")
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("cmd.Wait: %v", err)
	}
	if err := proc.WaitQuiescent(); err != nil {
		t.Fatalf("WaitQuiescent: %v", err)
	}
}
