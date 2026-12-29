package httpserver

import (
	"log/slog"

	"github.com/agenthub/edge-server/internal/adapters"
	"github.com/agenthub/edge-server/internal/adapters/claude"
	"github.com/agenthub/edge-server/internal/adapters/codex"
	"github.com/agenthub/edge-server/internal/adapters/opencode"
	"github.com/agenthub/edge-server/internal/adapters/orchestrator"
	"github.com/agenthub/edge-server/internal/adapters/sdk"
	"github.com/agenthub/edge-server/internal/edgehttp"
)

// AdapterConfig is shared by standalone and embedded Edge. SDKs are opt-in:
// use an explicit key or "env" to enable a provider.
type AdapterConfig struct {
	DeviceMode       bool
	ClaudeCodePath   string
	ClaudeACPPath    string
	CodexACPPath     string
	OpencodeACPPath  string
	RuntimeManifests []string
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

	registerClaudeCodeAdapter(reg, cfg)
	registerCodexACPAdapter(reg, cfg)
	registerOpenCodeACPAdapter(reg, cfg)
	registerClaudeACPAdapter(reg, cfg)
	registerManifestAdapters(reg, cfg)
	registerSDKAdapters(reg, cfg)
	registerOrchestratorAdapter(reg, cfg)

	if cfg.AgentDefault != "" {
		reg.SetDefault("default", cfg.AgentDefault)
	}

	return reg
}

// registerClaudeCodeAdapter registers the legacy claude-code NDJSON adapter.
func registerClaudeCodeAdapter(reg *adapters.Registry, cfg AdapterConfig) {
	if cfg.ClaudeCodePath == "" {
		return
	}
	a := claude.NewClaudeCodeAdapter(cfg.ClaudeCodePath, cfg.AgentModel, "")
	if err := reg.Register(a); err != nil {
		slog.Warn("failed to register claude-code adapter", "err", err)
		return
	}
	slog.Info("registered adapter", "id", a.Metadata().ID, "path", cfg.ClaudeCodePath)
}

// registerCodexACPAdapter registers the official codex-acp ACP adapter via
// npx. ACP is the default codex runtime; an empty launcher falls back to the
// platform-native npx (acp.DefaultNpxPath inside NewCodexACPadapter).
func registerCodexACPAdapter(reg *adapters.Registry, cfg AdapterConfig) {
	a := codex.NewCodexACPadapter(cfg.CodexACPPath)
	if err := reg.Register(a); err != nil {
		slog.Warn("failed to register codex-acp adapter", "err", err)
		return
	}
	slog.Info("registered adapter", "id", a.Metadata().ID, "launcher", cfg.CodexACPPath, "version", a.Metadata().Version, "available", a.Available())
}

// registerOpenCodeACPAdapter registers the native `opencode acp` subcommand
// adapter. ACP is the default opencode runtime; an empty path falls back to
// the platform-native "opencode" binary.
func registerOpenCodeACPAdapter(reg *adapters.Registry, cfg AdapterConfig) {
	a := opencode.NewOpenCodeACPAdapter(cfg.OpencodeACPPath)
	if err := reg.Register(a); err != nil {
		slog.Warn("failed to register opencode-acp adapter", "err", err)
		return
	}
	slog.Info("registered adapter", "id", a.Metadata().ID, "path", cfg.OpencodeACPPath, "version", a.Metadata().Version, "available", a.Available())
}

// registerClaudeACPAdapter registers the official claude-agent-acp ACP adapter
// via npx. ACP is the default claude runtime; an empty launcher falls back to
// the platform-native npx (acp.DefaultNpxPath inside NewClaudeACPAdapter).
// The legacy claude-code NDJSON parser stays registered as the orchestrator
// inner and fallback (claude_code.go).
func registerClaudeACPAdapter(reg *adapters.Registry, cfg AdapterConfig) {
	a := claude.NewClaudeACPAdapter(cfg.ClaudeACPPath, cfg.AgentModel)
	if err := reg.Register(a); err != nil {
		slog.Warn("failed to register claude-acp adapter", "err", err)
		return
	}
	slog.Info("registered adapter", "id", a.Metadata().ID, "launcher", cfg.ClaudeACPPath, "version", a.Metadata().Version, "available", a.Available())
}

// registerManifestAdapters registers fixture-only custom runtime manifests.
func registerManifestAdapters(reg *adapters.Registry, cfg AdapterConfig) {
	for _, manifestPath := range cfg.RuntimeManifests {
		manifest, err := sdk.LoadRuntimeManifestFile(manifestPath)
		if err != nil {
			slog.Warn("failed to load runtime manifest", "path", manifestPath, "err", err)
			continue
		}
		a := sdk.NewRuntimeManifestAdapter(manifest)
		if err := reg.Register(a); err != nil {
			slog.Warn("failed to register runtime manifest adapter", "id", manifest.ID, "path", manifestPath, "err", err)
			continue
		}
		slog.Info("registered runtime manifest adapter", "id", a.Metadata().ID, "path", manifestPath, "fixture", manifest.Fixture.Type)
	}
}

// Each provider reuses its own redirect-refusing client across streaming requests.
func registerSDKAdapters(reg *adapters.Registry, cfg AdapterConfig) {
	if cfg.AnthropicAPIKey != "" {
		registerSDK(reg, sdk.NewAnthropicSDKAdapter(cfg.AnthropicAPIKey, cfg.AgentModel, cfg.AnthropicBaseURL, edgehttp.NewClient(sdk.AnthropicHTTPTimeout)))
	}
	if cfg.OpenAIAPIKey != "" {
		registerSDK(reg, sdk.NewOpenAISDKAdapter(cfg.OpenAIAPIKey, cfg.AgentModel, cfg.OpenAIBaseURL, edgehttp.NewClient(sdk.OpenAIHTTPTimeout)))
	}
}

func registerSDK(reg *adapters.Registry, a adapters.AgentAdapter) {
	if err := reg.Register(a); err != nil {
		slog.Warn("failed to register SDK adapter", "id", a.Metadata().ID, "err", err)
		return
	}
	slog.Info("registered adapter", "id", a.Metadata().ID, "available", a.Available())
}

// registerOrchestratorAdapter registers the orchestrator adapter with the
// registered child agent IDs when a claude-code binary is configured.
// The orchestrator leaf package gets the concrete ClaudeCodeAdapter through
// its AgentExecutor port (composition root injects concrete deps).
func registerOrchestratorAdapter(reg *adapters.Registry, cfg AdapterConfig) {
	if cfg.ClaudeCodePath == "" {
		return
	}
	childAgents := registeredChildAgentIDs(reg)
	inner := claude.NewClaudeCodeAdapter(cfg.ClaudeCodePath, cfg.AgentModel, "")
	a := orchestrator.NewOrchestratorAdapter(inner, orchestrator.DefaultOrchestratorPrompt(childAgents))
	if err := reg.Register(a); err != nil {
		slog.Warn("failed to register orchestrator adapter", "err", err)
		return
	}
	reg.SetDefault("orchestrator", a.Metadata().ID)
	slog.Info("registered adapter", "id", a.Metadata().ID, "path", cfg.ClaudeCodePath, "children", childAgents)
}

func registeredChildAgentIDs(reg *adapters.Registry) []string {
	ids := make([]string, 0, 5)
	for _, id := range []string{"claude-code", "codex-acp", "opencode-acp", "anthropic-sdk", "openai-sdk"} {
		if _, ok := reg.Get(id); ok {
			ids = append(ids, id)
		}
	}
	return ids
}
