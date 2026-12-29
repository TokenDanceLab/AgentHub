//go:build !windows

package host

import "os/exec"

// hideConsoleWindow is a no-op on non-Windows platforms.
func hideConsoleWindow(*exec.Cmd) {}
