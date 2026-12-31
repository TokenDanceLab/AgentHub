package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness/acp"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness/cli"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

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
	Store        domain.Store
	Adapter      domain.DomainAdapter
	Harnesses    *harness.Registry
	Profiles     []domain.HarnessProfile
	EnvBuilder   harness.EnvBuilder
	Supervisors  domain.SupervisorFactory
	Checks       map[string]CheckTemplate
	ExtraDrivers []domain.HarnessDriver
	ScratchRoot  string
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
	adapter     domain.DomainAdapter
	harnesses   *harness.Registry
	broker      *harness.InteractionBroker
	supervisors domain.SupervisorFactory
	checks      map[string]CheckTemplate
	scratchRoot string

	threadMu    sync.Mutex
	threadLocks map[string]*sync.Mutex

	runsMu sync.Mutex
	runs   map[string]activeRun

	subsMu sync.Mutex
	subs   map[chan domain.LiveEvent]struct{}

	probeMu    sync.RWMutex
	probeCache map[string]domain.ProbeResult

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
		drivers := []domain.HarnessDriver{
			acp.NewDriver(trackedFactory, envBuilder),
			cli.NewDriver(trackedFactory, envBuilder),
		}
		drivers = append(drivers, opts.ExtraDrivers...)
		opts.Harnesses = harness.NewRegistry(profiles, drivers...)
	}
	checks := DefaultCheckTemplates()
	for k, v := range opts.Checks {
		checks[k] = v
	}
	svc.adapter = opts.Adapter
	svc.harnesses = opts.Harnesses
	svc.supervisors = trackedFactory
	svc.checks = checks
	svc.threadLocks = make(map[string]*sync.Mutex)
	svc.subs = make(map[chan domain.LiveEvent]struct{})
	svc.probeCache = make(map[string]domain.ProbeResult)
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
	return svc, nil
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

func (s *Service) publish(ev domain.LiveEvent) {
	s.subsMu.Lock()
	defer s.subsMu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Service) SubscribeEvents(ctx context.Context) (<-chan domain.LiveEvent, error) {
	ch := make(chan domain.LiveEvent, 64)
	s.subsMu.Lock()
	s.subs[ch] = struct{}{}
	s.subsMu.Unlock()
	go func() {
		<-ctx.Done()
		s.subsMu.Lock()
		delete(s.subs, ch)
		close(ch)
		s.subsMu.Unlock()
	}()
	return ch, nil
}

func (s *Service) UpdateEnvironmentSettings(ctx context.Context, in domain.EnvironmentSettings) (domain.EnvironmentMeta, error) {
	settings := domain.DefaultEnvironmentSettings()
	if in.DefaultEnvMode == domain.EnvModeLocal || in.DefaultEnvMode == domain.EnvModeWorktree {
		settings.DefaultEnvMode = in.DefaultEnvMode
	} else if in.DefaultEnvMode != "" {
		return domain.EnvironmentMeta{}, domain.NewError(domain.ErrCodeInvalidRequest, "default_env_mode must be local or worktree")
	}
	if in.DefaultRuntimeMode == domain.RuntimeModeSupervised ||
		in.DefaultRuntimeMode == domain.RuntimeModeAutoEdit ||
		in.DefaultRuntimeMode == domain.RuntimeModeFullAccess {
		settings.DefaultRuntimeMode = in.DefaultRuntimeMode
	} else if in.DefaultRuntimeMode != "" {
		return domain.EnvironmentMeta{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid default_runtime_mode")
	}
	settings.WorktreeRoot = strings.TrimSpace(in.WorktreeRoot)
	if prefix := strings.TrimSpace(in.BranchPrefix); prefix != "" {
		if strings.HasPrefix(prefix, "-") || strings.Contains(prefix, "..") || strings.ContainsAny(prefix, " \t\r\n\\:~^?*[]") {
			return domain.EnvironmentMeta{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid branch_prefix")
		}
		settings.BranchPrefix = prefix
	}
	if len(in.EnabledHarnesses) > 0 {
		seen := make(map[string]struct{}, len(in.EnabledHarnesses))
		for _, raw := range in.EnabledHarnesses {
			id := strings.TrimSpace(raw)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			settings.EnabledHarnesses = append(settings.EnabledHarnesses, id)
		}
	}
	if len(in.CustomHarnesses) > 0 {
		normalized, err := s.harnesses.ValidateCustomProfiles(in.CustomHarnesses)
		if err != nil {
			return domain.EnvironmentMeta{}, err
		}
		settings.CustomHarnesses = normalized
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
}

func (s *Service) hydrateProject(ctx context.Context, p domain.Project) domain.Project {
	cfg, _ := s.adapter.ReadProjectConfig(p.WorkspaceRoot)
	ignore := append([]string(nil), p.Settings.IgnoreRepositories...)
	if cfg != nil {
		ignore = append(ignore, cfg.IgnoreRepositories...)
		if approvals, err := s.store.ListProjectCommandApprovals(ctx, p.ProjectID); err == nil {
			if cfg.WorktreeSetupHash != "" {
				cfg.WorktreeSetupApproved = approvals[cfg.WorktreeSetupHash]
			}
			for i := range cfg.Checks {
				cfg.Checks[i].Approved = approvals[cfg.Checks[i].CommandHash]
			}
		}
		p.Config = cfg
	}
	vcs, err := s.adapter.InspectProject(ctx, p.WorkspaceRoot, ignore)
	if err != nil {
		p.Vcs = domain.ProjectVcs{Kind: domain.VcsKindNone}
	} else {
		p.Vcs = vcs
	}
	return p
}

func defaultProjectName(root string) string {
	base := filepath.Base(root)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return root
	}
	return base
}

func (s *Service) RegisterProject(ctx context.Context, in domain.RegisterProjectInput) (domain.Project, error) {
	rawRoot := strings.TrimSpace(in.WorkspaceRoot)
	if rawRoot == "" {
		return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "workspace_root is required")
	}
	root, err := s.adapter.AuthorizeDirectory(ctx, rawRoot)
	if err != nil {
		return domain.Project{}, err
	}
	lookup := func() (domain.Project, error) {
		projects, err := s.store.ListProjects(ctx)
		if err != nil {
			return domain.Project{}, err
		}
		for _, existing := range projects {
			if existing.WorkspaceRoot == root {
				return s.hydrateProject(ctx, existing), nil
			}
		}
		return domain.Project{}, nil
	}
	if existing, err := lookup(); err != nil || existing.ProjectID != "" {
		return existing, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = defaultProjectName(root)
	}
	now := domain.NowMillis()
	project := domain.Project{
		ProjectID:     domain.NewUUIDv7(),
		Name:          name,
		WorkspaceRoot: root,
		State:         domain.ProjectStateActive,
		Settings:      in.Settings,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.store.CreateProject(ctx, project); err != nil {
		if domain.HasCode(err, domain.ErrCodeIdempotencyConflict) {
			if existing, readErr := lookup(); readErr != nil || existing.ProjectID != "" {
				return existing, readErr
			}
		}
		return domain.Project{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.created"})
	return s.hydrateProject(ctx, project), nil
}

func (s *Service) UpdateProject(ctx context.Context, in domain.UpdateProjectInput) (domain.Project, error) {
	if strings.TrimSpace(in.ProjectID) == "" {
		return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project_id is required")
	}
	p, err := s.store.GetProject(ctx, in.ProjectID)
	if err != nil {
		return domain.Project{}, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project name cannot be empty")
		}
		p.Name = name
	}
	if in.Pinned != nil {
		p.Pinned = *in.Pinned
	}
	if in.State != nil {
		if *in.State != domain.ProjectStateActive && *in.State != domain.ProjectStateArchived {
			return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid project state")
		}
		p.State = *in.State
	}
	if in.Settings != nil {
		p.Settings = *in.Settings
	}
	p.UpdatedAt = domain.NowMillis()
	if err := s.store.UpdateProject(ctx, p); err != nil {
		return domain.Project{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.updated"})
	return s.hydrateProject(ctx, p), nil
}

func (s *Service) DeleteProject(ctx context.Context, projectID string) error {
	if strings.TrimSpace(projectID) == "" {
		return domain.NewError(domain.ErrCodeInvalidRequest, "project_id is required")
	}
	if err := s.store.DeleteProject(ctx, projectID, domain.NowMillis()); err != nil {
		return err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.archived"})
	return nil
}

func (s *Service) InitProjectGit(ctx context.Context, projectID string) (domain.Project, error) {
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return domain.Project{}, err
	}
	vcs, err := s.adapter.InitGit(ctx, p.WorkspaceRoot)
	if err != nil {
		return domain.Project{}, err
	}
	p = s.hydrateProject(ctx, p)
	p.Vcs = vcs
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.git_initialized"})
	return p, nil
}

func (s *Service) ApproveProjectCommand(ctx context.Context, in domain.ApproveCommandInput) (domain.Project, error) {
	if strings.TrimSpace(in.ProjectID) == "" || strings.TrimSpace(in.CommandText) == "" {
		return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project_id and command_text are required")
	}
	p, err := s.store.GetProject(ctx, in.ProjectID)
	if err != nil {
		return domain.Project{}, err
	}
	hash := gitadapter.CommandHash(in.CommandText)
	if err := s.store.ApproveProjectCommand(ctx, p.ProjectID, hash, in.CommandText, domain.NowMillis()); err != nil {
		return domain.Project{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.command_approved"})
	return s.hydrateProject(ctx, p), nil
}

func deriveThreadTitle(explicit, instruction, goal string) string {
	if t := strings.TrimSpace(explicit); t != "" {
		return t
	}
	src := cmp.Or(strings.TrimSpace(instruction), strings.TrimSpace(goal))
	if src == "" {
		return "New thread"
	}
	firstLine, _, _ := strings.Cut(src, "\n")
	firstLine = strings.Join(strings.Fields(firstLine), " ")
	if firstLine == "" {
		return "New thread"
	}
	if utf8.RuneCountInString(firstLine) <= 64 {
		return firstLine
	}
	runes := []rune(firstLine)
	return strings.TrimSpace(string(runes[:61])) + "…"
}

func (s *Service) ensureScratchProject(ctx context.Context) (domain.Project, error) {
	if s.scratchRoot == "" {
		return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project_id is required")
	}
	projects, err := s.store.ListProjects(ctx)
	if err != nil {
		return domain.Project{}, err
	}
	for _, p := range projects {
		if p.IsScratch && p.State == domain.ProjectStateActive {
			return s.hydrateProject(ctx, p), nil
		}
	}
	if err := os.MkdirAll(s.scratchRoot, 0700); err != nil {
		return domain.Project{}, err
	}
	root, err := s.adapter.AuthorizeDirectory(ctx, s.scratchRoot)
	if err != nil {
		return domain.Project{}, err
	}
	now := domain.NowMillis()
	scratch := domain.Project{
		ProjectID:     domain.NewUUIDv7(),
		Name:          "Scratch",
		WorkspaceRoot: root,
		IsScratch:     true,
		State:         domain.ProjectStateActive,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.store.CreateProject(ctx, scratch); err != nil {
		return domain.Project{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.created"})
	return s.hydrateProject(ctx, scratch), nil
}

func (s *Service) CreateThread(ctx context.Context, in domain.CreateThreadInput) (domain.Thread, *domain.Run, error) {
	var project domain.Project
	var err error
	if strings.TrimSpace(in.ProjectID) == "" {
		project, err = s.ensureScratchProject(ctx)
		if err != nil {
			return domain.Thread{}, nil, err
		}
	} else {
		project, err = s.store.GetProject(ctx, in.ProjectID)
		if err != nil {
			return domain.Thread{}, nil, err
		}
		project = s.hydrateProject(ctx, project)
	}

	env, err := s.store.GetEnvironment(ctx)
	if err != nil {
		return domain.Thread{}, nil, err
	}

	if in.StartRun {
		if strings.TrimSpace(in.HarnessID) == "" {
			return domain.Thread{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "choose an agent to start the thread")
		}
		if _, ok := s.harnesses.Get(in.HarnessID); !ok {
			return domain.Thread{}, nil, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness")
		}
	}

	// Resolve EnvMode inheritance: Thread -> Project -> agenthub.json -> Environment -> local.
	envMode := in.EnvMode
	explicitWorktree := envMode == domain.EnvModeWorktree
	if envMode == "" {
		envMode = project.Settings.DefaultEnvMode
	}
	if envMode == "" && project.Config != nil {
		envMode = project.Config.DefaultEnvMode
	}
	if envMode == "" {
		envMode = env.Settings.DefaultEnvMode
	}
	if envMode == "" {
		envMode = domain.EnvModeLocal
	}
	if envMode != domain.EnvModeLocal && envMode != domain.EnvModeWorktree {
		return domain.Thread{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "env_mode must be local or worktree")
	}
	canWorktree := project.Vcs.Kind == domain.VcsKindGit && project.Vcs.HasCommits
	if envMode == domain.EnvModeWorktree && !canWorktree {
		if explicitWorktree {
			return domain.Thread{}, nil, domain.NewError(domain.ErrCodeGitRequired, "worktree mode requires a Git repository with at least one commit")
		}
		envMode = domain.EnvModeLocal
	}

	// Resolve RuntimeMode inheritance: Thread -> Project -> Environment -> auto_edit.
	runtimeMode := cmp.Or(in.RuntimeMode, project.Settings.DefaultRuntimeMode, env.Settings.DefaultRuntimeMode, domain.RuntimeModeAutoEdit)
	if runtimeMode != domain.RuntimeModeSupervised && runtimeMode != domain.RuntimeModeAutoEdit && runtimeMode != domain.RuntimeModeFullAccess {
		return domain.Thread{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "invalid runtime_mode")
	}

	threadID := domain.NewUUIDv7()
	workspacePath := project.WorkspaceRoot
	var branchName, baseCommit, targetBranch string
	var createdRef *domain.WorktreeRef

	if envMode == domain.EnvModeWorktree {
		targetBranch = strings.TrimPrefix(cmp.Or(
			strings.TrimSpace(in.TargetBranch),
			strings.TrimSpace(project.Settings.DefaultBranch),
			project.Vcs.DefaultBranch,
		), "refs/heads/")
		if targetBranch == "" {
			return domain.Thread{}, nil, domain.NewError(domain.ErrCodeInvalidTarget, "choose a local base branch for the worktree")
		}
		wtRoot := cmp.Or(strings.TrimSpace(project.Settings.WorktreeRoot), strings.TrimSpace(env.Settings.WorktreeRoot))
		prefix := cmp.Or(strings.TrimSpace(project.Settings.BranchPrefix), strings.TrimSpace(env.Settings.BranchPrefix), "agenthub/")
		ref, err := s.adapter.PrepareWorktree(ctx, domain.WorktreeSpec{
			RepoRoot:      project.WorkspaceRoot,
			ProjectID:     project.ProjectID,
			ThreadID:      threadID,
			BaseRef:       targetBranch,
			WorktreeRoot:  wtRoot,
			BranchPrefix:  prefix,
			AllowlistRoot: project.WorkspaceRoot,
		})
		if err != nil {
			return domain.Thread{}, nil, err
		}
		workspacePath = ref.WorktreePath
		branchName = ref.BranchName
		baseCommit = ref.BaseCommit
		createdRef = &ref
	} else if project.Vcs.Kind == domain.VcsKindGit {
		targetBranch = cmp.Or(strings.TrimSpace(in.TargetBranch), project.Vcs.DefaultBranch)
	}

	instruction := cmp.Or(strings.TrimSpace(in.Instruction), strings.TrimSpace(in.Goal))
	title := deriveThreadTitle(in.Title, instruction, in.Goal)
	now := domain.NowMillis()
	thread := domain.Thread{
		ThreadID:        threadID,
		ProjectID:       project.ProjectID,
		Title:           title,
		Goal:            strings.TrimSpace(in.Goal),
		EnvMode:         envMode,
		RuntimeMode:     runtimeMode,
		Model:           strings.TrimSpace(in.Model),
		ReasoningEffort: strings.TrimSpace(in.ReasoningEffort),
		WorkspacePath:   workspacePath,
		BranchName:      branchName,
		BaseCommit:      baseCommit,
		TargetBranch:    targetBranch,
		State:           domain.ThreadStateActive,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.store.CreateThread(ctx, thread); err != nil {
		if createdRef != nil {
			_ = s.adapter.CleanupWorktree(context.Background(), *createdRef, true)
		}
		return domain.Thread{}, nil, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.created", ThreadID: thread.ThreadID})
	if !in.StartRun {
		return thread, nil, nil
	}
	started, err := s.StartRun(ctx, domain.StartRunInput{
		ThreadID:        thread.ThreadID,
		HarnessID:       in.HarnessID,
		Model:           thread.Model,
		ReasoningEffort: thread.ReasoningEffort,
		Instruction:     cmp.Or(instruction, thread.Title),
		RuntimeMode:     runtimeMode,
	})
	if err != nil {
		problem := domain.WrapError(cmp.Or(domain.CodeOf(err), domain.ErrorCode("INTERNAL_ERROR")), "Thread created, but the run could not start. Retry from this thread.", err)
		problem.Details = map[string]any{"created_thread_id": thread.ThreadID}
		return thread, nil, problem
	}
	return thread, &started, nil
}

func (s *Service) UpdateThread(ctx context.Context, in domain.UpdateThreadInput) (domain.Thread, error) {
	if strings.TrimSpace(in.ThreadID) == "" {
		return domain.Thread{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	unlock := s.lockThread(in.ThreadID)
	defer unlock()
	t, err := s.store.GetThread(ctx, in.ThreadID)
	if err != nil {
		return domain.Thread{}, err
	}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return domain.Thread{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread title cannot be empty")
		}
		t.Title = title
	}
	if in.State != nil {
		if *in.State != domain.ThreadStateActive && *in.State != domain.ThreadStateSettled && *in.State != domain.ThreadStateArchived {
			return domain.Thread{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid thread state")
		}
		t.State = *in.State
	}
	if in.RuntimeMode != nil {
		if *in.RuntimeMode != domain.RuntimeModeSupervised && *in.RuntimeMode != domain.RuntimeModeAutoEdit && *in.RuntimeMode != domain.RuntimeModeFullAccess {
			return domain.Thread{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid runtime_mode")
		}
		t.RuntimeMode = *in.RuntimeMode
	}
	if in.Model != nil {
		t.Model = strings.TrimSpace(*in.Model)
	}
	if in.ReasoningEffort != nil {
		t.ReasoningEffort = strings.TrimSpace(*in.ReasoningEffort)
	}
	t.UpdatedAt = domain.NowMillis()
	if err := s.store.UpdateThread(ctx, t); err != nil {
		return domain.Thread{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.updated", ThreadID: t.ThreadID})
	return t, nil
}

func (s *Service) DeleteThread(ctx context.Context, threadID string, force bool) error {
	if strings.TrimSpace(threadID) == "" {
		return domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	unlock := s.lockThread(threadID)
	defer unlock()
	t, err := s.store.GetIdleThread(ctx, threadID)
	if err != nil {
		return err
	}
	if t.EnvMode == domain.EnvModeWorktree && t.WorkspacePath != "" {
		project, err := s.store.GetProject(ctx, t.ProjectID)
		if err == nil {
			if _, statErr := os.Stat(t.WorkspacePath); statErr == nil {
				ref := domain.WorktreeRef{
					RepoRoot:     project.WorkspaceRoot,
					WorktreePath: t.WorkspacePath,
					BranchName:   t.BranchName,
					BaseCommit:   t.BaseCommit,
				}
				if err := s.adapter.CleanupWorktree(ctx, ref, force); err != nil {
					return err
				}
			}
		}
	}
	if err := s.store.DeleteThread(ctx, threadID, domain.NowMillis()); err != nil {
		return err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.archived", ThreadID: threadID})
	return nil
}

func (s *Service) threadRef(ctx context.Context, t domain.Thread) (domain.WorktreeRef, domain.Project, error) {
	project, err := s.store.GetProject(ctx, t.ProjectID)
	if err != nil {
		return domain.WorktreeRef{}, domain.Project{}, err
	}
	if t.EnvMode != domain.EnvModeWorktree {
		return domain.WorktreeRef{}, project, domain.NewError(domain.ErrCodeGitRequired, "this action requires an isolated Git worktree thread")
	}
	return domain.WorktreeRef{
		RepoRoot:     project.WorkspaceRoot,
		WorktreePath: t.WorkspacePath,
		BranchName:   t.BranchName,
		BaseCommit:   t.BaseCommit,
	}, project, nil
}

func (s *Service) StartRun(ctx context.Context, in domain.StartRunInput) (domain.Run, error) {
	if strings.TrimSpace(in.ThreadID) == "" || strings.TrimSpace(in.HarnessID) == "" {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id and harness_id are required")
	}
	profile, ok := s.harnesses.Get(in.HarnessID)
	if !ok {
		return domain.Run{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness "+in.HarnessID)
	}
	unlock := s.lockThread(in.ThreadID)
	defer unlock()
	thread, err := s.store.GetIdleThread(ctx, in.ThreadID)
	if err != nil {
		return domain.Run{}, err
	}
	runtimeMode := cmp.Or(in.RuntimeMode, thread.RuntimeMode, domain.RuntimeModeAutoEdit)
	model := cmp.Or(strings.TrimSpace(in.Model), thread.Model)
	effort := cmp.Or(strings.TrimSpace(in.ReasoningEffort), thread.ReasoningEffort)
	if (in.RuntimeMode != "" && in.RuntimeMode != thread.RuntimeMode) ||
		(strings.TrimSpace(in.Model) != "" && model != thread.Model) ||
		(strings.TrimSpace(in.ReasoningEffort) != "" && effort != thread.ReasoningEffort) {
		thread.RuntimeMode = runtimeMode
		thread.Model = model
		thread.ReasoningEffort = effort
		thread.UpdatedAt = domain.NowMillis()
		_ = s.store.UpdateThread(ctx, thread)
	}
	create := s.store.CreateRun
	if in.ResumeSession {
		if !profile.Capabilities.SessionResume {
			return domain.Run{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "Session continuation is disabled for this runner. Start a new session.")
		}
		create = s.store.CreateResumedRun
	}
	now := domain.NowMillis()
	startedAt := now
	run, err := create(ctx, domain.Run{
		RunID:           domain.NewUUIDv7(),
		ThreadID:        thread.ThreadID,
		WorkspacePath:   thread.WorkspacePath,
		Kind:            domain.RunKindAgent,
		HarnessID:       in.HarnessID,
		Model:           model,
		ReasoningEffort: effort,
		Instruction:     in.Instruction,
		State:           domain.RunStateRunning,
		ResourceState:   domain.ResourceStateActive,
		CreatedAt:       now,
		StartedAt:       &startedAt,
	})
	if err != nil {
		return domain.Run{}, err
	}

	runCtx, cancel := context.WithCancel(context.Background())
	sink := &runSink{svc: s, threadID: thread.ThreadID, runID: run.RunID, canResume: profile.Capabilities.SessionResume}
	s.runsMu.Lock()
	s.runs[run.RunID] = activeRun{cancel: cancel, harness: run.HarnessID, output: sink}
	s.runsMu.Unlock()

	s.publish(domain.LiveEvent{Kind: "change", EventType: "run.started", ThreadID: thread.ThreadID, RunID: run.RunID})

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.releaseRun(run.RunID, cancel)
		s.executeAgentRun(runCtx, thread, runtimeMode, run, sink)
	}()
	return run, nil
}

func (s *Service) executeAgentRun(ctx context.Context, thread domain.Thread, runtimeMode domain.RuntimeMode, run domain.Run, sink *runSink) {
	var resumeID string
	if run.HarnessSessionRef != nil {
		resumeID = *run.HarnessSessionRef
	}
	req := domain.TurnRequest{
		Owner:           domain.RunIdentity{ThreadID: thread.ThreadID, RunID: run.RunID, Attempt: run.Attempt},
		WorkspacePath:   thread.WorkspacePath,
		Instruction:     run.Instruction,
		ResumeSessionID: resumeID,
		RuntimeMode:     runtimeMode,
		Model:           run.Model,
		ReasoningEffort: run.ReasoningEffort,
	}
	res, err := s.harnesses.RunTurn(ctx, run.HarnessID, req, sink)
	output := sink.finish()

	finished := domain.NowMillis()
	next := domain.Run{
		State:         domain.RunStateCompleted,
		ResourceState: domain.ResourceStateQuiescent,
		FinishedAt:    &finished,
	}
	if sink.canResume && res.SessionResume && res.SessionID != "" && sink.Redact(res.SessionID) == res.SessionID {
		sid := res.SessionID
		next.HarnessSessionRef = &sid
	} else if err != nil && res.SessionID == "" && resumeID != "" && sink.Redact(resumeID) == resumeID {
		next.HarnessSessionRef = &resumeID
	}
	if !res.Quiescent {
		next.ResourceState = domain.ResourceStateDraining
		if err == nil {
			err = domain.NewError(domain.ErrCodeProcessTreeUnconfirmed, "could not confirm the agent process exited")
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			next.State = domain.RunStateCancelled
		} else {
			next.State = domain.RunStateFailed
			code := string(cmp.Or(domain.CodeOf(err), domain.ErrCodeHarnessUnavailable))
			msg := sink.Redact(err.Error())
			next.ErrorCode = &code
			next.ErrorMessage = &msg
		}
	}

	unlock := s.lockThread(thread.ThreadID)
	var capture *domain.Revision
	if next.State == domain.RunStateCompleted && thread.EnvMode == domain.EnvModeWorktree {
		captureCtx, stop := context.WithTimeout(ctx, 30*time.Second)
		rev, changed, captureErr := s.prepareRevision(captureCtx, thread, domain.RevisionSourceRun, &run.RunID)
		stop()
		switch {
		case ctx.Err() != nil:
			next.State = domain.RunStateCancelled
		case captureErr != nil:
			failCapture(&next, captureErr)
		case changed:
			capture = &rev
		}
	}
	transCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	saved := s.saveAgentResult(transCtx, run, next, output, capture)
	unlock()
	if saved && next.State == domain.RunStateCompleted && next.ResourceState == domain.ResourceStateQuiescent {
		s.dispatchNextQueued(thread.ThreadID)
	}
}

func (s *Service) dispatchNextQueued(threadID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	item, ok, err := s.store.PopNextQueuedTurn(ctx, threadID)
	if err != nil || !ok {
		return
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: threadID})
	_, err = s.StartRun(ctx, domain.StartRunInput{
		ThreadID:        item.ThreadID,
		HarnessID:       item.HarnessID,
		Model:           item.Model,
		ReasoningEffort: item.ReasoningEffort,
		RuntimeMode:     item.RuntimeMode,
		ResumeSession:   item.ResumeSession,
		Instruction:     item.Instruction,
	})
	if err != nil {
		// Restore the queued prompt if auto-dispatch could not start (e.g., race or offline harness).
		_, _ = s.store.EnqueueTurn(ctx, item)
		s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: threadID})
	}
}

func (s *Service) EnqueueTurn(ctx context.Context, in domain.EnqueueTurnInput) (domain.QueuedTurn, error) {
	if strings.TrimSpace(in.ThreadID) == "" || strings.TrimSpace(in.HarnessID) == "" {
		return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id and harness_id are required")
	}
	instruction := strings.TrimSpace(in.Instruction)
	if instruction == "" {
		return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeInvalidRequest, "instruction is required")
	}
	if _, ok := s.harnesses.Get(in.HarnessID); !ok {
		return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness "+in.HarnessID)
	}
	unlock := s.lockThread(in.ThreadID)
	defer unlock()
	thread, err := s.store.GetThread(ctx, in.ThreadID)
	if err != nil {
		return domain.QueuedTurn{}, err
	}
	runtimeMode := cmp.Or(in.RuntimeMode, thread.RuntimeMode, domain.RuntimeModeAutoEdit)
	if runtimeMode != domain.RuntimeModeSupervised && runtimeMode != domain.RuntimeModeAutoEdit && runtimeMode != domain.RuntimeModeFullAccess {
		return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid runtime_mode")
	}
	item, err := s.store.EnqueueTurn(ctx, domain.QueuedTurn{
		QueueID:         domain.NewUUIDv7(),
		ThreadID:        thread.ThreadID,
		HarnessID:       in.HarnessID,
		Model:           cmp.Or(strings.TrimSpace(in.Model), thread.Model),
		ReasoningEffort: cmp.Or(strings.TrimSpace(in.ReasoningEffort), thread.ReasoningEffort),
		RuntimeMode:     runtimeMode,
		ResumeSession:   in.ResumeSession,
		Instruction:     instruction,
		CreatedAt:       domain.NowMillis(),
	})
	if err != nil {
		return domain.QueuedTurn{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: thread.ThreadID})
	return item, nil
}

func (s *Service) UpdateQueuedTurn(ctx context.Context, in domain.UpdateQueuedTurnInput) (domain.QueuedTurn, error) {
	if strings.TrimSpace(in.ThreadID) == "" || strings.TrimSpace(in.QueueID) == "" {
		return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id and queue_id are required")
	}
	unlock := s.lockThread(in.ThreadID)
	defer unlock()
	items, err := s.store.ListThreadQueue(ctx, in.ThreadID)
	if err != nil {
		return domain.QueuedTurn{}, err
	}
	var current domain.QueuedTurn
	found := false
	for _, cand := range items {
		if cand.QueueID == in.QueueID {
			current = cand
			found = true
			break
		}
	}
	if !found {
		return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeNotFound, "queued turn not found")
	}
	if in.HarnessID != nil {
		hid := strings.TrimSpace(*in.HarnessID)
		if _, ok := s.harnesses.Get(hid); !ok {
			return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness "+hid)
		}
		current.HarnessID = hid
	}
	if in.Model != nil {
		current.Model = strings.TrimSpace(*in.Model)
	}
	if in.ReasoningEffort != nil {
		current.ReasoningEffort = strings.TrimSpace(*in.ReasoningEffort)
	}
	if in.RuntimeMode != nil {
		if *in.RuntimeMode != domain.RuntimeModeSupervised && *in.RuntimeMode != domain.RuntimeModeAutoEdit && *in.RuntimeMode != domain.RuntimeModeFullAccess {
			return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid runtime_mode")
		}
		current.RuntimeMode = *in.RuntimeMode
	}
	if in.Instruction != nil {
		inst := strings.TrimSpace(*in.Instruction)
		if inst == "" {
			return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeInvalidRequest, "instruction is required")
		}
		current.Instruction = inst
	}
	item, err := s.store.UpdateQueuedTurn(ctx, current)
	if err != nil {
		return domain.QueuedTurn{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: in.ThreadID})
	return item, nil
}

func (s *Service) DeleteQueuedTurn(ctx context.Context, threadID, queueID string) error {
	if strings.TrimSpace(threadID) == "" || strings.TrimSpace(queueID) == "" {
		return domain.NewError(domain.ErrCodeInvalidRequest, "thread_id and queue_id are required")
	}
	unlock := s.lockThread(threadID)
	defer unlock()
	if err := s.store.DeleteQueuedTurn(ctx, threadID, queueID); err != nil {
		return err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: threadID})
	return nil
}

func failCapture(next *domain.Run, cause error) {
	action := "Check the worktree and available storage"
	switch domain.CodeOf(cause) {
	case domain.ErrCodeSnapshotTooLarge:
		action = "Exclude oversized files from the change"
	case domain.ErrCodeThreadBusy:
		action = "Wait for workspace edits to finish"
	case domain.ErrCodeUnsupportedSnapshot, domain.ErrCodePathDenied:
		action = "Check file paths, links and the Git index"
	}
	next.State = domain.RunStateFailed
	next.ErrorCode = new("REVISION_CAPTURE_FAILED")
	next.ErrorMessage = new("The agent finished, but no snapshot was saved. " + action + ".")
}

func (s *Service) CancelRun(ctx context.Context, runID string) error {
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	active := s.activeRun(runID)
	if active.pending != nil {
		unlock := s.lockThread(run.ThreadID)
		defer unlock()
		return s.recordFailure(ctx, runID, *active.pending)
	}
	if active.harness != "" {
		_ = s.harnesses.Cancel(ctx, active.harness, domain.RunIdentity{ThreadID: run.ThreadID, RunID: run.RunID, Attempt: run.Attempt})
	}
	if active.cancel != nil {
		active.cancel()
	}
	return nil
}

func (s *Service) GetLiveDiff(ctx context.Context, threadID, repoRelPath, cursor string) (domain.LiveDiffResult, error) {
	thread, err := s.store.GetThread(ctx, threadID)
	if err != nil {
		return domain.LiveDiffResult{}, err
	}
	baseCommit := ""
	if thread.EnvMode == domain.EnvModeWorktree && repoRelPath == "" {
		baseCommit = thread.BaseCommit
	}
	return s.adapter.LiveDiff(ctx, domain.LiveDiffRequest{
		ThreadID:      thread.ThreadID,
		WorkspacePath: thread.WorkspacePath,
		RepoRelPath:   repoRelPath,
		BaseCommit:    baseCommit,
		Cursor:        cursor,
	})
}

func (s *Service) CaptureRevision(ctx context.Context, threadID string) (domain.Revision, error) {
	thread, unlock, err := s.acquireReview(ctx, threadID)
	if err != nil {
		return domain.Revision{}, err
	}
	defer unlock()
	return s.captureRevisionInternal(ctx, thread, domain.RevisionSourceSubmit)
}

func (s *Service) prepareRevision(ctx context.Context, thread domain.Thread, source domain.RevisionSource, sourceRunID *string) (domain.Revision, bool, error) {
	ref, _, err := s.threadRef(ctx, thread)
	if err != nil {
		return domain.Revision{}, false, err
	}
	snap, err := s.adapter.ComputeRevision(ctx, ref)
	if err != nil {
		return domain.Revision{}, false, err
	}
	active, err := s.store.GetActiveRevision(ctx, thread.ThreadID)
	switch {
	case domain.HasCode(err, domain.ErrCodeNotFound):
		if source == domain.RevisionSourceRun && snap.Summary.FilesChanged == 0 {
			return domain.Revision{}, false, nil
		}
	case err != nil:
		return domain.Revision{}, false, err
	case active.ContentDigest == snap.ContentDigest:
		return active, false, nil
	}
	return domain.Revision{
		RevisionID:      domain.NewUUIDv7(),
		ThreadID:        thread.ThreadID,
		Source:          source,
		SourceRunID:     sourceRunID,
		BaseCommit:      snap.BaseCommit,
		HeadCommit:      snap.HeadCommit,
		ContentDigest:   snap.ContentDigest,
		DiffSummaryJSON: cmp.Or(snap.DiffSummaryJSON, "{}"),
		State:           domain.RevisionStateDraft,
		CreatedAt:       domain.NowMillis(),
	}, true, nil
}

func (s *Service) captureRevisionInternal(ctx context.Context, thread domain.Thread, source domain.RevisionSource) (domain.Revision, error) {
	rev, changed, err := s.prepareRevision(ctx, thread, source, nil)
	if err != nil {
		return domain.Revision{}, err
	}
	if !changed {
		if err := s.store.ConfirmRevision(ctx, rev.RevisionID, rev.ContentDigest); err != nil {
			return domain.Revision{}, err
		}
		s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.confirmed", ThreadID: thread.ThreadID})
		return rev, nil
	}
	rev, err = s.store.CaptureRevision(ctx, rev)
	if err != nil {
		return domain.Revision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.captured", ThreadID: thread.ThreadID})
	return rev, nil
}

func (s *Service) inspectRevision(ctx context.Context, thread domain.Thread, revID, expectedDigest string) (domain.Revision, *domain.Revision, error) {
	if !domain.IsValidDigest(expectedDigest) {
		return domain.Revision{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "invalid expected_revision_digest")
	}
	ref, _, err := s.threadRef(ctx, thread)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	snap, err := s.adapter.ComputeRevision(ctx, ref)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	active, err := s.store.GetActiveRevision(ctx, thread.ThreadID)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	if snap.ContentDigest != active.ContentDigest {
		return active, &domain.Revision{
			RevisionID:      domain.NewUUIDv7(),
			ThreadID:        thread.ThreadID,
			Source:          domain.RevisionSourceSubmit,
			BaseCommit:      snap.BaseCommit,
			HeadCommit:      snap.HeadCommit,
			ContentDigest:   snap.ContentDigest,
			DiffSummaryJSON: cmp.Or(snap.DiffSummaryJSON, "{}"),
			State:           domain.RevisionStateDraft,
			CreatedAt:       domain.NowMillis(),
		}, nil
	}
	if active.RevisionID != revID || active.ContentDigest != expectedDigest {
		return domain.Revision{}, nil, &domain.Error{
			Code:    domain.ErrCodeStaleRevision,
			Message: "request targets a superseded revision",
			Details: map[string]any{
				"revision_id":         revID,
				"current_revision_id": active.RevisionID,
				"expected_digest":     expectedDigest,
				"actual_digest":       active.ContentDigest,
			},
		}
	}
	return active, nil, nil
}

func (s *Service) verifyFresh(ctx context.Context, thread domain.Thread, revID, expectedDigest string) (domain.Revision, error) {
	active, drift, err := s.inspectRevision(ctx, thread, revID, expectedDigest)
	if err != nil || drift == nil {
		return active, err
	}
	nextRev, err := s.store.CaptureRevision(ctx, *drift)
	if err != nil {
		return domain.Revision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.stale", ThreadID: thread.ThreadID})
	return domain.Revision{}, &domain.Error{
		Code:    domain.ErrCodeStaleRevision,
		Message: "worktree modified since revision was captured",
		Details: map[string]any{
			"revision_id":         revID,
			"current_revision_id": nextRev.RevisionID,
			"expected_digest":     expectedDigest,
			"actual_digest":       nextRev.ContentDigest,
		},
	}
}

func (s *Service) SyncBase(ctx context.Context, threadID string) (domain.Revision, error) {
	thread, unlock, err := s.acquireReview(ctx, threadID)
	if err != nil {
		return domain.Revision{}, err
	}
	defer unlock()
	ref, _, err := s.threadRef(ctx, thread)
	if err != nil {
		return domain.Revision{}, err
	}
	newBase, err := s.adapter.SyncBase(ctx, ref, thread.TargetBranch)
	if err != nil {
		return domain.Revision{}, err
	}
	if err := s.store.UpdateThreadBaseCommit(ctx, thread.ThreadID, newBase, domain.NowMillis()); err != nil {
		return domain.Revision{}, err
	}
	thread.BaseCommit = newBase
	return s.captureRevisionInternal(ctx, thread, domain.RevisionSourceSyncBase)
}

func (s *Service) GetRevisionDiff(ctx context.Context, req domain.DiffRequest) (domain.RevisionDiff, error) {
	rev, err := s.store.GetRevision(ctx, req.RevisionID)
	if err != nil {
		return domain.RevisionDiff{}, err
	}
	if req.ContentDigest != "" && req.ContentDigest != rev.ContentDigest {
		return domain.RevisionDiff{}, domain.NewError(domain.ErrCodeStaleRevision, "revision digest mismatch")
	}
	req.ThreadID = rev.ThreadID
	req.ContentDigest = rev.ContentDigest
	return s.adapter.DiffRevision(ctx, req)
}

func (s *Service) DecideInteraction(ctx context.Context, in domain.DecideInteractionInput) error {
	payload := `{"allow":false}`
	if in.Decision == domain.InteractionStateApprovedOnce || in.Decision == domain.InteractionStateApprovedForRun {
		payload = `{"allow":true}`
	} else if in.Decision == domain.InteractionStateAnswered {
		raw, _ := json.Marshal(map[string]string{"answer": in.Answer})
		payload = string(raw)
	}
	if err := s.broker.Decide(ctx, in.InteractionID, in.RunID, in.Decision, payload); err != nil {
		return err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "interaction.decided", RunID: in.RunID})
	return nil
}

func (s *Service) resolveCheckTemplate(ctx context.Context, project domain.Project, name string) (CheckTemplate, error) {
	if project.Config != nil {
		for _, cfg := range project.Config.Checks {
			if cfg.Name != name {
				continue
			}
			if !cfg.Approved {
				return CheckTemplate{}, domain.NewError(domain.ErrCodeCommandApprovalRequired, "approve project check command before running it")
			}
			timeout := 5 * time.Minute
			if cfg.TimeoutSeconds > 0 {
				timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
			}
			return CheckTemplate{
				Name:       cfg.Name,
				Executable: cfg.Command[0],
				Args:       cfg.Command[1:],
				Timeout:    timeout,
			}, nil
		}
	}
	if tmpl, ok := s.checks[name]; ok {
		return tmpl, nil
	}
	return CheckTemplate{}, domain.NewError(domain.ErrCodeInvalidRequest, "unknown check template "+name)
}

func (s *Service) StartCheck(ctx context.Context, in domain.StartCheckInput) (domain.Check, error) {
	unlock := s.lockThread(in.ThreadID)
	defer unlock()
	thread, err := s.store.GetThreadForCheck(ctx, in.ThreadID)
	if err != nil {
		return domain.Check{}, err
	}
	project, err := s.store.GetProject(ctx, thread.ProjectID)
	if err != nil {
		return domain.Check{}, err
	}
	project = s.hydrateProject(ctx, project)
	tmpl, err := s.resolveCheckTemplate(ctx, project, in.CheckName)
	if err != nil {
		return domain.Check{}, err
	}

	var rev domain.Revision
	if in.RevisionID == "" {
		rev, err = s.captureRevisionInternal(ctx, thread, domain.RevisionSourceSubmit)
		if err != nil {
			return domain.Check{}, err
		}
	} else {
		rev, err = s.verifyFresh(ctx, thread, in.RevisionID, in.ExpectedRevisionDigest)
		if err != nil {
			return domain.Check{}, err
		}
	}
	now := domain.NowMillis()
	startedAt := now
	checkRun := domain.Run{
		RunID:         domain.NewUUIDv7(),
		ThreadID:      thread.ThreadID,
		WorkspacePath: thread.WorkspacePath,
		Kind:          domain.RunKindCheck,
		HarnessID:     "check:" + tmpl.Name,
		Instruction:   tmpl.Name,
		State:         domain.RunStateRunning,
		ResourceState: domain.ResourceStateActive,
		CreatedAt:     now,
		StartedAt:     &startedAt,
	}
	chk := domain.Check{
		CheckID:       domain.NewUUIDv7(),
		RevisionID:    rev.RevisionID,
		ContentDigest: rev.ContentDigest,
		RunID:         &checkRun.RunID,
		CheckName:     tmpl.Name,
		CommandDigest: tmpl.digest(),
		Status:        domain.CheckStatusRunning,
		EvidenceJSON:  `{}`,
		StartedAt:     &startedAt,
	}
	if err := s.store.CreateCheckRun(ctx, checkRun, chk); err != nil {
		return domain.Check{}, err
	}

	timeout := cmp.Or(tmpl.Timeout, 5*time.Minute)
	checkCtx, cancel := context.WithTimeout(context.Background(), timeout)
	s.runsMu.Lock()
	s.runs[checkRun.RunID] = activeRun{cancel: cancel}
	s.runsMu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.releaseRun(checkRun.RunID, cancel)
		s.executeCheck(checkCtx, thread.WorkspacePath, checkRun, chk, tmpl)
	}()
	return chk, nil
}

func (s *Service) executeCheck(ctx context.Context, workspace string, checkRun domain.Run, chk domain.Check, tmpl CheckTemplate) {
	env, err := proc.SanitizeEnv(os.Environ(), nil, nil)
	if err == nil && tmpl.Executable == "go" {
		if _, statErr := os.Lstat(filepath.Join(workspace, "go.work")); os.IsNotExist(statErr) {
			env = append(env, "GOWORK=off")
		}
	}
	sup := s.supervisors()
	defer func() { _ = sup.Close() }()

	status := domain.CheckStatusFailed
	resourceState := domain.ResourceStateQuiescent
	var exitCode int
	var summary string

	if err == nil {
		var streams domain.ProcStreams
		streams, err = sup.Start(ctx, domain.ProcSpec{
			ScopeID:    checkRun.RunID,
			Executable: tmpl.Executable,
			Args:       tmpl.Args,
			Dir:        workspace,
			Env:        env,
		})
		if err == nil {
			resourceState = domain.ResourceStateDraining
			_ = streams.Stdin.Close()
			var closePipesOnce sync.Once
			closePipes := func() {
				closePipesOnce.Do(func() {
					if streams.Stdout != nil {
						_ = streams.Stdout.Close()
					}
					if streams.Stderr != nil {
						_ = streams.Stderr.Close()
					}
				})
			}
			defer closePipes()

			stopped := make(chan struct{})
			stop := context.AfterFunc(ctx, func() {
				defer close(stopped)
				cleanup, done := context.WithTimeout(context.Background(), 3*time.Second)
				defer done()
				if cErr := sup.Cancel(cleanup); cErr != nil {
					_ = sup.ForceKill()
				}
				closePipes()
			})

			stderrDone := make(chan struct{})
			go func() {
				defer close(stderrDone)
				if streams.Stderr != nil {
					_, _ = io.Copy(io.Discard, streams.Stderr)
				}
			}()
			outBytes, _ := io.ReadAll(io.LimitReader(streams.Stdout, 16<<10))
			_, _ = io.Copy(io.Discard, streams.Stdout)
			<-stderrDone
			closePipes()

			drainCtx, drainCancel := context.WithTimeout(context.Background(), 7*time.Second)
			defer drainCancel()
			exit, wErr := sup.WaitQuiescent(drainCtx)
			if !stop() {
				<-stopped
			}
			exitCode = exit.Code
			summary = strings.TrimSpace(string(outBytes) + "\n" + exit.StderrTail)
			if wErr == nil {
				resourceState = domain.ResourceStateQuiescent
				if ctx.Err() != nil {
					status = domain.CheckStatusCancelled
					summary = cmp.Or(summary, ctx.Err().Error())
				} else if exit.Code == 0 && !exit.Forced && exit.Signal == "" {
					status = domain.CheckStatusPassed
				}
			} else {
				_ = sup.ForceKill()
				if ctx.Err() != nil {
					status = domain.CheckStatusCancelled
				}
				summary = wErr.Error()
			}
		} else {
			if domain.HasCode(err, domain.ErrCodeProcessTreeUnconfirmed) {
				resourceState = domain.ResourceStateDraining
			}
			if ctx.Err() != nil {
				status = domain.CheckStatusCancelled
			}
			summary = err.Error()
		}
	} else {
		summary = err.Error()
	}

	chk.Status, chk.ExitCode = status, &exitCode
	checkRun.ResourceState = resourceState
	s.finishCheck(checkRun, chk, summary)
}

func checkEvidence(summary string, stale bool) string {
	data, _ := json.Marshal(map[string]any{"summary": summary, "stale": stale})
	return string(data)
}

func (s *Service) finishCheck(checkRun domain.Run, chk domain.Check, summary string) {
	unlock := s.lockThread(checkRun.ThreadID)
	defer unlock()
	finalCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
	defer done()
	var drift *domain.Revision
	current, verifyErr := s.store.GetThreadForCheck(finalCtx, checkRun.ThreadID)
	if verifyErr == nil && checkRun.ResourceState == domain.ResourceStateQuiescent {
		_, drift, verifyErr = s.inspectRevision(finalCtx, current, chk.RevisionID, chk.ContentDigest)
	}
	chk.Stale = drift != nil || domain.HasCode(verifyErr, domain.ErrCodeStaleRevision)
	if verifyErr != nil && !chk.Stale && chk.Status == domain.CheckStatusPassed {
		chk.Status = domain.CheckStatusFailed
		summary = strings.TrimSpace(summary + "\nCould not verify the worktree after this check. Run it again.")
	}
	chk.FinishedAt = new(domain.NowMillis())
	next := domain.Run{RunID: checkRun.RunID, ResourceState: checkRun.ResourceState}
	saveCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	save := func() error {
		chk.EvidenceJSON = checkEvidence(summary, chk.Stale)
		return s.store.FinishCheck(saveCtx, chk, next, drift)
	}
	err := save()
	if drift != nil && domain.HasCode(err, domain.ErrCodeThreadBusy) {
		drift, chk.Stale = nil, false
		if chk.Status == domain.CheckStatusPassed {
			chk.Status = domain.CheckStatusFailed
		}
		summary = strings.TrimSpace(summary + "\nThe workspace changed. Retry after the other checks finish.")
		err = save()
	}
	if err != nil {
		next.ErrorCode = new("CHECK_RESULT_UNAVAILABLE")
		next.ErrorMessage = new("Could not save the check result. Run the check again.")
		chk.Status, chk.ExitCode, chk.Stale = domain.CheckStatusFailed, nil, false
		chk.EvidenceJSON = checkEvidence(*next.ErrorMessage, false)
		s.saveFailure(saveCtx, checkRun, pendingFailure{run: next, check: &chk})
		return
	}
	if drift != nil {
		s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.stale", ThreadID: checkRun.ThreadID})
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "check." + string(chk.Status), ThreadID: checkRun.ThreadID, RunID: checkRun.RunID})
}

func (s *Service) RecordDecision(ctx context.Context, in domain.RecordDecisionInput) (domain.Decision, error) {
	thread, unlock, err := s.acquireReview(ctx, in.ThreadID)
	if err != nil {
		return domain.Decision{}, err
	}
	defer unlock()
	rev, err := s.verifyFresh(ctx, thread, in.RevisionID, in.ExpectedRevisionDigest)
	if err != nil {
		return domain.Decision{}, err
	}
	targetDigest, err := decisionTarget(thread, rev, in)
	if err != nil {
		return domain.Decision{}, err
	}
	dec := domain.Decision{
		DecisionID:    domain.NewUUIDv7(),
		RevisionID:    rev.RevisionID,
		ContentDigest: rev.ContentDigest,
		TargetDigest:  targetDigest,
		Verdict:       in.Verdict,
		Comment:       in.Comment,
		DecidedAt:     domain.NowMillis(),
	}
	if err := s.store.RecordDecision(ctx, dec); err != nil {
		return domain.Decision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "decision.recorded", ThreadID: thread.ThreadID})
	return dec, nil
}

func (s *Service) Deliver(ctx context.Context, in domain.DeliverInput) (domain.Delivery, error) {
	op := cmp.Or(strings.TrimSpace(in.Op), "deliver")
	if op == "probe" {
		return s.probeExistingDelivery(ctx, in.DeliveryID)
	}
	if op != "deliver" {
		return domain.Delivery{}, domain.NewError(domain.ErrCodeInvalidRequest, "unknown delivery op "+op)
	}
	unlock := s.lockThread(in.ThreadID)
	defer unlock()

	mode := cmp.Or(in.Mode, domain.DeliveryModeBranch)
	rawKey := strings.TrimSpace(in.IdempotencyKey)
	if rawKey != "" {
		existing, err := s.store.GetDeliveryByIdempotencyKey(ctx, rawKey)
		if err == nil {
			if !deliveryMatchesInput(existing, in.ThreadID, in, mode) {
				return domain.Delivery{}, domain.NewError(domain.ErrCodeIdempotencyConflict, "idempotency key bound to different delivery request")
			}
			return existing, nil
		}
		if !domain.HasCode(err, domain.ErrCodeNotFound) {
			return domain.Delivery{}, err
		}
	}

	thread, err := s.store.GetIdleThread(ctx, in.ThreadID)
	if err != nil {
		return domain.Delivery{}, err
	}
	if thread.EnvMode != domain.EnvModeWorktree {
		return domain.Delivery{}, domain.NewError(domain.ErrCodeGitRequired, "branch delivery is available for isolated worktree threads")
	}

	// Lightweight delivery: if caller omitted RevisionID, automatically capture the
	// current immutable AHG1 snapshot; if supplied, enforce exact digest freshness.
	var rev domain.Revision
	if in.RevisionID == "" {
		rev, err = s.captureRevisionInternal(ctx, thread, domain.RevisionSourceSubmit)
		if err != nil {
			return domain.Delivery{}, err
		}
	} else {
		rev, err = s.verifyFresh(ctx, thread, in.RevisionID, in.ExpectedRevisionDigest)
		if err != nil {
			return domain.Delivery{}, err
		}
	}

	var decisionPtr *string
	if strings.TrimSpace(in.DecisionID) != "" {
		decision, err := s.store.GetActiveDecision(ctx, rev.RevisionID)
		if err != nil && !domain.HasCode(err, domain.ErrCodeNotFound) {
			return domain.Delivery{}, err
		}
		if decision.DecisionID != in.DecisionID || approvedMode(thread, rev, decision) != mode {
			return domain.Delivery{}, domain.NewError(domain.ErrCodeApprovalRequired, "delivery does not match the approved target")
		}
		id := in.DecisionID
		decisionPtr = &id
	}

	project, err := s.store.GetProject(ctx, thread.ProjectID)
	if err != nil {
		return domain.Delivery{}, err
	}
	env, _ := s.store.GetEnvironment(ctx)
	prefix := cmp.Or(strings.TrimSpace(project.Settings.BranchPrefix), strings.TrimSpace(env.Settings.BranchPrefix), "agenthub/")
	idemKey := cmp.Or(rawKey, domain.NewUUIDv7())
	delID := domain.NewUUIDv7()

	plan, err := s.adapter.PlanDelivery(ctx, domain.DeliveryRequest{
		DeliveryID:     delID,
		ThreadID:       thread.ThreadID,
		RevisionID:     rev.RevisionID,
		ContentDigest:  rev.ContentDigest,
		Mode:           mode,
		ProjectID:      project.ProjectID,
		RepoRoot:       project.WorkspaceRoot,
		TargetBranch:   thread.TargetBranch,
		DeliveryBranch: in.DeliveryBranch,
		BranchPrefix:   prefix,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		return domain.Delivery{}, err
	}

	now := domain.NowMillis()
	del, replayed, err := s.store.PlanDelivery(ctx, domain.Delivery{
		DeliveryID:     delID,
		ThreadID:       thread.ThreadID,
		RevisionID:     rev.RevisionID,
		ContentDigest:  rev.ContentDigest,
		DecisionID:     decisionPtr,
		Mode:           mode,
		TargetDigest:   plan.TargetDigest,
		TargetKey:      plan.TargetKey,
		TargetSpecJSON: plan.TargetSpecJSON,
		IdempotencyKey: idemKey,
		State:          domain.DeliveryStatePlanned,
		CreatedAt:      now,
		UpdatedAt:      now,
	})
	if err != nil {
		return domain.Delivery{}, err
	}
	if replayed {
		return del, nil
	}

	if _, err := s.verifyFresh(ctx, thread, rev.RevisionID, rev.ContentDigest); err != nil {
		return domain.Delivery{}, s.failPlannedDelivery(del.DeliveryID, err)
	}
	phaseJSON, _ := json.Marshal(map[string]string{
		"commit_oid":    plan.CommitOID,
		"expected_tree": plan.ExpectedTree,
	})
	if err := s.store.BeginDeliveryCommit(ctx, del.DeliveryID, rev.ContentDigest, string(phaseJSON), domain.NowMillis()); err != nil {
		return domain.Delivery{}, s.failPlannedDelivery(del.DeliveryID, err)
	}

	obs, execErr := s.adapter.ExecuteDelivery(ctx, domain.DeliveryIntent{
		DeliveryID:     del.DeliveryID,
		ThreadID:       del.ThreadID,
		RevisionID:     del.RevisionID,
		ContentDigest:  del.ContentDigest,
		Mode:           del.Mode,
		TargetKey:      del.TargetKey,
		TargetDigest:   del.TargetDigest,
		TargetSpecJSON: del.TargetSpecJSON,
		IdempotencyKey: del.IdempotencyKey,
	})
	if execErr != nil && obs.Outcome == "" {
		obs = domain.DeliveryObservation{
			Outcome:   domain.ObservationOutcomeUnknown,
			ErrorCode: cmp.Or(domain.CodeOf(execErr), domain.ErrCodeDeliveryUncertain),
			Reason:    execErr.Error(),
		}
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.store.FinishDelivery(settleCtx, del.DeliveryID, obs, domain.NowMillis()); err != nil {
		return domain.Delivery{}, err
	}
	settled, err := s.store.GetDelivery(settleCtx, del.DeliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "delivery." + string(settled.State), ThreadID: thread.ThreadID})
	return settled, nil
}

func deliveryMatchesInput(existing domain.Delivery, threadID string, in domain.DeliverInput, mode domain.DeliveryMode) bool {
	if existing.ThreadID != threadID || existing.Mode != mode {
		return false
	}
	if in.RevisionID != "" && existing.RevisionID != in.RevisionID {
		return false
	}
	if in.ExpectedRevisionDigest != "" && existing.ContentDigest != in.ExpectedRevisionDigest {
		return false
	}
	existingDecision := ""
	if existing.DecisionID != nil {
		existingDecision = *existing.DecisionID
	}
	if existingDecision != in.DecisionID {
		return false
	}
	if mode == domain.DeliveryModeBranch && strings.TrimSpace(in.DeliveryBranch) != "" {
		var spec struct {
			DeliveryBranch string `json:"delivery_branch"`
		}
		if json.Unmarshal([]byte(existing.TargetSpecJSON), &spec) != nil {
			return false
		}
		wantBranch := strings.TrimPrefix(strings.TrimSpace(in.DeliveryBranch), "refs/heads/")
		if spec.DeliveryBranch != "refs/heads/"+wantBranch {
			return false
		}
	}
	return true
}

func (s *Service) failPlannedDelivery(deliveryID string, cause error) error {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code := cmp.Or(domain.CodeOf(cause), domain.ErrCodeDeliveryNotApplied)
	if err := s.store.FailPlannedDelivery(cleanupCtx, deliveryID, code, domain.NowMillis()); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func (s *Service) probeExistingDelivery(ctx context.Context, deliveryID string) (domain.Delivery, error) {
	del, err := s.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	unlock := s.lockThread(del.ThreadID)
	defer unlock()
	del, err = s.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	if del.State != domain.DeliveryStateCommitting && del.State != domain.DeliveryStateUncertain {
		return del, nil
	}
	phases, err := s.store.DeliveryPhases(ctx, del.ThreadID, del.DeliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	obs, err := s.adapter.ProbeDelivery(ctx, domain.DeliveryIntent{
		DeliveryID:     del.DeliveryID,
		ThreadID:       del.ThreadID,
		RevisionID:     del.RevisionID,
		ContentDigest:  del.ContentDigest,
		Mode:           del.Mode,
		TargetKey:      del.TargetKey,
		TargetDigest:   del.TargetDigest,
		TargetSpecJSON: del.TargetSpecJSON,
		IdempotencyKey: del.IdempotencyKey,
		PhaseEvents:    phases,
	})
	if err != nil && obs.Outcome == "" {
		obs = domain.DeliveryObservation{
			Outcome:   domain.ObservationOutcomeUnknown,
			ErrorCode: domain.ErrCodeDeliveryUncertain,
			Reason:    err.Error(),
		}
	}
	changed, sErr := s.store.SettleCommittingDelivery(ctx, del.DeliveryID, "", obs, domain.NowMillis())
	if sErr != nil {
		return domain.Delivery{}, sErr
	}
	del, err = s.store.GetDelivery(ctx, del.DeliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	if changed {
		s.publish(domain.LiveEvent{Kind: "change", EventType: "delivery." + string(del.State), ThreadID: del.ThreadID})
	}
	return del, nil
}

func (s *Service) ListHarnesses(_ context.Context) ([]domain.HarnessProfile, error) {
	return s.harnesses.List(), nil
}

func (s *Service) ProbeHarness(ctx context.Context, harnessID string) (domain.ProbeResult, error) {
	res, err := s.harnesses.Probe(ctx, harnessID)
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
	s.probeMu.Unlock()
	s.publish(domain.LiveEvent{Kind: "change", EventType: "harness.probed"})
	return res, err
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
