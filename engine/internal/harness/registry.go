package harness

import (
	"cmp"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

var validCustomHarnessID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// Registry holds built-in + startup profiles alongside hot-reloaded custom profiles.
type Registry struct {
	mu       sync.RWMutex
	base     []domain.HarnessProfile
	profiles []domain.HarnessProfile
	drivers  map[string]domain.HarnessDriver
}

func NewRegistry(profiles []domain.HarnessProfile, drivers ...domain.HarnessDriver) *Registry {
	base := cloneProfiles(profiles)
	r := &Registry{base: base, profiles: cloneProfiles(base), drivers: make(map[string]domain.HarnessDriver)}
	for _, d := range drivers {
		r.Register(d)
	}
	return r
}

func (r *Registry) Register(d domain.HarnessDriver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drivers[d.Protocol()] = d
}

// HasDriver reports whether a runtime driver is registered for protocol.
func (r *Registry) HasDriver(protocol string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.drivers[strings.ToLower(strings.TrimSpace(protocol))]
	return ok
}

// ValidateCustomProfiles normalizes user-defined harness profiles and rejects
// collisions with base/built-in IDs or invalid protocols.
func (r *Registry) ValidateCustomProfiles(in []domain.HarnessProfile) ([]domain.HarnessProfile, error) {
	r.mu.RLock()
	baseIDs := make(map[string]struct{}, len(r.base))
	for _, p := range r.base {
		baseIDs[p.ID] = struct{}{}
	}
	r.mu.RUnlock()

	out := make([]domain.HarnessProfile, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw.ID)
		if !validCustomHarnessID.MatchString(id) {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "invalid custom harness id: "+id)
		}
		if _, builtIn := baseIDs[id]; builtIn {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "custom harness id conflicts with built-in harness: "+id)
		}
		if _, dup := seen[id]; dup {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "duplicate custom harness id: "+id)
		}
		seen[id] = struct{}{}
		proto := strings.ToLower(strings.TrimSpace(raw.Protocol))
		if proto == "" || (!r.HasDriver(proto) && proto != "acp" && proto != "cli") {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "unsupported custom harness protocol: "+proto)
		}
		exe := strings.TrimSpace(raw.Executable)
		if exe == "" {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "custom harness executable is required")
		}
		p := domain.HarnessProfile{
			ID:           id,
			DisplayName:  cmp.Or(strings.TrimSpace(raw.DisplayName), id),
			Protocol:     proto,
			Executable:   exe,
			Args:         cleanStringSlice(raw.Args),
			AuthEnvKeys:  cleanStringSlice(raw.AuthEnvKeys),
			ConfigPaths:  cleanStringSlice(raw.ConfigPaths),
			Capabilities: raw.Capabilities,
			Custom:       true,
		}
		if proto == "acp" {
			p.PromptMode = "acp"
			p.OutputFormat = "acp"
			p.Capabilities.Streaming = true
			p.Capabilities.InteractivePermissions = true
			p.Capabilities.SessionResume = true
			p.Capabilities.MCPStdio = true
		} else {
			p.PromptMode = cmp.Or(strings.TrimSpace(raw.PromptMode), "arg")
			p.OutputFormat = cmp.Or(strings.TrimSpace(raw.OutputFormat), "text")
			if (p.PromptMode != "arg" && p.PromptMode != "stdin") || (p.OutputFormat != "text" && p.OutputFormat != "stream-json") {
				return nil, domain.NewError(domain.ErrCodeInvalidRequest, "invalid CLI modes for custom harness "+id)
			}
			p.Capabilities = domain.HarnessCapabilities{Streaming: true, NativeSkills: raw.Capabilities.NativeSkills}
		}
		out = append(out, p)
	}
	return out, nil
}

func cleanStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	var out []string
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (r *Registry) SetCustomProfiles(custom []domain.HarnessProfile) error {
	normalized, err := r.ValidateCustomProfiles(custom)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	combined := make([]domain.HarnessProfile, 0, len(r.base)+len(normalized))
	combined = append(combined, cloneProfiles(r.base)...)
	combined = append(combined, cloneProfiles(normalized)...)
	r.profiles = combined
	return nil
}

func cloneProfiles(in []domain.HarnessProfile) []domain.HarnessProfile {
	out := slices.Clone(in)
	for i, p := range out {
		out[i].Args = slices.Clone(p.Args)
		out[i].ConfigPaths = slices.Clone(p.ConfigPaths)
		out[i].AuthEnvKeys = slices.Clone(p.AuthEnvKeys)
		if p.SetupHints != nil {
			h := *p.SetupHints
			out[i].SetupHints = &h
		}
	}
	return out
}
func (r *Registry) List() []domain.HarnessProfile {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneProfiles(r.profiles)
}
func (r *Registry) Get(id string) (domain.HarnessProfile, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for i, p := range r.profiles {
		if p.ID == id {
			return cloneProfiles(r.profiles[i : i+1])[0], true
		}
	}
	return domain.HarnessProfile{}, false
}
func (r *Registry) resolve(id string) (domain.HarnessProfile, domain.HarnessDriver, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var p domain.HarnessProfile
	found := false
	for i, cand := range r.profiles {
		if cand.ID == id {
			p = cloneProfiles(r.profiles[i : i+1])[0]
			found = true
			break
		}
	}
	if !found {
		return p, nil, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness")
	}
	d := r.drivers[p.Protocol]
	if d == nil {
		return p, nil, domain.NewError(domain.ErrCodeHarnessUnavailable, "no driver for harness protocol")
	}
	return p, d, nil
}
func (r *Registry) Probe(ctx context.Context, id string) (domain.ProbeResult, error) {
	return r.ProbeWithOptions(ctx, id, domain.ProbeOptions{})
}
func (r *Registry) ProbeWithOptions(ctx context.Context, id string, opts domain.ProbeOptions) (domain.ProbeResult, error) {
	p, d, err := r.resolve(id)
	if err != nil {
		return domain.ProbeResult{HarnessID: id, Protocol: p.Protocol, Reason: err.Error()}, err
	}
	var res domain.ProbeResult
	if pr, ok := d.(domain.ProbeRequester); ok {
		res, err = pr.ProbeWithOptions(ctx, p, opts)
	} else {
		res, err = d.Probe(ctx, p)
	}
	NormalizeProbeResult(&res, userHomeDir())
	return res, err
}
func (r *Registry) RunTurn(ctx context.Context, id string, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	p, d, err := r.resolve(id)
	if err != nil {
		return domain.TurnResult{Quiescent: true}, err
	}
	return d.RunTurn(ctx, p, req, sink)
}
func (r *Registry) Cancel(ctx context.Context, id string, owner domain.RunIdentity) error {
	_, d, err := r.resolve(id)
	if err != nil {
		return err
	}
	return d.Cancel(ctx, owner)
}

// ResolveCommand pins the executable and argv before switching to the worktree.
// Windows CreateProcess cannot launch npm .cmd wrappers directly. Only accept
// the standard node entry point; never pass instructions through cmd.exe.
func ResolveCommand(name string, args []string) (string, []string, error) {
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return "", nil, domain.WrapError(domain.ErrCodeHarnessUnavailable, "harness executable unavailable", err)
	}
	if runtime.GOOS != "windows" || strings.EqualFold(filepath.Ext(path), ".exe") || strings.EqualFold(filepath.Ext(path), ".com") {
		return path, args, nil
	}
	unavailable := domain.NewError(domain.ErrCodeHarnessUnavailable, "unsupported launcher: configure a native executable or a standard npm Node shim")
	if !strings.EqualFold(filepath.Ext(path), ".cmd") {
		return "", nil, unavailable
	}
	f, err := os.Open(path) // #nosec G304 -- absolute command resolved from the configured harness.
	if err != nil {
		return "", nil, unavailable
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil || len(raw) > 8192 {
		return "", nil, unavailable
	}
	match := npmEntry.FindSubmatch(raw)
	if match == nil || !strings.Contains(string(raw), `SET "_prog=node"`) {
		return "", nil, unavailable
	}
	dir := filepath.Dir(path)
	script := filepath.Join(dir, string(match[1]))
	if info, err := os.Stat(script); err != nil || !info.Mode().IsRegular() {
		return "", nil, unavailable
	}
	node := filepath.Join(dir, "node.exe")
	if _, err := exec.LookPath(node); err != nil {
		node, err = exec.LookPath("node.exe")
		if err != nil || !filepath.IsAbs(node) {
			return "", nil, domain.NewError(domain.ErrCodeHarnessUnavailable, "Node.js is required for this harness")
		}
	}
	return node, append([]string{script}, args...), nil
}

var npmEntry = regexp.MustCompile(`"%_prog%"[ \t]+"%dp0%\\(node_modules\\(?:[a-zA-Z0-9_@-][a-zA-Z0-9_@.-]*\\)*[a-zA-Z0-9_-][a-zA-Z0-9_.-]*\.[cm]?js)"[ \t]+%\*\s*$`)
