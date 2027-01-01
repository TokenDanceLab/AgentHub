package harness

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// ProbeCacheFile is the engine data-dir file holding the non-secret probe
// catalog so the UI can show models before any ACP subprocess is started.
const ProbeCacheFile = "harness-probe-cache.json"

const maxProbeCacheBytes = 2 << 20

// cachedProbe mirrors only the non-secret catalog fields of domain.ProbeResult.
// Tokens, environment variables and auth grants are never serialized.
type cachedProbe struct {
	HarnessID            string                       `json:"harness_id"`
	Protocol             string                       `json:"protocol,omitempty"`
	Available            bool                         `json:"available"`
	AuthRequired         bool                         `json:"auth_required,omitempty"`
	Version              string                       `json:"version,omitempty"`
	Reason               string                       `json:"reason,omitempty"`
	MCPStdio             bool                         `json:"mcp_stdio,omitempty"`
	MCPHTTP              bool                         `json:"mcp_http,omitempty"`
	MCPSse               bool                         `json:"mcp_sse,omitempty"`
	Models               []domain.HarnessOptionChoice `json:"models,omitempty"`
	CurrentModel         string                       `json:"current_model,omitempty"`
	ModelConfigID        string                       `json:"model_config_id,omitempty"`
	ThoughtLevels        []domain.HarnessOptionChoice `json:"thought_levels,omitempty"`
	CurrentThoughtLevel  string                       `json:"current_thought_level,omitempty"`
	ThoughtLevelConfigID string                       `json:"thought_level_config_id,omitempty"`
	ProbedAt             int64                        `json:"probed_at,omitempty"`
}

func toCachedProbe(res domain.ProbeResult) cachedProbe {
	return cachedProbe{
		HarnessID:            res.HarnessID,
		Protocol:             res.Protocol,
		Available:            res.Available,
		AuthRequired:         res.AuthRequired,
		Version:              res.Version,
		Reason:               res.Reason,
		MCPStdio:             res.MCPStdio,
		MCPHTTP:              res.MCPHTTP,
		MCPSse:               res.MCPSse,
		Models:               slices.Clone(res.Models),
		CurrentModel:         res.CurrentModel,
		ModelConfigID:        res.ModelConfigID,
		ThoughtLevels:        slices.Clone(res.ThoughtLevels),
		CurrentThoughtLevel:  res.CurrentThoughtLevel,
		ThoughtLevelConfigID: res.ThoughtLevelConfigID,
		ProbedAt:             res.ProbedAt,
	}
}

func (c cachedProbe) probeResult(harnessID string) domain.ProbeResult {
	return domain.ProbeResult{
		HarnessID:            harnessID,
		Protocol:             c.Protocol,
		Available:            c.Available,
		AuthRequired:         c.AuthRequired,
		Version:              c.Version,
		Reason:               c.Reason,
		MCPStdio:             c.MCPStdio,
		MCPHTTP:              c.MCPHTTP,
		MCPSse:               c.MCPSse,
		Models:               slices.Clone(c.Models),
		CurrentModel:         c.CurrentModel,
		ModelConfigID:        c.ModelConfigID,
		ThoughtLevels:        slices.Clone(c.ThoughtLevels),
		CurrentThoughtLevel:  c.CurrentThoughtLevel,
		ThoughtLevelConfigID: c.ThoughtLevelConfigID,
		ProbedAt:             c.ProbedAt,
	}
}

// LoadProbeCache reads the persisted probe catalog. Missing, unreadable,
// oversized or corrupt files yield an empty map so startup never fails.
func LoadProbeCache(path string) map[string]domain.ProbeResult {
	out := make(map[string]domain.ProbeResult)
	path = strings.TrimSpace(path)
	if path == "" {
		return out
	}
	f, err := os.Open(path) // #nosec G304 -- engine data-dir path from the composition root.
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxProbeCacheBytes {
		return out
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxProbeCacheBytes+1))
	if err != nil || len(raw) > maxProbeCacheBytes {
		return out
	}
	var stored map[string]cachedProbe
	if err := json.Unmarshal(raw, &stored); err != nil {
		return out
	}
	for id, entry := range stored {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		out[id] = entry.probeResult(id)
	}
	return out
}

// SaveProbeCache atomically persists the probe catalog with owner-only
// permissions, stripping every field outside the non-secret catalog allowlist.
func SaveProbeCache(path string, results map[string]domain.ProbeResult) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	stored := make(map[string]cachedProbe, len(results))
	for id, res := range results {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		entry := toCachedProbe(res)
		entry.HarnessID = id
		stored[id] = entry
	}
	raw, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".harness-probe-cache-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// InstalledMap reports, for every profile in the registry, whether its
// executable currently resolves on PATH.
func (r *Registry) InstalledMap() map[string]bool {
	out := make(map[string]bool)
	if r == nil {
		return out
	}
	for _, p := range r.List() {
		exe := strings.TrimSpace(p.Executable)
		if exe == "" {
			out[p.ID] = false
			continue
		}
		_, err := exec.LookPath(exe)
		out[p.ID] = err == nil
	}
	return out
}

// HydrateFromLocalConfig builds the startup probe cache without spawning any
// subprocess. Cached entries are kept only for registered, installed harnesses;
// built-in adapters then overlay fresh values from read-only local config
// files, and synthesize an available entry when config reveals models.
// Synthesized entries leave ProbedAt at zero to distinguish them from full ACP
// probe results.
func (r *Registry) HydrateFromLocalConfig(home string, installed map[string]bool, cached map[string]domain.ProbeResult) map[string]domain.ProbeResult {
	out := make(map[string]domain.ProbeResult)
	if r == nil {
		return out
	}
	for _, p := range r.List() {
		if installed != nil && !installed[p.ID] {
			continue
		}
		entry, hasCached := cached[p.ID]
		adapter := AdapterFor(p.ID)
		var local LocalConfigDiscovery
		if adapter != nil {
			local = adapter.InspectLocalConfig(home)
		}
		if hasCached {
			entry.HarnessID = cmp.Or(entry.HarnessID, p.ID)
			entry.Protocol = cmp.Or(entry.Protocol, p.Protocol)
			if adapter != nil {
				mergeLocalConfig(&entry, local, p.ID)
			}
			out[p.ID] = entry
			continue
		}
		if adapter == nil || (local.CurrentModel == "" && len(local.Models) == 0) {
			continue
		}
		res := domain.ProbeResult{
			HarnessID: p.ID,
			Protocol:  p.Protocol,
			Available: true,
			Reason:    "local_config",
		}
		mergeLocalConfig(&res, local, p.ID)
		out[p.ID] = res
	}
	return out
}

func mergeLocalConfig(res *domain.ProbeResult, local LocalConfigDiscovery, harnessID string) {
	if local.CurrentModel != "" {
		res.CurrentModel = local.CurrentModel
	}
	seen := make(map[string]struct{}, len(res.Models)+len(local.Models))
	for _, m := range res.Models {
		seen[m.ID] = struct{}{}
	}
	for _, m := range local.Models {
		if m.ID == "" {
			continue
		}
		if _, ok := seen[m.ID]; ok {
			continue
		}
		seen[m.ID] = struct{}{}
		name := FormatModelName(m.ID, m.Name)
		m.Name = name
		if m.Vendor == "" {
			m.Vendor = DetectVendor(m.ID, name, harnessID)
		}
		res.Models = append(res.Models, m)
	}
	if res.CurrentModel != "" {
		if _, ok := seen[res.CurrentModel]; !ok {
			name := FormatModelName(res.CurrentModel, "")
			res.Models = append([]domain.HarnessOptionChoice{{
				ID:     res.CurrentModel,
				Name:   name,
				Vendor: DetectVendor(res.CurrentModel, name, harnessID),
			}}, res.Models...)
		}
	}
	if len(res.ThoughtLevels) == 0 && len(local.ThoughtLevels) > 0 {
		res.ThoughtLevels = make([]domain.HarnessOptionChoice, 0, len(local.ThoughtLevels))
		for _, t := range local.ThoughtLevels {
			t.Name = FormatEffortName(t.ID, t.Name)
			res.ThoughtLevels = append(res.ThoughtLevels, t)
		}
	}
	if local.ThoughtLevelConfigID != "" {
		res.ThoughtLevelConfigID = local.ThoughtLevelConfigID
	}
	if local.CurrentThoughtLevel != "" {
		res.CurrentThoughtLevel = local.CurrentThoughtLevel
	}
	if local.Warning != "" && res.Reason != "local_config" && !strings.Contains(res.Reason, local.Warning) {
		if res.Reason == "" {
			res.Reason = local.Warning
		} else {
			res.Reason = res.Reason + " (" + local.Warning + ")"
		}
	}
}
