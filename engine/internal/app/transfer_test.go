package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

type transferDriver struct {
	protocol string

	mu   sync.Mutex
	reqs []domain.TurnRequest
	turn func(ctx context.Context, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error)
}

func (d *transferDriver) Protocol() string { return d.protocol }
func (*transferDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (*transferDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }
func (d *transferDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	d.mu.Lock()
	d.reqs = append(d.reqs, req)
	turn := d.turn
	d.mu.Unlock()
	if turn != nil {
		return turn(ctx, req, sink)
	}
	if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "done"}); err != nil {
		return domain.TurnResult{Quiescent: true}, err
	}
	return domain.TurnResult{Quiescent: true}, nil
}
func (d *transferDriver) lastRequest() domain.TurnRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.reqs) == 0 {
		return domain.TurnRequest{}
	}
	return d.reqs[len(d.reqs)-1]
}
func (d *transferDriver) requestCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.reqs)
}

func newTransferService(t *testing.T, st domain.Store, adapter domain.VcsAdapter, profiles []domain.HarnessProfile, drivers ...domain.HarnessDriver) *Service {
	t.Helper()
	svc, err := NewService(ServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Harnesses:   harness.NewRegistry(profiles, drivers...),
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

func waitTerminalRun(t *testing.T, st *transcriptStore, runID string) domain.Run {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		run, err := st.GetRun(t.Context(), runID)
		if err == nil && run.State.IsTerminal() {
			return run
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("run %s did not reach terminal state", runID)
	return domain.Run{}
}

func TestSeamlessHandoffAcrossHarnesses(t *testing.T) {
	redactedVal := strings.Join([]string{"fixture", "handoff", "val", "987654"}, "-")
	t.Setenv("HANDOFF_SECRET_TOKEN", redactedVal)

	st := newTranscriptStore()
	root := t.TempDir()
	p := st.addProject("p1", root)
	thr := st.addThread(domain.Thread{
		ThreadID: "handoff-thread", ProjectID: p.ProjectID, Title: "Handoff work",
		EnvMode: domain.EnvModeLocal, WorkspacePath: root, OriginKind: "root",
		RuntimeMode: domain.RuntimeModeAutoEdit,
	})

	alphaSession := "alpha-session-1"
	betaSession := "beta-session-1"
	alpha := &transferDriver{protocol: "proto-alpha"}
	alpha.turn = func(ctx context.Context, _ domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "thinking", Delta: "PRIVATE REASONING TRACE"}); err != nil {
			return domain.TurnResult{}, err
		}
		if err := sink.Emit(ctx, domain.TurnEvent{
			Kind: "tool_call", CallID: "call-1", ToolKind: domain.ToolKindEdit,
			Summary: "raw tool output should not leak", Paths: []string{"engine/parser.go", "engine/parser_test.go"},
			Status: domain.ToolStatusCompleted,
		}); err != nil {
			return domain.TurnResult{}, err
		}
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "Conclusion: migrated parser value=" + redactedVal}); err != nil {
			return domain.TurnResult{}, err
		}
		return domain.TurnResult{Quiescent: true, SessionResume: true, SessionID: alphaSession}, nil
	}
	beta := &transferDriver{protocol: "proto-beta"}
	beta.turn = func(ctx context.Context, _ domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
		if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "Beta finished the next step."}); err != nil {
			return domain.TurnResult{}, err
		}
		return domain.TurnResult{Quiescent: true, SessionResume: true, SessionID: betaSession}, nil
	}
	profiles := []domain.HarnessProfile{
		{ID: "alpha", DisplayName: "Alpha", Protocol: "proto-alpha", Executable: "unused",
			Capabilities: domain.HarnessCapabilities{Streaming: true, SessionResume: true}},
		{ID: "beta", DisplayName: "Beta", Protocol: "proto-beta", Executable: "unused",
			Capabilities: domain.HarnessCapabilities{Streaming: true, SessionResume: true}},
	}
	svc := newTransferService(t, st, &fakeVcsAdapter{}, profiles, alpha, beta)

	first, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: thr.ThreadID, HarnessID: "alpha", Instruction: "Migrate the parser",
	})
	if err != nil {
		t.Fatalf("StartRun alpha: %v", err)
	}
	done := waitTerminalRun(t, st, first.RunID)
	if done.State != domain.RunStateCompleted || done.HarnessSessionRef == nil || *done.HarnessSessionRef != alphaSession {
		t.Fatalf("alpha run = %+v", done)
	}

	second, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: thr.ThreadID, HarnessID: "beta", Instruction: "Continue with beta", ResumeSession: true,
	})
	if err != nil {
		t.Fatalf("StartRun beta resume: %v", err)
	}
	waitTerminalRun(t, st, second.RunID)
	req := beta.lastRequest()
	if req.ResumeSessionID != "" {
		t.Fatalf("beta received foreign session ref %q", req.ResumeSessionID)
	}
	if req.Instruction != "Continue with beta" && !strings.HasSuffix(strings.TrimSpace(req.Instruction), "Continue with beta") {
		t.Fatalf("beta prompt lost instruction: %q", req.Instruction)
	}
	for _, want := range []string{
		"<session_handoff>", "</session_handoff>",
		"Migrate the parser", "Conclusion: migrated parser", "[REDACTED]",
		"Touched paths:", "engine/parser.go", "engine/parser_test.go",
	} {
		if !strings.Contains(req.Instruction, want) {
			t.Fatalf("handoff prompt missing %q:\n%s", want, req.Instruction)
		}
	}
	for _, leaked := range []string{redactedVal, "PRIVATE REASONING TRACE", "raw tool output should not leak"} {
		if strings.Contains(req.Instruction, leaked) {
			t.Fatalf("handoff prompt leaked %q:\n%s", leaked, req.Instruction)
		}
	}
	storedSecond, err := st.GetRun(t.Context(), second.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if storedSecond.Instruction != "Continue with beta" || strings.Contains(storedSecond.Instruction, "<session_handoff>") {
		t.Fatalf("stored beta instruction polluted: %q", storedSecond.Instruction)
	}

	fresh, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: thr.ThreadID, HarnessID: "beta", Instruction: "fresh start", ResumeSession: false,
	})
	if err != nil {
		t.Fatalf("StartRun beta fresh: %v", err)
	}
	waitTerminalRun(t, st, fresh.RunID)
	freshReq := beta.lastRequest()
	if freshReq.ResumeSessionID != "" || freshReq.Instruction != "fresh start" {
		t.Fatalf("fresh run must be clean: resume=%q prompt=%q", freshReq.ResumeSessionID, freshReq.Instruction)
	}
	if strings.Contains(freshReq.Instruction, "<session_handoff>") || strings.Contains(freshReq.Instruction, "<forked_context") {
		t.Fatalf("fresh run received transfer preamble: %q", freshReq.Instruction)
	}

	resumed, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: thr.ThreadID, HarnessID: "alpha", Instruction: "Resume alpha", ResumeSession: true,
	})
	if err != nil {
		t.Fatalf("StartRun alpha native resume: %v", err)
	}
	waitTerminalRun(t, st, resumed.RunID)
	resumeReq := alpha.lastRequest()
	if resumeReq.ResumeSessionID != alphaSession {
		t.Fatalf("alpha native resume id = %q, want %q", resumeReq.ResumeSessionID, alphaSession)
	}
	if resumeReq.Instruction != "Resume alpha" || strings.Contains(resumeReq.Instruction, "<session_handoff>") {
		t.Fatalf("native resume injected handoff: %q", resumeReq.Instruction)
	}
}

type forkTestAdapter struct {
	domain.VcsAdapter

	mu       sync.Mutex
	prepared []domain.WorktreeSpec
}

func (*forkTestAdapter) AuthorizeDirectory(_ context.Context, path string) (string, error) {
	return path, nil
}

func (*forkTestAdapter) ReadProjectConfig(string) (*domain.ProjectConfig, error) { return nil, nil }

func (*forkTestAdapter) InspectProject(context.Context, string, []string) (domain.ProjectVcs, error) {
	return domain.ProjectVcs{Kind: domain.VcsKindGit, DefaultBranch: "main", HasCommits: true}, nil
}

func (a *forkTestAdapter) PrepareWorktree(_ context.Context, spec domain.WorktreeSpec) (domain.WorktreeRef, error) {
	a.mu.Lock()
	a.prepared = append(a.prepared, spec)
	a.mu.Unlock()
	return domain.WorktreeRef{
		RepoRoot:     spec.RepoRoot,
		WorktreePath: spec.RepoRoot + "/.worktrees/" + spec.ThreadID,
		BranchName:   spec.BranchPrefix + spec.ThreadID,
		BaseCommit:   "base-" + spec.BaseRef,
	}, nil
}

func (a *forkTestAdapter) preparedSpecs() []domain.WorktreeSpec {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]domain.WorktreeSpec(nil), a.prepared...)
}

func (*forkTestAdapter) CleanupWorktree(context.Context, domain.WorktreeRef, bool) error { return nil }

func (*forkTestAdapter) ComputeRevision(context.Context, domain.WorktreeRef) (domain.Snapshot, error) {
	return domain.Snapshot{}, nil
}

func TestForkThreadLineageAndPrefixContext(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	p := st.addProject("p1", root)
	source := st.addThread(domain.Thread{
		ThreadID: "src-thread", ProjectID: p.ProjectID, Title: "Source thread", Goal: "Ship feature",
		EnvMode: domain.EnvModeLocal, WorkspacePath: root, OriginKind: "root",
		RuntimeMode: domain.RuntimeModeAutoEdit, Model: "model-src", ReasoningEffort: "high",
		TargetBranch: "main",
	})
	run1 := st.addRunWith(source, "prompt-capture", 1, "First goal", domain.RunStateCompleted, nil, []domain.RunItem{
		{ItemID: "tool:1", Kind: domain.RunItemKindTool, ToolKind: domain.ToolKindEdit, Paths: []string{"a.go"}, OutputPreview: "NOISY"},
		{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "First conclusion"},
	})
	run2 := st.addRunWith(source, "prompt-capture", 2, "Second prompt", domain.RunStateCompleted, nil, []domain.RunItem{
		{ItemID: "tool:2", Kind: domain.RunItemKindTool, ToolKind: domain.ToolKindEdit, Paths: []string{"b.go"}},
		{ItemID: "msg:2", Kind: domain.RunItemKindMessage, Text: "Second conclusion"},
	})
	inFlight := st.addRunWith(source, "prompt-capture", 3, "In flight", domain.RunStateRunning, nil, nil)

	other := st.addThread(domain.Thread{
		ThreadID: "other-thread", ProjectID: p.ProjectID, Title: "Other", EnvMode: domain.EnvModeLocal, WorkspacePath: root,
	})
	otherRun := st.addRunWith(other, "prompt-capture", 1, "Other goal", domain.RunStateCompleted, nil, nil)
	_ = otherRun

	drv := &contextPromptDriver{}
	svc := newTranscriptService(t, st, drv)

	child, err := svc.ForkThread(t.Context(), domain.ForkThreadInput{SourceThreadID: source.ThreadID, AfterRunID: run1.RunID})
	if err != nil {
		t.Fatalf("ForkThread: %v", err)
	}
	if child.ParentThreadID != source.ThreadID || child.OriginKind != "fork" || child.ForkAfterRunID != run1.RunID {
		t.Fatalf("fork lineage = %+v", child)
	}
	if child.ThreadID == source.ThreadID || child.ProjectID != source.ProjectID || child.EnvMode != domain.EnvModeLocal ||
		child.WorkspacePath != root || child.Title != source.Title || child.Model != "model-src" ||
		child.ReasoningEffort != "high" || child.RuntimeMode != source.RuntimeMode {
		t.Fatalf("fork defaults = %+v", child)
	}
	if runs, err := st.ListRunsByThread(t.Context(), child.ThreadID); err != nil || len(runs) != 0 {
		t.Fatalf("fork copied runs: %+v err=%v", runs, err)
	}

	if _, err := svc.ForkThread(t.Context(), domain.ForkThreadInput{SourceThreadID: source.ThreadID, AfterRunID: inFlight.RunID}); !domain.HasCode(err, domain.ErrCodeConflict) {
		t.Fatalf("in-flight after_run_id err = %v, want CONFLICT", err)
	}
	if _, err := svc.ForkThread(t.Context(), domain.ForkThreadInput{SourceThreadID: source.ThreadID, AfterRunID: "missing-run"}); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("unknown after_run_id err = %v, want NOT_FOUND", err)
	}
	if _, err := svc.ForkThread(t.Context(), domain.ForkThreadInput{SourceThreadID: source.ThreadID, AfterRunID: otherRun.RunID}); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("foreign after_run_id err = %v, want NOT_FOUND", err)
	}

	latest, err := svc.ForkThread(t.Context(), domain.ForkThreadInput{SourceThreadID: source.ThreadID})
	if err != nil {
		t.Fatalf("ForkThread latest: %v", err)
	}
	if latest.ForkAfterRunID != run2.RunID {
		t.Fatalf("default fork boundary = %q, want latest terminal %q", latest.ForkAfterRunID, run2.RunID)
	}

	run, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: child.ThreadID, HarnessID: "prompt-capture", Instruction: "Continue the fork", ResumeSession: true,
	})
	if err != nil {
		t.Fatalf("fork first StartRun: %v", err)
	}
	waitTerminalRun(t, st, run.RunID)
	req := drv.lastRequest()
	if req.ResumeSessionID != "" {
		t.Fatalf("fork first run reused a session ref: %q", req.ResumeSessionID)
	}
	for _, want := range []string{
		`<forked_context source_thread="src-thread">`, "</forked_context>",
		"First goal", "First conclusion", "a.go",
	} {
		if !strings.Contains(req.Instruction, want) {
			t.Fatalf("fork prompt missing %q:\n%s", want, req.Instruction)
		}
	}
	for _, unwanted := range []string{"Second prompt", "Second conclusion", "b.go", "In flight", "NOISY"} {
		if strings.Contains(req.Instruction, unwanted) {
			t.Fatalf("fork prompt leaked %q beyond boundary:\n%s", unwanted, req.Instruction)
		}
	}
	storedRun, err := st.GetRun(t.Context(), run.RunID)
	if err != nil || storedRun.Instruction != "Continue the fork" || strings.Contains(storedRun.Instruction, "<forked_context") {
		t.Fatalf("stored fork instruction polluted: %q err=%v", storedRun.Instruction, err)
	}

	// Missing or archived parents degrade to no prefix instead of failing the run.
	if prefix, err := svc.buildForkPrefixContext(t.Context(), "missing-parent", "", 0); err != nil || prefix != "" {
		t.Fatalf("missing parent prefix = %q err=%v", prefix, err)
	}
	archived := source
	archived.State = domain.ThreadStateArchived
	if err := st.UpdateThread(t.Context(), archived); err != nil {
		t.Fatal(err)
	}
	if prefix, err := svc.buildForkPrefixContext(t.Context(), source.ThreadID, run1.RunID, 0); err != nil || prefix != "" {
		t.Fatalf("archived parent prefix = %q err=%v", prefix, err)
	}
}

func TestForkThreadWorktreeAllocatesFreshCheckout(t *testing.T) {
	root := t.TempDir()
	st := newTranscriptStore()
	p := st.addProject("p1", root)
	source := st.addThread(domain.Thread{
		ThreadID: "wt-source", ProjectID: p.ProjectID, Title: "Worktree source",
		EnvMode: domain.EnvModeWorktree, WorkspacePath: root + "/.worktrees/wt-source",
		BranchName: "agenthub/wt-source", BaseCommit: "base-main", TargetBranch: "main",
		RuntimeMode: domain.RuntimeModeAutoEdit, OriginKind: "root",
	})
	adapter := &forkTestAdapter{}
	svc := newTransferService(t, st, adapter, nil)

	child, err := svc.ForkThread(t.Context(), domain.ForkThreadInput{SourceThreadID: source.ThreadID})
	if err != nil {
		t.Fatalf("ForkThread worktree: %v", err)
	}
	specs := adapter.preparedSpecs()
	if len(specs) != 1 {
		t.Fatalf("prepared worktrees = %d, want 1", len(specs))
	}
	if specs[0].ThreadID != child.ThreadID || specs[0].BaseRef != "main" || specs[0].RepoRoot != root {
		t.Fatalf("worktree spec = %+v", specs[0])
	}
	if child.EnvMode != domain.EnvModeWorktree || child.WorkspacePath == source.WorkspacePath ||
		child.BranchName == source.BranchName || child.BaseCommit != "base-main" || child.TargetBranch != "main" {
		t.Fatalf("forked worktree thread = %+v", child)
	}
	if child.ParentThreadID != source.ThreadID || child.OriginKind != "fork" || child.ForkAfterRunID != "" {
		t.Fatalf("forked worktree lineage = %+v", child)
	}

	localChild, err := svc.ForkThread(t.Context(), domain.ForkThreadInput{SourceThreadID: source.ThreadID, EnvMode: domain.EnvModeLocal})
	if err != nil {
		t.Fatalf("ForkThread local override: %v", err)
	}
	if got := len(adapter.preparedSpecs()); got != 1 {
		t.Fatalf("local fork prepared worktree: count=%d", got)
	}
	if localChild.EnvMode != domain.EnvModeLocal || localChild.WorkspacePath != root {
		t.Fatalf("local fork workspace = %+v", localChild)
	}
}

func TestMergeBackContext(t *testing.T) {
	redactedVal := strings.Join([]string{"fixture", "merge", "val", "123456"}, "-")
	t.Setenv("MERGE_BACK_SECRET_TOKEN", redactedVal)

	st := newTranscriptStore()
	root := t.TempDir()
	p := st.addProject("p1", root)
	parent := st.addThread(domain.Thread{ThreadID: "parent-thread", ProjectID: p.ProjectID, Title: "Parent", EnvMode: domain.EnvModeLocal, WorkspacePath: root})
	child := st.addThread(domain.Thread{
		ThreadID: "child-thread", ProjectID: p.ProjectID, Title: "Child exploration",
		ParentThreadID: parent.ThreadID, OriginKind: "fork", EnvMode: domain.EnvModeLocal, WorkspacePath: root,
	})
	orphan := st.addThread(domain.Thread{ThreadID: "orphan", ProjectID: p.ProjectID, Title: "Orphan", EnvMode: domain.EnvModeLocal, WorkspacePath: root})
	p2 := st.addProject("p2", t.TempDir())
	foreign := st.addThread(domain.Thread{ThreadID: "foreign", ProjectID: p2.ProjectID, Title: "Foreign", EnvMode: domain.EnvModeLocal, WorkspacePath: p2.WorkspaceRoot})

	run1 := st.addRunWith(child, "prompt-capture", 1, "Earlier step", domain.RunStateCompleted, nil, []domain.RunItem{
		{ItemID: "tool:old", Kind: domain.RunItemKindTool, ToolKind: domain.ToolKindEdit, Paths: []string{"old.go"}},
		{ItemID: "msg:old", Kind: domain.RunItemKindMessage, Text: "Earlier finding"},
	})
	run2 := st.addRunWith(child, "prompt-capture", 2, "Latest step", domain.RunStateCompleted, nil, []domain.RunItem{
		{ItemID: "tool:new", Kind: domain.RunItemKindTool, ToolKind: domain.ToolKindEdit, Paths: []string{"new.go"}},
		{ItemID: "msg:new", Kind: domain.RunItemKindMessage, Text: "Latest conclusion with " + redactedVal},
	})
	parentRun := st.addRunWith(parent, "prompt-capture", 1, "Parent work", domain.RunStateCompleted, nil, nil)

	svc := newTranscriptService(t, st, &contextPromptDriver{})

	res, err := svc.MergeBackContext(t.Context(), domain.MergeBackInput{SourceThreadID: child.ThreadID})
	if err != nil {
		t.Fatalf("MergeBackContext: %v", err)
	}
	if res.TargetThreadID != parent.ThreadID {
		t.Fatalf("default target = %q, want parent %q", res.TargetThreadID, parent.ThreadID)
	}
	ref := res.ContextRef
	if ref.ThreadID != child.ThreadID || ref.Kind != "thread" || ref.Title != "Child exploration" || ref.RunID != run2.RunID {
		t.Fatalf("merge back ref = %+v", ref)
	}
	if !strings.Contains(ref.Excerpt, "Latest conclusion with [REDACTED]") || !strings.Contains(ref.Excerpt, "new.go") {
		t.Fatalf("merge back excerpt = %q", ref.Excerpt)
	}
	if strings.Contains(ref.Excerpt, redactedVal) {
		t.Fatalf("merge back excerpt leaked value: %q", ref.Excerpt)
	}
	if got := utf8.RuneCountInString(ref.Excerpt); got == 0 || got > maxMergeBackExcerptRunes {
		t.Fatalf("merge back excerpt runes = %d, want 1..%d", got, maxMergeBackExcerptRunes)
	}

	turnRes, err := svc.MergeBackContext(t.Context(), domain.MergeBackInput{
		SourceThreadID: child.ThreadID, TargetThreadID: parent.ThreadID, RunID: run1.RunID,
	})
	if err != nil {
		t.Fatalf("MergeBackContext run: %v", err)
	}
	if turnRes.ContextRef.Kind != "turn" || turnRes.ContextRef.RunID != run1.RunID ||
		!strings.Contains(turnRes.ContextRef.Excerpt, "Earlier finding") || !strings.Contains(turnRes.ContextRef.Excerpt, "old.go") {
		t.Fatalf("turn merge back = %+v", turnRes.ContextRef)
	}
	if strings.Contains(turnRes.ContextRef.Excerpt, "Latest conclusion") {
		t.Fatalf("turn merge back leaked another turn: %q", turnRes.ContextRef.Excerpt)
	}

	if _, err := svc.MergeBackContext(t.Context(), domain.MergeBackInput{
		SourceThreadID: child.ThreadID, RunID: parentRun.RunID,
	}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("foreign run_id err = %v, want INVALID_REQUEST", err)
	}
	if _, err := svc.MergeBackContext(t.Context(), domain.MergeBackInput{SourceThreadID: orphan.ThreadID}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("missing target err = %v, want INVALID_REQUEST", err)
	}
	if _, err := svc.MergeBackContext(t.Context(), domain.MergeBackInput{SourceThreadID: child.ThreadID, TargetThreadID: child.ThreadID}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("self target err = %v, want INVALID_REQUEST", err)
	}
	if _, err := svc.MergeBackContext(t.Context(), domain.MergeBackInput{SourceThreadID: child.ThreadID, TargetThreadID: foreign.ThreadID}); !domain.HasCode(err, domain.ErrCodeForbidden) {
		t.Fatalf("cross-project target err = %v, want FORBIDDEN", err)
	}
	if _, err := svc.MergeBackContext(t.Context(), domain.MergeBackInput{SourceThreadID: "missing-thread"}); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("missing source err = %v, want NOT_FOUND", err)
	}
}

func TestUpdateQueuedTurnContextRefs(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	p := st.addProject("p1", root)
	reference := st.addThread(domain.Thread{ThreadID: "ref-thread", ProjectID: p.ProjectID, Title: "Reference", EnvMode: domain.EnvModeLocal, WorkspacePath: root})
	refRun := st.addRunWith(reference, "prompt-capture", 1, "Ref goal", domain.RunStateCompleted, nil, []domain.RunItem{
		{ItemID: "msg:ref", Kind: domain.RunItemKindMessage, Text: "Ref conclusion"},
	})
	target := st.addThread(domain.Thread{ThreadID: "target-thread", ProjectID: p.ProjectID, Title: "Target", EnvMode: domain.EnvModeLocal, WorkspacePath: root})
	p2 := st.addProject("p2", t.TempDir())
	foreign := st.addThread(domain.Thread{ThreadID: "foreign", ProjectID: p2.ProjectID, Title: "Foreign", EnvMode: domain.EnvModeLocal, WorkspacePath: p2.WorkspaceRoot})

	svc := newTranscriptService(t, st, &contextPromptDriver{})
	queued, err := svc.EnqueueTurn(t.Context(), domain.EnqueueTurnInput{
		ThreadID: target.ThreadID, HarnessID: "prompt-capture", Instruction: "queued prompt",
		ContextRefs: []domain.ContextRef{{Kind: "thread", ThreadID: reference.ThreadID, Excerpt: "first"}},
	})
	if err != nil {
		t.Fatalf("EnqueueTurn: %v", err)
	}

	edited := "edited prompt"
	kept, err := svc.UpdateQueuedTurn(t.Context(), domain.UpdateQueuedTurnInput{
		ThreadID: target.ThreadID, QueueID: queued.QueueID, Instruction: &edited,
	})
	if err != nil {
		t.Fatalf("UpdateQueuedTurn keep: %v", err)
	}
	if len(kept.ContextRefs) != 1 || kept.ContextRefs[0].Excerpt != "first" {
		t.Fatalf("omitted context_refs did not keep refs: %+v", kept.ContextRefs)
	}

	replacement := []domain.ContextRef{{Kind: "turn", ThreadID: reference.ThreadID, RunID: refRun.RunID, Excerpt: "second"}}
	replaced, err := svc.UpdateQueuedTurn(t.Context(), domain.UpdateQueuedTurnInput{
		ThreadID: target.ThreadID, QueueID: queued.QueueID, ContextRefs: &replacement,
	})
	if err != nil {
		t.Fatalf("UpdateQueuedTurn replace: %v", err)
	}
	if len(replaced.ContextRefs) != 1 || replaced.ContextRefs[0].Kind != "turn" || replaced.ContextRefs[0].RunID != refRun.RunID ||
		replaced.ContextRefs[0].Excerpt != "second" {
		t.Fatalf("replaced refs = %+v", replaced.ContextRefs)
	}

	bad := []domain.ContextRef{{Kind: "thread", ThreadID: foreign.ThreadID}}
	if _, err := svc.UpdateQueuedTurn(t.Context(), domain.UpdateQueuedTurnInput{
		ThreadID: target.ThreadID, QueueID: queued.QueueID, ContextRefs: &bad,
	}); !domain.HasCode(err, domain.ErrCodeForbidden) {
		t.Fatalf("cross-project replacement err = %v, want FORBIDDEN", err)
	}
	stored, err := st.ListThreadQueue(t.Context(), target.ThreadID)
	if err != nil || len(stored) != 1 || len(stored[0].ContextRefs) != 1 || stored[0].ContextRefs[0].Excerpt != "second" {
		t.Fatalf("rejected replacement mutated queue: %+v err=%v", stored, err)
	}

	empty := []domain.ContextRef{}
	cleared, err := svc.UpdateQueuedTurn(t.Context(), domain.UpdateQueuedTurnInput{
		ThreadID: target.ThreadID, QueueID: queued.QueueID, ContextRefs: &empty,
	})
	if err != nil {
		t.Fatalf("UpdateQueuedTurn clear: %v", err)
	}
	if len(cleared.ContextRefs) != 0 {
		t.Fatalf("cleared refs = %+v", cleared.ContextRefs)
	}
	stored, err = st.ListThreadQueue(t.Context(), target.ThreadID)
	if err != nil || len(stored) != 1 || len(stored[0].ContextRefs) != 0 {
		t.Fatalf("cleared queue still has refs: %+v err=%v", stored, err)
	}
}
