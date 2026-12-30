//go:build unix && !linux

package proc

import "syscall"

func processAttrs() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}
