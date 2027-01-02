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

// CommandPolicy restricts where a first-party runner's executable may come from.
type CommandPolicy struct {
	// Official allows the official install directory and the sidecar next to
	// the AgentHub executable as fallbacks after PATH.
	Official bool
	// Confined rejects PATH entries inside the process working directory and
	// the turn's workspace, so a program shipped with an opened project is
	// never launched under a built-in runner's name.
	Confined bool
}

// CommandPolicyProvider is implemented by adapters whose runner is resolved
// under a restricted policy instead of the plain PATH lookup.
type CommandPolicyProvider interface {
	CommandPolicy() CommandPolicy
}

// hostExecutable is a seam for tests; production always reads the running binary.
var hostExecutable = os.Executable

// SidecarDir is the directory holding the AgentHub executable and any sidecar
// runner placed next to it. For a macOS app bundle it is the enclosing folder.
func SidecarDir() (string, error) {
	host, err := hostExecutable()
	if err != nil {
		return "", err
	}
	return sidecarDirFor(host), nil
}

func sidecarDirFor(host string) string {
	dir := filepath.Dir(host)
	contents := filepath.Dir(dir)
	bundle := filepath.Dir(contents)
	if filepath.Base(dir) == "MacOS" && filepath.Base(contents) == "Contents" && strings.HasSuffix(bundle, ".app") {
		return bundle
	}
	return dir
}

// InstallDir is the official install directory shared with the TokenDance Code
// installer scripts: ~/.tokendance/bin.
func InstallDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", os.ErrNotExist
	}
	return filepath.Join(home, ".tokendance", "bin"), nil
}

// locatedBinary resolves name inside a fixed directory under the platform's
// executable rules instead of trusting a bare file name.
func locatedBinary(dir, name string) (string, error) {
	candidate := filepath.Join(dir, name)
	if runtime.GOOS == "windows" && filepath.Ext(candidate) == "" {
		candidate += ".exe"
	}
	resolved, err := exec.LookPath(candidate)
	if err != nil || !filepath.IsAbs(resolved) {
		return "", os.ErrNotExist
	}
	return resolved, nil
}

func hasPathSeparator(name string) bool {
	if runtime.GOOS == "windows" {
		return strings.ContainsAny(name, `/\`)
	}
	return strings.ContainsRune(name, '/')
}

// withinExcluded reports whether candidate lives in the process working
// directory or the turn's workspace, directly or through a symlink.
func withinExcluded(candidate, workspace string) bool {
	var roots []string
	if cwd, err := os.Getwd(); err == nil {
		roots = append(roots, cwd)
	}
	if filepath.IsAbs(workspace) {
		roots = append(roots, workspace)
	}
	dirs := pathVariants(filepath.Dir(candidate))
	if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
		dirs = append(dirs, pathVariants(filepath.Dir(resolved))...)
	}
	for _, root := range roots {
		for _, r := range pathVariants(root) {
			for _, dir := range dirs {
				if underRoot(r, dir) {
					return true
				}
			}
		}
	}
	return false
}

func pathVariants(path string) []string {
	out := []string{filepath.Clean(path)}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		out = append(out, filepath.Clean(resolved))
	}
	return out
}

func underRoot(root, dir string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		root, dir = strings.ToLower(root), strings.ToLower(dir)
	}
	if dir == root {
		return true
	}
	if !strings.HasSuffix(root, string(filepath.Separator)) {
		root += string(filepath.Separator)
	}
	return strings.HasPrefix(dir, root)
}

// ResolveProfileCommand pins the executable and argv before switching to the
// worktree. An explicit absolute path wins, then PATH, then the official
// install directory and finally the sidecar next to the AgentHub executable
// when the adapter's policy allows them. Relative results are never accepted,
// and a confined profile never takes PATH entries from the process working
// directory or the turn's workspace.
func ResolveProfileCommand(p domain.HarnessProfile, workspace string) (string, []string, error) {
	name := strings.TrimSpace(p.Executable)
	unavailable := func(err error) (string, []string, error) {
		return "", nil, domain.WrapError(domain.ErrCodeHarnessUnavailable, "harness executable unavailable", err)
	}
	if name == "" {
		return unavailable(nil)
	}
	policy := CommandPolicy{}
	if a := AdapterFor(p.ID); a != nil {
		if provider, ok := a.(CommandPolicyProvider); ok {
			policy = provider.CommandPolicy()
		}
	}
	path, err := exec.LookPath(name)
	if err == nil && filepath.IsAbs(path) && (hasPathSeparator(name) || !policy.Confined || !withinExcluded(path, workspace)) {
		return launchCommand(path, p.Args)
	}
	if !hasPathSeparator(name) && policy.Official {
		for _, dir := range []func() (string, error){InstallDir, SidecarDir} {
			base, dirErr := dir()
			if dirErr != nil {
				continue
			}
			if found, findErr := locatedBinary(base, name); findErr == nil {
				return launchCommand(found, p.Args)
			}
		}
	}
	return unavailable(err)
}

// Windows CreateProcess cannot launch .cmd wrappers directly. Only the
// standard npm Node shim and the standard Electron-as-Node shim are translated
// into a direct executable launch; never pass instructions through cmd.exe.
func launchCommand(path string, args []string) (string, []string, error) {
	if runtime.GOOS != "windows" || strings.EqualFold(filepath.Ext(path), ".exe") || strings.EqualFold(filepath.Ext(path), ".com") {
		return path, args, nil
	}
	unavailable := domain.NewError(domain.ErrCodeHarnessUnavailable, "unsupported launcher: configure a native executable or a standard npm or Electron Node shim")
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
	dir := filepath.Dir(path)
	if match := npmEntry.FindSubmatch(raw); match != nil && strings.Contains(string(raw), `SET "_prog=node"`) {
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
	if shim, ok := electronNodeShim(raw, dir); ok {
		return shim.executable, append(shim.prefix, args...), nil
	}
	return "", nil, unavailable
}

var npmEntry = regexp.MustCompile(`"%_prog%"[ \t]+"%dp0%\\(node_modules\\(?:[a-zA-Z0-9_@-][a-zA-Z0-9_@.-]*\\)*[a-zA-Z0-9_-][a-zA-Z0-9_.-]*\.[cm]?js)"[ \t]+%\*\s*$`)

// electronNodeShim matches the shim Electron applications generate to expose a
// CLI in Node mode: it sets ELECTRON_RUN_AS_NODE=1 and runs the Electron binary
// with --expose-internals and the packaged CLI entry. The adapter supplies the
// matching environment value (see RunnerEnvProvider); the shim only decides
// which binary and entry point to launch.
var electronNodeShimPattern = regexp.MustCompile(`(?i)^@echo off\r?\nsetlocal DisableDelayedExpansion\r?\nset "ELECTRON_RUN_AS_NODE=1"\r?\n"%~dp0([^"%\r\n]+)" --expose-internals "%~dp0([^"%\r\n]+)" %\*\r?\nexit /b %errorlevel%\r?\n?$`)

type electronShim struct {
	executable string
	prefix     []string
}

func electronNodeShim(raw []byte, dir string) (electronShim, bool) {
	match := electronNodeShimPattern.FindSubmatch(raw)
	if match == nil {
		return electronShim{}, false
	}
	executable := filepath.Clean(filepath.Join(dir, string(match[1])))
	script := filepath.Clean(filepath.Join(dir, string(match[2])))
	if !filepath.IsAbs(executable) || !strings.EqualFold(filepath.Ext(executable), ".exe") || !isRegularFile(executable) || !electronResourceExists(script) {
		return electronShim{}, false
	}
	return electronShim{executable: executable, prefix: []string{"--expose-internals", script}}, true
}

// electronResourceExists accepts a plain file or a path inside a packaged
// Electron archive. Files inside app.asar are only visible to Electron's own
// filesystem layer, so the enclosing archive is verified instead.
func electronResourceExists(script string) bool {
	if isRegularFile(script) {
		return true
	}
	parts := strings.Split(filepath.ToSlash(script), "/")
	for i, part := range parts {
		if strings.HasSuffix(strings.ToLower(part), ".asar") {
			return isRegularFile(filepath.FromSlash(strings.Join(parts[:i+1], "/")))
		}
	}
	return false
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
