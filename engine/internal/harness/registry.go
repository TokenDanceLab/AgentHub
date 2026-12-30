package harness

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// Registry is configured at startup, then shared read-only across runs.
type Registry struct {
	profiles []domain.HarnessProfile
	drivers  map[string]domain.HarnessDriver
}

func NewRegistry(profiles []domain.HarnessProfile, drivers ...domain.HarnessDriver) *Registry {
	r := &Registry{profiles: cloneProfiles(profiles), drivers: make(map[string]domain.HarnessDriver)}
	for _, d := range drivers {
		r.Register(d)
	}
	return r
}

func (r *Registry) Register(d domain.HarnessDriver) { r.drivers[d.Protocol()] = d }

func cloneProfiles(in []domain.HarnessProfile) []domain.HarnessProfile {
	out := slices.Clone(in)
	for i, p := range out {
		out[i].Args = slices.Clone(p.Args)
		out[i].ConfigPaths = slices.Clone(p.ConfigPaths)
		out[i].AuthEnvKeys = slices.Clone(p.AuthEnvKeys)
	}
	return out
}
func (r *Registry) List() []domain.HarnessProfile { return cloneProfiles(r.profiles) }
func (r *Registry) Get(id string) (domain.HarnessProfile, bool) {
	for i, p := range r.profiles {
		if p.ID == id {
			return cloneProfiles(r.profiles[i : i+1])[0], true
		}
	}
	return domain.HarnessProfile{}, false
}
func (r *Registry) resolve(id string) (domain.HarnessProfile, domain.HarnessDriver, error) {
	p, ok := r.Get(id)
	if !ok {
		return p, nil, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness")
	}
	d := r.drivers[p.Protocol]
	if d == nil {
		return p, nil, domain.NewError(domain.ErrCodeHarnessUnavailable, "no driver for harness protocol")
	}
	return p, d, nil
}
func (r *Registry) Probe(ctx context.Context, id string) (domain.ProbeResult, error) {
	p, d, err := r.resolve(id)
	if err != nil {
		return domain.ProbeResult{HarnessID: id, Protocol: p.Protocol, Reason: err.Error()}, err
	}
	return d.Probe(ctx, p)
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
