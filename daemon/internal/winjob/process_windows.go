//go:build windows

// Package winjob preserves legacy daemon imports while delegating to pkg/winjob.
package winjob

import (
	"os/exec"

	shared "github.com/TokenDanceLab/AgentHub/pkg/winjob"
)

type Process = shared.Process

func Start(cmd *exec.Cmd) (*Process, error) {
	return shared.Start(cmd)
}
