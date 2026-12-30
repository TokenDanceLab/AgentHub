//go:build windows

package acp

import (
	"os/exec"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/winjob"
)

func startReadinessProcess(cmd *exec.Cmd) (waitReleased func(), err error) {
	process, err := winjob.Start(cmd)
	if err != nil {
		return nil, err
	}
	return process.WaitReleased, nil
}
