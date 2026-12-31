//go:build !windows

package gitadapter

import "os/exec"

func hideWindow(*exec.Cmd) {}
