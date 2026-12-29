//go:build windows

package host

import (
	"os/exec"
	"syscall"
)

// hideConsoleWindow suppresses the console popup on Windows when spawning
// read-only helper processes (CLI --version probes).
func hideConsoleWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
