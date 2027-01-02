package harness

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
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
		piAdapter{},
		dshAdapter{},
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
		AuthEnvKeys:  []string{"TOKENDANCE_BASE_URL", "TOKENDANCE_MODEL", "TOKENDANCE_API_KEY", "TOKENDANCE_HOME", "AGENT_BASE_URL", "AGENT_MODEL", "AGENT_API_KEY"},
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true, DiscardUnfinishedTurn: true},
		SetupHints: &domain.HarnessSetupHints{
			Install:    "go install github.com/TokenDanceLab/tokendance-code/cmd/tokendance@latest",
			Login:      "Run tokendance init (or edit ~/.tokendance/config.toml), or set TOKENDANCE_BASE_URL, TOKENDANCE_MODEL, and TOKENDANCE_API_KEY",
			ConfigPath: "~/.tokendance/config.toml",
		},
	}
}

// CommandPolicy keeps the first-party runner out of opened projects: only an
// explicit path, PATH outside the working directory and workspace, the official
// install directory or the sidecar next to AgentHub can supply it.
func (tokendanceCodeAdapter) CommandPolicy() CommandPolicy {
	return CommandPolicy{Official: true, Confined: true}
}

// ConfigCommand is the runner's read-only, offline report of its effective
// configuration. It reads no project files, needs no key and writes nothing.
// Selector flags carried by the profile (for example --profile fast or
// --config PATH) are forwarded so the report matches what the runner would use.
func (tokendanceCodeAdapter) ConfigCommand(p domain.HarnessProfile) []string {
	args := []string{"config", "show", "--json"}
	for i := 0; i < len(p.Args); i++ {
		arg := p.Args[i]
		switch {
		case arg == "--profile" || arg == "--config":
			if i+1 < len(p.Args) {
				args = append(args, arg, p.Args[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--profile=") || strings.HasPrefix(arg, "--config="):
			args = append(args, arg)
		}
	}
	return args
}

var (
	discoveredModel  = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._:/@\[\]()+ -]{0,199}$`)
	discoveredEffort = map[string]bool{"": true, "default": true, "none": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}
)

// ParseDiscoveredConfig accepts only the documented flat object of string
// fields. Anything else - a non-string field, an unknown model or effort, a
// value that could be mistaken for a flag - yields no discovery at all.
func (tokendanceCodeAdapter) ParseDiscoveredConfig(raw []byte) LocalConfigDiscovery {
	var out LocalConfigDiscovery
	var fields map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(raw))
	if dec.Decode(&fields) != nil || fields == nil || dec.Decode(&struct{}{}) != io.EOF {
		return out
	}
	text := func(key string) (string, bool) {
		raw, ok := fields[key]
		if !ok {
			return "", true
		}
		var value *string
		if json.Unmarshal(raw, &value) != nil || value == nil {
			return "", false
		}
		return *value, true
	}
	model, okModel := text("model")
	effort, okEffort := text("reasoning_effort")
	_, okProtocol := text("protocol")
	_, okProfile := text("profile")
	if !okModel || !okEffort || !okProtocol || !okProfile || !discoveredEffort[effort] || (model != "" && !discoveredModel.MatchString(model)) {
		return out
	}
	if model != "" {
		out.CurrentModel = model
		out.Models = []domain.HarnessOptionChoice{{ID: model}}
	}
	out.CurrentThoughtLevel = effort
	return out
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

// --- Pi (CLI) ---

type piAdapter struct{}

func (piAdapter) ID() string { return "pi" }
func (piAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "pi", DisplayName: "Pi", Protocol: "cli", Executable: "pi", Args: []string{"-p", "--mode", "json", "{{prompt}}"}, PromptMode: "arg", OutputFormat: "stream-json",
		AuthEnvKeys: []string{
			"ANTHROPIC_API_KEY", "ANT_LING_API_KEY", "OPENAI_API_KEY", "DEEPSEEK_API_KEY", "NVIDIA_API_KEY", "GEMINI_API_KEY",
			"COPILOT_GITHUB_TOKEN", "MISTRAL_API_KEY", "GROQ_API_KEY", "CEREBRAS_API_KEY", "XAI_API_KEY", "OPENROUTER_API_KEY",
			"AI_GATEWAY_API_KEY", "ZAI_API_KEY", "ZAI_CODING_CN_API_KEY", "OPENCODE_API_KEY", "RADIUS_API_KEY", "TYPESAFE_API_KEY",
			"HF_TOKEN", "FIREWORKS_API_KEY", "TOGETHER_API_KEY", "BASETEN_API_KEY", "KIMI_API_KEY", "META_API_KEY",
			"MINIMAX_API_KEY", "MINIMAX_CN_API_KEY", "MOONSHOT_API_KEY", "QWEN_TOKEN_PLAN_TEAM_API_KEY", "QWEN_TOKEN_PLAN_TEAM_CN_API_KEY",
			"QWEN_TOKEN_PLAN_INDIVIDUAL_API_KEY", "QWEN_TOKEN_PLAN_INDIVIDUAL_CN_API_KEY", "XIAOMI_API_KEY", "XIAOMI_TOKEN_PLAN_CN_API_KEY",
			"XIAOMI_TOKEN_PLAN_AMS_API_KEY", "XIAOMI_TOKEN_PLAN_SGP_API_KEY",
		},
		Capabilities: domain.HarnessCapabilities{Streaming: true},
		SetupHints: &domain.HarnessSetupHints{
			Install:    "npm install -g --ignore-scripts @earendil-works/pi-coding-agent",
			Login:      "pi auth login <provider>, or configure a provider in ~/.pi/agent/models.json",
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
			{ID: "max", Name: "Max"},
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
				if p := strings.TrimSpace(settings.DefaultProvider); p != "" && !strings.HasPrefix(m, p+"/") {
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
					if provName != "" && !strings.HasPrefix(id, provName+"/") {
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

// --- DeepSeek Harness (ACP) ---

type dshAdapter struct{}

func (dshAdapter) ID() string { return "dsh" }
func (dshAdapter) Profile() domain.HarnessProfile {
	return domain.HarnessProfile{
		ID: "dsh", DisplayName: "DeepSeek Harness", Protocol: "acp", Executable: "dsh", Args: []string{"--profile", "acp"}, PromptMode: "acp", OutputFormat: "acp",
		AuthEnvKeys:  []string{"DSH_HOME"},
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true, SessionResume: true, MCPStdio: true},
		SetupHints: &domain.HarnessSetupHints{
			Install:    "Install DeepSeek Harness (includes the dsh CLI)",
			Login:      "Sign in to DeepSeek Harness, or configure ~/.dsh/settings.yaml",
			ConfigPath: "~/.dsh/settings.yaml",
		},
	}
}

// CommandPolicy keeps a first-party runner out of opened projects: PATH entries
// inside the working directory or workspace are never accepted.
func (dshAdapter) CommandPolicy() CommandPolicy { return CommandPolicy{Confined: true} }

// RunnerEnv lets the Electron-based CLI run as Node when AgentHub launches its
// binary directly instead of through the installed shim.
func (dshAdapter) RunnerEnv() map[string]string {
	return map[string]string{"ELECTRON_RUN_AS_NODE": "1"}
}

func (dshAdapter) ApplyTurnOptions(domain.TurnRequest, *domain.HarnessProfile) {}
func (dshAdapter) InspectLocalConfig(string) LocalConfigDiscovery {
	return LocalConfigDiscovery{}
}

// PrepareProbe redirects the probe session's history to a temporary directory
// so discovery never adds entries to the user's DeepSeek Harness sessions.
func (dshAdapter) PrepareProbe(p *domain.HarnessProfile) (func(), error) {
	if p == nil || argFlagSet(p.Args, "--patch") {
		return func() {}, nil
	}
	dir, err := os.MkdirTemp("", "agenthub-dsh-probe-")
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	patch, err := json.Marshal([]map[string]any{
		{"id": "session-persistence-jsonl", "config": map[string]any{"root": filepath.Join(dir, "sessions")}},
		{"id": "session-projection-cache", "disabled": true},
	})
	if err != nil {
		cleanup()
		return nil, err
	}
	patchPath := filepath.Join(dir, "probe.json")
	if err := os.WriteFile(patchPath, patch, 0o600); err != nil {
		cleanup()
		return nil, err
	}
	p.Args = slices.Clone(p.Args)
	p.Args = append(p.Args, "--patch", patchPath)
	return cleanup, nil
}
