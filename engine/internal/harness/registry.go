package harness

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"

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

// ResolveExecutable pins the command before the supervisor changes directories.
func ResolveExecutable(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return "", domain.WrapError(domain.ErrCodeHarnessUnavailable, "harness executable unavailable", err)
	}
	return path, nil
}
