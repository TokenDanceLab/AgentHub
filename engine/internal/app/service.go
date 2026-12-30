package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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
}

type scopeProvider interface {
	ScopeJSON() string
}

type scopedSupervisor struct {
	inner domain.ProcessSupervisor
	store domain.Store
}

func (s *scopedSupervisor) Start(ctx context.Context, spec domain.ProcSpec) (domain.ProcStreams, error) {
	streams, err := s.inner.Start(ctx, spec)
	if err != nil {
		return streams, err
	}
	if spec.ScopeID != "" {
		if sp, ok := s.inner.(scopeProvider); ok {
			if scope := sp.ScopeJSON(); scope != "" {
				if err := s.store.UpdateRunScope(context.Background(), spec.ScopeID, scope); err != nil {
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
					return domain.ProcStreams{}, domain.WrapError(domain.ErrCodeWorkBusy, "failed to persist process scope", err)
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

	workMu    sync.Mutex
	workLocks map[string]*sync.Mutex

	runsMu     sync.Mutex
	runCancels map[string]context.CancelFunc
	runHarness map[string]string
	runOut     map[string]*strings.Builder
	runSeq     map[string]int64
	runTrunc   map[string]bool

	subsMu sync.Mutex
	subs   map[chan domain.LiveEvent]struct{}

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
	trackedFactory := func() domain.ProcessSupervisor {
		return &scopedSupervisor{inner: baseFactory(), store: opts.Store}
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
	svc := &Service{
		store:       opts.Store,
		adapter:     opts.Adapter,
		harnesses:   opts.Harnesses,
		supervisors: trackedFactory,
		checks:      checks,
		workLocks:   make(map[string]*sync.Mutex),
		runCancels:  make(map[string]context.CancelFunc),
		runHarness:  make(map[string]string),
		runOut:      make(map[string]*strings.Builder),
		runSeq:      make(map[string]int64),
		runTrunc:    make(map[string]bool),
		subs:        make(map[chan domain.LiveEvent]struct{}),
	}
	svc.broker = harness.NewInteractionBroker(opts.Store, func(inter domain.Interaction) {
		svc.publish(domain.LiveEvent{
			Kind:      "change",
			EventType: "interaction.pending",
			RunID:     inter.RunID,
			Summary:   inter.ActionSummary,
		})
	})
	return svc, nil
}

func (s *Service) Shutdown() {
	s.runsMu.Lock()
	for _, cancel := range s.runCancels {
		cancel()
	}
	s.runsMu.Unlock()
	s.wg.Wait()
}

func (s *Service) lockWork(workID string) func() {
	s.workMu.Lock()
	mu, ok := s.workLocks[workID]
	if !ok {
		mu = &sync.Mutex{}
		s.workLocks[workID] = mu
	}
	s.workMu.Unlock()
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

func (s *Service) appendOutput(runID string, ev domain.TurnEvent) (int64, string) {
	if ev.Delta == "" && ev.Summary == "" {
		return 0, ""
	}
	const maxRunOutput = 256 << 10
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	b, ok := s.runOut[runID]
	if !ok {
		b = &strings.Builder{}
		s.runOut[runID] = b
	}
	chunk := ev.Delta
	if chunk == "" {
		chunk = "[" + ev.Kind + "] " + ev.Summary + "\n"
		if b.Len() > 0 && (s.runTrunc[runID] || !strings.HasSuffix(b.String(), "\n")) {
			chunk = "\n" + chunk
		}
	}
	live := chunk
	s.runSeq[runID]++
	if b.Len() < maxRunOutput {
		remain := maxRunOutput - b.Len()
		if len(chunk) > remain {
			chunk = chunk[:remain]
			s.runTrunc[runID] = true
		}
		_, _ = b.WriteString(chunk)
	} else {
		s.runTrunc[runID] = true
	}
	return s.runSeq[runID], live
}

func (s *Service) GetRunOutput(_ context.Context, runID, _ string) (domain.RunOutputPage, error) {
	s.runsMu.Lock()
	b, ok := s.runOut[runID]
	var content string
	if ok {
		content = b.String()
	}
	seq := s.runSeq[runID]
	truncated := s.runTrunc[runID]
	s.runsMu.Unlock()
	var cursor string
	if seq > 0 {
		cursor = strconv.FormatInt(seq, 10)
	}
	return domain.RunOutputPage{RunID: runID, Content: content, Truncated: truncated, NextCursor: cursor}, nil
}

func (s *Service) RegisterRepo(ctx context.Context, in domain.RegisterRepoInput) (domain.Repo, error) {
	root := strings.TrimSpace(in.RootPath)
	if root == "" {
		return domain.Repo{}, domain.NewError(domain.ErrCodeInvalidRequest, "root_path is required")
	}
	// Only persist authorized checkouts. Startup restores the allowlist from these rows.
	root, err := s.adapter.Repository(ctx, root)
	if err != nil {
		return domain.Repo{}, err
	}
	// A retry must still pass checkout authorization, even after a restart.
	lookup := func() (domain.Repo, error) {
		repos, err := s.store.ListRepos(ctx)
		if err != nil {
			return domain.Repo{}, err
		}
		for _, existing := range repos {
			if existing.RootPath == root {
				return existing, nil
			}
		}
		return domain.Repo{}, nil
	}
	if existing, err := lookup(); err != nil || existing.RepoID != "" {
		return existing, err
	}
	branch, err := s.adapter.DefaultBranch(ctx, root, strings.TrimSpace(in.DefaultBranch))
	if err != nil {
		return domain.Repo{}, err
	}
	repo := domain.Repo{
		RepoID:        domain.NewUUIDv7(),
		RootPath:      root,
		DefaultBranch: branch,
		State:         domain.RepoStateActive,
		CreatedAt:     domain.NowMillis(),
	}
	if err := s.store.CreateRepo(ctx, repo); err != nil {
		// A concurrent registration won the unique root_path insert.
		if domain.HasCode(err, domain.ErrCodeIdempotencyConflict) {
			if existing, readErr := lookup(); readErr != nil || existing.RepoID != "" {
				return existing, readErr
			}
		}
		return domain.Repo{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "repo.created"})
	return repo, nil
}

func (s *Service) CreateWork(ctx context.Context, in domain.CreateWorkInput) (domain.Work, *domain.Run, error) {
	if strings.TrimSpace(in.RepoID) == "" || strings.TrimSpace(in.Title) == "" {
		return domain.Work{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "repo_id and title are required")
	}
	repo, err := s.store.GetRepo(ctx, in.RepoID)
	if err != nil {
		return domain.Work{}, nil, err
	}
	if in.StartRun {
		if strings.TrimSpace(in.HarnessID) == "" {
			return domain.Work{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "choose a harness or create work without a run")
		}
		if _, ok := s.harnesses.Get(in.HarnessID); !ok {
			return domain.Work{}, nil, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness")
		}
	}
	workID := domain.NewUUIDv7()
	targetBranch := strings.TrimPrefix(cmp.Or(strings.TrimSpace(in.TargetBranch), repo.DefaultBranch), "refs/heads/")
	if targetBranch == "" {
		return domain.Work{}, nil, domain.NewError(domain.ErrCodeInvalidTarget, "choose a local target branch")
	}
	ref, err := s.adapter.PrepareWorktree(ctx, domain.WorktreeSpec{
		RepoRoot:      repo.RootPath,
		WorkID:        workID,
		BaseRef:       targetBranch,
		AllowlistRoot: repo.RootPath,
	})
	if err != nil {
		return domain.Work{}, nil, err
	}
	now := domain.NowMillis()
	work := domain.Work{
		WorkID:       workID,
		RepoID:       repo.RepoID,
		Title:        strings.TrimSpace(in.Title),
		Goal:         strings.TrimSpace(in.Goal),
		AdapterKind:  domain.AdapterKindGit,
		WorktreePath: ref.WorktreePath,
		BranchName:   ref.BranchName,
		BaseCommit:   ref.BaseCommit,
		TargetBranch: targetBranch,
		State:        domain.WorkStateOpen,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.store.CreateWork(ctx, work); err != nil {
		_ = s.adapter.CleanupWorktree(context.Background(), ref)
		return domain.Work{}, nil, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "work.created", WorkID: work.WorkID})
	if !in.StartRun {
		return work, nil, nil
	}
	started, err := s.StartRun(ctx, domain.StartRunInput{
		WorkID:      work.WorkID,
		HarnessID:   in.HarnessID,
		Instruction: cmp.Or(work.Goal, work.Title),
	})
	if err != nil {
		problem := domain.WrapError(cmp.Or(domain.CodeOf(err), domain.ErrorCode("INTERNAL_ERROR")), "Work created, but the run could not start. Retry from this work item.", err)
		problem.Details = map[string]any{"created_work_id": work.WorkID}
		return work, nil, problem
	}
	return work, &started, nil
}

func (s *Service) workRef(ctx context.Context, w domain.Work) (domain.WorktreeRef, domain.Repo, error) {
	repo, err := s.store.GetRepo(ctx, w.RepoID)
	if err != nil {
		return domain.WorktreeRef{}, domain.Repo{}, err
	}
	return domain.WorktreeRef{
		RepoRoot:     repo.RootPath,
		WorktreePath: w.WorktreePath,
		BranchName:   w.BranchName,
		BaseCommit:   w.BaseCommit,
	}, repo, nil
}

func (s *Service) StartRun(ctx context.Context, in domain.StartRunInput) (domain.Run, error) {
	if strings.TrimSpace(in.WorkID) == "" || strings.TrimSpace(in.HarnessID) == "" {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "work_id and harness_id are required")
	}
	if _, ok := s.harnesses.Get(in.HarnessID); !ok {
		return domain.Run{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness "+in.HarnessID)
	}
	work, err := s.store.GetWork(ctx, in.WorkID)
	if err != nil {
		return domain.Run{}, err
	}
	var resumeID string
	if in.ResumeSession {
		if prevRuns, err := s.store.ListRunsByWork(ctx, work.WorkID); err == nil {
			for i := len(prevRuns) - 1; i >= 0; i-- {
				if prevRuns[i].Kind == domain.RunKindAgent && prevRuns[i].HarnessID == in.HarnessID && prevRuns[i].HarnessSessionRef != nil && *prevRuns[i].HarnessSessionRef != "" {
					resumeID = *prevRuns[i].HarnessSessionRef
					break
				}
			}
		}
	}
	now := domain.NowMillis()
	startedAt := now
	run, err := s.store.CreateRun(ctx, domain.Run{
		RunID:         domain.NewUUIDv7(),
		WorkID:        work.WorkID,
		Kind:          domain.RunKindAgent,
		HarnessID:     in.HarnessID,
		Instruction:   in.Instruction,
		State:         domain.RunStateRunning,
		ResourceState: domain.ResourceStateActive,
		CreatedAt:     now,
		StartedAt:     &startedAt,
	})
	if err != nil {
		return domain.Run{}, err
	}

	runCtx, cancel := context.WithCancel(context.Background())
	s.runsMu.Lock()
	s.runCancels[run.RunID] = cancel
	s.runHarness[run.RunID] = run.HarnessID
	s.runsMu.Unlock()

	s.publish(domain.LiveEvent{Kind: "change", EventType: "run.started", WorkID: work.WorkID, RunID: run.RunID})

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			cancel()
			s.runsMu.Lock()
			delete(s.runCancels, run.RunID)
			delete(s.runHarness, run.RunID)
			s.runsMu.Unlock()
		}()
		s.executeAgentRun(runCtx, work, run, resumeID)
	}()
	return run, nil
}

type runSink struct {
	svc    *Service
	workID string
	runID  string
}

func (rs runSink) Emit(_ context.Context, ev domain.TurnEvent) error {
	chunkSeq, chunk := rs.svc.appendOutput(rs.runID, ev)
	rs.svc.publish(domain.LiveEvent{
		Kind:      "delta",
		Seq:       chunkSeq,
		EventType: "run." + cmp.Or(ev.Kind, "event"),
		WorkID:    rs.workID,
		RunID:     rs.runID,
		Delta:     chunk,
		Summary:   ev.Summary,
	})
	return nil
}

func (rs runSink) RequestPermission(ctx context.Context, req domain.PermissionRequest) (domain.InteractionOutcome, error) {
	return rs.svc.broker.RequestPermission(ctx, req)
}

func (s *Service) executeAgentRun(ctx context.Context, work domain.Work, run domain.Run, resumeID string) {
	req := domain.TurnRequest{
		Owner:           domain.RunIdentity{WorkID: work.WorkID, RunID: run.RunID, Attempt: run.Attempt},
		WorktreeRoot:    work.WorktreePath,
		Instruction:     run.Instruction,
		ResumeSessionID: resumeID,
	}
	res, err := s.harnesses.RunTurn(ctx, run.HarnessID, req, runSink{svc: s, workID: work.WorkID, runID: run.RunID})

	finished := domain.NowMillis()
	next := domain.Run{
		State:         domain.RunStateCompleted,
		ResourceState: domain.ResourceStateQuiescent,
		FinishedAt:    &finished,
	}
	if res.SessionID != "" {
		sid := res.SessionID
		next.HarnessSessionRef = &sid
	}
	if !res.Quiescent && err != nil {
		next.ResourceState = domain.ResourceStateDraining
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			next.State = domain.RunStateCancelled
		} else {
			next.State = domain.RunStateFailed
			code := string(cmp.Or(domain.CodeOf(err), domain.ErrCodeHarnessUnavailable))
			msg := err.Error()
			next.ErrorCode = &code
			next.ErrorMessage = &msg
		}
	}

	// Current state may be running or waiting_interaction; try running first, then waiting_interaction.
	transCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if trErr := s.store.TransitionRun(transCtx, run.RunID, domain.RunStateRunning, next); trErr != nil {
		_ = s.store.TransitionRun(transCtx, run.RunID, domain.RunStateWaitingInteraction, next)
	}
	if next.State == domain.RunStateCompleted && next.ResourceState == domain.ResourceStateQuiescent {
		unlock := s.lockWork(work.WorkID)
		_, _ = s.captureRevisionInternal(transCtx, work, domain.RevisionSourceRun, &run.RunID)
		unlock()
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "run." + string(next.State), WorkID: work.WorkID, RunID: run.RunID})
}

func (s *Service) CancelRun(ctx context.Context, runID string) error {
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	s.runsMu.Lock()
	cancel := s.runCancels[runID]
	hid := s.runHarness[runID]
	s.runsMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if hid != "" {
		_ = s.harnesses.Cancel(ctx, hid, domain.RunIdentity{WorkID: run.WorkID, RunID: run.RunID, Attempt: run.Attempt})
	}
	return nil
}

func (s *Service) CaptureRevision(ctx context.Context, workID string) (domain.Revision, error) {
	work, err := s.store.GetWork(ctx, workID)
	if err != nil {
		return domain.Revision{}, err
	}
	unlock := s.lockWork(work.WorkID)
	defer unlock()
	return s.captureRevisionInternal(ctx, work, domain.RevisionSourceSubmit, nil)
}

func (s *Service) captureRevisionInternal(ctx context.Context, work domain.Work, source domain.RevisionSource, sourceRunID *string) (domain.Revision, error) {
	ref, _, err := s.workRef(ctx, work)
	if err != nil {
		return domain.Revision{}, err
	}
	snap, err := s.adapter.ComputeRevision(ctx, ref)
	if err != nil {
		return domain.Revision{}, err
	}
	// If active revision already matches this digest, return it without spawning redundant revisions.
	if active, err := s.store.GetActiveRevision(ctx, work.WorkID); err == nil && active.ContentDigest == snap.ContentDigest {
		return active, nil
	}
	rev, err := s.store.CaptureRevision(ctx, domain.Revision{
		RevisionID:      domain.NewUUIDv7(),
		WorkID:          work.WorkID,
		Source:          source,
		SourceRunID:     sourceRunID,
		BaseCommit:      snap.BaseCommit,
		HeadCommit:      snap.HeadCommit,
		ContentDigest:   snap.ContentDigest,
		DiffSummaryJSON: cmp.Or(snap.DiffSummaryJSON, "{}"),
		State:           domain.RevisionStateDraft,
		CreatedAt:       domain.NowMillis(),
	})
	if err != nil {
		return domain.Revision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.captured", WorkID: work.WorkID})
	return rev, nil
}

func (s *Service) verifyFresh(ctx context.Context, work domain.Work, revID, expectedDigest string) (domain.Revision, error) {
	if !domain.IsValidDigest(expectedDigest) {
		return domain.Revision{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid expected_revision_digest")
	}
	ref, _, err := s.workRef(ctx, work)
	if err != nil {
		return domain.Revision{}, err
	}
	snap, err := s.adapter.ComputeRevision(ctx, ref)
	if err != nil {
		return domain.Revision{}, err
	}
	active, err := s.store.GetActiveRevision(ctx, work.WorkID)
	if err != nil {
		return domain.Revision{}, err
	}
	if snap.ContentDigest != active.ContentDigest {
		// Worktree drifted on disk: atomically create V(n+1) and stale old checks/decisions.
		nextRev, capErr := s.store.CaptureRevision(ctx, domain.Revision{
			RevisionID:      domain.NewUUIDv7(),
			WorkID:          work.WorkID,
			Source:          domain.RevisionSourceSubmit,
			BaseCommit:      snap.BaseCommit,
			HeadCommit:      snap.HeadCommit,
			ContentDigest:   snap.ContentDigest,
			DiffSummaryJSON: cmp.Or(snap.DiffSummaryJSON, "{}"),
			State:           domain.RevisionStateDraft,
			CreatedAt:       domain.NowMillis(),
		})
		if capErr != nil {
			return domain.Revision{}, capErr
		}
		s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.stale", WorkID: work.WorkID})
		return domain.Revision{}, &domain.Error{
			Code:    domain.ErrCodeStaleRevision,
			Message: "worktree modified since revision was captured",
			Details: map[string]any{
				"revision_id":         revID,
				"current_revision_id": nextRev.RevisionID,
				"expected_digest":     expectedDigest,
				"actual_digest":       snap.ContentDigest,
			},
		}
	}
	if active.RevisionID != revID || active.ContentDigest != expectedDigest {
		return domain.Revision{}, &domain.Error{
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
	return active, nil
}

func (s *Service) SyncBase(ctx context.Context, workID string) (domain.Revision, error) {
	work, err := s.store.GetWork(ctx, workID)
	if err != nil {
		return domain.Revision{}, err
	}
	unlock := s.lockWork(work.WorkID)
	defer unlock()
	ref, _, err := s.workRef(ctx, work)
	if err != nil {
		return domain.Revision{}, err
	}
	newBase, err := s.adapter.SyncBase(ctx, ref, work.TargetBranch)
	if err != nil {
		return domain.Revision{}, err
	}
	if err := s.store.UpdateWorkBaseCommit(ctx, work.WorkID, newBase, domain.NowMillis()); err != nil {
		return domain.Revision{}, err
	}
	work.BaseCommit = newBase
	return s.captureRevisionInternal(ctx, work, domain.RevisionSourceSyncBase, nil)
}

func (s *Service) GetRevisionDiff(ctx context.Context, req domain.DiffRequest) (domain.RevisionDiff, error) {
	rev, err := s.store.GetRevision(ctx, req.RevisionID)
	if err != nil {
		return domain.RevisionDiff{}, err
	}
	if req.ContentDigest != "" && req.ContentDigest != rev.ContentDigest {
		return domain.RevisionDiff{}, domain.NewError(domain.ErrCodeStaleRevision, "revision digest mismatch")
	}
	req.WorkID = rev.WorkID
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

func (s *Service) StartCheck(ctx context.Context, in domain.StartCheckInput) (domain.Check, error) {
	tmpl, ok := s.checks[in.CheckName]
	if !ok {
		return domain.Check{}, domain.NewError(domain.ErrCodeInvalidRequest, "unknown check template "+in.CheckName)
	}
	work, err := s.store.GetWork(ctx, in.WorkID)
	if err != nil {
		return domain.Check{}, err
	}
	unlock := s.lockWork(work.WorkID)
	rev, err := s.verifyFresh(ctx, work, in.RevisionID, in.ExpectedRevisionDigest)
	if err != nil {
		unlock()
		return domain.Check{}, err
	}
	now := domain.NowMillis()
	startedAt := now
	checkRun, err := s.store.CreateRun(ctx, domain.Run{
		RunID:         domain.NewUUIDv7(),
		WorkID:        work.WorkID,
		Kind:          domain.RunKindCheck,
		HarnessID:     "check:" + tmpl.Name,
		Instruction:   tmpl.Name,
		State:         domain.RunStateRunning,
		ResourceState: domain.ResourceStateActive,
		CreatedAt:     now,
		StartedAt:     &startedAt,
	})
	if err != nil {
		unlock()
		return domain.Check{}, err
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
	if err := s.store.CreateCheck(ctx, chk); err != nil {
		finished := domain.NowMillis()
		_ = s.store.TransitionRun(ctx, checkRun.RunID, domain.RunStateRunning, domain.Run{
			State: domain.RunStateFailed, ResourceState: domain.ResourceStateQuiescent, FinishedAt: &finished,
		})
		unlock()
		return domain.Check{}, err
	}
	unlock()

	timeout := cmp.Or(tmpl.Timeout, 5*time.Minute)
	checkCtx, cancel := context.WithTimeout(context.Background(), timeout)
	s.runsMu.Lock()
	s.runCancels[checkRun.RunID] = cancel
	s.runsMu.Unlock()

	// Execute check with ZERO model API keys via supervised process tree.
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			cancel()
			s.runsMu.Lock()
			delete(s.runCancels, checkRun.RunID)
			s.runsMu.Unlock()
		}()
		s.executeCheck(checkCtx, work, rev, checkRun, chk, tmpl)
	}()
	return chk, nil
}

func (s *Service) executeCheck(ctx context.Context, work domain.Work, rev domain.Revision, checkRun domain.Run, chk domain.Check, tmpl CheckTemplate) {
	env, err := proc.SanitizeEnv(os.Environ(), nil, nil)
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
			Dir:        work.WorktreePath,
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

			// Drain stderr concurrently so stdout and stderr never block each other.
			stderrDone := make(chan struct{})
			go func() {
				defer close(stderrDone)
				if streams.Stderr != nil {
					_, _ = io.Copy(io.Discard, streams.Stderr)
				}
			}()
			// Retain at most 16 KiB of stdout, then discard the rest so verbose checks
			// like `go test ./...` never deadlock on a full pipe.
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

	// Re-verify live content digest after check finishes so concurrent edits mark the check stale!
	markStale := false
	if ref, _, rErr := s.workRef(context.Background(), work); rErr == nil {
		if postSnap, cErr := s.adapter.ComputeRevision(context.Background(), ref); cErr == nil && postSnap.ContentDigest != rev.ContentDigest {
			markStale = true
		}
	}

	evBytes, _ := json.Marshal(map[string]any{
		"summary": summary,
		"stale":   markStale,
	})
	finished := domain.NowMillis()
	_ = s.store.CompleteCheck(context.Background(), chk.CheckID, status, &exitCode, string(evBytes), markStale, finished)
	runState := domain.RunStateCompleted
	switch status {
	case domain.CheckStatusPassed:
		runState = domain.RunStateCompleted
	case domain.CheckStatusCancelled:
		runState = domain.RunStateCancelled
	default:
		runState = domain.RunStateFailed
	}
	_ = s.store.TransitionRun(context.Background(), checkRun.RunID, domain.RunStateRunning, domain.Run{
		State: runState, ResourceState: resourceState, FinishedAt: &finished,
	})
	s.publish(domain.LiveEvent{Kind: "change", EventType: "check." + string(status), WorkID: work.WorkID, RunID: checkRun.RunID})
}

func (s *Service) RecordDecision(ctx context.Context, in domain.RecordDecisionInput) (domain.Decision, error) {
	work, err := s.store.GetWork(ctx, in.WorkID)
	if err != nil {
		return domain.Decision{}, err
	}
	unlock := s.lockWork(work.WorkID)
	defer unlock()
	rev, err := s.verifyFresh(ctx, work, in.RevisionID, in.ExpectedRevisionDigest)
	if err != nil {
		return domain.Decision{}, err
	}
	targetDigest := in.TargetDigest
	if targetDigest == "" {
		mode := cmp.Or(in.Mode, domain.DeliveryModeBranch)
		targetDigest = gitadapter.TargetDigest(mode, work.RepoID, "refs/heads/"+work.TargetBranch, work.BaseCommit)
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
	s.publish(domain.LiveEvent{Kind: "change", EventType: "decision.recorded", WorkID: work.WorkID})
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
	work, err := s.store.GetWork(ctx, in.WorkID)
	if err != nil {
		return domain.Delivery{}, err
	}
	unlock := s.lockWork(work.WorkID)
	defer unlock()

	mode := cmp.Or(in.Mode, domain.DeliveryModeBranch)
	rawKey := strings.TrimSpace(in.IdempotencyKey)
	if rawKey != "" {
		existing, err := s.store.GetDeliveryByIdempotencyKey(ctx, rawKey)
		if err == nil {
			if !deliveryMatchesInput(existing, work.WorkID, in, mode) {
				return domain.Delivery{}, domain.NewError(domain.ErrCodeIdempotencyConflict, "idempotency key bound to different delivery request")
			}
			return existing, nil
		}
		if !domain.HasCode(err, domain.ErrCodeNotFound) {
			return domain.Delivery{}, err
		}
	}

	// Freshness gate before planning (catches F03!).
	rev, err := s.verifyFresh(ctx, work, in.RevisionID, in.ExpectedRevisionDigest)
	if err != nil {
		return domain.Delivery{}, err
	}
	repo, err := s.store.GetRepo(ctx, work.RepoID)
	if err != nil {
		return domain.Delivery{}, err
	}
	idemKey := cmp.Or(rawKey, domain.NewUUIDv7())
	delID := domain.NewUUIDv7()

	plan, err := s.adapter.PlanDelivery(ctx, domain.DeliveryRequest{
		DeliveryID:     delID,
		WorkID:         work.WorkID,
		RevisionID:     rev.RevisionID,
		ContentDigest:  rev.ContentDigest,
		Mode:           mode,
		RepoID:         repo.RepoID,
		RepoRoot:       repo.RootPath,
		TargetBranch:   work.TargetBranch,
		DeliveryBranch: in.DeliveryBranch,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		return domain.Delivery{}, err
	}

	now := domain.NowMillis()
	del, replayed, err := s.store.PlanDelivery(ctx, domain.Delivery{
		DeliveryID:     delID,
		WorkID:         work.WorkID,
		RevisionID:     rev.RevisionID,
		ContentDigest:  rev.ContentDigest,
		DecisionID:     in.DecisionID,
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

	// Re-check freshness right before T1 committing! Release planned lock if pre-commit fails.
	if _, err := s.verifyFresh(ctx, work, rev.RevisionID, rev.ContentDigest); err != nil {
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
		WorkID:         del.WorkID,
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
	if err := s.store.FinishDelivery(ctx, del.DeliveryID, obs, domain.NowMillis()); err != nil {
		return domain.Delivery{}, err
	}
	settled, err := s.store.GetDelivery(ctx, del.DeliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "delivery." + string(settled.State), WorkID: work.WorkID})
	return settled, nil
}

func deliveryMatchesInput(existing domain.Delivery, workID string, in domain.DeliverInput, mode domain.DeliveryMode) bool {
	if existing.WorkID != workID || existing.RevisionID != in.RevisionID ||
		existing.ContentDigest != in.ExpectedRevisionDigest || existing.DecisionID != in.DecisionID ||
		existing.Mode != mode {
		return false
	}
	if mode == domain.DeliveryModeBranch {
		var spec struct {
			DeliveryBranch string `json:"delivery_branch"`
		}
		if json.Unmarshal([]byte(existing.TargetSpecJSON), &spec) != nil {
			return false
		}
		wantBranch := strings.TrimPrefix(strings.TrimSpace(in.DeliveryBranch), "refs/heads/")
		if wantBranch == "" {
			wantBranch = "agenthub/" + workID
		}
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
	// Serialize with Deliver so probe cannot race an in-flight commit and mark it failed.
	unlock := s.lockWork(del.WorkID)
	defer unlock()
	del, err = s.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return domain.Delivery{}, err
	}
	if del.State != domain.DeliveryStateCommitting && del.State != domain.DeliveryStateUncertain {
		return del, nil
	}
	var phases []domain.Event
	if evs, err := s.store.ListEventsSince(ctx, del.WorkID, 0, 1000); err == nil {
		for _, ev := range evs {
			if strings.HasPrefix(ev.EventType, "delivery.") && strings.Contains(ev.PayloadJSON, del.DeliveryID) {
				phases = append(phases, ev)
			}
		}
	}
	obs, err := s.adapter.ProbeDelivery(ctx, domain.DeliveryIntent{
		DeliveryID:     del.DeliveryID,
		WorkID:         del.WorkID,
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
		s.publish(domain.LiveEvent{Kind: "change", EventType: "delivery." + string(del.State), WorkID: del.WorkID})
	}
	return del, nil
}

func (s *Service) ListHarnesses(_ context.Context) ([]domain.HarnessProfile, error) {
	return s.harnesses.List(), nil
}

func (s *Service) ProbeHarness(ctx context.Context, harnessID string) (domain.ProbeResult, error) {
	return s.harnesses.Probe(ctx, harnessID)
}

func (s *Service) GetSnapshot(ctx context.Context, selectedWorkID string) (domain.EngineSnapshot, error) {
	seq, err := s.store.LatestEventSeq(ctx)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	repos, err := s.store.ListRepos(ctx)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	works, err := s.store.ListWorks(ctx, "")
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	summaries := make(map[string]domain.WorkSummary, len(works))
	for _, w := range works {
		summaries[w.WorkID] = s.summarizeWork(ctx, w)
	}
	snap := domain.EngineSnapshot{
		Seq:            seq,
		Repos:          repos,
		Harnesses:      s.harnesses.List(),
		CheckTemplates: slices.Sorted(maps.Keys(s.checks)),
		Works:          works,
		WorkSummaries:  summaries,
	}
	if selectedWorkID != "" {
		detail, err := s.buildWorkDetail(ctx, selectedWorkID)
		if err != nil {
			return domain.EngineSnapshot{}, err
		}
		snap.Selected = &detail
	}
	return snap, nil
}

func (s *Service) summarizeWork(ctx context.Context, w domain.Work) domain.WorkSummary {
	var harnessID string
	var activeRun bool
	var waitingRun bool
	if runs, err := s.store.ListRunsByWork(ctx, w.WorkID); err == nil {
		for _, r := range runs {
			if r.ResourceState != domain.ResourceStateQuiescent {
				activeRun = true
			}
			if r.Kind == domain.RunKindAgent {
				harnessID = r.HarnessID
				if r.State == domain.RunStateWaitingInteraction {
					waitingRun = true
				}
			}
		}
	}
	if dels, err := s.store.ListDeliveriesByWork(ctx, w.WorkID); err == nil {
		for _, d := range dels {
			if d.State == domain.DeliveryStateUncertain {
				return domain.WorkSummary{Badge: "uncertain", HarnessID: harnessID}
			}
		}
	}
	if pending, err := s.store.ListPendingInteractions(ctx, w.WorkID); err == nil && len(pending) > 0 || waitingRun {
		return domain.WorkSummary{Badge: "waiting_interaction", HarnessID: harnessID}
	}
	if activeRun {
		return domain.WorkSummary{Badge: "running", HarnessID: harnessID}
	}
	if revs, err := s.store.ListRevisionsByWork(ctx, w.WorkID); err == nil && len(revs) > 0 {
		state := revs[len(revs)-1].State
		if state == domain.RevisionStateApproved {
			return domain.WorkSummary{Badge: "verified", HarnessID: harnessID}
		}
		return domain.WorkSummary{Badge: string(state), HarnessID: harnessID}
	}
	return domain.WorkSummary{Badge: string(w.State), HarnessID: harnessID}
}

func (s *Service) buildWorkDetail(ctx context.Context, workID string) (domain.WorkDetail, error) {
	work, err := s.store.GetWork(ctx, workID)
	if err != nil {
		return domain.WorkDetail{}, err
	}
	runs, err := s.store.ListRunsByWork(ctx, workID)
	if err != nil {
		return domain.WorkDetail{}, err
	}
	interactions, err := s.store.ListPendingInteractions(ctx, workID)
	if err != nil {
		return domain.WorkDetail{}, err
	}
	revs, err := s.store.ListRevisionsByWork(ctx, workID)
	if err != nil {
		return domain.WorkDetail{}, err
	}
	deliveries, err := s.store.ListDeliveriesByWork(ctx, workID)
	if err != nil {
		return domain.WorkDetail{}, err
	}
	var checks []domain.Check
	var decisions []domain.Decision
	if len(revs) > 0 {
		latest := revs[len(revs)-1]
		if cs, err := s.store.ListChecksByRevision(ctx, latest.RevisionID); err == nil {
			checks = cs
		}
		if dec, err := s.store.GetActiveDecision(ctx, latest.RevisionID); err == nil {
			decisions = []domain.Decision{dec}
		}
	}
	var actions, blockers []string
	hasActiveAgent := false
	for _, r := range runs {
		if r.Kind == domain.RunKindAgent && r.ResourceState != domain.ResourceStateQuiescent {
			hasActiveAgent = true
			break
		}
	}
	if hasActiveAgent {
		actions = append(actions, "cancel_run")
		blockers = append(blockers, "agent run in progress")
	} else {
		actions = append(actions, "start_run", "capture_revision", "sync_base")
	}
	if len(interactions) > 0 {
		actions = append(actions, "decide_interaction")
		blockers = append(blockers, "pending interaction requires decision")
	}
	for _, d := range deliveries {
		if d.State == domain.DeliveryStateUncertain {
			actions = append(actions, "probe_delivery")
			blockers = append(blockers, "uncertain delivery requires verification")
		}
	}
	if len(revs) > 0 && !hasActiveAgent {
		latest := revs[len(revs)-1]
		if latest.State != domain.RevisionStateDelivered && latest.State != domain.RevisionStateStale {
			actions = append(actions, "start_check")
			if latest.State == domain.RevisionStateVerified {
				actions = append(actions, "record_decision")
			}
			if latest.State == domain.RevisionStateApproved && len(decisions) > 0 {
				actions = append(actions, "deliver")
			}
		}
	}
	return domain.WorkDetail{
		Work:           work,
		Runs:           runs,
		Interactions:   interactions,
		Revisions:      revs,
		Checks:         checks,
		Decisions:      decisions,
		Deliveries:     deliveries,
		AllowedActions: actions,
		Blockers:       blockers,
	}, nil
}
