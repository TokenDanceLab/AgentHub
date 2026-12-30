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
	"strings"
	"sync"
	"time"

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

	runsMu sync.Mutex
	runs   map[string]activeRun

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
	svc := &Service{store: opts.Store, runs: make(map[string]activeRun)}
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
	svc.workLocks = make(map[string]*sync.Mutex)
	svc.subs = make(map[chan domain.LiveEvent]struct{})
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

type activeRun struct {
	cancel  context.CancelFunc
	harness string
	output  *runSink
	pending *pendingFailure
}

// Keep only the failure receipt while storage is blocked.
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

// Keep writer admission and the final capture in the same per-Work critical
// section as review commands. The subprocess itself runs outside the lock.
func (s *Service) StartRun(ctx context.Context, in domain.StartRunInput) (domain.Run, error) {
	if strings.TrimSpace(in.WorkID) == "" || strings.TrimSpace(in.HarnessID) == "" {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "work_id and harness_id are required")
	}
	profile, ok := s.harnesses.Get(in.HarnessID)
	if !ok {
		return domain.Run{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness "+in.HarnessID)
	}
	unlock := s.lockWork(in.WorkID)
	defer unlock()
	work, err := s.store.GetIdleWork(ctx, in.WorkID)
	if err != nil {
		return domain.Run{}, err
	}
	var resumeID string
	if in.ResumeSession {
		if !profile.Capabilities.SessionResume {
			return domain.Run{}, domain.NewError(domain.ErrCodeHarnessUnavailable, "session loading disabled for this harness")
		}
		previous, err := s.store.ListRunsByWork(ctx, work.WorkID)
		if err != nil {
			return domain.Run{}, err
		}
		for i := len(previous) - 1; i >= 0; i-- {
			r := previous[i]
			if r.Kind == domain.RunKindAgent && r.HarnessID == in.HarnessID {
				if r.HarnessSessionRef != nil {
					resumeID = *r.HarnessSessionRef
				}
				break
			}
		}
		if resumeID == "" {
			return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "no resumable session for this work and harness")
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
	sink := &runSink{svc: s, workID: work.WorkID, runID: run.RunID}
	s.runsMu.Lock()
	s.runs[run.RunID] = activeRun{cancel: cancel, harness: run.HarnessID, output: sink}
	s.runsMu.Unlock()

	s.publish(domain.LiveEvent{Kind: "change", EventType: "run.started", WorkID: work.WorkID, RunID: run.RunID})

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.releaseRun(run.RunID, cancel)
		s.executeAgentRun(runCtx, work, run, resumeID, sink)
	}()
	return run, nil
}

func (s *Service) executeAgentRun(ctx context.Context, work domain.Work, run domain.Run, resumeID string, sink *runSink) {
	req := domain.TurnRequest{
		Owner:           domain.RunIdentity{WorkID: work.WorkID, RunID: run.RunID, Attempt: run.Attempt},
		WorktreeRoot:    work.WorktreePath,
		Instruction:     run.Instruction,
		ResumeSessionID: resumeID,
	}
	res, err := s.harnesses.RunTurn(ctx, run.HarnessID, req, sink)
	output := sink.finish()

	finished := domain.NowMillis()
	next := domain.Run{
		State:         domain.RunStateCompleted,
		ResourceState: domain.ResourceStateQuiescent,
		FinishedAt:    &finished,
	}
	if res.SessionResume && res.SessionID != "" && sink.Redact(res.SessionID) == res.SessionID {
		sid := res.SessionID
		next.HarnessSessionRef = &sid
	} else if err != nil && res.SessionID == "" && resumeID != "" && sink.Redact(resumeID) == resumeID {
		// A retry before binding still targets the previously verified session.
		// Binding a different, non-loadable session must supersede it.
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

	unlock := s.lockWork(work.WorkID)
	defer unlock()
	var capture *domain.Revision
	if next.State == domain.RunStateCompleted {
		captureCtx, stop := context.WithTimeout(ctx, 30*time.Second)
		rev, changed, captureErr := s.prepareRevision(captureCtx, work, domain.RevisionSourceRun, &run.RunID)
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
	// A cancelled or timed-out snapshot must not consume the output write budget.
	transCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s.saveAgentResult(transCtx, run, next, output, capture)
}

func failCapture(next *domain.Run, cause error) {
	// The underlying Git or storage error can contain private paths or output.
	action := "Check the worktree and available storage"
	switch domain.CodeOf(cause) {
	case domain.ErrCodeSnapshotTooLarge:
		action = "Exclude oversized files from the change"
	case domain.ErrCodeWorkBusy:
		action = "Wait for worktree edits to finish"
	case domain.ErrCodeUnsupportedSnapshot, domain.ErrCodePathDenied:
		action = "Check file paths, links and the Git index"
	}
	next.State = domain.RunStateFailed
	next.ErrorCode = new("REVISION_CAPTURE_FAILED")
	next.ErrorMessage = new("The agent finished, but no revision was saved. " + action + ", then use Capture revision.")
}

func (s *Service) CancelRun(ctx context.Context, runID string) error {
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	active := s.activeRun(runID)
	if active.pending != nil {
		unlock := s.lockWork(run.WorkID)
		defer unlock()
		return s.recordFailure(ctx, runID, *active.pending)
	}
	// Give the driver its bounded notification window while stdin is open.
	// Cancelling the owner context first would let the supervisor close it.
	if active.harness != "" {
		_ = s.harnesses.Cancel(ctx, active.harness, domain.RunIdentity{WorkID: run.WorkID, RunID: run.RunID, Attempt: run.Attempt})
	}
	if active.cancel != nil {
		active.cancel()
	}
	return nil
}

func (s *Service) CaptureRevision(ctx context.Context, workID string) (domain.Revision, error) {
	work, unlock, err := s.acquireReview(ctx, workID)
	if err != nil {
		return domain.Revision{}, err
	}
	defer unlock()
	return s.captureRevisionInternal(ctx, work, domain.RevisionSourceSubmit)
}

// prepareRevision freezes Git content outside the database transaction.
// The bool reports whether the caller needs to persist a new revision.
func (s *Service) prepareRevision(ctx context.Context, work domain.Work, source domain.RevisionSource, sourceRunID *string) (domain.Revision, bool, error) {
	ref, _, err := s.workRef(ctx, work)
	if err != nil {
		return domain.Revision{}, false, err
	}
	snap, err := s.adapter.ComputeRevision(ctx, ref)
	if err != nil {
		return domain.Revision{}, false, err
	}
	active, err := s.store.GetActiveRevision(ctx, work.WorkID)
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
	// Reverting an existing change still needs to supersede its old approval.
	return domain.Revision{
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
	}, true, nil
}

func (s *Service) captureRevisionInternal(ctx context.Context, work domain.Work, source domain.RevisionSource) (domain.Revision, error) {
	rev, changed, err := s.prepareRevision(ctx, work, source, nil)
	if err != nil {
		return domain.Revision{}, err
	}
	if !changed {
		// The user may have fixed a failed capture by reverting to the
		// reviewed content. Keep the original revision and its history.
		if err := s.store.ConfirmRevision(ctx, rev.RevisionID, rev.ContentDigest); err != nil {
			return domain.Revision{}, err
		}
		s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.confirmed", WorkID: work.WorkID})
		return rev, nil
	}
	rev, err = s.store.CaptureRevision(ctx, rev)
	if err != nil {
		return domain.Revision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.captured", WorkID: work.WorkID})
	return rev, nil
}

// Check completion must commit a replacement revision with its evidence.
// Other callers can persist it immediately in verifyFresh.
func (s *Service) inspectRevision(ctx context.Context, work domain.Work, revID, expectedDigest string) (domain.Revision, *domain.Revision, error) {
	if !domain.IsValidDigest(expectedDigest) {
		return domain.Revision{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "invalid expected_revision_digest")
	}
	ref, _, err := s.workRef(ctx, work)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	snap, err := s.adapter.ComputeRevision(ctx, ref)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	active, err := s.store.GetActiveRevision(ctx, work.WorkID)
	if err != nil {
		return domain.Revision{}, nil, err
	}
	if snap.ContentDigest != active.ContentDigest {
		return active, &domain.Revision{
			RevisionID:      domain.NewUUIDv7(),
			WorkID:          work.WorkID,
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

func (s *Service) verifyFresh(ctx context.Context, work domain.Work, revID, expectedDigest string) (domain.Revision, error) {
	active, drift, err := s.inspectRevision(ctx, work, revID, expectedDigest)
	if err != nil || drift == nil {
		return active, err
	}
	nextRev, err := s.store.CaptureRevision(ctx, *drift)
	if err != nil {
		return domain.Revision{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.stale", WorkID: work.WorkID})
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

func (s *Service) SyncBase(ctx context.Context, workID string) (domain.Revision, error) {
	work, unlock, err := s.acquireReview(ctx, workID)
	if err != nil {
		return domain.Revision{}, err
	}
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
	return s.captureRevisionInternal(ctx, work, domain.RevisionSourceSyncBase)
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
	unlock := s.lockWork(in.WorkID)
	defer unlock()
	work, err := s.store.GetWorkForCheck(ctx, in.WorkID)
	if err != nil {
		return domain.Check{}, err
	}
	rev, err := s.verifyFresh(ctx, work, in.RevisionID, in.ExpectedRevisionDigest)
	if err != nil {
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
		// The run already owns the worktree, even if the client disconnected.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		finished := domain.NowMillis()
		next := domain.Run{
			State: domain.RunStateFailed, ResourceState: domain.ResourceStateQuiescent, FinishedAt: &finished,
		}
		if ctx.Err() != nil {
			next.State = domain.RunStateCancelled
		}
		if releaseErr := s.store.TransitionRun(cleanup, checkRun.RunID, domain.RunStateRunning, next); releaseErr != nil {
			return domain.Check{}, errors.Join(err, releaseErr)
		}
		return domain.Check{}, err
	}

	timeout := cmp.Or(tmpl.Timeout, 5*time.Minute)
	checkCtx, cancel := context.WithTimeout(context.Background(), timeout)
	s.runsMu.Lock()
	s.runs[checkRun.RunID] = activeRun{cancel: cancel}
	s.runsMu.Unlock()

	// Execute check with ZERO model API keys via supervised process tree.
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.releaseRun(checkRun.RunID, cancel)
		s.executeCheck(checkCtx, work.WorktreePath, checkRun, chk, tmpl)
	}()
	return chk, nil
}

func (s *Service) executeCheck(ctx context.Context, worktree string, checkRun domain.Run, chk domain.Check, tmpl CheckTemplate) {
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
			Dir:        worktree,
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

	chk.Status, chk.ExitCode = status, &exitCode
	checkRun.ResourceState = resourceState
	s.finishCheck(checkRun, chk, summary)
}

func checkEvidence(summary string, stale bool) string {
	data, _ := json.Marshal(map[string]any{"summary": summary, "stale": stale})
	return string(data)
}

// A successful exit only counts after verifying the final fingerprint and
// committing the evidence with the run that owns the worktree.
func (s *Service) finishCheck(checkRun domain.Run, chk domain.Check, summary string) {
	unlock := s.lockWork(checkRun.WorkID)
	defer unlock()
	finalCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
	defer done()
	var drift *domain.Revision
	current, verifyErr := s.store.GetWorkForCheck(finalCtx, checkRun.WorkID)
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
	if drift != nil && domain.HasCode(err, domain.ErrCodeWorkBusy) {
		// Keep the current revision and the other check's Stop action visible.
		// This check cannot attest to content that changed while it ran.
		drift, chk.Stale = nil, false
		if chk.Status == domain.CheckStatusPassed {
			chk.Status = domain.CheckStatusFailed
		}
		summary = strings.TrimSpace(summary + "\nThe worktree changed. Retry after the other checks finish.")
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
		s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.stale", WorkID: checkRun.WorkID})
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "check." + string(chk.Status), WorkID: checkRun.WorkID, RunID: checkRun.RunID})
}

func (s *Service) RecordDecision(ctx context.Context, in domain.RecordDecisionInput) (domain.Decision, error) {
	work, unlock, err := s.acquireReview(ctx, in.WorkID)
	if err != nil {
		return domain.Decision{}, err
	}
	defer unlock()
	rev, err := s.verifyFresh(ctx, work, in.RevisionID, in.ExpectedRevisionDigest)
	if err != nil {
		return domain.Decision{}, err
	}
	targetDigest, err := decisionTarget(work, rev, in)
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
	unlock := s.lockWork(in.WorkID)
	defer unlock()

	mode := cmp.Or(in.Mode, domain.DeliveryModeBranch)
	rawKey := strings.TrimSpace(in.IdempotencyKey)
	if rawKey != "" {
		existing, err := s.store.GetDeliveryByIdempotencyKey(ctx, rawKey)
		if err == nil {
			if !deliveryMatchesInput(existing, in.WorkID, in, mode) {
				return domain.Delivery{}, domain.NewError(domain.ErrCodeIdempotencyConflict, "idempotency key bound to different delivery request")
			}
			return existing, nil
		}
		if !domain.HasCode(err, domain.ErrCodeNotFound) {
			return domain.Delivery{}, err
		}
	}

	// A replay only reads a receipt. A new delivery must own the worktree.
	work, err := s.store.GetIdleWork(ctx, in.WorkID)
	if err != nil {
		return domain.Delivery{}, err
	}
	rev, err := s.verifyFresh(ctx, work, in.RevisionID, in.ExpectedRevisionDigest)
	if err != nil {
		return domain.Delivery{}, err
	}
	decision, err := s.store.GetActiveDecision(ctx, rev.RevisionID)
	if err != nil && !domain.HasCode(err, domain.ErrCodeNotFound) {
		return domain.Delivery{}, err
	}
	if decision.DecisionID != in.DecisionID || approvedMode(work, rev, decision) != mode {
		return domain.Delivery{}, domain.NewError(domain.ErrCodeApprovalRequired, "delivery does not match the approved target")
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
	// Once the intent is durable, loss of the HTTP client must not discard
	// the Git observation. Never repeat the write while settling.
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.store.FinishDelivery(settleCtx, del.DeliveryID, obs, domain.NowMillis()); err != nil {
		return domain.Delivery{}, err
	}
	settled, err := s.store.GetDelivery(settleCtx, del.DeliveryID)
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
	phases, err := s.store.DeliveryPhases(ctx, del.WorkID, del.DeliveryID)
	if err != nil {
		return domain.Delivery{}, err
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
