package main

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/httpserver"
)

func applyRunnerProfile(cfg *config) error {
	cfg.RunnerProfile = strings.TrimSpace(cfg.RunnerProfile)
	if cfg.RunnerProfile == "" {
		return nil
	}
	switch cfg.RunnerProfile {
	case runnerProfileAgentHubMock:
		// Mock executor is the default when no runner command is specified.
		// The profile exists for backward compatibility; it no longer sets RunnerCommand.
		if cfg.RunnerCommand == "" && cfg.AgentDefault == "" {
			slog.Debug("using mock executor fallback — no runner command or agent configured")
		}
	case runnerProfileClaudeCode, runnerProfileCodex, runnerProfileOpenCode:
		if cfg.AgentDefault == "" {
			cfg.AgentDefault = strings.TrimSuffix(cfg.RunnerProfile, "-code") + "-acp"
		}
	default:
		return fmt.Errorf("unknown --runner-profile %q; supported values: agenthub-runner-mock, claude-code, codex, opencode", cfg.RunnerProfile)
	}
	return nil
}

func buildAdapterRegistry(cfg config) *adapters.Registry {
	return httpserver.BuildAdapterRegistry(httpserver.AdapterConfig{
		DeviceMode:      cfg.DeviceCredential != nil,
		ClaudeACPPath:   cfg.ClaudeACPPath,
		CodexACPPath:    cfg.CodexACPPath,
		OpencodeACPPath: cfg.OpencodeACPPath,
		AgentDefault:    cfg.AgentDefault,
		AgentModel:      cfg.AgentModel,
		OpenAIAPIKey:    cfg.OpenAISDKPath,
		AnthropicAPIKey: cfg.AnthropicSDKPath,
	})
}
