package harness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestFormatModelNameAndVendor(t *testing.T) {
	cases := []struct {
		id, rawName, harnessID string
		wantName, wantVendor   string
	}{
		{"opus", "opus", "claude-acp", "Claude Opus", "anthropic"},
		{"sonnet", "", "claude-acp", "Claude Sonnet", "anthropic"},
		{"claude-opus-4-6", "", "claude-acp", "Claude Opus 4.6", "anthropic"},
		{"auto/minimax-m4[1m]", "auto/minimax-m4[1m]", "claude-acp", "[Auto] MiniMax M4 (1M)", "minimax"},
		{"gpt-5.3-codex", "gpt-5.3-codex", "codex-acp", "GPT-5.3 Codex", "openai"},
		{"openai/o4-mini", "", "opencode-acp", "o4 Mini", "openai"},
		{"deepseek/deepseek-r1", "", "opencode-acp", "DeepSeek R1", "deepseek"},
		{"google/gemini-2.5-pro", "Gemini 2.5 Pro", "agy", "Gemini 2.5 Pro", "gemini"},
		{"qwen3-coder-480b", "", "opencode-acp", "Qwen3 Coder 480B", "qwen"},
		{"moonshot/kimi-k2.5", "", "opencode-acp", "Kimi K2.5", "kimi"},
		{"zhipu/glm-4.5", "", "opencode-acp", "GLM-4.5", "zhipu"},
		{"xai/grok-3", "", "opencode-acp", "Grok 3", "grok"},
		{"default", "default", "claude-acp", "Default", "anthropic"},
		{"deepseek-v4-flash", "deepseek-v4-flash", "dsh", "DeepSeek V4 Flash", "deepseek"},
		{"gateway-model", "", "dsh", "Gateway Model", "deepseek"},
	}
	for _, tc := range cases {
		gotName := FormatModelName(tc.id, tc.rawName)
		if gotName != tc.wantName {
			t.Errorf("FormatModelName(%q, %q) = %q, want %q", tc.id, tc.rawName, gotName, tc.wantName)
		}
		gotVendor := DetectVendor(tc.id, gotName, tc.harnessID)
		if gotVendor != tc.wantVendor {
			t.Errorf("DetectVendor(%q, %q, %q) = %q, want %q", tc.id, gotName, tc.harnessID, gotVendor, tc.wantVendor)
		}
	}
}

func TestLocalConfigDiscoveryAndNormalizeProbeResult(t *testing.T) {
	home := t.TempDir()

	// 1. Codex with missing model_catalog_json should surface an actionable warning.
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte("model = \"gpt-5.3-codex\"\nmodel_reasoning_effort = \"high\"\nmodel_catalog_json = \"~/.codex/missing-catalog.json\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	codexRes := domain.ProbeResult{HarnessID: "codex-acp", Protocol: "acp", Available: true}
	NormalizeProbeResult(&codexRes, home)
	if !strings.Contains(codexRes.Reason, "missing model_catalog_json") {
		t.Fatalf("expected missing catalog warning, got %q", codexRes.Reason)
	}
	if codexRes.CurrentModel != "gpt-5.3-codex" || len(codexRes.Models) != 1 || codexRes.Models[0].Name != "GPT-5.3 Codex" || codexRes.Models[0].Vendor != "openai" {
		t.Fatalf("unexpected codex normalized probe: %+v", codexRes)
	}

	// 2. Pi models.json + settings.json discovery and TurnOptions injection.
	piDir := filepath.Join(home, ".pi", "agent")
	if err := os.MkdirAll(piDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(piDir, "settings.json"), []byte(`{"defaultProvider":"anthropic","defaultModel":"claude-sonnet-4-5","defaultThinkingLevel":"high"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(piDir, "models.json"), []byte(`{"providers":{"anthropic":{"models":[{"id":"claude-sonnet-4-5"}]},"deepseek":{"models":[{"id":"deepseek-r1"}]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	piRes := domain.ProbeResult{HarnessID: "pi", Protocol: "cli", Available: true}
	NormalizeProbeResult(&piRes, home)
	if piRes.CurrentModel != "anthropic/claude-sonnet-4-5" || piRes.CurrentThoughtLevel != "high" || len(piRes.ThoughtLevels) != 7 || piRes.ThoughtLevels[6].ID != "max" {
		t.Fatalf("unexpected pi probe: %+v", piRes)
	}
	if len(piRes.Models) != 2 || piRes.Models[0].Name != "Claude Sonnet 4.5" || piRes.Models[1].Vendor != "deepseek" {
		t.Fatalf("unexpected pi models: %+v", piRes.Models)
	}

	piProfile := piAdapter{}.Profile()
	ApplyProviderTurnOptions(domain.TurnRequest{Model: "deepseek/deepseek-r1", ReasoningEffort: "xhigh"}, &piProfile)
	wantArgs := []string{"-p", "--mode", "json", "--model", "deepseek/deepseek-r1", "--thinking", "xhigh", "{{prompt}}"}
	if !slices.Equal(piProfile.Args, wantArgs) {
		t.Fatalf("pi args = %v, want %v", piProfile.Args, wantArgs)
	}

	// Model IDs may contain slashes (for example a gateway's routing prefix);
	// defaultProvider still qualifies them.
	if err := os.WriteFile(filepath.Join(piDir, "settings.json"), []byte(`{"defaultProvider":"magpie","defaultModel":"auto/deepseek-v4.1-flash","defaultThinkingLevel":"medium"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(piDir, "models.json"), []byte(`{"providers":{"magpie":{"models":[{"id":"auto/deepseek-v4.1-flash","name":"Auto"}]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	slashedRes := domain.ProbeResult{HarnessID: "pi", Protocol: "cli", Available: true}
	NormalizeProbeResult(&slashedRes, home)
	if slashedRes.CurrentModel != "magpie/auto/deepseek-v4.1-flash" || len(slashedRes.Models) != 1 || slashedRes.Models[0].ID != "magpie/auto/deepseek-v4.1-flash" {
		t.Fatalf("slashed pi default discovery = %+v", slashedRes)
	}
	if err := os.WriteFile(filepath.Join(piDir, "settings.json"), []byte(`{"defaultProvider":"magpie","defaultModel":"magpie/auto/deepseek-v4.1-flash"}`), 0600); err != nil {
		t.Fatal(err)
	}
	qualifiedRes := domain.ProbeResult{HarnessID: "pi", Protocol: "cli", Available: true}
	NormalizeProbeResult(&qualifiedRes, home)
	if qualifiedRes.CurrentModel != "magpie/auto/deepseek-v4.1-flash" {
		t.Fatalf("qualified pi default was prefixed twice: %q", qualifiedRes.CurrentModel)
	}
}

func TestRegistryCustomProfilesHotReload(t *testing.T) {
	reg := NewRegistry(BuiltInProfiles())
	if err := reg.SetCustomProfiles([]domain.HarnessProfile{
		{ID: "my-acp", DisplayName: "My ACP", Protocol: "acp", Executable: "my-agent", Args: []string{"acp"}, AuthEnvKeys: []string{"MY_KEY"}},
	}); err != nil {
		t.Fatal(err)
	}
	p, ok := reg.Get("my-acp")
	if !ok || !p.Custom || p.DisplayName != "My ACP" || !p.Capabilities.SessionResume || p.PromptMode != "acp" {
		t.Fatalf("unexpected custom profile: %+v", p)
	}
	// Reject collision with built-in ID.
	if err := reg.SetCustomProfiles([]domain.HarnessProfile{
		{ID: "claude-acp", Protocol: "acp", Executable: "other"},
	}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("expected invalid request for built-in collision, got %v", err)
	}
	// Removing custom profiles restores only built-ins.
	if err := reg.SetCustomProfiles(nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("my-acp"); ok {
		t.Fatal("removed custom profile still present")
	}
}
