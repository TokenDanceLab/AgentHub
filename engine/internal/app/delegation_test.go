package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

type delegationDriver struct {
	protocol string

	mu   sync.Mutex
	reqs []domain.TurnRequest
	run  func(ctx context.Context, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error)
}

func (d *delegationDriver) Protocol() string { return d.protocol }
func (*delegationDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (*delegationDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }
func (d *delegationDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	d.mu.Lock()
	d.reqs = append(d.reqs, req)
	run := d.run
	d.mu.Unlock()
	if run != nil {
		return run(ctx, req, sink)
	}
	if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "done"}); err != nil {
		return domain.TurnResult{Quiescent: true}, err
	}
	return domain.TurnResult{Quiescent: true}, nil
}

func (d *delegationDriver) requestCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.reqs)
}

func (d *delegationDriver) lastRequest() domain.TurnRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.reqs) == 0 {
		return domain.TurnRequest{}
	}
	return d.reqs[len(d.reqs)-1]
}

func (s *transcriptStore) ListThreads(_ context.Context, projectID string) ([]domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Thread, 0, len(s.threads))
	for _, thread := range s.threads {
		if projectID == "" || thread.ProjectID == projectID {
			out = append(out, thread)
		}
	}
	return out, nil
}

func (s *transcriptStore) DeleteThread(_ context.Context, id string, _ int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.threads, id)
	return nil
}

func (*transcriptStore) GetActiveRevision(context.Context, string) (domain.Revision, error) {
	return domain.Revision{}, domain.NewError(domain.ErrCodeNotFound, "no active revision")
}

func (*transcriptStore) CaptureRevision(_ context.Context, rev domain.Revision) (domain.Revision, error) {
	return rev, nil
}

var delegationProfile = domain.HarnessProfile{
	ID: "agent", DisplayName: "Agent", Protocol: "delegation-test", Executable: "unused",
}

func newDelegationService(t *testing.T, st domain.Store, adapter domain.VcsAdapter, driver domain.HarnessDriver) *Service {
	t.Helper()
	svc, err := NewService(ServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Harnesses:   harness.NewRegistry([]domain.HarnessProfile{delegationProfile}, driver),
		DataDir:     t.TempDir(),
		UserHome:    t.TempDir(),
		ScratchRoot: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	return svc
}

func waitRunState(t *testing.T, st *transcriptStore, runID string, want domain.RunState) domain.Run {
	t.Helper()
	run := waitTerminalRun(t, st, runID)
	if run.State != want {
		t.Fatalf("run %s state = %s, want %s", runID, run.State, want)
	}
	return run
}

func TestDelegateTaskCreatesIsolatedChildWithZeroParentHistory(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := st.addThread(domain.Thread{
		ThreadID: "parent", ProjectID: project.ProjectID, Title: "Parent", Goal: "Parent goal",
		EnvMode: domain.EnvModeLocal, WorkspacePath: root, OriginKind: "root",
		RuntimeMode: domain.RuntimeModeAutoEdit, Model: "parent-model", ReasoningEffort: "high",
	})
	parentRun := st.addRunWith(parent, "agent", 1, "parent history", domain.RunStateCompleted, nil, []domain.RunItem{
		{ItemID: "msg:p", Kind: domain.RunItemKindMessage, Text: "parent private conclusion"},
	})
	task := "Inspect module X\nMore detail"
	driver := &delegationDriver{
		protocol: "delegation-test",
		run: func(ctx context.Context, _ domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
			if err := sink.Emit(ctx, domain.TurnEvent{Kind: "tool_call", CallID: "c1", ToolKind: domain.ToolKindEdit, Paths: []string{"engine/a.go"}, Status: domain.ToolStatusCompleted}); err != nil {
				return domain.TurnResult{}, err
			}
			if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "child finished"}); err != nil {
				return domain.TurnResult{}, err
			}
			return domain.TurnResult{Quiescent: true}, nil
		},
	}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	result, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{
		ParentThreadID: parent.ThreadID, ParentRunID: parentRun.RunID, Task: task,
	})
	if err != nil {
		t.Fatalf("DelegateTask: %v", err)
	}
	child := result.Thread
	if child.ParentThreadID != parent.ThreadID || child.OriginKind != domain.OriginKindDelegate ||
		child.ForkAfterRunID != parentRun.RunID || child.ProjectID != project.ProjectID {
		t.Fatalf("child lineage = %+v", child)
	}
	if child.Title != "Inspect module X" || child.Goal != task || child.EnvMode != domain.EnvModeLocal ||
		child.RuntimeMode != domain.RuntimeModeAutoEdit || child.Model != "parent-model" || child.ReasoningEffort != "high" ||
		child.WorkspacePath != root || child.State != domain.ThreadStateActive {
		t.Fatalf("child defaults = %+v", child)
	}
	if result.Run.ThreadID != child.ThreadID || result.Run.HarnessID != "agent" || result.Run.Instruction != task {
		t.Fatalf("child run = %+v", result.Run)
	}
	waitRunState(t, st, result.Run.RunID, domain.RunStateCompleted)
	req := driver.lastRequest()
	if req.Instruction != task || req.ResumeSessionID != "" {
		t.Fatalf("child prompt was not clean: instruction=%q session=%q", req.Instruction, req.ResumeSessionID)
	}
	for _, leaked := range []string{"<session_handoff>", "<forked_context", "parent private conclusion", "parent history"} {
		if strings.Contains(req.Instruction, leaked) {
			t.Fatalf("child prompt leaked %q: %q", leaked, req.Instruction)
		}
	}
	if req.RuntimeMode != domain.RuntimeModeAutoEdit || req.ProjectID != project.ProjectID || req.WorkspacePath != root {
		t.Fatalf("child request context = %+v", req)
	}
	runs, err := st.ListRunsByThread(t.Context(), child.ThreadID)
	if err != nil || len(runs) != 1 || runs[0].RunID != result.Run.RunID {
		t.Fatalf("child runs = %+v err=%v", runs, err)
	}
	parentRuns, _ := st.ListRunsByThread(t.Context(), parent.ThreadID)
	if len(parentRuns) != 1 {
		t.Fatalf("parent runs mutated: %+v", parentRuns)
	}

	// Explicit title and explicit harness selection are honored.
	explicit, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{
		ParentThreadID: parent.ThreadID, Task: "second task", Title: "Explicit Title", HarnessID: "agent",
	})
	if err != nil {
		t.Fatalf("DelegateTask explicit: %v", err)
	}
	if explicit.Thread.Title != "Explicit Title" || explicit.Thread.ForkAfterRunID != "" || explicit.Run.HarnessID != "agent" {
		t.Fatalf("explicit child = %+v run=%+v", explicit.Thread, explicit.Run)
	}
	waitRunState(t, st, explicit.Run.RunID, domain.RunStateCompleted)

	// Unknown harness and blank inputs are rejected before creating a thread.
	threadsBefore, _ := st.ListThreads(t.Context(), project.ProjectID)
	if _, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "   "}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("blank task err = %v", err)
	}
	if _, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: "missing", Task: "x"}); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("missing parent err = %v", err)
	}
	if _, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "x", HarnessID: "ghost"}); !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
		t.Fatalf("unknown harness err = %v", err)
	}
	threadsAfter, _ := st.ListThreads(t.Context(), project.ProjectID)
	if len(threadsAfter) != len(threadsBefore) {
		t.Fatalf("rejected delegations created threads: %d -> %d", len(threadsBefore), len(threadsAfter))
	}

	// Archived parents cannot delegate.
	archived := st.addThread(domain.Thread{ThreadID: "archived-parent", ProjectID: project.ProjectID, WorkspacePath: root, State: domain.ThreadStateArchived, OriginKind: "root"})
	if _, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: archived.ThreadID, Task: "x"}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("archived parent err = %v", err)
	}
}

func TestDelegateTaskIsolation(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := st.addThread(domain.Thread{
		ThreadID: "parent", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit, TargetBranch: "main",
	})
	driver := &delegationDriver{protocol: "delegation-test"}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	if _, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "x", Isolation: "worktree"}); !domain.HasCode(err, domain.ErrCodeGitRequired) {
		t.Fatalf("worktree on plain folder err = %v, want GIT_REQUIRED", err)
	}
	if _, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "x", Isolation: "sandbox"}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("invalid isolation err = %v, want INVALID_REQUEST", err)
	}

	gitStore := newTranscriptStore()
	gitProject := gitStore.addProject("p-git", root)
	gitParent := gitStore.addThread(domain.Thread{
		ThreadID: "git-parent", ProjectID: gitProject.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit, TargetBranch: "main",
	})
	adapter := &forkTestAdapter{}
	gitDriver := &delegationDriver{protocol: "delegation-test"}
	gitSvc := newDelegationService(t, gitStore, adapter, gitDriver)
	worktreeChild, err := gitSvc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: gitParent.ThreadID, Task: "isolated work", Isolation: "worktree"})
	if err != nil {
		t.Fatalf("worktree DelegateTask: %v", err)
	}
	if worktreeChild.Thread.EnvMode != domain.EnvModeWorktree || worktreeChild.Thread.WorkspacePath == root ||
		!strings.Contains(worktreeChild.Thread.WorkspacePath, "/.worktrees/") || worktreeChild.Thread.TargetBranch != "main" {
		t.Fatalf("worktree child = %+v", worktreeChild.Thread)
	}
	specs := adapter.preparedSpecs()
	if len(specs) != 1 || specs[0].ThreadID != worktreeChild.Thread.ThreadID || specs[0].BaseRef != "main" {
		t.Fatalf("worktree specs = %+v", specs)
	}
	waitRunState(t, gitStore, worktreeChild.Run.RunID, domain.RunStateCompleted)

	sharedChild, err := gitSvc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: gitParent.ThreadID, Task: "shared work"})
	if err != nil {
		t.Fatalf("shared DelegateTask: %v", err)
	}
	if sharedChild.Thread.EnvMode != domain.EnvModeLocal || sharedChild.Thread.WorkspacePath != root || len(adapter.preparedSpecs()) != 1 {
		t.Fatalf("shared child = %+v specs=%d", sharedChild.Thread, len(adapter.preparedSpecs()))
	}
	waitRunState(t, gitStore, sharedChild.Run.RunID, domain.RunStateCompleted)
}

func TestDelegateTaskRuntimeModeNarrowingOnly(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := st.addThread(domain.Thread{
		ThreadID: "parent", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit, Model: "m1",
	})
	driver := &delegationDriver{protocol: "delegation-test"}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	for _, requested := range []domain.RuntimeMode{domain.RuntimeModeFullAccess, "bogus"} {
		_, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "x", RuntimeMode: requested})
		if requested == domain.RuntimeModeFullAccess {
			if !domain.HasCode(err, domain.ErrCodeForbidden) {
				t.Fatalf("escalation err = %v, want FORBIDDEN", err)
			}
			if strings.Contains(err.Error(), "auto_edit") && !strings.Contains(err.Error(), "runtime_mode") {
				t.Fatalf("unexpected escalation error: %v", err)
			}
		} else if !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
			t.Fatalf("invalid mode err = %v, want INVALID_REQUEST", err)
		}
	}
	if threads, _ := st.ListThreads(t.Context(), project.ProjectID); len(threads) != 1 {
		t.Fatalf("rejected escalations created threads: %+v", threads)
	}
	narrowed, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "x", RuntimeMode: domain.RuntimeModeSupervised})
	if err != nil {
		t.Fatalf("narrowed DelegateTask: %v", err)
	}
	if narrowed.Thread.RuntimeMode != domain.RuntimeModeSupervised {
		t.Fatalf("child runtime mode = %s", narrowed.Thread.RuntimeMode)
	}
	waitRunState(t, st, narrowed.Run.RunID, domain.RunStateCompleted)
	if driver.lastRequest().RuntimeMode != domain.RuntimeModeSupervised {
		t.Fatalf("driver runtime mode = %s", driver.lastRequest().RuntimeMode)
	}
}

func TestDelegateTaskDepthLimit(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := st.addThread(domain.Thread{
		ThreadID: "root", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit,
	})
	driver := &delegationDriver{protocol: "delegation-test"}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	child, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "level 1"})
	if err != nil {
		t.Fatalf("delegate child: %v", err)
	}
	waitRunState(t, st, child.Run.RunID, domain.RunStateCompleted)
	grandchild, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: child.Thread.ThreadID, Task: "level 2"})
	if err != nil {
		t.Fatalf("delegate grandchild: %v", err)
	}
	waitRunState(t, st, grandchild.Run.RunID, domain.RunStateCompleted)
	if grandchild.Thread.ParentThreadID != child.Thread.ThreadID || grandchild.Thread.OriginKind != domain.OriginKindDelegate {
		t.Fatalf("grandchild lineage = %+v", grandchild.Thread)
	}
	_, err = svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: grandchild.Thread.ThreadID, Task: "level 3"})
	if !domain.HasCode(err, domain.ErrCodeInvalidRequest) || !strings.Contains(err.Error(), "maximum delegation depth") {
		t.Fatalf("depth limit err = %v", err)
	}
	if threads, _ := st.ListThreads(t.Context(), project.ProjectID); len(threads) != 3 {
		t.Fatalf("depth rejection created a thread: %d", len(threads))
	}
}

func TestDelegateTaskActiveFanOutLimit(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := st.addThread(domain.Thread{
		ThreadID: "parent", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit,
	})
	driver := &delegationDriver{
		protocol: "delegation-test",
		run: func(ctx context.Context, _ domain.TurnRequest, _ domain.TurnSink) (domain.TurnResult, error) {
			<-ctx.Done()
			return domain.TurnResult{Quiescent: true}, ctx.Err()
		},
	}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	var runs []domain.Run
	for i := range domain.MaxActiveDelegations {
		result, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: fmt.Sprintf("task %d", i)})
		if err != nil {
			t.Fatalf("delegate %d: %v", i, err)
		}
		runs = append(runs, result.Run)
	}
	_, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "overflow"})
	if !domain.HasCode(err, domain.ErrCodeInvalidRequest) || !strings.Contains(err.Error(), "maximum active delegated children") {
		t.Fatalf("fan-out limit err = %v", err)
	}
	if threads, _ := st.ListThreads(t.Context(), project.ProjectID); len(threads) != 1+domain.MaxActiveDelegations {
		t.Fatalf("fan-out rejection created a thread: %d", len(threads))
	}
	cancelled, err := svc.CancelThreadTree(t.Context(), parent.ThreadID)
	if err != nil || cancelled != domain.MaxActiveDelegations {
		t.Fatalf("CancelThreadTree = %d, %v; want %d", cancelled, err, domain.MaxActiveDelegations)
	}
	for _, run := range runs {
		waitRunState(t, st, run.RunID, domain.RunStateCancelled)
	}

	// Once children are terminal, the parent may delegate again.
	again, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "after cancel"})
	if err != nil {
		t.Fatalf("delegate after cancel: %v", err)
	}
	if cancelled, err := svc.CancelThreadTree(t.Context(), parent.ThreadID); err != nil || cancelled != 1 {
		t.Fatalf("cleanup cancel = %d, %v", cancelled, err)
	}
	waitRunState(t, st, again.Run.RunID, domain.RunStateCancelled)
}

func TestChildDelegationStatusAndRedactedSummary(t *testing.T) {
	secret := strings.Join([]string{"delegation", "secret", "987654"}, "-")
	t.Setenv("DELEGATION_SECRET_TOKEN", secret)
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	parent := st.addThread(domain.Thread{
		ThreadID: "parent", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit,
	})
	gate := make(chan struct{})
	driver := &delegationDriver{
		protocol: "delegation-test",
		run: func(ctx context.Context, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
			if strings.HasPrefix(req.Instruction, "long ") {
				<-gate
				if err := sink.Emit(ctx, domain.TurnEvent{
					Kind: "tool_call", CallID: "c1", ToolKind: domain.ToolKindEdit, Summary: "edit",
					Paths: []string{"engine/a.go", "engine/b.go"}, Status: domain.ToolStatusCompleted,
				}); err != nil {
					return domain.TurnResult{}, err
				}
				text := "Final result: " + secret + " " + strings.Repeat("detail ", 120)
				if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: text}); err != nil {
					return domain.TurnResult{}, err
				}
				return domain.TurnResult{Quiescent: true}, nil
			}
			return domain.TurnResult{Quiescent: true}, errors.New("boom")
		},
	}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	// Non-delegate children and archived delegate children are excluded.
	st.addThread(domain.Thread{
		ThreadID: "fork-child", ProjectID: project.ProjectID, WorkspacePath: root, ParentThreadID: parent.ThreadID,
		OriginKind: "fork", RuntimeMode: domain.RuntimeModeAutoEdit,
	})
	st.addThread(domain.Thread{
		ThreadID: "archived-child", ProjectID: project.ProjectID, WorkspacePath: root, ParentThreadID: parent.ThreadID,
		OriginKind: domain.OriginKindDelegate, State: domain.ThreadStateArchived, RuntimeMode: domain.RuntimeModeAutoEdit,
	})

	child, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "long task"})
	if err != nil {
		t.Fatalf("DelegateTask: %v", err)
	}
	working, err := svc.GetDelegationStatus(t.Context(), child.Thread.ThreadID)
	if err != nil {
		t.Fatalf("GetDelegationStatus working: %v", err)
	}
	if working.WorkState != domain.WorkStateWorking || working.LatestRun == nil || working.LatestRun.RunID != child.Run.RunID ||
		working.Summary != "" || len(working.TouchedFiles) != 0 {
		t.Fatalf("working status = %+v", working)
	}
	listed, err := svc.ListChildDelegations(t.Context(), parent.ThreadID)
	if err != nil || len(listed) != 1 || listed[0].Thread.ThreadID != child.Thread.ThreadID || listed[0].WorkState != domain.WorkStateWorking {
		t.Fatalf("children while working = %+v err=%v", listed, err)
	}

	close(gate)
	waitRunState(t, st, child.Run.RunID, domain.RunStateCompleted)
	done, err := svc.GetDelegationStatus(t.Context(), child.Thread.ThreadID)
	if err != nil {
		t.Fatalf("GetDelegationStatus done: %v", err)
	}
	if done.WorkState != domain.WorkStateResultAvailable || done.LatestRun == nil || done.LatestRun.State != domain.RunStateCompleted {
		t.Fatalf("done status = %+v", done)
	}
	if !strings.HasPrefix(done.Summary, "Final result: [REDACTED]") || strings.Contains(done.Summary, secret) {
		t.Fatalf("summary not redacted: %q", done.Summary)
	}
	if n := utf8.RuneCountInString(done.Summary); n > 400 {
		t.Fatalf("summary length = %d runes, want <= 400", n)
	}
	if !slices.Contains(done.TouchedFiles, "engine/a.go") || !slices.Contains(done.TouchedFiles, "engine/b.go") {
		t.Fatalf("touched files = %v", done.TouchedFiles)
	}
	listed, err = svc.ListChildDelegations(t.Context(), parent.ThreadID)
	if err != nil || len(listed) != 1 || listed[0].Summary != done.Summary || !slices.Equal(listed[0].TouchedFiles, done.TouchedFiles) {
		t.Fatalf("children after completion = %+v err=%v", listed, err)
	}

	failure, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: parent.ThreadID, Task: "fail fast"})
	if err != nil {
		t.Fatalf("DelegateTask failing: %v", err)
	}
	waitRunState(t, st, failure.Run.RunID, domain.RunStateFailed)
	failed, err := svc.GetDelegationStatus(t.Context(), failure.Thread.ThreadID)
	if err != nil || failed.WorkState != domain.WorkStateFailed {
		t.Fatalf("failed status = %+v err=%v", failed, err)
	}
	listed, err = svc.ListChildDelegations(t.Context(), parent.ThreadID)
	if err != nil || len(listed) != 2 {
		t.Fatalf("children after failure = %+v err=%v", listed, err)
	}
	foundFailure := false
	for _, summary := range listed {
		if summary.Thread.ThreadID == failure.Thread.ThreadID {
			foundFailure = summary.WorkState == domain.WorkStateFailed
		}
	}
	if !foundFailure {
		t.Fatalf("failed child missing from list: %+v", listed)
	}
}

func TestSendToThreadStartsQueuesResumesAndNarrows(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	thread := st.addThread(domain.Thread{
		ThreadID: "t-send", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit, Model: "m-base",
	})
	st.addRunWith(thread, "agent", 1, "initial goal", domain.RunStateCompleted, nil, []domain.RunItem{
		{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "prior conclusion"},
	})
	driver := &delegationDriver{
		protocol: "delegation-test",
		run: func(ctx context.Context, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
			if strings.Contains(req.Instruction, "BLOCK") {
				<-ctx.Done()
				return domain.TurnResult{Quiescent: true}, ctx.Err()
			}
			if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "reply to: " + req.Instruction}); err != nil {
				return domain.TurnResult{}, err
			}
			return domain.TurnResult{Quiescent: true}, nil
		},
	}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	// Explicit fresh context skips handoff even on a thread with history.
	fresh := false
	started, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{
		ThreadID: thread.ThreadID, Instruction: "fresh work", Mode: "auto", ResumeSession: &fresh,
	})
	if err != nil {
		t.Fatalf("SendToThread fresh: %v", err)
	}
	if started.Delivery != domain.DeliveryStarted || started.Run == nil || started.Queued != nil ||
		started.Run.ThreadID != thread.ThreadID || started.Run.Instruction != "fresh work" || started.Run.HarnessID != "agent" || started.Run.Model != "m-base" {
		t.Fatalf("fresh result = %+v run=%+v", started, started.Run)
	}
	waitRunState(t, st, started.Run.RunID, domain.RunStateCompleted)
	req := driver.lastRequest()
	if req.Instruction != "fresh work" || strings.Contains(req.Instruction, "<session_handoff>") || req.ResumeSessionID != "" {
		t.Fatalf("fresh prompt = %q session=%q", req.Instruction, req.ResumeSessionID)
	}

	// Default resume builds a bounded handoff for a non-native-resume harness.
	followUp, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{ThreadID: thread.ThreadID, Instruction: "follow up"})
	if err != nil {
		t.Fatalf("SendToThread default: %v", err)
	}
	if followUp.Delivery != domain.DeliveryStarted || followUp.Run == nil {
		t.Fatalf("follow up result = %+v", followUp)
	}
	waitRunState(t, st, followUp.Run.RunID, domain.RunStateCompleted)
	req = driver.lastRequest()
	if !strings.Contains(req.Instruction, "<session_handoff>") || !strings.HasSuffix(req.Instruction, "follow up") ||
		!strings.Contains(req.Instruction, "prior conclusion") || req.ResumeSessionID != "" {
		t.Fatalf("resumed prompt = %q session=%q", req.Instruction, req.ResumeSessionID)
	}

	// Queued threads (with history) default to resume=true and respect narrowing.
	queueThread := st.addThread(domain.Thread{
		ThreadID: "t-queue", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit,
	})
	st.addRunWith(queueThread, "agent", 1, "seed", domain.RunStateCompleted, nil, []domain.RunItem{
		{ItemID: "msg:q", Kind: domain.RunItemKindMessage, Text: "seed conclusion"},
	})
	queued, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{
		ThreadID: queueThread.ThreadID, Instruction: "queued work", Mode: "queue", RuntimeMode: domain.RuntimeModeSupervised,
	})
	if err != nil {
		t.Fatalf("SendToThread queue: %v", err)
	}
	if queued.Delivery != domain.DeliveryQueued || queued.Queued == nil || queued.Run != nil ||
		queued.Queued.Instruction != "queued work" || queued.Queued.RuntimeMode != domain.RuntimeModeSupervised ||
		!queued.Queued.ResumeSession || queued.Queued.HarnessID != "agent" {
		t.Fatalf("queued result = %+v queued=%+v", queued, queued.Queued)
	}

	// Auto on a busy thread queues automatically.
	blocking, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{ThreadID: queueThread.ThreadID, Instruction: "BLOCK now", Mode: "auto"})
	if err != nil {
		t.Fatalf("SendToThread blocking: %v", err)
	}
	if blocking.Delivery != domain.DeliveryStarted || blocking.Run == nil || blocking.Run.State != domain.RunStateRunning {
		t.Fatalf("blocking result = %+v", blocking)
	}
	busy, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{ThreadID: queueThread.ThreadID, Instruction: "while busy", Mode: "auto"})
	if err != nil {
		t.Fatalf("SendToThread busy: %v", err)
	}
	if busy.Delivery != domain.DeliveryQueued || busy.Queued == nil || busy.Run != nil ||
		busy.Queued.Instruction != "while busy" || !busy.Queued.ResumeSession {
		t.Fatalf("busy result = %+v queued=%+v", busy, busy.Queued)
	}
	if len(st.queue[queueThread.ThreadID]) != 2 {
		t.Fatalf("queue length = %d, want 2", len(st.queue[queueThread.ThreadID]))
	}
	cancelled, err := svc.CancelThreadTree(t.Context(), queueThread.ThreadID)
	if err != nil || cancelled != 1 {
		t.Fatalf("CancelThreadTree = %d, %v; want 1", cancelled, err)
	}
	waitRunState(t, st, blocking.Run.RunID, domain.RunStateCancelled)

	// Widening is rejected; invalid inputs fail before dispatch.
	if _, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{ThreadID: thread.ThreadID, Instruction: "x", RuntimeMode: domain.RuntimeModeFullAccess}); !domain.HasCode(err, domain.ErrCodeForbidden) {
		t.Fatalf("widening SendToThread err = %v, want FORBIDDEN", err)
	}
	if _, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{ThreadID: thread.ThreadID, Instruction: "   "}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("blank instruction err = %v", err)
	}
	if _, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{ThreadID: thread.ThreadID, Instruction: "x", Mode: "later"}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("invalid mode err = %v", err)
	}
	if _, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{ThreadID: "missing", Instruction: "x"}); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("missing thread err = %v", err)
	}
	archived := st.addThread(domain.Thread{ThreadID: "archived-send", ProjectID: project.ProjectID, WorkspacePath: root, State: domain.ThreadStateArchived, RuntimeMode: domain.RuntimeModeAutoEdit})
	if _, err := svc.SendToThread(t.Context(), domain.SendToThreadInput{ThreadID: archived.ThreadID, Instruction: "x"}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("archived thread err = %v", err)
	}
}

func TestCancelThreadTreeCascadesToDescendants(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	rootThread := st.addThread(domain.Thread{
		ThreadID: "root", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit,
	})
	otherThread := st.addThread(domain.Thread{
		ThreadID: "other", ProjectID: project.ProjectID, EnvMode: domain.EnvModeLocal, WorkspacePath: root,
		OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit,
	})
	driver := &delegationDriver{
		protocol: "delegation-test",
		run: func(ctx context.Context, _ domain.TurnRequest, _ domain.TurnSink) (domain.TurnResult, error) {
			<-ctx.Done()
			return domain.TurnResult{Quiescent: true}, ctx.Err()
		},
	}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)

	rootRun, err := svc.StartRun(t.Context(), domain.StartRunInput{ThreadID: rootThread.ThreadID, HarnessID: "agent", Instruction: "root work"})
	if err != nil {
		t.Fatalf("root StartRun: %v", err)
	}
	child, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: rootThread.ThreadID, Task: "child work"})
	if err != nil {
		t.Fatalf("child DelegateTask: %v", err)
	}
	grandchild, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: child.Thread.ThreadID, Task: "grandchild work"})
	if err != nil {
		t.Fatalf("grandchild DelegateTask: %v", err)
	}
	if grandchild.Thread.ParentThreadID != child.Thread.ThreadID {
		t.Fatalf("grandchild lineage = %+v", grandchild.Thread)
	}
	otherRun, err := svc.StartRun(t.Context(), domain.StartRunInput{ThreadID: otherThread.ThreadID, HarnessID: "agent", Instruction: "unrelated"})
	if err != nil {
		t.Fatalf("other StartRun: %v", err)
	}

	cancelled, err := svc.CancelThreadTree(t.Context(), rootThread.ThreadID)
	if err != nil || cancelled != 3 {
		t.Fatalf("CancelThreadTree = %d, %v; want 3", cancelled, err)
	}
	waitRunState(t, st, rootRun.RunID, domain.RunStateCancelled)
	waitRunState(t, st, child.Run.RunID, domain.RunStateCancelled)
	waitRunState(t, st, grandchild.Run.RunID, domain.RunStateCancelled)
	// Unrelated threads are untouched.
	other, err := st.GetRun(t.Context(), otherRun.RunID)
	if err != nil || other.State == domain.RunStateCancelled {
		t.Fatalf("unrelated run cancelled: %+v err=%v", other, err)
	}
	if second, err := svc.CancelThreadTree(t.Context(), rootThread.ThreadID); err != nil || second != 0 {
		t.Fatalf("second CancelThreadTree = %d, %v; want 0", second, err)
	}
	if cancelled, err := svc.CancelThreadTree(t.Context(), otherThread.ThreadID); err != nil || cancelled != 1 {
		t.Fatalf("other CancelThreadTree = %d, %v; want 1", cancelled, err)
	}
	waitRunState(t, st, otherRun.RunID, domain.RunStateCancelled)
	if _, err := svc.CancelThreadTree(t.Context(), "missing"); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("missing tree err = %v", err)
	}
	if _, err := svc.CancelThreadTree(t.Context(), "  "); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("blank tree err = %v", err)
	}
}

func TestDelegationTreeCycleIsBounded(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	project := st.addProject("p1", root)
	st.addThread(domain.Thread{ThreadID: "a", ProjectID: project.ProjectID, WorkspacePath: root, ParentThreadID: "c", OriginKind: domain.OriginKindDelegate, RuntimeMode: domain.RuntimeModeAutoEdit, State: domain.ThreadStateActive})
	st.addThread(domain.Thread{ThreadID: "b", ProjectID: project.ProjectID, WorkspacePath: root, ParentThreadID: "a", OriginKind: domain.OriginKindDelegate, RuntimeMode: domain.RuntimeModeAutoEdit, State: domain.ThreadStateActive})
	st.addThread(domain.Thread{ThreadID: "c", ProjectID: project.ProjectID, WorkspacePath: root, ParentThreadID: "b", OriginKind: domain.OriginKindDelegate, RuntimeMode: domain.RuntimeModeAutoEdit, State: domain.ThreadStateActive})
	driver := &delegationDriver{protocol: "delegation-test"}
	svc := newDelegationService(t, st, &fakeVcsAdapter{}, driver)
	// A corrupt cycle must not hang depth computation; it walks the bounded chain.
	if _, err := svc.DelegateTask(t.Context(), domain.DelegateTaskInput{ParentThreadID: "a", Task: "cycle"}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("cycle depth err = %v, want INVALID_REQUEST", err)
	}
}
