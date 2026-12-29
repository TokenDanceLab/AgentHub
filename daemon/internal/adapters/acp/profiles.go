package acp

import "cmp"

// Profiles returns fresh configurations for each Edge instance.
func Profiles(claudePath, codexPath, opencodePath, model string) []AcpAdapterConfig {
	const (
		claudeVersion   = "0.67.0"
		codexVersion    = "1.1.7"
		opencodeVersion = "1.18.5"
	)
	return []AcpAdapterConfig{
		{
			ID:           "claude-acp",
			Binary:       cmp.Or(claudePath, DefaultNpxPath()),
			Args:         []string{"-y", "@agentclientprotocol/claude-agent-acp@" + claudeVersion},
			DisplayName:  "Claude Code (ACP)",
			VersionLabel: "claude-acp " + claudeVersion + " (npx)",
			EnvKeys:      []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL"},
			ModelEnvKey:  "ANTHROPIC_MODEL",
			DefaultModel: model,
			InstallHint:  "install Node.js/npx",
		},
		{
			ID:           "codex-acp",
			Binary:       cmp.Or(codexPath, DefaultNpxPath()),
			Args:         []string{"-y", "@agentclientprotocol/codex-acp@" + codexVersion},
			DisplayName:  "Codex (ACP)",
			VersionLabel: "codex-acp " + codexVersion + " (npx)",
			EnvKeys:      []string{"OPENAI_API_KEY", "OPENAI_BASE_URL"},
			InstallHint:  "install Node.js/npx",
		},
		{
			ID:           "opencode-acp",
			Binary:       cmp.Or(opencodePath, "opencode"),
			Args:         []string{"acp"},
			DisplayName:  "OpenCode (ACP)",
			VersionLabel: "opencode-acp " + opencodeVersion + " (binary)",
			EnvKeys: []string{
				"OPENAI_API_KEY",
				"ANTHROPIC_API_KEY",
				"OPENROUTER_API_KEY",
				"GEMINI_API_KEY",
			},
			InstallHint: "install opencode >= " + opencodeVersion,
		},
	}
}
