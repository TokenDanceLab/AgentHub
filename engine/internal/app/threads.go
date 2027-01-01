package app

import (
	"cmp"
	"context"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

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

	envMode, err := resolveThreadEnvMode(project, env, in.EnvMode)
	if err != nil {
		return domain.Thread{}, nil, err
	}

	// Resolve RuntimeMode inheritance: Thread -> Project -> Environment -> auto_edit.
	runtimeMode := cmp.Or(in.RuntimeMode, project.Settings.DefaultRuntimeMode, env.Settings.DefaultRuntimeMode, domain.RuntimeModeAutoEdit)
	if !validRuntimeMode(runtimeMode) {
		return domain.Thread{}, nil, domain.NewError(domain.ErrCodeInvalidRequest, "invalid runtime_mode")
	}

	instruction := cmp.Or(strings.TrimSpace(in.Instruction), strings.TrimSpace(in.Goal))
	title := deriveThreadTitle(in.Title, instruction, in.Goal)
	thread, err := s.createThreadRecord(ctx, project, env, threadCreationSpec{
		Title:           title,
		Goal:            strings.TrimSpace(in.Goal),
		EnvMode:         envMode,
		RuntimeMode:     runtimeMode,
		Model:           strings.TrimSpace(in.Model),
		ReasoningEffort: strings.TrimSpace(in.ReasoningEffort),
		TargetBranch:    strings.TrimSpace(in.TargetBranch),
		OriginKind:      "root",
	})
	if err != nil {
		return domain.Thread{}, nil, err
	}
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

func validRuntimeMode(mode domain.RuntimeMode) bool {
	return mode == domain.RuntimeModeSupervised || mode == domain.RuntimeModeAutoEdit || mode == domain.RuntimeModeFullAccess
}

// resolveThreadEnvMode applies EnvMode inheritance: Thread -> Project -> agenthub.json -> Environment -> local.
func resolveThreadEnvMode(project domain.Project, env domain.EnvironmentMeta, requested domain.EnvMode) (domain.EnvMode, error) {
	envMode := requested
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
		return "", domain.NewError(domain.ErrCodeInvalidRequest, "env_mode must be local or worktree")
	}
	canWorktree := project.Vcs.Kind == domain.VcsKindGit && project.Vcs.HasCommits
	if envMode == domain.EnvModeWorktree && !canWorktree {
		if explicitWorktree {
			return "", domain.NewError(domain.ErrCodeGitRequired, "worktree mode requires a Git repository with at least one commit")
		}
		envMode = domain.EnvModeLocal
	}
	return envMode, nil
}

type threadCreationSpec struct {
	Title           string
	Goal            string
	EnvMode         domain.EnvMode
	RuntimeMode     domain.RuntimeMode
	Model           string
	ReasoningEffort string
	TargetBranch    string
	ParentThreadID  string
	OriginKind      string
	ForkAfterRunID  string
}

// createThreadRecord allocates the thread's workspace (a fresh isolated
// worktree or the shared project root), persists the thread with lineage, and
// publishes creation. It never copies runs or queue state.
func (s *Service) createThreadRecord(ctx context.Context, project domain.Project, env domain.EnvironmentMeta, spec threadCreationSpec) (domain.Thread, error) {
	threadID := domain.NewUUIDv7()
	workspacePath := project.WorkspaceRoot
	var branchName, baseCommit, targetBranch string
	var createdRef *domain.WorktreeRef

	if spec.EnvMode == domain.EnvModeWorktree {
		targetBranch = strings.TrimPrefix(cmp.Or(
			strings.TrimSpace(spec.TargetBranch),
			strings.TrimSpace(project.Settings.DefaultBranch),
			project.Vcs.DefaultBranch,
		), "refs/heads/")
		if targetBranch == "" {
			return domain.Thread{}, domain.NewError(domain.ErrCodeInvalidTarget, "choose a local base branch for the worktree")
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
			return domain.Thread{}, err
		}
		workspacePath = ref.WorktreePath
		branchName = ref.BranchName
		baseCommit = ref.BaseCommit
		createdRef = &ref
	} else if project.Vcs.Kind == domain.VcsKindGit {
		targetBranch = cmp.Or(strings.TrimSpace(spec.TargetBranch), project.Vcs.DefaultBranch)
	}

	now := domain.NowMillis()
	thread := domain.Thread{
		ThreadID:        threadID,
		ProjectID:       project.ProjectID,
		Title:           spec.Title,
		Goal:            spec.Goal,
		EnvMode:         spec.EnvMode,
		RuntimeMode:     spec.RuntimeMode,
		Model:           spec.Model,
		ReasoningEffort: spec.ReasoningEffort,
		WorkspacePath:   workspacePath,
		BranchName:      branchName,
		BaseCommit:      baseCommit,
		TargetBranch:    targetBranch,
		ParentThreadID:  spec.ParentThreadID,
		OriginKind:      cmp.Or(spec.OriginKind, "root"),
		ForkAfterRunID:  spec.ForkAfterRunID,
		State:           domain.ThreadStateActive,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.store.CreateThread(ctx, thread); err != nil {
		if createdRef != nil {
			_ = s.adapter.CleanupWorktree(context.Background(), *createdRef, true)
		}
		return domain.Thread{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.created", ThreadID: thread.ThreadID})
	return thread, nil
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

func (s *Service) dispatchNextQueued(threadID string) {
	s.dispatchNextQueuedWithin(threadID, 15*time.Second)
}

func (s *Service) dispatchNextQueuedWithin(threadID string, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, _ = s.DispatchQueuedTurn(ctx, threadID, "")
}

func (s *Service) DispatchQueuedTurn(ctx context.Context, threadID, queueID string) (domain.Run, error) {
	if strings.TrimSpace(threadID) == "" {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	unlock := s.lockThread(threadID)
	defer unlock()
	item, ok, err := s.store.PopQueuedTurn(ctx, threadID, queueID)
	if err != nil {
		return domain.Run{}, err
	}
	if !ok {
		return domain.Run{}, domain.NewError(domain.ErrCodeNotFound, "queued turn not found")
	}
	run, err := s.startRunLocked(ctx, domain.StartRunInput{
		ThreadID:        item.ThreadID,
		HarnessID:       item.HarnessID,
		Model:           item.Model,
		ReasoningEffort: item.ReasoningEffort,
		RuntimeMode:     item.RuntimeMode,
		ResumeSession:   item.ResumeSession,
		Instruction:     item.Instruction,
		ContextRefs:     item.ContextRefs,
	})
	if err != nil {
		requeueCtx, requeueCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _ = s.store.EnqueueTurn(requeueCtx, item)
		requeueCancel()
		s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: threadID})
		return domain.Run{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "thread.queue_updated", ThreadID: threadID})
	return run, nil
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
	refs, err := normalizeContextRefs(in.ContextRefs)
	if err != nil {
		return domain.QueuedTurn{}, err
	}
	if len(refs) > 0 {
		if _, err := s.resolveContextRefs(ctx, thread, refs); err != nil {
			return domain.QueuedTurn{}, err
		}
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
		ContextRefs:     refs,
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
	if in.ContextRefs != nil {
		thread, err := s.store.GetThread(ctx, in.ThreadID)
		if err != nil {
			return domain.QueuedTurn{}, err
		}
		refs, err := normalizeContextRefs(*in.ContextRefs)
		if err != nil {
			return domain.QueuedTurn{}, err
		}
		if len(refs) > 0 {
			if _, err := s.resolveContextRefs(ctx, thread, refs); err != nil {
				return domain.QueuedTurn{}, err
			}
		}
		current.ContextRefs = refs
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
