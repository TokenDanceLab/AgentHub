package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestProbeCacheRoundTripAndSanitization(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", ProbeCacheFile)
	in := map[string]domain.ProbeResult{
		"claude-acp": {
			HarnessID:            "claude-acp",
			Protocol:             "acp",
			Available:            true,
			AuthRequired:         true,
			Version:              "1.2.3",
			Reason:               "ok",
			MCPStdio:             true,
			MCPHTTP:              true,
			SessionResume:        true,
			SessionResumeMethod:  "load",
			AuthMethods:          []domain.HarnessAuthMethod{{ID: "oauth", Name: "OAuth"}},
			Models:               []domain.HarnessOptionChoice{{ID: "claude-opus-4-6", Name: "Claude Opus 4.6", Vendor: "anthropic"}},
			CurrentModel:         "claude-opus-4-6",
			ModelConfigID:        "model",
			ThoughtLevels:        []domain.HarnessOptionChoice{{ID: "high", Name: "High"}},
			CurrentThoughtLevel:  "high",
			ThoughtLevelConfigID: "effort",
			ProbedAt:             1700000000000,
		},
	}
	if err := SaveProbeCache(path, in); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "oauth") || strings.Contains(string(raw), "session_resume") || strings.Contains(string(raw), "auth_methods") || strings.Contains(string(raw), "load") {
		t.Fatalf("cache persisted fields outside non-secret allowlist: %s", raw)
	}
	var rawMap map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{
		"harness_id": true, "protocol": true, "available": true, "version": true,
		"models": true, "current_model": true, "model_config_id": true,
		"thought_levels": true, "current_thought_level": true, "thought_level_config_id": true,
		"probed_at": true, "reason": true, "auth_required": true,
		"mcp_stdio": true, "mcp_http": true, "mcp_sse": true,
	}
	for key := range rawMap["claude-acp"] {
		if !allowed[key] {
			t.Errorf("cache field %q not in allowlist", key)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("cache permissions = %o, want 600", perm)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != ProbeCacheFile {
		t.Fatalf("unexpected leftover files after save: %v", entries)
	}

	got := LoadProbeCache(path)
	res, ok := got["claude-acp"]
	if !ok {
		t.Fatalf("missing cached entry: %+v", got)
	}
	if res.Version != "1.2.3" || res.CurrentModel != "claude-opus-4-6" || res.ProbedAt != 1700000000000 ||
		len(res.Models) != 1 || len(res.ThoughtLevels) != 1 || !res.AuthRequired || res.Reason != "ok" {
		t.Fatalf("round-trip mismatch: %+v", res)
	}
	if res.AuthMethods != nil || res.SessionResume {
		t.Fatalf("non-allowlisted fields survived load: %+v", res)
	}
	if !res.MCPStdio || !res.MCPHTTP || res.MCPSse {
		t.Fatalf("MCP capabilities did not round-trip: %+v", res)
	}
}

func TestLoadProbeCacheHandlesMissingCorruptAndOversized(t *testing.T) {
	dir := t.TempDir()
	if got := LoadProbeCache(filepath.Join(dir, "missing.json")); len(got) != 0 {
		t.Fatalf("missing cache = %+v, want empty", got)
	}
	if got := LoadProbeCache(""); len(got) != 0 {
		t.Fatalf("empty path cache = %+v, want empty", got)
	}
	corrupt := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corrupt, []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadProbeCache(corrupt); len(got) != 0 {
		t.Fatalf("corrupt cache = %+v, want empty", got)
	}
	oversized := filepath.Join(dir, "oversized.json")
	big := append([]byte(`{"claude-acp":{"harness_id":"claude-acp"}}`), make([]byte, maxProbeCacheBytes)...)
	if err := os.WriteFile(oversized, big, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadProbeCache(oversized); len(got) != 0 {
		t.Fatalf("oversized cache = %+v, want empty", got)
	}
	// Unknown fields in an existing cache file must be ignored, not surfaced.
	extra := filepath.Join(dir, "extra.json")
	if err := os.WriteFile(extra, []byte(`{"claude-acp":{"harness_id":"claude-acp","available":true,"token":"secret","auth_methods":[{"id":"x"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := LoadProbeCache(extra)
	if len(got) != 1 || !got["claude-acp"].Available || got["claude-acp"].AuthMethods != nil {
		t.Fatalf("extra-field cache mismatch: %+v", got)
	}
}

func writeHomeFile(t *testing.T, home, rel, body string) {
	t.Helper()
	path := filepath.Join(home, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHydrateFromLocalConfigMergesCacheAndSynthesizes(t *testing.T) {
	home := t.TempDir()
	writeHomeFile(t, home, ".claude/settings.json", `{"model":"claude-opus-4-6","env":{"ANTHROPIC_DEFAULT_HAIKU_MODEL":"claude-haiku-4-5"}}`)
	writeHomeFile(t, home, ".codex/config.toml", "model = \"gpt-5.3-codex\"\nmodel_reasoning_effort = \"high\"\n")
	writeHomeFile(t, home, ".pi/agent/settings.json", `{"defaultProvider":"anthropic","defaultModel":"claude-sonnet-4-5","defaultThinkingLevel":"high"}`)
	writeHomeFile(t, home, ".pi/agent/models.json", `{"providers":{"anthropic":{"models":[{"id":"claude-sonnet-4-5"},{"id":"claude-opus-4-6"}]},"deepseek":{"models":[{"id":"deepseek-r1"}]}}}`)

	reg := NewRegistry(BuiltInProfiles())
	installed := map[string]bool{
		"claude-acp":   true,
		"codex-acp":    false,
		"opencode-acp": false,
		"agy":          false,
		"tdagent-acp":  false,
		"pi":           true,
	}
	cached := map[string]domain.ProbeResult{
		"claude-acp": {
			HarnessID:    "claude-acp",
			Protocol:     "acp",
			Available:    true,
			Version:      "2.1.0",
			Reason:       "acp",
			CurrentModel: "claude-sonnet-4-5",
			Models: []domain.HarnessOptionChoice{
				{ID: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5", Vendor: "anthropic"},
				{ID: "claude-cached-only", Name: "Claude Cached Only", Vendor: "anthropic"},
			},
			ProbedAt: 1700000000000,
		},
		// Not installed on PATH: must be dropped.
		"codex-acp": {HarnessID: "codex-acp", Protocol: "acp", Available: true, CurrentModel: "gpt-5.3-codex", ProbedAt: 1700000000001},
		// Removed from registry: must be dropped.
		"ghost": {HarnessID: "ghost", Protocol: "acp", Available: true, ProbedAt: 1700000000002},
	}

	got := reg.HydrateFromLocalConfig(home, installed, cached)

	if _, ok := got["codex-acp"]; ok {
		t.Fatalf("uninstalled harness kept in cache: %+v", got["codex-acp"])
	}
	if _, ok := got["ghost"]; ok {
		t.Fatalf("unregistered harness kept in cache: %+v", got["ghost"])
	}
	if _, ok := got["opencode-acp"]; ok {
		t.Fatalf("harness without config synthesized: %+v", got["opencode-acp"])
	}

	claude, ok := got["claude-acp"]
	if !ok {
		t.Fatal("claude-acp missing from hydrated cache")
	}
	if !claude.Available || claude.Version != "2.1.0" || claude.ProbedAt != 1700000000000 {
		t.Fatalf("cached claude fields not preserved: %+v", claude)
	}
	if claude.CurrentModel != "claude-opus-4-6" {
		t.Fatalf("claude current model = %q, want fresh local config value", claude.CurrentModel)
	}
	ids := make([]string, len(claude.Models))
	for i, m := range claude.Models {
		ids[i] = m.ID
	}
	for _, want := range []string{"claude-sonnet-4-5", "claude-cached-only", "claude-opus-4-6", "claude-haiku-4-5"} {
		if !slices.Contains(ids, want) {
			t.Errorf("claude models missing %q: %v", want, ids)
		}
	}
	for _, m := range claude.Models {
		if m.Name == "" || m.Vendor == "" {
			t.Errorf("claude model not normalized: %+v", m)
		}
	}

	pi, ok := got["pi"]
	if !ok {
		t.Fatal("pi synthesized entry missing")
	}
	if !pi.Available || pi.Reason != "local_config" || pi.ProbedAt != 0 || pi.Protocol != "cli" {
		t.Fatalf("unexpected synthesized pi entry: %+v", pi)
	}
	if pi.CurrentModel != "anthropic/claude-sonnet-4-5" || pi.CurrentThoughtLevel != "high" || pi.ThoughtLevelConfigID != "thinking" {
		t.Fatalf("pi local config not hydrated: %+v", pi)
	}
	if len(pi.Models) != 3 || len(pi.ThoughtLevels) != 6 {
		t.Fatalf("pi catalog sizes: models=%d levels=%d", len(pi.Models), len(pi.ThoughtLevels))
	}
	for _, m := range pi.Models {
		if m.Name == "" || m.Vendor == "" {
			t.Errorf("pi model not normalized: %+v", m)
		}
	}
	if got := pi.Models[2]; got.ID != "deepseek/deepseek-r1" || got.Name != "DeepSeek R1" || got.Vendor != "deepseek" {
		t.Fatalf("pi models not normalized/sorted as expected: %+v", pi.Models)
	}
	for _, lv := range pi.ThoughtLevels {
		if lv.Name == "" {
			t.Errorf("pi thought level missing display name: %+v", lv)
		}
	}
}

func TestHydrateFromLocalConfigEmptyWithoutConfigOrCache(t *testing.T) {
	reg := NewRegistry(BuiltInProfiles())
	installed := map[string]bool{}
	for _, p := range reg.List() {
		installed[p.ID] = true
	}
	got := reg.HydrateFromLocalConfig(t.TempDir(), installed, nil)
	if len(got) != 0 {
		t.Fatalf("expected no synthesized entries without local config, got %+v", got)
	}
}

func TestInstalledMapReflectsPath(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry([]domain.HarnessProfile{
		{ID: "present", Protocol: "cli", Executable: exe},
		{ID: "absent", Protocol: "cli", Executable: "agenthub-definitely-not-on-path-xyz"},
		{ID: "blank", Protocol: "cli"},
	})
	got := reg.InstalledMap()
	if !got["present"] || got["absent"] || got["blank"] {
		t.Fatalf("unexpected InstalledMap: %+v", got)
	}
}
