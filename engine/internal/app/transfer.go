package app

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

// ForkThread creates a child thread that shares the source thread's history up
// to after_run_id without copying runs, queue items, or session references.
func (s *Service) ForkThread(ctx context.Context, in domain.ForkThreadInput) (domain.Thread, error) {
	sourceID := strings.TrimSpace(in.SourceThreadID)
	if sourceID == "" {
		return domain.Thread{}, domain.NewError(domain.ErrCodeInvalidRequest, "source_thread_id is required")
	}
	source, err := s.store.GetThread(ctx, sourceID)
	if err != nil {
		return domain.Thread{}, err
	}
	if source.State == domain.ThreadStateArchived {
		return domain.Thread{}, domain.NewError(domain.ErrCodeInvalidRequest, "source thread is archived")
	}
	forkAfterRunID, err := s.resolveForkBoundary(ctx, source.ThreadID, in.AfterRunID)
	if err != nil {
		return domain.Thread{}, err
	}
	project, err := s.store.GetProject(ctx, source.ProjectID)
	if err != nil {
		return domain.Thread{}, err
	}
	project = s.hydrateProject(ctx, project)
	env, err := s.store.GetEnvironment(ctx)
	if err != nil {
		return domain.Thread{}, err
	}

	requestedEnv := in.EnvMode
	if requestedEnv == "" {
		requestedEnv = cmp.Or(source.EnvMode, domain.EnvModeLocal)
	}
	envMode, err := resolveThreadEnvMode(project, env, requestedEnv)
	if err != nil {
		return domain.Thread{}, err
	}
	runtimeMode := cmp.Or(in.RuntimeMode, source.RuntimeMode, project.Settings.DefaultRuntimeMode, env.Settings.DefaultRuntimeMode, domain.RuntimeModeAutoEdit)
	if !validRuntimeMode(runtimeMode) {
		return domain.Thread{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid runtime_mode")
	}
	title := cmp.Or(strings.TrimSpace(in.Title), strings.TrimSpace(source.Title), "New thread")
	return s.createThreadRecord(ctx, project, env, threadCreationSpec{
		Title:           title,
		Goal:            source.Goal,
		EnvMode:         envMode,
		RuntimeMode:     runtimeMode,
		Model:           cmp.Or(strings.TrimSpace(in.Model), source.Model),
		ReasoningEffort: cmp.Or(strings.TrimSpace(in.ReasoningEffort), source.ReasoningEffort),
		TargetBranch:    cmp.Or(strings.TrimSpace(in.TargetBranch), source.TargetBranch),
		ParentThreadID:  source.ThreadID,
		OriginKind:      "fork",
		ForkAfterRunID:  forkAfterRunID,
	})
}

func (s *Service) resolveForkBoundary(ctx context.Context, sourceThreadID, requestedRunID string) (string, error) {
	runs, err := s.store.ListRunsByThread(ctx, sourceThreadID)
	if err != nil {
		return "", err
	}
	if requested := strings.TrimSpace(requestedRunID); requested != "" {
		for _, run := range runs {
			if run.RunID != requested {
				continue
			}
			if run.Kind != domain.RunKindAgent {
				return "", domain.NewError(domain.ErrCodeInvalidRequest, "after_run_id must be an agent run")
			}
			if !run.State.IsTerminal() {
				return "", domain.NewError(domain.ErrCodeConflict, "after_run_id is still in flight")
			}
			return run.RunID, nil
		}
		return "", domain.NewError(domain.ErrCodeNotFound, "after_run_id not found in source thread")
	}
	agentRuns := 0
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Kind != domain.RunKindAgent {
			continue
		}
		agentRuns++
		if run.State.IsTerminal() {
			return run.RunID, nil
		}
	}
	if agentRuns == 0 {
		return "", nil
	}
	return "", domain.NewError(domain.ErrCodeConflict, "source thread has no terminal run to fork from")
}

// MergeBackContext builds a concise, redacted context reference summarizing the
// source thread's work for the target thread (defaulting to its parent).
func (s *Service) MergeBackContext(ctx context.Context, in domain.MergeBackInput) (domain.MergeBackResult, error) {
	sourceID := strings.TrimSpace(in.SourceThreadID)
	if sourceID == "" {
		return domain.MergeBackResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "source_thread_id is required")
	}
	source, err := s.store.GetThread(ctx, sourceID)
	if err != nil {
		return domain.MergeBackResult{}, err
	}
	if source.State == domain.ThreadStateArchived {
		return domain.MergeBackResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "source thread is archived")
	}
	targetID := cmp.Or(strings.TrimSpace(in.TargetThreadID), strings.TrimSpace(source.ParentThreadID))
	if targetID == "" {
		return domain.MergeBackResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "target_thread_id is required")
	}
	if targetID == source.ThreadID {
		return domain.MergeBackResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "cannot merge back into the same thread")
	}
	target, err := s.store.GetThread(ctx, targetID)
	if err != nil {
		return domain.MergeBackResult{}, err
	}
	if target.ProjectID != source.ProjectID {
		return domain.MergeBackResult{}, domain.NewError(domain.ErrCodeForbidden, "merge target belongs to another project")
	}
	if target.State == domain.ThreadStateArchived {
		return domain.MergeBackResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "target thread is archived")
	}
	kind, runID, excerpt, err := s.buildMergeBackExcerpt(ctx, source, in.RunID)
	if err != nil {
		return domain.MergeBackResult{}, err
	}
	return domain.MergeBackResult{
		TargetThreadID: target.ThreadID,
		ContextRef: domain.ContextRef{
			Kind:     kind,
			ThreadID: source.ThreadID,
			RunID:    runID,
			Title:    source.Title,
			Excerpt:  excerpt,
		},
	}, nil
}

func (s *Service) loadTurnItems(ctx context.Context, threadID string, run domain.Run) ([]domain.RunItem, error) {
	items, err := s.store.ListRunItems(ctx, run.RunID)
	if err != nil {
		return nil, err
	}
	if len(items) > 0 {
		return items, nil
	}
	transcript, err := s.store.ReadThreadTranscript(ctx, threadID, run.Attempt+1, 1)
	if err != nil {
		return nil, nil
	}
	for _, turn := range transcript.Turns {
		if turn.Run.RunID == run.RunID {
			return turn.Items, nil
		}
	}
	return nil, nil
}

func (s *Service) buildMergeBackExcerpt(ctx context.Context, source domain.Thread, requestedRunID string) (kind, runID, excerpt string, err error) {
	filter := proc.EnvironmentFilter(os.Environ())
	var parts []string
	if explicit := strings.TrimSpace(requestedRunID); explicit != "" {
		run, getErr := s.store.GetRun(ctx, explicit)
		if getErr != nil {
			return "", "", "", getErr
		}
		if run.ThreadID != source.ThreadID {
			return "", "", "", domain.NewError(domain.ErrCodeInvalidRequest, "run_id does not belong to source thread")
		}
		items, itemsErr := s.loadTurnItems(ctx, source.ThreadID, run)
		if itemsErr != nil {
			return "", "", "", itemsErr
		}
		if instr := collapseContextWhitespace(run.Instruction); instr != "" {
			parts = append(parts, "Instruction: "+boundRedactedContext(&filter, instr, maxContextGoalRunes))
		}
		if conclusion := lastAssistantMessage(items); conclusion != "" {
			parts = append(parts, "Conclusion: "+boundRedactedContext(&filter, collapseContextWhitespace(conclusion), maxContextConclusionRunes))
		}
		if paths := collectTouchedPaths(items, &filter, maxMergeBackPaths); len(paths) > 0 {
			parts = append(parts, "Touched paths: "+strings.Join(paths, ", "))
		}
		return "turn", run.RunID, boundRedactedContext(&filter, strings.Join(parts, "\n"), maxMergeBackExcerptRunes), nil
	}

	transcript, readErr := s.store.ReadThreadTranscript(ctx, source.ThreadID, 0, handoffTranscriptScanLimit)
	if readErr != nil {
		return "", "", "", readErr
	}
	var completed []domain.TranscriptTurn
	for i := len(transcript.Turns) - 1; i >= 0 && len(completed) < maxMergeBackConclusions; i-- {
		turn := transcript.Turns[i]
		if turn.Run.Kind != domain.RunKindAgent || turn.Run.State != domain.RunStateCompleted {
			continue
		}
		completed = append(completed, turn)
	}
	kind = "thread"
	if len(completed) > 0 {
		runID = completed[0].Run.RunID
	}
	for i, turn := range completed {
		conclusion := lastAssistantMessage(turn.Items)
		if conclusion == "" {
			continue
		}
		label := "Conclusion"
		if i > 0 {
			label = "Earlier conclusion"
		}
		parts = append(parts, fmt.Sprintf("%s (turn %d): %s", label, turn.Run.Attempt,
			boundRedactedContext(&filter, collapseContextWhitespace(conclusion), maxContextConclusionRunes)))
	}
	var allItems []domain.RunItem
	for _, turn := range completed {
		allItems = append(allItems, turn.Items...)
	}
	if paths := collectTouchedPaths(allItems, &filter, maxMergeBackPaths); len(paths) > 0 {
		parts = append(parts, "Touched paths: "+strings.Join(paths, ", "))
	}
	return kind, runID, boundRedactedContext(&filter, strings.Join(parts, "\n"), maxMergeBackExcerptRunes), nil
}
