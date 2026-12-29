package httpserver

import (
	"log/slog"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters/acp"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters/sdk"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/edgehttp"
)

// AdapterConfig is shared by standalone and embedded Edge. SDKs are opt-in:
// use an explicit key or "env" to enable a provider.
type AdapterConfig struct {
	DeviceMode       bool
	ClaudeACPPath    string
	CodexACPPath     string
	OpencodeACPPath  string
	AgentDefault     string
	AgentModel       string
	OpenAIAPIKey     string
	OpenAIBaseURL    string
	AnthropicAPIKey  string
	AnthropicBaseURL string
}

// BuildAdapterRegistry assembles the execution adapters and role defaults.
func BuildAdapterRegistry(cfg AdapterConfig) *adapters.Registry {
	reg := adapters.NewRegistry()
	if cfg.DeviceMode {
		registerSDKAdapters(reg, cfg)
		reg.SetDefault("default", "openai-sdk")
		return reg
	}

	for _, profile := range acp.Profiles(cfg.ClaudeACPPath, cfg.CodexACPPath, cfg.OpencodeACPPath, cfg.AgentModel) {
		registerAdapter(reg, acp.NewAcpAdapterConfig(profile))
	}
	registerSDKAdapters(reg, cfg)

	if cfg.AgentDefault != "" {
		reg.SetDefault("default", cfg.AgentDefault)
	}

	return reg
}

// Each provider reuses its own redirect-refusing client across streaming requests.
func registerSDKAdapters(reg *adapters.Registry, cfg AdapterConfig) {
	if cfg.AnthropicAPIKey != "" {
		registerAdapter(reg, sdk.NewAnthropicSDKAdapter(cfg.AnthropicAPIKey, cfg.AgentModel, cfg.AnthropicBaseURL, edgehttp.NewClient(sdk.AnthropicHTTPTimeout)))
	}
	if cfg.OpenAIAPIKey != "" {
		registerAdapter(reg, sdk.NewOpenAISDKAdapter(cfg.OpenAIAPIKey, cfg.AgentModel, cfg.OpenAIBaseURL, edgehttp.NewClient(sdk.OpenAIHTTPTimeout)))
	}
}

func registerAdapter(reg *adapters.Registry, a adapters.AgentAdapter) {
	if err := reg.Register(a); err != nil {
		slog.Warn("failed to register adapter", "id", a.Metadata().ID, "err", err)
		return
	}
	slog.Info("registered adapter", "id", a.Metadata().ID, "available", a.Available())
}
