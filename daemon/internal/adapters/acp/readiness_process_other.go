//go:build !windows

package acp

import "os/exec"

func startReadinessProcess(cmd *exec.Cmd) (waitReleased func(), err error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() {}, nil
}
