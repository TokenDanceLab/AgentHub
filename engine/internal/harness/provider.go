package harness

import (
	"cmp"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// LocalConfigDiscovery captures local CLI config models, defaults, and diagnostics
// without invoking any network APIs or external subprocesses.
type LocalConfigDiscovery struct {
	Models               []domain.HarnessOptionChoice
	CurrentModel         string
	ThoughtLevels        []domain.HarnessOptionChoice
	CurrentThoughtLevel  string
	ThoughtLevelConfigID string
	Warning              string
}

// ProviderAdapter encapsulates vendor-specific setup metadata, local config
// discovery, and CLI turn-option translation so protocol drivers stay generic.
type ProviderAdapter interface {
	ID() string
	Profile() domain.HarnessProfile
	InspectLocalConfig(home string) LocalConfigDiscovery
	ApplyTurnOptions(req domain.TurnRequest, p *domain.HarnessProfile)
}

// ConfigDiscoverer is implemented by adapters whose installed runner reports
// its effective configuration through a read-only, offline subcommand. Drivers
// run that subcommand only while probing, never at startup, and pass the
// profile so selector flags such as --profile or --config reach the report.
type ConfigDiscoverer interface {
	ConfigCommand(p domain.HarnessProfile) []string
	ParseDiscoveredConfig(raw []byte) LocalConfigDiscovery
}

// RunnerEnvProvider is implemented by adapters whose runner needs fixed,
// non-secret environment values (for example an Electron CLI that must run as
// Node when its binary is launched directly).
type RunnerEnvProvider interface {
	RunnerEnv() map[string]string
}

// ProbePreparer is optionally implemented by adapters whose runner persists
// probe sessions or needs probe-only arguments. Implementations append to
// p.Args and return a cleanup function that runs after the probe exits.
type ProbePreparer interface {
	PrepareProbe(p *domain.HarnessProfile) (cleanup func(), err error)
}

func AdapterFor(id string) ProviderAdapter {
	for _, a := range BuiltInAdapters() {
		if a.ID() == id {
			return a
		}
	}
	return nil
}

func ApplyProviderTurnOptions(req domain.TurnRequest, p *domain.HarnessProfile) {
	if p == nil {
		return
	}
	if a := AdapterFor(p.ID); a != nil {
		a.ApplyTurnOptions(req, p)
	}
}

func userHomeDir() string {
	home, _ := os.UserHomeDir()
	return home
}

// NormalizeProbeResult enriches a raw driver ProbeResult with local config
// discovery and canonical CamelCase model/effort labels and vendor tags.
func NormalizeProbeResult(res *domain.ProbeResult, home string) {
	if res == nil {
		return
	}
	if a := AdapterFor(res.HarnessID); a != nil {
		local := a.InspectLocalConfig(home)
		FillFromLocalConfig(res, local)
		if local.Warning != "" {
			if res.Reason == "" {
				res.Reason = local.Warning
			} else if !strings.Contains(res.Reason, local.Warning) {
				res.Reason = res.Reason + " (" + local.Warning + ")"
			}
		}
	}
	for i := range res.Models {
		m := &res.Models[i]
		m.Name = FormatModelName(m.ID, m.Name)
		if m.Vendor == "" {
			m.Vendor = DetectVendor(m.ID, m.Name, res.HarnessID)
		}
	}
	for i := range res.ThoughtLevels {
		t := &res.ThoughtLevels[i]
		t.Name = FormatEffortName(t.ID, t.Name)
	}
}

// FillFromLocalConfig applies discovery values only where the live probe found
// none, so a runner's own session options always win.
func FillFromLocalConfig(res *domain.ProbeResult, local LocalConfigDiscovery) {
	if len(res.Models) == 0 && len(local.Models) > 0 {
		res.Models = slices.Clone(local.Models)
	}
	if res.CurrentModel == "" && local.CurrentModel != "" {
		res.CurrentModel = local.CurrentModel
	}
	if res.CurrentModel != "" && !slices.ContainsFunc(res.Models, func(c domain.HarnessOptionChoice) bool { return c.ID == res.CurrentModel }) {
		res.Models = append([]domain.HarnessOptionChoice{{ID: res.CurrentModel}}, res.Models...)
	}
	if len(res.ThoughtLevels) == 0 && len(local.ThoughtLevels) > 0 {
		res.ThoughtLevels = slices.Clone(local.ThoughtLevels)
	}
	if res.ThoughtLevelConfigID == "" && local.ThoughtLevelConfigID != "" {
		res.ThoughtLevelConfigID = local.ThoughtLevelConfigID
	}
	if res.CurrentThoughtLevel == "" && local.CurrentThoughtLevel != "" {
		res.CurrentThoughtLevel = local.CurrentThoughtLevel
	}
}

var (
	reContextBracket = regexp.MustCompile(`(?i)\[(\d+[km])\]`)
	reContextParen   = regexp.MustCompile(`(?i)\((\d+[km])\)`)
	reClaudeDate     = regexp.MustCompile(`-\d{8}$`)
	reClaudeVerDash  = regexp.MustCompile(`^claude-(opus|sonnet|haiku)-(\d+)-(\d+)$`)
	reClaudeVerFirst = regexp.MustCompile(`^claude-(\d+)(?:[.-](\d+))?-(opus|sonnet|haiku)$`)
	reOpenAIOSeries  = regexp.MustCompile(`(?i)^o([134])(?:-([a-z0-9-]+))?$`)
	reOpenAIBoundary = regexp.MustCompile(`(^|[^a-z0-9])(o1|o3|o4)([^a-z0-9]|$)`)
	reSizeToken      = regexp.MustCompile(`(?i)^(\d+)([kmb])$`)
)

var specialTokens = map[string]string{
	"gpt":        "GPT",
	"glm":        "GLM",
	"llm":        "LLM",
	"ai":         "AI",
	"api":        "API",
	"acp":        "ACP",
	"cli":        "CLI",
	"minimax":    "MiniMax",
	"deepseek":   "DeepSeek",
	"openai":     "OpenAI",
	"openrouter": "OpenRouter",
	"anthropic":  "Anthropic",
	"claude":     "Claude",
	"gemini":     "Gemini",
	"codex":      "Codex",
	"sonnet":     "Sonnet",
	"opus":       "Opus",
	"haiku":      "Haiku",
	"qwen":       "Qwen",
	"qwen3":      "Qwen3",
	"kimi":       "Kimi",
	"grok":       "Grok",
	"llama":      "Llama",
	"mistral":    "Mistral",
	"devstral":   "Devstral",
	"codestral":  "Codestral",
	"pixtral":    "Pixtral",
	"pro":        "Pro",
	"max":        "Max",
	"mini":       "Mini",
	"nano":       "Nano",
	"flash":      "Flash",
	"lite":       "Lite",
	"thinking":   "Thinking",
	"reasoner":   "Reasoner",
	"coder":      "Coder",
	"code":       "Code",
	"chat":       "Chat",
	"fast":       "Fast",
	"plus":       "Plus",
	"turbo":      "Turbo",
	"preview":    "Preview",
	"exp":        "Exp",
	"auto":       "Auto",
	"default":    "Default",
	"high":       "High",
	"medium":     "Medium",
	"low":        "Low",
	"xhigh":      "Extra High",
	"r1":         "R1",
	"v3":         "V3",
	"k2":         "K2",
	"m4":         "M4",
}

func looksHumanFormatted(s string) bool {
	if s == "" {
		return false
	}
	if strings.Contains(s, "/") || strings.Contains(s, "[") {
		return false
	}
	hasUpper := false
	hasSpace := false
	for _, r := range s {
		if unicode.IsUpper(r) {
			hasUpper = true
		}
		if r == ' ' {
			hasSpace = true
		}
	}
	return hasUpper && (hasSpace || !strings.ContainsAny(s, "-_"))
}

// FormatModelName turns raw model slugs (e.g. "opus", "auto/minimax-m4[1m]",
// "gpt-5.3-codex") into canonical CamelCase product display names.
func FormatModelName(id, rawName string) string {
	raw := strings.TrimSpace(rawName)
	if looksHumanFormatted(raw) {
		return reContextParen.ReplaceAllStringFunc(raw, strings.ToUpper)
	}
	src := cmp.Or(raw, strings.TrimSpace(id))
	if src == "" {
		return ""
	}
	var ctxSuffix string
	if m := reContextBracket.FindStringSubmatch(src); len(m) == 2 {
		ctxSuffix = " (" + strings.ToUpper(m[1]) + ")"
		src = strings.TrimSpace(reContextBracket.ReplaceAllString(src, ""))
	}

	var prefix string
	if slash := strings.IndexByte(src, '/'); slash >= 0 {
		head := strings.ToLower(strings.TrimSpace(src[:slash]))
		tail := strings.TrimSpace(src[slash+1:])
		if tail != "" {
			if head == "auto" {
				prefix = "[Auto] "
			}
			src = tail
		}
	}

	lower := strings.ToLower(strings.TrimSpace(src))
	switch lower {
	case "default":
		return prefix + "Default" + ctxSuffix
	case "opus":
		return prefix + "Claude Opus" + ctxSuffix
	case "sonnet":
		return prefix + "Claude Sonnet" + ctxSuffix
	case "haiku":
		return prefix + "Claude Haiku" + ctxSuffix
	}

	trimmed := reClaudeDate.ReplaceAllString(lower, "")
	if m := reClaudeVerDash.FindStringSubmatch(trimmed); len(m) == 4 {
		return prefix + "Claude " + formatToken(m[1]) + " " + m[2] + "." + m[3] + ctxSuffix
	}
	if m := reClaudeVerFirst.FindStringSubmatch(trimmed); len(m) == 4 {
		ver := m[1]
		if m[2] != "" {
			ver += "." + m[2]
		}
		return prefix + "Claude " + ver + " " + formatToken(m[3]) + ctxSuffix
	}
	if m := reOpenAIOSeries.FindStringSubmatch(trimmed); len(m) == 3 {
		name := "o" + m[1]
		if m[2] != "" {
			parts := strings.Split(m[2], "-")
			for i, part := range parts {
				parts[i] = formatToken(part)
			}
			name += " " + strings.Join(parts, " ")
		}
		return prefix + name + ctxSuffix
	}

	// Preserve version joins like "GPT-5.3" or "GLM-4.5" while turning hyphenated
	// slugs into spaced CamelCase words.
	normalized := strings.ReplaceAll(trimmed, "_", "-")
	parts := strings.Split(normalized, "-")
	var out []string
	for i := 0; i < len(parts); i++ {
		tok := strings.TrimSpace(parts[i])
		if tok == "" {
			continue
		}
		if (tok == "gpt" || tok == "glm") && i+1 < len(parts) && len(parts[i+1]) > 0 && unicode.IsDigit(rune(parts[i+1][0])) {
			out = append(out, strings.ToUpper(tok)+"-"+parts[i+1])
			i++
			continue
		}
		out = append(out, formatToken(tok))
	}
	if len(out) == 0 {
		return cmp.Or(raw, id)
	}
	return prefix + strings.Join(out, " ") + ctxSuffix
}

func formatToken(tok string) string {
	lower := strings.ToLower(tok)
	if mapped, ok := specialTokens[lower]; ok {
		return mapped
	}
	if m := reSizeToken.FindStringSubmatch(lower); len(m) == 3 {
		return m[1] + strings.ToUpper(m[2])
	}
	if len(lower) >= 2 && lower[0] >= 'a' && lower[0] <= 'z' && unicode.IsDigit(rune(lower[1])) && !strings.HasPrefix(lower, "v") && !strings.HasPrefix(lower, "o") {
		return strings.ToUpper(lower[:1]) + lower[1:]
	}
	if len(lower) >= 2 && (lower[0] == 'v' || lower[0] == 'm' || lower[0] == 'k' || lower[0] == 'r') && unicode.IsDigit(rune(lower[1])) {
		return strings.ToUpper(lower[:1]) + lower[1:]
	}
	runes := []rune(tok)
	if len(runes) == 0 {
		return ""
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// DetectVendor returns the canonical vendor slug for icon rendering.
func DetectVendor(id, name, harnessID string) string {
	s := strings.ToLower(id + " " + name)
	switch {
	case strings.Contains(s, "minimax"):
		return "minimax"
	case strings.Contains(s, "deepseek"):
		return "deepseek"
	case strings.Contains(s, "claude") || strings.Contains(s, "anthropic") ||
		strings.Contains(s, "opus") || strings.Contains(s, "sonnet") || strings.Contains(s, "haiku"):
		return "anthropic"
	case strings.Contains(s, "antigravity") || strings.Contains(s, "agy"):
		return "antigravity"
	case strings.Contains(s, "gemini"):
		return "gemini"
	case strings.Contains(s, "qwen"):
		return "qwen"
	case strings.Contains(s, "kimi") || strings.Contains(s, "moonshot"):
		return "kimi"
	case strings.Contains(s, "glm") || strings.Contains(s, "zhipu") || strings.Contains(s, "bigmodel"):
		return "zhipu"
	case strings.Contains(s, "grok") || strings.Contains(s, "xai"):
		return "grok"
	case strings.Contains(s, "llama") || strings.Contains(s, "meta"):
		return "meta"
	case strings.Contains(s, "mistral") || strings.Contains(s, "codestral") || strings.Contains(s, "devstral") || strings.Contains(s, "pixtral"):
		return "mistral"
	case strings.Contains(s, "gpt") || strings.Contains(s, "codex") || strings.Contains(s, "openai") || reOpenAIBoundary.MatchString(s):
		return "openai"
	}
	switch harnessID {
	case "claude-acp":
		return "anthropic"
	case "codex-acp":
		return "openai"
	case "agy":
		return "antigravity"
	case "opencode-acp":
		return "opencode"
	case "pi":
		return "pi"
	case "dsh":
		return "deepseek"
	default:
		return ""
	}
}

func FormatEffortName(id, rawName string) string {
	key := strings.ToLower(strings.TrimSpace(cmp.Or(id, rawName)))
	switch key {
	case "off", "none":
		return "Off"
	case "minimal", "min":
		return "Minimal"
	case "low":
		return "Low"
	case "medium", "med", "normal", "default":
		return "Medium"
	case "high":
		return "High"
	case "xhigh", "extra_high", "extra-high", "extra high":
		return "Extra High"
	case "max", "maximum":
		return "Max"
	case "auto":
		return "Auto"
	}
	raw := strings.TrimSpace(rawName)
	if raw != "" {
		return formatToken(raw)
	}
	return formatToken(id)
}
