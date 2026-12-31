//go:build windows

package winjob

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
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

func TestSetResourceLimitsHidesConsoleWindow(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/C", "exit", "0")
	setResourceLimits(cmd)
	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr must be initialized")
	}
	want := uint32(windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW)
	if cmd.SysProcAttr.CreationFlags&want != want {
		t.Fatalf("CreationFlags = 0x%x, want flags 0x%x set", cmd.SysProcAttr.CreationFlags, want)
	}
}
