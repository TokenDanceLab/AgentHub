//go:build windows

package proc

import (
	"os"
	"os/exec"

	"github.com/TokenDanceLab/AgentHub/pkg/winjob"
)

type processTree struct{ job *winjob.Process }

func startTree(cmd *exec.Cmd) (*processTree, error) {
	job, err := winjob.Start(cmd)
	if err != nil {
		return nil, err
	}
	return &processTree{job: job}, nil
}

func (p *processTree) terminate() error  { return nil } // stdin EOF is the cooperative request
func (p *processTree) kill() error       { return p.job.Kill() }
func (p *processTree) wait() error       { return p.job.WaitQuiescent() }
func exitSignal(*os.ProcessState) string { return "" }
