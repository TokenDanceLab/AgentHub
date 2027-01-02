package harness

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func BuiltInAdapters() []ProviderAdapter {
	return []ProviderAdapter{
		codexAdapter{},
		claudeAdapter{},
		opencodeAdapter{},
		agyAdapter{},
		tokendanceCodeAdapter{},
		tdagentAdapter{},
		piAdapter{},
	}
}

func readSmallFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(path) // #nosec G304 -- fixed per-provider local config path under user home.
}

func expandHomePath(home, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || home == "" {
		return raw
	}
	if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		return filepath.Join(home, raw[2:])
	}
	return raw
}

// --- Codex (ACP) ---

type codexAdapter struct{}

func (codexAdapter) ID() string { return "codex-acp" }
func (codexAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "codex-acp", DisplayName: "Codex (ACP)", Protocol: "acp", Executable: "codex-acp", PromptMode: "acp", OutputFormat: "acp",
		AuthEnvKeys:  []string{"OPENAI_API_KEY", "OPENAI_BASE_URL"},
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true},
		SetupHints: &domain.HarnessSetupHints{
			Install:    "npm i -g @zed-industries/codex-acp",
			Login:      "codex login",
			ConfigPath: "~/.codex/config.toml",
		},
	}
}
func (codexAdapter) ApplyTurnOptions(domain.TurnRequest, *domain.HarnessProfile) {}
func (codexAdapter) InspectLocalConfig(home string) LocalConfigDiscovery {
	var out LocalConfigDiscovery
	if home == "" {
		return out
	}
	raw, err := readSmallFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		return out
	}
	var catalogPath string
	inRoot := true
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inRoot = false
			continue
		}
		if !inRoot {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if idx := strings.Index(val, " #"); idx >= 0 {
			val = strings.TrimSpace(val[:idx])
		}
		val = strings.Trim(val, `"'`)
		switch key {
		case "model":
			out.CurrentModel = val
		case "model_reasoning_effort":
			out.CurrentThoughtLevel = val
		case "model_catalog_json":
			catalogPath = val
		}
	}
	if catalogPath != "" {
		resolved := expandHomePath(home, catalogPath)
		catBytes, err := readSmallFile(resolved)
		if err != nil {
			out.Warning = "Codex config.toml references missing model_catalog_json; remove or fix that line."
		} else {
			var parsed struct {
				Models []struct {
					Slug        string `json:"slug"`
					ID          string `json:"id"`
					DisplayName string `json:"display_name"`
					Name        string `json:"name"`
				} `json:"models"`
			}
			if json.Unmarshal(catBytes, &parsed) != nil {
				out.Warning = "Codex model_catalog_json is not valid JSON."
			} else {
				for _, m := range parsed.Models {
					id := cmp.Or(strings.TrimSpace(m.Slug), strings.TrimSpace(m.ID))
					if id == "" {
						continue
					}
					out.Models = append(out.Models, domain.HarnessOptionChoice{
						ID:   id,
						Name: cmp.Or(strings.TrimSpace(m.DisplayName), strings.TrimSpace(m.Name)),
					})
				}
			}
		}
	}
	if out.CurrentModel != "" && len(out.Models) == 0 {
		out.Models = []domain.HarnessOptionChoice{{ID: out.CurrentModel}}
	}
	return out
}

// --- Claude Code (ACP) ---

type claudeAdapter struct{}

func (claudeAdapter) ID() string { return "claude-acp" }
func (claudeAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "claude-acp", DisplayName: "Claude Code (ACP)", Protocol: "acp", Executable: "claude-agent-acp", PromptMode: "acp", OutputFormat: "acp",
		AuthEnvKeys:  []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL"},
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true},
		SetupHints: &domain.HarnessSetupHints{
			Install:    "npm i -g @agentclientprotocol/claude-agent-acp",
			Login:      "claude login",
			ConfigPath: "~/.claude/settings.json",
		},
	}
}
func (claudeAdapter) ApplyTurnOptions(domain.TurnRequest, *domain.HarnessProfile) {}
func (claudeAdapter) InspectLocalConfig(home string) LocalConfigDiscovery {
	var out LocalConfigDiscovery
	if home == "" {
		return out
	}
	raw, err := readSmallFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		return out
	}
	var cfg struct {
		Model string            `json:"model"`
		Env   map[string]string `json:"env"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return out
	}
	seen := make(map[string]struct{})
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out.Models = append(out.Models, domain.HarnessOptionChoice{ID: id})
	}
	out.CurrentModel = cmp.Or(strings.TrimSpace(cfg.Model), strings.TrimSpace(cfg.Env["ANTHROPIC_MODEL"]))
	add(out.CurrentModel)
	add(cfg.Env["ANTHROPIC_DEFAULT_OPUS_MODEL"])
	add(cfg.Env["ANTHROPIC_DEFAULT_SONNET_MODEL"])
	add(cfg.Env["ANTHROPIC_DEFAULT_HAIKU_MODEL"])
	return out
}

// --- OpenCode (ACP) ---

type opencodeAdapter struct{}

func (opencodeAdapter) ID() string { return "opencode-acp" }
func (opencodeAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "opencode-acp", DisplayName: "OpenCode (ACP)", Protocol: "acp", Executable: "opencode", Args: []string{"acp"}, PromptMode: "acp", OutputFormat: "acp",
		AuthEnvKeys:  []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "OPENROUTER_API_KEY", "GEMINI_API_KEY"},
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true},
		SetupHints: &domain.HarnessSetupHints{
			Install:    "npm i -g opencode-ai",
			Login:      "opencode auth login",
			ConfigPath: "~/.config/opencode/opencode.json",
		},
	}
}
func (opencodeAdapter) ApplyTurnOptions(domain.TurnRequest, *domain.HarnessProfile) {}
func (opencodeAdapter) InspectLocalConfig(home string) LocalConfigDiscovery {
	var out LocalConfigDiscovery
	if home == "" {
		return out
	}
	raw, err := readSmallFile(filepath.Join(home, ".config", "opencode", "opencode.json"))
	if err != nil {
		return out
	}
	var cfg struct {
		Model    string `json:"model"`
		Provider map[string]struct {
			Models map[string]struct {
				Name string `json:"name"`
			} `json:"models"`
		} `json:"provider"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return out
	}
	out.CurrentModel = strings.TrimSpace(cfg.Model)
	for provID, prov := range cfg.Provider {
		for modelID, meta := range prov.Models {
			fullID := provID + "/" + modelID
			out.Models = append(out.Models, domain.HarnessOptionChoice{
				ID:    fullID,
				Name:  strings.TrimSpace(meta.Name),
				Group: provID,
			})
		}
	}
	slices.SortFunc(out.Models, func(a, b domain.HarnessOptionChoice) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// --- Antigravity (ACP) ---

type agyAdapter struct{}

func (agyAdapter) ID() string { return "agy" }
func (agyAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "agy", DisplayName: "Antigravity (ACP)", Protocol: "acp", Executable: "agy", Args: []string{"acp"}, PromptMode: "acp", OutputFormat: "acp",
		AuthEnvKeys:  []string{"GEMINI_API_KEY"},
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true},
		SetupHints: &domain.HarnessSetupHints{
			Install:    "Install Antigravity CLI (agy)",
			Login:      "agy auth login",
			ConfigPath: "~/.gemini/settings.json",
		},
	}
}
func (agyAdapter) ApplyTurnOptions(domain.TurnRequest, *domain.HarnessProfile) {}
func (agyAdapter) InspectLocalConfig(string) LocalConfigDiscovery              { return LocalConfigDiscovery{} }

// --- TokenDance Code (ACP) ---

type tokendanceCodeAdapter struct{}

func (tokendanceCodeAdapter) ID() string { return "tokendance-code" }
func (tokendanceCodeAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "tokendance-code", DisplayName: "TokenDance Code", Protocol: "acp", Executable: "tokendance", Args: []string{"acp"}, PromptMode: "acp", OutputFormat: "acp",
		AuthEnvKeys:  []string{"TOKENDANCE_BASE_URL", "TOKENDANCE_MODEL", "TOKENDANCE_API_KEY", "AGENT_BASE_URL", "AGENT_MODEL", "AGENT_API_KEY"},
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true},
		SetupHints: &domain.HarnessSetupHints{
			Install: "go install github.com/TokenDanceLab/tokendance-code/cmd/tokendance@latest",
			Login:   "Set TOKENDANCE_BASE_URL, TOKENDANCE_MODEL, and TOKENDANCE_API_KEY",
		},
	}
}

// ApplyTurnOptions exposes mutation tools without --auto-approve so every
// write or command still passes through ACP session/request_permission and the
// workbench runtime mode decides the outcome.
func (tokendanceCodeAdapter) ApplyTurnOptions(req domain.TurnRequest, p *domain.HarnessProfile) {
	if p == nil {
		return
	}
	p.Args = slices.Clone(p.Args)
	addFlag := func(flag string) {
		if !argFlagSet(p.Args, flag) {
			p.Args = append(p.Args, flag)
		}
	}
	addFlag("--allow-edit")
	addFlag("--allow-create")
	addFlag("--allow-exec")
	addValueFlag := func(flag, value string) {
		if value = strings.TrimSpace(value); value != "" && !argFlagSet(p.Args, flag) {
			p.Args = append(p.Args, flag, value)
		}
	}
	addValueFlag("--model", req.Model)
	addValueFlag("--session-dir", req.SessionDir)
}

func argFlagSet(args []string, flag string) bool {
	want := strings.TrimLeft(flag, "-")
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		key, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if key == want {
			return true
		}
	}
	return false
}

func (tokendanceCodeAdapter) InspectLocalConfig(string) LocalConfigDiscovery {
	var out LocalConfigDiscovery
	if m := cmp.Or(strings.TrimSpace(os.Getenv("TOKENDANCE_MODEL")), strings.TrimSpace(os.Getenv("AGENT_MODEL"))); m != "" {
		out.CurrentModel = m
		out.Models = []domain.HarnessOptionChoice{{ID: m}}
	}
	return out
}

// --- TokenDance Agent (ACP) ---

type tdagentAdapter struct{}

func (tdagentAdapter) ID() string { return "tdagent-acp" }
func (tdagentAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "tdagent-acp", DisplayName: "TokenDance Agent (ACP)", Protocol: "acp", Executable: "tdagent", Args: []string{"acp"}, PromptMode: "acp", OutputFormat: "acp",
		AuthEnvKeys:  []string{"AGENT_BASE_URL", "AGENT_MODEL", "AGENT_API_KEY"},
		Capabilities: domain.HarnessCapabilities{Streaming: true, SessionResume: true, MCPStdio: true},
		SetupHints: &domain.HarnessSetupHints{
			Install: "go install github.com/TokenDanceLab/agent-sdk-go/cmd/tdagent@latest",
			Login:   "Set AGENT_API_KEY and AGENT_MODEL",
		},
	}
}
func (tdagentAdapter) ApplyTurnOptions(domain.TurnRequest, *domain.HarnessProfile) {}
func (tdagentAdapter) InspectLocalConfig(string) LocalConfigDiscovery {
	var out LocalConfigDiscovery
	if m := strings.TrimSpace(os.Getenv("AGENT_MODEL")); m != "" {
		out.CurrentModel = m
		out.Models = []domain.HarnessOptionChoice{{ID: m}}
	}
	return out
}

// --- Pi (CLI) ---

type piAdapter struct{}

func (piAdapter) ID() string { return "pi" }
func (piAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "pi", DisplayName: "Pi", Protocol: "cli", Executable: "pi", Args: []string{"-p", "--mode", "json", "{{prompt}}"}, PromptMode: "arg", OutputFormat: "stream-json",
		Capabilities: domain.HarnessCapabilities{Streaming: true},
		SetupHints: &domain.HarnessSetupHints{
			Install:    "npm i -g @mariozechner/pi-coding-agent",
			Login:      "pi /login",
			ConfigPath: "~/.pi/agent/settings.json",
		},
	}
}
func (piAdapter) ApplyTurnOptions(req domain.TurnRequest, p *domain.HarnessProfile) {
	if p == nil {
		return
	}
	var extra []string
	if m := strings.TrimSpace(req.Model); m != "" {
		extra = append(extra, "--model", m)
	}
	if e := strings.TrimSpace(req.ReasoningEffort); e != "" {
		extra = append(extra, "--thinking", e)
	}
	if len(extra) == 0 {
		return
	}
	p.Args = slices.Clone(p.Args)
	promptIdx := -1
	for i, arg := range p.Args {
		if strings.Contains(arg, "{{prompt}}") {
			promptIdx = i
			break
		}
	}
	if promptIdx >= 0 {
		p.Args = slices.Insert(p.Args, promptIdx, extra...)
	} else {
		p.Args = append(p.Args, extra...)
	}
}
func (piAdapter) InspectLocalConfig(home string) LocalConfigDiscovery {
	out := LocalConfigDiscovery{
		ThoughtLevelConfigID: "thinking",
		ThoughtLevels: []domain.HarnessOptionChoice{
			{ID: "off", Name: "Off"},
			{ID: "minimal", Name: "Minimal"},
			{ID: "low", Name: "Low"},
			{ID: "medium", Name: "Medium"},
			{ID: "high", Name: "High"},
			{ID: "xhigh", Name: "Extra High"},
		},
	}
	if home == "" {
		return out
	}
	if raw, err := readSmallFile(filepath.Join(home, ".pi", "agent", "settings.json")); err == nil {
		var settings struct {
			DefaultProvider      string `json:"defaultProvider"`
			DefaultModel         string `json:"defaultModel"`
			DefaultThinkingLevel string `json:"defaultThinkingLevel"`
		}
		if json.Unmarshal(raw, &settings) == nil {
			if m := strings.TrimSpace(settings.DefaultModel); m != "" {
				if p := strings.TrimSpace(settings.DefaultProvider); p != "" && !strings.Contains(m, "/") {
					out.CurrentModel = p + "/" + m
				} else {
					out.CurrentModel = m
				}
			}
			out.CurrentThoughtLevel = strings.TrimSpace(settings.DefaultThinkingLevel)
		}
	}
	if raw, err := readSmallFile(filepath.Join(home, ".pi", "agent", "models.json")); err == nil {
		var modelsCfg struct {
			Providers map[string]struct {
				Models []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"models"`
			} `json:"providers"`
		}
		if json.Unmarshal(raw, &modelsCfg) == nil {
			for provName, prov := range modelsCfg.Providers {
				for _, m := range prov.Models {
					id := strings.TrimSpace(m.ID)
					if id == "" {
						continue
					}
					fullID := id
					if provName != "" && !strings.Contains(id, "/") {
						fullID = provName + "/" + id
					}
					out.Models = append(out.Models, domain.HarnessOptionChoice{
						ID:    fullID,
						Name:  strings.TrimSpace(m.Name),
						Group: provName,
					})
				}
			}
			slices.SortFunc(out.Models, func(a, b domain.HarnessOptionChoice) int {
				return strings.Compare(a.ID, b.ID)
			})
		}
	}
	return out
}
