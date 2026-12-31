//go:build !windows

package embedded

import "os/exec"

func hideWindow(*exec.Cmd) {}
