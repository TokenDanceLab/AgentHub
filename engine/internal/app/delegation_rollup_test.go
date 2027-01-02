package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func delegationParent(st *transcriptStore, root, projectID string) domain.Thread {
	return st.addThread(domain.Thread{
		ThreadID: "parent", ProjectID: projectID, Title: "Parent", EnvMode: domain.EnvModeLocal,
		WorkspacePath: root, OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit,
	})
}

func waitCheck(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func nextDelegationSettledEvent(t *testing.T, ch <-chan domain.LiveEvent, parentID string) domain.LiveEvent {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("event subscription closed")
			}
			if ev.EventType == "thread.delegation_settled" && ev.ThreadID == parentID {
				return ev
			}
		case <-timeout:
			t.Fatalf("timed out waiting for thread.delegation_settled on %s", parentID)
		}
	}
}

func armedCount(svc *Service, parentID string) int {
	svc.wakeupMu.Lock()
	defer svc.wakeupMu.Unlock()
	return len(svc.wakeupParents[parentID])
}

func TestRollupChildDelegationsBoundsRedactsAndLimitsContextRefs(t *testing.T) {
	secret := strings.Join([]string{"rollup", "secret", "987654"}, "-")
	t.Setenv("ROLLUP_SECRET_TOKEN", secret)
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := delegationParent(st, root, project.ProjectID)
	paths := []string{"engine/f0.go", "engine/f1.go", "engine/f2.go", "engine/f3.go", "engine/f4.go", "engine/f5.go", "engine/f6.go"}
	driver := &delegationDriver{
		protocol: "delegation-test",
		run: func(ctx context.Context, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
			if strings.HasPrefix(req.Instruction, "block") {
				<-ctx.Done()
				return domain.TurnResult{Quiescent: true}, ctx.Err()
			}
			for i, p := range paths {
				if err := sink.Emit(ctx, domain.TurnEvent{
					Kind: "tool_call", CallID: fmt.Sprintf("c%d", i), ToolKind: domain.ToolKindEdit,
					Summary: "edit " + p, OutputPreview: "raw tool log " + secret, Paths: []string{p}, Status: domain.ToolStatusCompleted,
				}); err != nil {
					return domain.TurnResult{}, err
				}
			}
			if err := sink.Emit(ctx, domain.TurnEvent{Kind: "thinking", Delta: "private reasoning " + secret}); err != nil {
				return domain.TurnResult{}, err
			}
			text := "Conclusion " + secret + " " + strings.Repeat("detail ", 200)
			if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: text}); err != nil {
				return domain.TurnResult{}, err
			}
			return domain.TurnResult{Quiescent: true}, nil
		},
	}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	var children []domain.DelegateTaskResult
	for i := range 5 {
		res, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{
			ParentThreadID: parent.ThreadID, Task: fmt.Sprintf("task %d", i), Title: fmt.Sprintf("Task %d", i),
		})
		if err != nil {
			t.Fatalf("delegate %d: %v", i, err)
		}
		waitRunState(t, st, res.Run.RunID, domain.RunStateCompleted)
		children = append(children, res)
	}
	pendingChild, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{
		ParentThreadID: parent.ThreadID, Task: "block pending", Title: "Pending task",
	})
	if err != nil {
		t.Fatalf("delegate pending: %v", err)
	}
	defer func() { _, _ = svc.CancelThreadTree(context.Background(), parent.ThreadID) }()

	result, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{ParentThreadID: parent.ThreadID})
	if err != nil {
		t.Fatalf("RollupChildDelegations: %v", err)
	}
	if result.ParentThreadID != parent.ThreadID || result.IncludedCount != 5 || result.PendingCount != 1 {
		t.Fatalf("rollup counts = %+v", result)
	}
	if n := utf8.RuneCountInString(result.Summary); n == 0 || n > maxRollupTotalRunes {
		t.Fatalf("summary runes = %d, want 1..%d", n, maxRollupTotalRunes)
	}
	if !strings.Contains(result.Summary, "[REDACTED]") || strings.Contains(result.Summary, secret) {
		t.Fatalf("summary not redacted: %q", result.Summary)
	}
	for _, leaked := range []string{"private reasoning", "raw tool log"} {
		if strings.Contains(result.Summary, leaked) {
			t.Fatalf("summary leaked %q: %q", leaked, result.Summary)
		}
	}
	if !strings.Contains(result.Summary, "engine/f0.go") || strings.Contains(result.Summary, "engine/f6.go") {
		t.Fatalf("touched files not bounded to 6: %q", result.Summary)
	}
	if len(result.ContextRefs) != maxContextRefs {
		t.Fatalf("context refs = %d, want %d", len(result.ContextRefs), maxContextRefs)
	}
	for i, ref := range result.ContextRefs {
		if ref.Kind != "turn" || ref.ThreadID != children[i].Thread.ThreadID || ref.RunID != children[i].Run.RunID || ref.Title != children[i].Thread.Title {
			t.Fatalf("context ref %d = %+v", i, ref)
		}
		if n := utf8.RuneCountInString(ref.Excerpt); n == 0 || n > maxRollupRefExcerptRunes {
			t.Fatalf("context ref %d excerpt runes = %d", i, n)
		}
		if strings.Contains(ref.Excerpt, secret) || strings.Contains(ref.Title, secret) {
			t.Fatalf("context ref %d leaked secret: %+v", i, ref)
		}
	}

	// Explicit child filter only includes children belonging to the parent.
	filtered, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{
		ParentThreadID: parent.ThreadID,
		ChildThreadIDs: []string{children[2].Thread.ThreadID, "not-a-child"},
	})
	if err != nil {
		t.Fatalf("filtered rollup: %v", err)
	}
	if filtered.IncludedCount != 1 || filtered.PendingCount != 0 || len(filtered.ContextRefs) != 1 ||
		filtered.ContextRefs[0].ThreadID != children[2].Thread.ThreadID {
		t.Fatalf("filtered rollup = %+v", filtered)
	}
	if strings.Contains(filtered.Summary, "Task 0") || !strings.Contains(filtered.Summary, "Task 2") {
		t.Fatalf("filtered summary = %q", filtered.Summary)
	}

	// Manual auto delivery starts when the parent is idle.
	started, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{
		ParentThreadID: parent.ThreadID, ChildThreadIDs: []string{children[0].Thread.ThreadID}, AutoDeliver: "auto",
	})
	if err != nil || started.Delivery != domain.DeliveryStarted || started.Run == nil || started.Queued != nil {
		t.Fatalf("auto rollup = %+v err=%v", started, err)
	}
	if !strings.Contains(started.Run.Instruction, "Delegated tasks rollup") || len(started.Run.Instruction) == 0 {
		t.Fatalf("delivered run instruction = %q", started.Run.Instruction)
	}
	waitRunState(t, st, started.Run.RunID, domain.RunStateCompleted)

	// Queue delivery always enqueues.
	queued, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{
		ParentThreadID: parent.ThreadID, ChildThreadIDs: []string{children[1].Thread.ThreadID}, AutoDeliver: "queue",
	})
	if err != nil || queued.Delivery != domain.DeliveryQueued || queued.Queued == nil || queued.Run != nil {
		t.Fatalf("queue rollup = %+v err=%v", queued, err)
	}
	if queued.Queued.ThreadID != parent.ThreadID || len(queued.Queued.ContextRefs) != 1 {
		t.Fatalf("queued rollup item = %+v", queued.Queued)
	}

	// Validation and failure modes.
	archived := st.addThread(domain.Thread{ThreadID: "archived-parent", ProjectID: project.ProjectID, WorkspacePath: root, State: domain.ThreadStateArchived, OriginKind: "root"})
	if _, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("blank parent err = %v", err)
	}
	if _, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{ParentThreadID: "missing"}); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("missing parent err = %v", err)
	}
	if _, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{ParentThreadID: archived.ThreadID}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("archived parent err = %v", err)
	}
	if _, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{ParentThreadID: parent.ThreadID, AutoDeliver: "push"}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("invalid auto_deliver err = %v", err)
	}
	if _, err := svc.RollupChildDelegations(t.Context(), domain.RollupDelegationsInput{
		ParentThreadID: parent.ThreadID, ChildThreadIDs: []string{pendingChild.Thread.ThreadID}, AutoDeliver: "auto",
	}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) || !strings.Contains(err.Error(), "no settled delegated tasks to deliver") {
		t.Fatalf("pending-only delivery err = %v", err)
	}
}

func TestAutoWakeupFanOutConvergesOnceOnIdleParent(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := delegationParent(st, root, project.ProjectID)
	gate1, gate2 := make(chan struct{}), make(chan struct{})
	driver := &delegationDriver{
		protocol: "delegation-test",
		run: func(ctx context.Context, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
			switch {
			case strings.HasPrefix(req.Instruction, "child-1"):
				select {
				case <-gate1:
				case <-ctx.Done():
					return domain.TurnResult{Quiescent: true}, ctx.Err()
				}
				if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "child one done"}); err != nil {
					return domain.TurnResult{}, err
				}
			case strings.HasPrefix(req.Instruction, "child-2"):
				select {
				case <-gate2:
				case <-ctx.Done():
					return domain.TurnResult{Quiescent: true}, ctx.Err()
				}
				if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "child two done"}); err != nil {
					return domain.TurnResult{}, err
				}
			case strings.Contains(req.Instruction, "Delegated tasks rollup"):
				if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "rollup received"}); err != nil {
					return domain.TurnResult{}, err
				}
			default:
				if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "done"}); err != nil {
					return domain.TurnResult{}, err
				}
			}
			return domain.TurnResult{Quiescent: true}, nil
		},
	}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)
	subCtx, unsub := context.WithCancel(t.Context())
	defer unsub()
	events, err := svc.SubscribeEvents(subCtx)
	if err != nil {
		t.Fatal(err)
	}

	child1, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{
		ParentThreadID: parent.ThreadID, Task: "child-1 work", Title: "Child 1", AutoWakeup: true,
	})
	if err != nil {
		t.Fatalf("delegate child1: %v", err)
	}
	child2, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{
		ParentThreadID: parent.ThreadID, Task: "child-2 work", Title: "Child 2", AutoWakeup: true,
	})
	if err != nil {
		t.Fatalf("delegate child2: %v", err)
	}
	if got := armedCount(svc, parent.ThreadID); got != 2 {
		t.Fatalf("armed children = %d, want 2", got)
	}

	// First child settles: parent receives the settlement event but stays idle.
	close(gate1)
	ev := nextDelegationSettledEvent(t, events, parent.ThreadID)
	if ev.RunID != child1.Run.RunID {
		t.Fatalf("settled event run = %q, want %q", ev.RunID, child1.Run.RunID)
	}
	waitRunState(t, st, child1.Run.RunID, domain.RunStateCompleted)
	time.Sleep(80 * time.Millisecond)
	if runs, _ := st.ListRunsByThread(t.Context(), parent.ThreadID); len(runs) != 0 {
		t.Fatalf("parent woke before convergence: %+v", runs)
	}
	if got := armedCount(svc, parent.ThreadID); got != 2 {
		t.Fatalf("armed children after partial settle = %d, want 2", got)
	}

	// Second child settles: parent wakes up exactly once with the rollup.
	close(gate2)
	ev = nextDelegationSettledEvent(t, events, parent.ThreadID)
	if ev.RunID != child2.Run.RunID {
		t.Fatalf("settled event run = %q, want %q", ev.RunID, child2.Run.RunID)
	}
	waitRunState(t, st, child2.Run.RunID, domain.RunStateCompleted)
	waitCheck(t, 5*time.Second, "parent rollup run", func() bool {
		runs, _ := st.ListRunsByThread(t.Context(), parent.ThreadID)
		return len(runs) >= 1
	})
	runs, _ := st.ListRunsByThread(t.Context(), parent.ThreadID)
	if len(runs) != 1 {
		t.Fatalf("parent runs = %d, want 1", len(runs))
	}
	waitRunState(t, st, runs[0].RunID, domain.RunStateCompleted)
	if !strings.Contains(runs[0].Instruction, "Delegated tasks rollup") ||
		!strings.Contains(runs[0].Instruction, "child one done") || !strings.Contains(runs[0].Instruction, "child two done") {
		t.Fatalf("wakeup instruction = %q", runs[0].Instruction)
	}
	if got := armedCount(svc, parent.ThreadID); got != 0 {
		t.Fatalf("wakeup armed count after convergence = %d, want 0", got)
	}
	time.Sleep(120 * time.Millisecond)
	if runsAfter, _ := st.ListRunsByThread(t.Context(), parent.ThreadID); len(runsAfter) != 1 {
		t.Fatalf("parent woke more than once: %d runs", len(runsAfter))
	}
	driver.mu.Lock()
	reqs := append([]domain.TurnRequest(nil), driver.reqs...)
	driver.mu.Unlock()
	rollupReqs := 0
	for _, req := range reqs {
		if strings.Contains(req.Instruction, "Delegated tasks rollup") {
			rollupReqs++
			if !strings.Contains(req.Instruction, "<referenced_threads>") || !strings.Contains(req.Instruction, child1.Thread.ThreadID) ||
				!strings.Contains(req.Instruction, child2.Thread.ThreadID) {
				t.Fatalf("rollup prompt missing context refs: %q", req.Instruction)
			}
		}
	}
	if rollupReqs != 1 {
		t.Fatalf("rollup requests = %d, want 1", rollupReqs)
	}
}

func TestAutoWakeupQueuesWhenParentBusy(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := delegationParent(st, root, project.ProjectID)
	driver := &delegationDriver{
		protocol: "delegation-test",
		run: func(ctx context.Context, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
			switch {
			case strings.HasPrefix(req.Instruction, "long parent work"):
				<-ctx.Done()
				return domain.TurnResult{Quiescent: true}, ctx.Err()
			case strings.Contains(req.Instruction, "Delegated tasks rollup"):
				if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "rollup received"}); err != nil {
					return domain.TurnResult{}, err
				}
			default:
				if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "child done"}); err != nil {
					return domain.TurnResult{}, err
				}
			}
			return domain.TurnResult{Quiescent: true}, nil
		},
	}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	parentRun, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: parent.ThreadID, HarnessID: "agent", Instruction: "long parent work",
	})
	if err != nil {
		t.Fatalf("parent StartRun: %v", err)
	}
	child, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{
		ParentThreadID: parent.ThreadID, Task: "child work", Title: "Child", AutoWakeup: true,
	})
	if err != nil {
		t.Fatalf("delegate child: %v", err)
	}
	waitRunState(t, st, child.Run.RunID, domain.RunStateCompleted)

	waitCheck(t, 5*time.Second, "queued rollup on busy parent", func() bool {
		items, _ := st.ListThreadQueue(t.Context(), parent.ThreadID)
		return len(items) == 1
	})
	items, err := st.ListThreadQueue(t.Context(), parent.ThreadID)
	if err != nil || len(items) != 1 {
		t.Fatalf("parent queue = %+v err=%v", items, err)
	}
	if !strings.Contains(items[0].Instruction, "Delegated tasks rollup") || !strings.Contains(items[0].Instruction, "child done") {
		t.Fatalf("queued rollup instruction = %q", items[0].Instruction)
	}
	if len(items[0].ContextRefs) != 1 || items[0].ContextRefs[0].Kind != "turn" || items[0].ContextRefs[0].ThreadID != child.Thread.ThreadID ||
		items[0].ContextRefs[0].RunID != child.Run.RunID {
		t.Fatalf("queued rollup context refs = %+v", items[0].ContextRefs)
	}
	if got := armedCount(svc, parent.ThreadID); got != 0 {
		t.Fatalf("wakeup armed count = %d, want 0", got)
	}
	time.Sleep(120 * time.Millisecond)
	if runs, _ := st.ListRunsByThread(t.Context(), parent.ThreadID); len(runs) != 1 || runs[0].RunID != parentRun.RunID {
		t.Fatalf("busy parent started extra runs: %+v", runs)
	}
	if queue, _ := st.ListThreadQueue(t.Context(), parent.ThreadID); len(queue) != 1 {
		t.Fatalf("busy parent queued rollup more than once: %d", len(queue))
	}

	if err := svc.CancelRun(t.Context(), parentRun.RunID); err != nil {
		t.Fatalf("CancelRun: %v", err)
	}
	waitRunState(t, st, parentRun.RunID, domain.RunStateCancelled)
}

func TestDelegationSettlementEventWithoutAutoWakeup(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := delegationParent(st, root, project.ProjectID)
	driver := &delegationDriver{protocol: "delegation-test"}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)
	subCtx, unsub := context.WithCancel(t.Context())
	defer unsub()
	events, err := svc.SubscribeEvents(subCtx)
	if err != nil {
		t.Fatal(err)
	}

	child, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{
		ParentThreadID: parent.ThreadID, Task: "quiet child", Title: "Quiet child",
	})
	if err != nil {
		t.Fatalf("delegate child: %v", err)
	}
	ev := nextDelegationSettledEvent(t, events, parent.ThreadID)
	if ev.RunID != child.Run.RunID {
		t.Fatalf("settled event run = %q, want %q", ev.RunID, child.Run.RunID)
	}
	waitRunState(t, st, child.Run.RunID, domain.RunStateCompleted)
	time.Sleep(120 * time.Millisecond)
	if runs, _ := st.ListRunsByThread(t.Context(), parent.ThreadID); len(runs) != 0 {
		t.Fatalf("default delegation woke parent: %+v", runs)
	}
	if queue, _ := st.ListThreadQueue(t.Context(), parent.ThreadID); len(queue) != 0 {
		t.Fatalf("default delegation queued parent work: %+v", queue)
	}
	if got := armedCount(svc, parent.ThreadID); got != 0 {
		t.Fatalf("unarmed parent has wakeup entries: %d", got)
	}
}
