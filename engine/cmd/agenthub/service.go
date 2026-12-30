package main

import "github.com/TokenDanceLab/AgentHub/engine/internal/app"

type checkTemplate = app.CheckTemplate
type engineServiceOptions = app.ServiceOptions
type engineService = app.Service

func newEngineService(opts engineServiceOptions) (*engineService, error) {
	return app.NewService(opts)
}
