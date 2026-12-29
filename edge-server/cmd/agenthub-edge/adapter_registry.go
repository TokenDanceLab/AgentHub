package main

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/agenthub/edge-server/internal/adapters"
	"github.com/agenthub/edge-server/internal/httpserver"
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
	case runnerProfileClaudeCode:
		if strings.TrimSpace(cfg.RunnerCommand) == "" {
			cfg.RunnerCommand = cfg.ClaudeCodePath
		}
		if cfg.AgentDefault == "" {
			cfg.AgentDefault = "claude-acp"
		}
	case runnerProfileCodex:
		// ACP-only profile: never point the legacy process path at the claude
		// binary (copy-paste regression from the ACP cutover). AgentDefault
		// alone selects codex-acp.
		if cfg.AgentDefault == "" {
			cfg.AgentDefault = "codex-acp"
		}
	case runnerProfileOpenCode:
		// ACP-only profile; see codex comment above.
		if cfg.AgentDefault == "" {
			cfg.AgentDefault = "opencode-acp"
		}
	default:
		return fmt.Errorf("unknown --runner-profile %q; supported values: agenthub-runner-mock, claude-code, codex, opencode", cfg.RunnerProfile)
	}
	return nil
}

func buildAdapterRegistry(cfg config) *adapters.Registry {
	return httpserver.BuildAdapterRegistry(httpserver.AdapterConfig{
		DeviceMode:       cfg.DeviceCredential != nil,
		ClaudeCodePath:   cfg.ClaudeCodePath,
		ClaudeACPPath:    cfg.ClaudeACPPath,
		CodexACPPath:     cfg.CodexACPPath,
		OpencodeACPPath:  cfg.OpencodeACPPath,
		RuntimeManifests: cfg.RuntimeManifests,
		AgentDefault:     cfg.AgentDefault,
		AgentModel:       cfg.AgentModel,
		OpenAIAPIKey:     cfg.OpenAISDKPath,
		AnthropicAPIKey:  cfg.AnthropicSDKPath,
	})
}
