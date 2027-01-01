package main

import (
	"path/filepath"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/app"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/eventbus"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness/acp"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness/cli"
	"github.com/TokenDanceLab/AgentHub/engine/internal/workspace"
)

type checkTemplate = app.CheckTemplate
type engineServiceOptions = app.ServiceOptions
type engineService = app.Service

func newEngineService(opts engineServiceOptions, dataDir ...string) (*engineService, error) {
	if opts.Workspace == nil {
		opts.Workspace = workspace.New(workspace.Config{})
	}
	if opts.Events == nil {
		opts.Events = eventbus.New()
	}
	if opts.Harnesses == nil && len(opts.DriverFactories) == 0 {
		opts.DriverFactories = []app.DriverFactory{
			func(sup domain.SupervisorFactory, env harness.EnvBuilder) domain.HarnessDriver {
				return acp.NewDriver(sup, env)
			},
			func(sup domain.SupervisorFactory, env harness.EnvBuilder) domain.HarnessDriver {
				return cli.NewDriver(sup, env)
			},
		}
	}
	if len(dataDir) > 0 {
		if dir := strings.TrimSpace(dataDir[0]); dir != "" {
			if opts.ProbeCachePath == "" {
				opts.ProbeCachePath = filepath.Join(dir, harness.ProbeCacheFile)
			}
			if opts.DataDir == "" {
				opts.DataDir = dir
			}
		}
	}
	return app.NewService(opts)
}
