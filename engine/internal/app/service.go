package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/eventbus"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/mcpconfig"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

type DriverFactory func(domain.SupervisorFactory, harness.EnvBuilder) domain.HarnessDriver

type CheckTemplate struct {
	Name       string
	Executable string
	Args       []string
	Timeout    time.Duration
}

func (c CheckTemplate) digest() string {
	h := sha256.New()
	_, _ = h.Write([]byte(c.Name + "\x00" + c.Executable + "\x00" + strings.Join(c.Args, "\x00")))
	return hex.EncodeToString(h.Sum(nil))
}

func DefaultCheckTemplates() map[string]CheckTemplate {
	return map[string]CheckTemplate{
		"go-test": {Name: "go-test", Executable: "go", Args: []string{"test", "./..."}, Timeout: 5 * time.Minute},
		"go-vet":  {Name: "go-vet", Executable: "go", Args: []string{"vet", "./..."}, Timeout: 2 * time.Minute},
	}
}

type ServiceOptions struct {
	Store           domain.Store
	Adapter         domain.VcsAdapter
	Workspace       domain.WorkspaceStore
	Events          domain.EventBus
	Harnesses       *harness.Registry
	Profiles        []domain.HarnessProfile
	EnvBuilder      harness.EnvBuilder
	Supervisors     domain.SupervisorFactory
	Checks          map[string]CheckTemplate
	DriverFactories []DriverFactory
	ExtraDrivers    []domain.HarnessDriver
	ScratchRoot     string
	ProbeCachePath  string
	DataDir         string
	UserHome        string
	RunnerInstall   harness.RunnerInstallOptions
}

type scopeProvider interface {
	ScopeJSON() string
}

type scopedSupervisor struct {
	inner domain.ProcessSupervisor
	svc   *Service
}

func (s *scopedSupervisor) Start(ctx context.Context, spec domain.ProcSpec) (domain.ProcStreams, error) {
	if run := s.svc.activeRun(spec.ScopeID); run.output != nil {
		if err := run.output.configure(spec.Env); err != nil {
			return domain.ProcStreams{}, err
		}
	}
	streams, err := s.inner.Start(ctx, spec)
	if err != nil {
		return streams, err
	}
	if spec.ScopeID != "" {
		if sp, ok := s.inner.(scopeProvider); ok {
			if scope := sp.ScopeJSON(); scope != "" {
				if err := s.svc.store.UpdateRunScope(context.Background(), spec.ScopeID, scope); err != nil {
					if streams.Stdin != nil {
						_ = streams.Stdin.Close()
					}
					if streams.Stdout != nil {
						_ = streams.Stdout.Close()
					}
					if streams.Stderr != nil {
						_ = streams.Stderr.Close()
					}
					cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
					defer done()
					if cancelErr := s.inner.Cancel(cleanup); cancelErr != nil {
						_ = s.inner.ForceKill()
					}
					if _, waitErr := s.inner.WaitQuiescent(cleanup); waitErr != nil {
						_ = s.inner.ForceKill()
						return domain.ProcStreams{}, domain.WrapError(domain.ErrCodeProcessTreeUnconfirmed, "failed to persist process scope and confirm drain", errors.Join(err, waitErr))
					}
					return domain.ProcStreams{}, domain.WrapError(domain.ErrCodeThreadBusy, "failed to persist process scope", err)
				}
			}
		}
	}
	return streams, nil
}
func (s *scopedSupervisor) ScopeJSON() string {
	if sp, ok := s.inner.(scopeProvider); ok {
		return sp.ScopeJSON()
	}
	return ""
}
func (s *scopedSupervisor) Cancel(ctx context.Context) error { return s.inner.Cancel(ctx) }
func (s *scopedSupervisor) ForceKill() error                 { return s.inner.ForceKill() }
func (s *scopedSupervisor) WaitQuiescent(ctx context.Context) (domain.ProcExit, error) {
	return s.inner.WaitQuiescent(ctx)
}
func (s *scopedSupervisor) Close() error { return s.inner.Close() }

type Service struct {
	store       domain.Store
	adapter     domain.VcsAdapter
	workspace   domain.WorkspaceStore
	events      domain.EventBus
	harnesses   *harness.Registry
	broker      *harness.InteractionBroker
	supervisors domain.SupervisorFactory
	checks      map[string]CheckTemplate
	scratchRoot string
	dataDir     string
	userHome    string

	runnerInstall harness.RunnerInstallOptions

	threadMu    sync.Mutex
	threadLocks map[string]*sync.Mutex

	runsMu sync.Mutex
	runs   map[string]activeRun

	probeMu        sync.RWMutex
	probeCache     map[string]domain.ProbeResult
	probeCachePath string

	commandsMu      sync.RWMutex
	harnessCommands map[string][]domain.AgentCommand

	setupMu        sync.Mutex
	worktreeSetups map[string]bool

	// Serialize the read-modify-write of persisted settings so concurrent
	// PATCHes cannot drop each other's fields.
	envSettingsMu     sync.Mutex
	projectSettingsMu sync.Mutex

	// In-memory delegation auto-wakeup batches, armed child IDs per parent.
	// Deliberately not persisted so no storage schema change is needed.
	wakeupMu      sync.Mutex
	wakeupParents map[string]map[string]bool

	wg sync.WaitGroup
}

var _ domain.EngineService = (*Service)(nil)

func NewService(opts ServiceOptions) (*Service, error) {
	if opts.Store == nil || opts.Adapter == nil {
		return nil, errors.New("engine service requires store and adapter")
	}
	baseFactory := opts.Supervisors
	if baseFactory == nil {
		baseFactory = proc.NewSupervisor
	}
	svc := &Service{
		store:       opts.Store,
		runs:        make(map[string]activeRun),
		scratchRoot: strings.TrimSpace(opts.ScratchRoot),
		dataDir:     strings.TrimSpace(opts.DataDir),
		userHome:    strings.TrimSpace(opts.UserHome),

		runnerInstall: opts.RunnerInstall,
	}
	if svc.userHome == "" {
		svc.userHome, _ = os.UserHomeDir()
	}
	trackedFactory := func() domain.ProcessSupervisor {
		return &scopedSupervisor{inner: baseFactory(), svc: svc}
	}
	if opts.Harnesses == nil {
		profiles := opts.Profiles
		if len(profiles) == 0 {
			profiles = harness.BuiltInProfiles()
		}
		envBuilder := opts.EnvBuilder
		if envBuilder == nil {
			envBuilder = func(authKeys []string) ([]string, error) {
				return proc.SanitizeEnv(os.Environ(), authKeys, nil)
			}
		}
		drivers := make([]domain.HarnessDriver, 0, len(opts.DriverFactories)+len(opts.ExtraDrivers))
		for _, factory := range opts.DriverFactories {
			if factory != nil {
				drivers = append(drivers, factory(trackedFactory, envBuilder))
			}
		}
		drivers = append(drivers, opts.ExtraDrivers...)
		opts.Harnesses = harness.NewRegistry(profiles, drivers...)
	}
	checks := DefaultCheckTemplates()
	for k, v := range opts.Checks {
		checks[k] = v
	}
	events := opts.Events
	if events == nil {
		events = eventbus.New()
	}
	svc.adapter = opts.Adapter
	svc.workspace = opts.Workspace
	svc.events = events
	svc.harnesses = opts.Harnesses
	svc.supervisors = trackedFactory
	svc.checks = checks
	svc.threadLocks = make(map[string]*sync.Mutex)
	svc.wakeupParents = make(map[string]map[string]bool)
	svc.probeCache = make(map[string]domain.ProbeResult)
	svc.probeCachePath = strings.TrimSpace(opts.ProbeCachePath)
	svc.harnessCommands = make(map[string][]domain.AgentCommand)
	svc.worktreeSetups = make(map[string]bool)
	svc.broker = harness.NewInteractionBroker(opts.Store, func(inter domain.Interaction) {
		svc.publish(domain.LiveEvent{
			Kind:      "change",
			EventType: "interaction.pending",
			RunID:     inter.RunID,
			Summary:   inter.ActionSummary,
		})
	})
	if env, err := opts.Store.GetEnvironment(context.Background()); err == nil && len(env.Settings.CustomHarnesses) > 0 {
		_ = svc.harnesses.SetCustomProfiles(env.Settings.CustomHarnesses)
	}
	if !isDemoHarness(svc.harnesses.List()) {
		home, _ := os.UserHomeDir()
		cached := harness.LoadProbeCache(svc.probeCachePath)
		svc.probeCache = svc.harnesses.HydrateFromLocalConfig(home, svc.harnesses.InstalledMap(), cached)
	}
	return svc, nil
}

func isDemoHarness(profiles []domain.HarnessProfile) bool {
	for _, p := range profiles {
		if p.ID == "demo" || p.Protocol == "demo" {
			return true
		}
	}
	return false
}

type activeRun struct {
	cancel  context.CancelFunc
	harness string
	output  *runSink
	pending *pendingFailure
}

type pendingFailure struct {
	run   domain.Run
	check *domain.Check
}

func (s *Service) releaseRun(id string, cancel context.CancelFunc) {
	cancel()
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	if s.runs[id].pending == nil {
		delete(s.runs, id)
	}
}

func (s *Service) activeRun(id string) activeRun {
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	return s.runs[id]
}

func (s *Service) Shutdown() {
	s.runsMu.Lock()
	for _, run := range s.runs {
		if run.cancel != nil {
			run.cancel()
		}
	}
	s.runsMu.Unlock()
	s.wg.Wait()
}

func (s *Service) lockThread(threadID string) func() {
	s.threadMu.Lock()
	mu, ok := s.threadLocks[threadID]
	if !ok {
		mu = &sync.Mutex{}
		s.threadLocks[threadID] = mu
	}
	s.threadMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

const maxEventReplay = 200

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func isEphemeralChangeEvent(eventType string) bool {
	switch eventType {
	case "harness.probed", "harness.commands_updated", "project.git_initialized",
		"workspace.attachment_saved", "run.storage_blocked", "events.overflow":
		return true
	default:
		return false
	}
}

func (s *Service) publish(ev domain.LiveEvent) {
	if s.events == nil {
		return
	}
	if ev.Kind == "change" && ev.Seq == 0 && !isEphemeralChangeEvent(ev.EventType) && s.store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		seq, err := s.store.LatestEventSeq(ctx)
		cancel()
		if err == nil && seq > 0 {
			ev.Seq = seq
		}
	}
	s.events.Publish(ev)
}

func (s *Service) SubscribeEvents(ctx context.Context) (<-chan domain.LiveEvent, error) {
	return s.SubscribeEventsSince(ctx, 0)
}

func (s *Service) SubscribeEventsSince(ctx context.Context, since int64) (<-chan domain.LiveEvent, error) {
	if since <= 0 {
		return s.events.Subscribe(ctx)
	}
	liveCtx, liveCancel := context.WithCancel(ctx)
	// Subscribe to live events before querying the store so no event committed
	// between the replay query and live forwarding can fall into a gap.
	live, err := s.events.Subscribe(liveCtx)
	if err != nil {
		liveCancel()
		return nil, err
	}
	if s.store == nil {
		out := make(chan domain.LiveEvent, 64)
		go func() {
			defer close(out)
			defer liveCancel()
			select {
			case out <- domain.LiveEvent{Kind: "reset", Summary: "store_unavailable"}:
			case <-ctx.Done():
				return
			}
			for {
				select {
				case <-ctx.Done():
					return
				case ev, ok := <-live:
					if !ok {
						return
					}
					select {
					case out <- ev:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
		return out, nil
	}

	latestSeq, err := s.store.LatestEventSeq(ctx)
	if err != nil {
		liveCancel()
		return nil, err
	}

	var missed []domain.Event
	if since <= latestSeq {
		missed, err = s.store.ListEventsSince(ctx, "", since, maxEventReplay+1)
		if err != nil {
			liveCancel()
			return nil, err
		}
	}

	out := make(chan domain.LiveEvent, 64)
	go func() {
		defer close(out)
		defer liveCancel()
		send := func(ev domain.LiveEvent) bool {
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				return false
			}
		}

		replayedUpTo := since
		switch {
		case since > latestSeq:
			if !send(domain.LiveEvent{Kind: "reset", Seq: latestSeq, Summary: "cursor_ahead"}) {
				return
			}
			replayedUpTo = latestSeq
		case len(missed) > maxEventReplay:
			if !send(domain.LiveEvent{Kind: "reset", Seq: latestSeq, Summary: "replay_window_exceeded"}) {
				return
			}
			replayedUpTo = latestSeq
		default:
			for _, ev := range missed {
				if !send(domain.LiveEvent{
					Kind:      "change",
					Seq:       ev.Seq,
					ThreadID:  derefString(ev.ThreadID),
					RunID:     derefString(ev.RunID),
					EventType: ev.EventType,
				}) {
					return
				}
				replayedUpTo = ev.Seq
			}
		}

		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-live:
				if !ok {
					return
				}
				if ev.Kind == "change" && ev.Seq > 0 && ev.Seq <= replayedUpTo {
					continue
				}
				if !send(ev) {
					return
				}
			}
		}
	}()
	return out, nil
}

func (s *Service) UpdateEnvironmentSettings(ctx context.Context, in domain.EnvironmentSettingsPatch) (domain.EnvironmentMeta, error) {
	s.envSettingsMu.Lock()
	defer s.envSettingsMu.Unlock()
	current, err := s.store.GetEnvironment(ctx)
	if err != nil {
		if !domain.HasCode(err, domain.ErrCodeNotFound) {
			return domain.EnvironmentMeta{}, err
		}
		current = domain.EnvironmentMeta{Settings: domain.DefaultEnvironmentSettings()}
	} else if current.Settings.DefaultEnvMode == "" && current.Settings.BranchPrefix == "" && current.Settings.DefaultRuntimeMode == "" {
		current.Settings = domain.DefaultEnvironmentSettings()
	}
	settings := current.Settings
	if in.DefaultEnvMode != nil {
		mode := *in.DefaultEnvMode
		if mode != domain.EnvModeLocal && mode != domain.EnvModeWorktree {
			return domain.EnvironmentMeta{}, domain.NewError(domain.ErrCodeInvalidRequest, "default_env_mode must be local or worktree")
		}
		settings.DefaultEnvMode = mode
	}
	if in.DefaultRuntimeMode != nil {
		mode := *in.DefaultRuntimeMode
		if mode != domain.RuntimeModeSupervised && mode != domain.RuntimeModeAutoEdit && mode != domain.RuntimeModeFullAccess {
			return domain.EnvironmentMeta{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid default_runtime_mode")
		}
		settings.DefaultRuntimeMode = mode
	}
	if in.WorktreeRoot != nil {
		settings.WorktreeRoot = strings.TrimSpace(*in.WorktreeRoot)
	}
	if in.BranchPrefix != nil {
		prefix := strings.TrimSpace(*in.BranchPrefix)
		if prefix == "" {
			prefix = "agenthub/"
		}
		if strings.HasPrefix(prefix, "-") || strings.Contains(prefix, "..") || strings.ContainsAny(prefix, " \t\r\n\\:~^?*[]") {
			return domain.EnvironmentMeta{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid branch_prefix")
		}
		settings.BranchPrefix = prefix
	}
	if in.EnabledHarnesses != nil {
		enabled := make([]string, 0, len(*in.EnabledHarnesses))
		seen := make(map[string]struct{}, len(*in.EnabledHarnesses))
		for _, raw := range *in.EnabledHarnesses {
			id := strings.TrimSpace(raw)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			enabled = append(enabled, id)
		}
		settings.EnabledHarnesses = enabled
	}
	if in.CustomHarnesses != nil {
		normalized, err := s.harnesses.ValidateCustomProfiles(*in.CustomHarnesses)
		if err != nil {
			return domain.EnvironmentMeta{}, err
		}
		settings.CustomHarnesses = normalized
	}
	if in.MCPServers != nil {
		if err := mcpconfig.ValidateServers(*in.MCPServers); err != nil {
			return domain.EnvironmentMeta{}, err
		}
		settings.MCPServers = append([]domain.MCPServerConfig{}, (*in.MCPServers)...)
	}
	if in.DisabledSkills != nil {
		settings.DisabledSkills = normalizeSkillNames(*in.DisabledSkills)
	}
	meta, err := s.store.UpdateEnvironmentSettings(ctx, settings, domain.NowMillis())
	if err != nil {
		return domain.EnvironmentMeta{}, err
	}
	if err := s.harnesses.SetCustomProfiles(settings.CustomHarnesses); err != nil {
		return domain.EnvironmentMeta{}, err
	}
	s.pruneStaleProbeCache()
	s.publish(domain.LiveEvent{Kind: "change", EventType: "environment.settings_updated"})
	return meta, nil
}

func (s *Service) pruneStaleProbeCache() {
	active := make(map[string]struct{})
	for _, p := range s.harnesses.List() {
		active[p.ID] = struct{}{}
	}
	s.probeMu.Lock()
	defer s.probeMu.Unlock()
	for id := range s.probeCache {
		if _, ok := active[id]; !ok {
			delete(s.probeCache, id)
		}
	}
	s.commandsMu.Lock()
	for id := range s.harnessCommands {
		if _, ok := active[id]; !ok {
			delete(s.harnessCommands, id)
		}
	}
	s.commandsMu.Unlock()
}

// setHarnessCommands stores the latest ephemeral command list reported by a
// harness session. It is never persisted to the database.
func (s *Service) setHarnessCommands(harnessID string, commands []domain.AgentCommand) {
	if harnessID == "" {
		return
	}
	s.commandsMu.Lock()
	if len(commands) == 0 {
		delete(s.harnessCommands, harnessID)
	} else {
		s.harnessCommands[harnessID] = append([]domain.AgentCommand(nil), commands...)
	}
	s.commandsMu.Unlock()
	s.publish(domain.LiveEvent{Kind: "change", EventType: "harness.commands_updated"})
}

func (s *Service) harnessCommandsSnapshot() map[string][]domain.AgentCommand {
	s.commandsMu.RLock()
	defer s.commandsMu.RUnlock()
	if len(s.harnessCommands) == 0 {
		return nil
	}
	out := make(map[string][]domain.AgentCommand, len(s.harnessCommands))
	for id, commands := range s.harnessCommands {
		out[id] = append([]domain.AgentCommand(nil), commands...)
	}
	return out
}

func (s *Service) ListHarnesses(_ context.Context) ([]domain.HarnessProfile, error) {
	return s.harnesses.List(), nil
}

// harnessSessionDir returns the host-owned persistent session journal directory
// for a runner that supports session/resume, creating it when a data directory
// is configured.
func (s *Service) harnessSessionDir(harnessID string) string {
	if s.dataDir == "" || harnessID != "tokendance-code" {
		return ""
	}
	dir := filepath.Join(s.dataDir, "harness-sessions", harnessID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	return dir
}

func (s *Service) ProbeHarness(ctx context.Context, harnessID string) (domain.ProbeResult, error) {
	res, err := s.harnesses.ProbeWithOptions(ctx, harnessID, domain.ProbeOptions{SessionDir: s.harnessSessionDir(harnessID)})
	if res.HarnessID == "" {
		res.HarnessID = harnessID
	}
	if res.ProbedAt == 0 {
		res.ProbedAt = domain.NowMillis()
	}
	if err != nil && res.Reason == "" {
		res.Reason = err.Error()
	}
	s.probeMu.Lock()
	s.probeCache[harnessID] = res
	var snapshot map[string]domain.ProbeResult
	// Persist every completed probe (including unavailable/auth-required results)
	// unless the probe was canceled, so restarts do not resurrect stale availability.
	if ctx.Err() == nil && s.probeCachePath != "" {
		snapshot = make(map[string]domain.ProbeResult, len(s.probeCache))
		for k, v := range s.probeCache {
			snapshot[k] = v
		}
	}
	s.probeMu.Unlock()
	if snapshot != nil {
		_ = harness.SaveProbeCache(s.probeCachePath, snapshot)
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "harness.probed"})
	return res, err
}

// InstallHarness downloads the official package for a first-party runner on
// explicit user request. Nothing is fetched on a schedule or in the background.
func (s *Service) InstallHarness(ctx context.Context, harnessID string) (domain.HarnessInstallResult, error) {
	if harnessID != "tokendance-code" {
		return domain.HarnessInstallResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "one-click install is only available for TokenDance Code")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	res, err := harness.InstallTokenDanceCode(ctx, s.runnerInstall)
	if err != nil {
		return res, err
	}
	if res.Installed {
		s.publish(domain.LiveEvent{Kind: "change", EventType: "harness.installed"})
	}
	return res, nil
}

func (s *Service) cachedProbeStatus() map[string]domain.ProbeResult {
	s.probeMu.RLock()
	defer s.probeMu.RUnlock()
	if len(s.probeCache) == 0 {
		return nil
	}
	out := make(map[string]domain.ProbeResult, len(s.probeCache))
	for k, v := range s.probeCache {
		out[k] = v
	}
	return out
}
