package app

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

const (
	maxDelegationDepth        = domain.MaxDelegationDepth
	maxActiveDelegations      = domain.MaxActiveDelegations
	maxDelegationSummaryRunes = 400
	maxDelegationTreeNodes    = 256
	maxRollupTotalRunes       = 4000
	maxRollupChildRunes       = 600
	minRollupChildRunes       = 200
	maxRollupTouchedFiles     = 6
	maxRollupRefExcerptRunes  = 600
	rollupDeliveryTimeout     = 5 * time.Second
	wakeupCheckTimeout        = 10 * time.Second
)

func narrowRuntimeMode(current, requested domain.RuntimeMode) (domain.RuntimeMode, error) {
	if requested == "" {
		return current, nil
	}
	if !validRuntimeMode(requested) {
		return "", domain.NewError(domain.ErrCodeInvalidRequest, "invalid runtime_mode")
	}
	if domain.RuntimeModeRank(requested) > domain.RuntimeModeRank(current) {
		return "", domain.NewError(domain.ErrCodeForbidden, "runtime_mode cannot be wider than the current thread's runtime_mode")
	}
	return requested, nil
}

func (s *Service) threadDepth(ctx context.Context, thread domain.Thread) int {
	const maxWalk = 64
	depth := 0
	seen := map[string]bool{thread.ThreadID: true}
	cur := thread
	for cur.ParentThreadID != "" && depth < maxWalk {
		if seen[cur.ParentThreadID] {
			break
		}
		seen[cur.ParentThreadID] = true
		parent, err := s.store.GetThread(ctx, cur.ParentThreadID)
		if err != nil {
			break
		}
		depth++
		cur = parent
	}
	return depth
}

func (s *Service) childDelegateThreads(ctx context.Context, parent domain.Thread) ([]domain.Thread, error) {
	threads, err := s.store.ListThreads(ctx, parent.ProjectID)
	if err != nil {
		return nil, err
	}
	children := make([]domain.Thread, 0)
	for _, t := range threads {
		if t.ParentThreadID == parent.ThreadID && t.OriginKind == domain.OriginKindDelegate && t.State != domain.ThreadStateArchived {
			children = append(children, t)
		}
	}
	return children, nil
}

func latestAgentRun(runs []domain.Run) *domain.Run {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Kind == domain.RunKindAgent {
			run := runs[i]
			return &run
		}
	}
	return nil
}

func hasCompletedAgentRun(runs []domain.Run) bool {
	for _, run := range runs {
		if run.Kind == domain.RunKindAgent && run.State == domain.RunStateCompleted {
			return true
		}
	}
	return false
}

func resolveDelegationEnvMode(project domain.Project, env domain.EnvironmentMeta, isolation string) (domain.EnvMode, error) {
	switch strings.ToLower(strings.TrimSpace(isolation)) {
	case "", "shared":
		return domain.EnvModeLocal, nil
	case "worktree":
		return resolveThreadEnvMode(project, env, domain.EnvModeWorktree)
	default:
		return "", domain.NewError(domain.ErrCodeInvalidRequest, "isolation must be shared or worktree")
	}
}

func (s *Service) resolveAgentHarness(ctx context.Context, requested string, runs []domain.Run) (string, error) {
	if id := strings.TrimSpace(requested); id != "" {
		if _, ok := s.harnesses.Get(id); !ok {
			return "", domain.NewError(domain.ErrCodeHarnessUnavailable, "unknown harness "+id)
		}
		return id, nil
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Kind != domain.RunKindAgent || run.HarnessID == "" {
			continue
		}
		if _, ok := s.harnesses.Get(run.HarnessID); ok {
			return run.HarnessID, nil
		}
	}
	if env, err := s.store.GetEnvironment(ctx); err == nil {
		for _, id := range env.Settings.EnabledHarnesses {
			if _, ok := s.harnesses.Get(id); ok {
				return id, nil
			}
		}
	}
	profiles := s.harnesses.List()
	for _, profile := range profiles {
		if s.harnesses.HasDriver(profile.Protocol) {
			return profile.ID, nil
		}
	}
	if len(profiles) > 0 {
		return profiles[0].ID, nil
	}
	return "", domain.NewError(domain.ErrCodeHarnessUnavailable, "no agent harness is available")
}

func (s *Service) DelegateTask(ctx context.Context, in domain.DelegateTaskInput) (domain.DelegateTaskResult, error) {
	parentID := strings.TrimSpace(in.ParentThreadID)
	if parentID == "" {
		return domain.DelegateTaskResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "parent_thread_id is required")
	}
	task := strings.TrimSpace(in.Task)
	if task == "" {
		return domain.DelegateTaskResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "task is required")
	}
	parent, err := s.store.GetThread(ctx, parentID)
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	if parent.State == domain.ThreadStateArchived {
		return domain.DelegateTaskResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "parent thread is archived")
	}
	if s.threadDepth(ctx, parent) >= maxDelegationDepth {
		return domain.DelegateTaskResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "maximum delegation depth (2) reached")
	}
	children, err := s.childDelegateThreads(ctx, parent)
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	active := 0
	for _, child := range children {
		if child.State != domain.ThreadStateActive {
			continue
		}
		runs, runErr := s.store.ListRunsByThread(ctx, child.ThreadID)
		if runErr != nil {
			return domain.DelegateTaskResult{}, runErr
		}
		if latest := latestAgentRun(runs); latest != nil && !latest.State.IsTerminal() {
			active++
		}
	}
	if active >= maxActiveDelegations {
		return domain.DelegateTaskResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "maximum active delegated children (8) reached")
	}
	parentMode := parent.RuntimeMode
	if !validRuntimeMode(parentMode) {
		parentMode = domain.RuntimeModeAutoEdit
	}
	runtimeMode, err := narrowRuntimeMode(parentMode, in.RuntimeMode)
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	project, err := s.store.GetProject(ctx, parent.ProjectID)
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	project = s.hydrateProject(ctx, project)
	env, err := s.store.GetEnvironment(ctx)
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	envMode, err := resolveDelegationEnvMode(project, env, in.Isolation)
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	parentRuns, err := s.store.ListRunsByThread(ctx, parent.ThreadID)
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	harnessID, err := s.resolveAgentHarness(ctx, in.HarnessID, parentRuns)
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	thread, err := s.createThreadRecord(ctx, project, env, threadCreationSpec{
		Title:           deriveThreadTitle(in.Title, task, ""),
		Goal:            task,
		EnvMode:         envMode,
		RuntimeMode:     runtimeMode,
		Model:           cmp.Or(strings.TrimSpace(in.Model), parent.Model),
		ReasoningEffort: cmp.Or(strings.TrimSpace(in.ReasoningEffort), parent.ReasoningEffort),
		TargetBranch:    cmp.Or(strings.TrimSpace(in.TargetBranch), parent.TargetBranch),
		ParentThreadID:  parent.ThreadID,
		OriginKind:      domain.OriginKindDelegate,
		ForkAfterRunID:  strings.TrimSpace(in.ParentRunID),
	})
	if err != nil {
		return domain.DelegateTaskResult{}, err
	}
	if in.AutoWakeup {
		// Arm before starting the run so a fast child cannot settle before the
		// wakeup batch is recorded.
		s.armDelegationWakeup(parent.ThreadID, thread.ThreadID)
	}
	run, err := s.StartRun(ctx, domain.StartRunInput{
		ThreadID:        thread.ThreadID,
		HarnessID:       harnessID,
		Model:           thread.Model,
		ReasoningEffort: thread.ReasoningEffort,
		Instruction:     task,
		ResumeSession:   false,
		RuntimeMode:     runtimeMode,
	})
	if err != nil {
		if in.AutoWakeup {
			s.disarmDelegationWakeup(parent.ThreadID, thread.ThreadID)
		}
		_ = s.DeleteThread(ctx, thread.ThreadID, true)
		return domain.DelegateTaskResult{}, err
	}
	return domain.DelegateTaskResult{Thread: thread, Run: run}, nil
}

func workStateOf(state domain.RunState) domain.WorkState {
	switch state {
	case domain.RunStateQueued, domain.RunStateRunning:
		return domain.WorkStateWorking
	case domain.RunStateWaitingInteraction:
		return domain.WorkStateWaitingInteraction
	case domain.RunStateCompleted:
		return domain.WorkStateResultAvailable
	case domain.RunStateFailed, domain.RunStateInterrupted:
		return domain.WorkStateFailed
	case domain.RunStateCancelled:
		return domain.WorkStateCancelled
	default:
		return domain.WorkStateIdle
	}
}

func (s *Service) delegationSummary(ctx context.Context, thread domain.Thread) (domain.DelegationSummary, error) {
	runs, err := s.store.ListRunsByThread(ctx, thread.ThreadID)
	if err != nil {
		return domain.DelegationSummary{}, err
	}
	latest := latestAgentRun(runs)
	summary := domain.DelegationSummary{Thread: thread, WorkState: domain.WorkStateIdle, LatestRun: latest}
	if latest != nil {
		summary.WorkState = workStateOf(latest.State)
	}
	filter := proc.EnvironmentFilter(os.Environ())
	var allItems []domain.RunItem
	var latestCompletedItems []domain.RunItem
	hasCompleted := false
	for _, run := range runs {
		if run.Kind != domain.RunKindAgent {
			continue
		}
		items, itemsErr := s.loadTurnItems(ctx, thread.ThreadID, run)
		if itemsErr != nil {
			continue
		}
		allItems = append(allItems, items...)
		if run.State == domain.RunStateCompleted {
			latestCompletedItems = items
			hasCompleted = true
		}
	}
	if hasCompleted {
		if conclusion := lastAssistantMessage(latestCompletedItems); conclusion != "" {
			summary.Summary = boundRedactedContext(&filter, collapseContextWhitespace(conclusion), maxDelegationSummaryRunes)
		}
	}
	if paths := collectTouchedPaths(allItems, &filter, maxMergeBackPaths); len(paths) > 0 {
		summary.TouchedFiles = paths
	}
	return summary, nil
}

func (s *Service) ListChildDelegations(ctx context.Context, parentThreadID string) ([]domain.DelegationSummary, error) {
	parentID := strings.TrimSpace(parentThreadID)
	if parentID == "" {
		return nil, domain.NewError(domain.ErrCodeInvalidRequest, "parent_thread_id is required")
	}
	parent, err := s.store.GetThread(ctx, parentID)
	if err != nil {
		return nil, err
	}
	children, err := s.childDelegateThreads(ctx, parent)
	if err != nil {
		return nil, err
	}
	sort.Slice(children, func(i, j int) bool {
		if children[i].CreatedAt != children[j].CreatedAt {
			return children[i].CreatedAt < children[j].CreatedAt
		}
		return children[i].ThreadID < children[j].ThreadID
	})
	out := make([]domain.DelegationSummary, 0, len(children))
	for _, child := range children {
		summary, err := s.delegationSummary(ctx, child)
		if err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	return out, nil
}

func (s *Service) GetDelegationStatus(ctx context.Context, childThreadID string) (domain.DelegationSummary, error) {
	id := strings.TrimSpace(childThreadID)
	if id == "" {
		return domain.DelegationSummary{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	thread, err := s.store.GetThread(ctx, id)
	if err != nil {
		return domain.DelegationSummary{}, err
	}
	return s.delegationSummary(ctx, thread)
}

func (s *Service) SendToThread(ctx context.Context, in domain.SendToThreadInput) (domain.SendToThreadResult, error) {
	threadID := strings.TrimSpace(in.ThreadID)
	if threadID == "" {
		return domain.SendToThreadResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	instruction := strings.TrimSpace(in.Instruction)
	if instruction == "" {
		return domain.SendToThreadResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "instruction is required")
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode != "" && mode != "auto" && mode != "queue" {
		return domain.SendToThreadResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "mode must be auto or queue")
	}
	thread, err := s.store.GetThread(ctx, threadID)
	if err != nil {
		return domain.SendToThreadResult{}, err
	}
	if thread.State == domain.ThreadStateArchived {
		return domain.SendToThreadResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread is archived")
	}
	currentMode := thread.RuntimeMode
	if !validRuntimeMode(currentMode) {
		currentMode = domain.RuntimeModeAutoEdit
	}
	runtimeMode, err := narrowRuntimeMode(currentMode, in.RuntimeMode)
	if err != nil {
		return domain.SendToThreadResult{}, err
	}
	runs, err := s.store.ListRunsByThread(ctx, threadID)
	if err != nil {
		return domain.SendToThreadResult{}, err
	}
	harnessID, err := s.resolveAgentHarness(ctx, in.HarnessID, runs)
	if err != nil {
		return domain.SendToThreadResult{}, err
	}
	resume := true
	if in.ResumeSession != nil {
		resume = *in.ResumeSession
	} else if !hasCompletedAgentRun(runs) {
		resume = false
	}
	model := cmp.Or(strings.TrimSpace(in.Model), thread.Model)
	effort := cmp.Or(strings.TrimSpace(in.ReasoningEffort), thread.ReasoningEffort)
	enqueue := func() (domain.SendToThreadResult, error) {
		item, err := s.EnqueueTurn(ctx, domain.EnqueueTurnInput{
			ThreadID:        threadID,
			HarnessID:       harnessID,
			Model:           model,
			ReasoningEffort: effort,
			Instruction:     instruction,
			ResumeSession:   resume,
			RuntimeMode:     runtimeMode,
			ContextRefs:     in.ContextRefs,
		})
		if err != nil {
			return domain.SendToThreadResult{}, err
		}
		return domain.SendToThreadResult{Delivery: domain.DeliveryQueued, Queued: &item}, nil
	}
	if mode == "queue" {
		return enqueue()
	}
	if _, idleErr := s.store.GetIdleThread(ctx, threadID); idleErr != nil {
		if domain.HasCode(idleErr, domain.ErrCodeThreadBusy) || domain.HasCode(idleErr, domain.ErrCodeConflict) {
			return enqueue()
		}
		return domain.SendToThreadResult{}, idleErr
	}
	run, err := s.StartRun(ctx, domain.StartRunInput{
		ThreadID:        threadID,
		HarnessID:       harnessID,
		Model:           model,
		ReasoningEffort: effort,
		Instruction:     instruction,
		ResumeSession:   resume,
		RuntimeMode:     runtimeMode,
		ContextRefs:     in.ContextRefs,
	})
	if err != nil {
		if domain.HasCode(err, domain.ErrCodeThreadBusy) || domain.HasCode(err, domain.ErrCodeConflict) {
			return enqueue()
		}
		return domain.SendToThreadResult{}, err
	}
	return domain.SendToThreadResult{Delivery: domain.DeliveryStarted, Run: &run}, nil
}

func (s *Service) CancelThreadTree(ctx context.Context, threadID string) (int, error) {
	id := strings.TrimSpace(threadID)
	if id == "" {
		return 0, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	root, err := s.store.GetThread(ctx, id)
	if err != nil {
		return 0, err
	}
	threads, err := s.store.ListThreads(ctx, root.ProjectID)
	if err != nil {
		return 0, err
	}
	byParent := make(map[string][]domain.Thread)
	for _, t := range threads {
		if t.OriginKind == domain.OriginKindDelegate && t.ParentThreadID != "" && t.State != domain.ThreadStateArchived {
			byParent[t.ParentThreadID] = append(byParent[t.ParentThreadID], t)
		}
	}
	queue := []domain.Thread{root}
	visited := map[string]bool{root.ThreadID: true}
	cancelled := 0
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return cancelled, err
		}
		cur := queue[0]
		queue = queue[1:]
		runs, runErr := s.store.ListRunsByThread(ctx, cur.ThreadID)
		if runErr != nil {
			return cancelled, runErr
		}
		for _, run := range runs {
			if run.Kind != domain.RunKindAgent || run.State.IsTerminal() {
				continue
			}
			if cancelErr := s.CancelRun(ctx, run.RunID); cancelErr != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return cancelled, ctxErr
				}
				continue
			}
			cancelled++
		}
		for _, child := range byParent[cur.ThreadID] {
			if visited[child.ThreadID] || len(visited) >= maxDelegationTreeNodes {
				continue
			}
			visited[child.ThreadID] = true
			queue = append(queue, child)
		}
	}
	return cancelled, nil
}

func (s *Service) armDelegationWakeup(parentID, childID string) {
	if parentID == "" || childID == "" {
		return
	}
	s.wakeupMu.Lock()
	defer s.wakeupMu.Unlock()
	if s.wakeupParents == nil {
		s.wakeupParents = make(map[string]map[string]bool)
	}
	armed := s.wakeupParents[parentID]
	if armed == nil {
		armed = make(map[string]bool)
		s.wakeupParents[parentID] = armed
	}
	armed[childID] = true
}

func (s *Service) disarmDelegationWakeup(parentID, childID string) {
	s.wakeupMu.Lock()
	defer s.wakeupMu.Unlock()
	armed := s.wakeupParents[parentID]
	if armed == nil {
		return
	}
	delete(armed, childID)
	if len(armed) == 0 {
		delete(s.wakeupParents, parentID)
	}
}

// RollupChildDelegations builds a bounded, redacted Markdown rollup of a
// parent's delegated children and optionally delivers it back to the parent.
func (s *Service) RollupChildDelegations(ctx context.Context, in domain.RollupDelegationsInput) (domain.RollupDelegationsResult, error) {
	parentID := strings.TrimSpace(in.ParentThreadID)
	if parentID == "" {
		return domain.RollupDelegationsResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "parent_thread_id is required")
	}
	autoDeliver := strings.ToLower(strings.TrimSpace(in.AutoDeliver))
	switch autoDeliver {
	case "", "draft", "queue", "auto":
	default:
		return domain.RollupDelegationsResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "auto_deliver must be draft, queue, or auto")
	}
	parent, err := s.store.GetThread(ctx, parentID)
	if err != nil {
		return domain.RollupDelegationsResult{}, err
	}
	if parent.State == domain.ThreadStateArchived {
		return domain.RollupDelegationsResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "parent thread is archived")
	}
	children, err := s.ListChildDelegations(ctx, parentID)
	if err != nil {
		return domain.RollupDelegationsResult{}, err
	}
	filterIDs := make(map[string]bool)
	for _, raw := range in.ChildThreadIDs {
		if id := strings.TrimSpace(raw); id != "" {
			filterIDs[id] = true
		}
	}
	filterSet := len(filterIDs) > 0
	settled := make([]domain.DelegationSummary, 0, len(children))
	pending := 0
	for _, child := range children {
		if filterSet && !filterIDs[child.Thread.ThreadID] {
			continue
		}
		switch child.WorkState {
		case domain.WorkStateResultAvailable, domain.WorkStateFailed, domain.WorkStateCancelled:
			settled = append(settled, child)
		default:
			pending++
		}
	}
	filter := proc.EnvironmentFilter(os.Environ())
	summary := renderDelegationRollup(settled, pending, &filter)
	result := domain.RollupDelegationsResult{
		ParentThreadID: parent.ThreadID,
		IncludedCount:  len(settled),
		PendingCount:   pending,
		Summary:        summary,
		ContextRefs:    buildRollupContextRefs(settled, &filter),
	}
	if autoDeliver == "queue" || autoDeliver == "auto" {
		if len(settled) == 0 {
			return domain.RollupDelegationsResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "no settled delegated tasks to deliver")
		}
		delivered, err := s.SendToThread(ctx, domain.SendToThreadInput{
			ThreadID:    parent.ThreadID,
			Mode:        autoDeliver,
			Instruction: "Delegated tasks rollup:\n\n" + summary,
			ContextRefs: result.ContextRefs,
		})
		if err != nil {
			return domain.RollupDelegationsResult{}, err
		}
		result.Delivery = delivered.Delivery
		result.Run = delivered.Run
		result.Queued = delivered.Queued
	}
	return result, nil
}

func renderDelegationRollup(settled []domain.DelegationSummary, pending int, filter *proc.OutputFilter) string {
	header := fmt.Sprintf("## Delegated tasks rollup\nSettled: %d | Pending: %d\n", len(settled), pending)
	sectionBudget := min(maxRollupChildRunes, max(minRollupChildRunes, maxRollupTotalRunes/max(1, len(settled))))
	blocks := make([]string, 0, len(settled))
	for _, child := range settled {
		var b strings.Builder
		title := boundRedactedContext(filter, collapseContextWhitespace(child.Thread.Title), 120)
		if title == "" {
			title = "Untitled task"
		}
		b.WriteString("### " + title + "\n")
		b.WriteString("- thread: " + child.Thread.ThreadID + "\n")
		harnessID := "unknown"
		if child.LatestRun != nil && strings.TrimSpace(child.LatestRun.HarnessID) != "" {
			harnessID = boundRedactedContext(filter, collapseContextWhitespace(child.LatestRun.HarnessID), 80)
		}
		b.WriteString("- harness: " + harnessID + "\n")
		b.WriteString("- state: " + string(child.WorkState) + "\n")
		if len(child.TouchedFiles) > 0 {
			limit := min(len(child.TouchedFiles), maxRollupTouchedFiles)
			shown := make([]string, 0, limit)
			for _, file := range child.TouchedFiles[:limit] {
				if rendered := boundRedactedContext(filter, strings.TrimSpace(file), 160); rendered != "" {
					shown = append(shown, rendered)
				}
			}
			if len(shown) > 0 {
				b.WriteString("- touched: " + strings.Join(shown, ", ") + "\n")
			}
		}
		label := "summary"
		detail := collapseContextWhitespace(child.Summary)
		if child.WorkState != domain.WorkStateResultAvailable {
			label = "error"
			detail = ""
			if child.LatestRun != nil {
				detail = collapseContextWhitespace(derefString(child.LatestRun.ErrorMessage))
			}
			if detail == "" {
				detail = collapseContextWhitespace(child.Summary)
			}
		}
		if detail != "" {
			b.WriteString("- " + label + ": " + boundRedactedContext(filter, detail, maxRollupChildRunes) + "\n")
		}
		block := filter.Text(strings.TrimRight(b.String(), "\n"))
		blocks = append(blocks, truncateContextRunes(block, sectionBudget))
	}
	var out strings.Builder
	out.WriteString(header)
	used := utf8.RuneCountInString(header)
	for _, block := range blocks {
		remaining := maxRollupTotalRunes - used - 1
		if remaining <= 12 {
			break
		}
		out.WriteString("\n")
		out.WriteString(truncateContextRunes(block, remaining))
		used += 1 + min(utf8.RuneCountInString(block), remaining)
	}
	summary := filter.Text(strings.TrimSpace(out.String()))
	return truncateContextRunes(summary, maxRollupTotalRunes)
}

func buildRollupContextRefs(settled []domain.DelegationSummary, filter *proc.OutputFilter) []domain.ContextRef {
	refs := make([]domain.ContextRef, 0, maxContextRefs)
	for _, child := range settled {
		if len(refs) >= maxContextRefs {
			break
		}
		if child.WorkState != domain.WorkStateResultAvailable || child.LatestRun == nil {
			continue
		}
		runID := strings.TrimSpace(child.LatestRun.RunID)
		if runID == "" {
			continue
		}
		parts := make([]string, 0, 2)
		if text := collapseContextWhitespace(child.Summary); text != "" {
			parts = append(parts, text)
		}
		if len(child.TouchedFiles) > 0 {
			limit := min(len(child.TouchedFiles), maxRollupTouchedFiles)
			parts = append(parts, "Touched files: "+strings.Join(child.TouchedFiles[:limit], ", "))
		}
		refs = append(refs, domain.ContextRef{
			Kind:     "turn",
			ThreadID: child.Thread.ThreadID,
			RunID:    runID,
			Title:    boundRedactedContext(filter, collapseContextWhitespace(child.Thread.Title), 200),
			Excerpt:  boundRedactedContext(filter, strings.Join(parts, "\n"), maxRollupRefExcerptRunes),
		})
	}
	return refs
}

// onDelegatedChildSettled publishes a convergence event to the parent and, when
// an auto-wakeup batch converged across all children, delivers a rollup once.
func (s *Service) onDelegatedChildSettled(ctx context.Context, thread domain.Thread, run domain.Run) {
	if thread.OriginKind != domain.OriginKindDelegate {
		return
	}
	parentID := strings.TrimSpace(thread.ParentThreadID)
	if parentID == "" {
		return
	}
	s.publish(domain.LiveEvent{Kind: "change", ThreadID: parentID, RunID: run.RunID, EventType: "thread.delegation_settled"})

	// Holding wakeupMu across the convergence check makes arming and disarming
	// atomic: concurrent child completions can only observe or consume a batch.
	s.wakeupMu.Lock()
	armed, ok := s.wakeupParents[parentID]
	if !ok || len(armed) == 0 {
		s.wakeupMu.Unlock()
		return
	}
	parent, err := s.store.GetThread(ctx, parentID)
	if err != nil || parent.State == domain.ThreadStateArchived {
		delete(s.wakeupParents, parentID)
		s.wakeupMu.Unlock()
		return
	}
	children, err := s.childDelegateThreads(ctx, parent)
	if err != nil {
		s.wakeupMu.Unlock()
		return
	}
	settledCount := 0
	for _, child := range children {
		summary, summaryErr := s.delegationSummary(ctx, child)
		if summaryErr != nil {
			s.wakeupMu.Unlock()
			return
		}
		switch summary.WorkState {
		case domain.WorkStateWorking, domain.WorkStateWaitingInteraction:
			s.wakeupMu.Unlock()
			return
		case domain.WorkStateResultAvailable, domain.WorkStateFailed, domain.WorkStateCancelled:
			settledCount++
		}
	}
	if settledCount == 0 {
		s.wakeupMu.Unlock()
		return
	}
	armedIDs := make([]string, 0, len(armed))
	for id := range armed {
		armedIDs = append(armedIDs, id)
	}
	delete(s.wakeupParents, parentID)
	s.wakeupMu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		wakeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollupDeliveryTimeout)
		defer cancel()
		_, _ = s.RollupChildDelegations(wakeCtx, domain.RollupDelegationsInput{
			ParentThreadID: parentID,
			ChildThreadIDs: armedIDs,
			AutoDeliver:    "auto",
		})
	}()
}
