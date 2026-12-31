//go:build !windows

package worktree

import "os/exec"

func hideWindow(*exec.Cmd) {}
