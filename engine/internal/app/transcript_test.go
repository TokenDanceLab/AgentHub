package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

type contextPromptDriver struct {
	mu   sync.Mutex
	reqs []domain.TurnRequest
	turn func(ctx context.Context, req domain.TurnRequest, sink domain.TurnSink) error
}

func (*contextPromptDriver) Protocol() string { return "prompt-capture" }
func (*contextPromptDriver) Probe(context.Context, domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true}, nil
}
func (*contextPromptDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }
func (d *contextPromptDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	d.mu.Lock()
	d.reqs = append(d.reqs, req)
	turn := d.turn
	d.mu.Unlock()
	var err error
	if turn != nil {
		err = turn(ctx, req, sink)
	} else {
		err = sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "done\n"})
	}
	return domain.TurnResult{Quiescent: true}, err
}
func (d *contextPromptDriver) requestCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.reqs)
}
func (d *contextPromptDriver) lastRequest() domain.TurnRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.reqs) == 0 {
		return domain.TurnRequest{}
	}
	return d.reqs[len(d.reqs)-1]
}

type transcriptStore struct {
	domain.Store
	mu       sync.Mutex
	env      domain.EnvironmentMeta
	projects map[string]domain.Project
	threads  map[string]domain.Thread
	runs     map[string]domain.Run
	items    map[string][]domain.RunItem
	outputs  map[string]domain.RunOutputPage
	queue    map[string][]domain.QueuedTurn
	seq      int64
}

func newTranscriptStore() *transcriptStore {
	return &transcriptStore{
		env:      domain.EnvironmentMeta{EnvironmentID: "env-test", Epoch: 1, Settings: domain.DefaultEnvironmentSettings()},
		projects: map[string]domain.Project{},
		threads:  map[string]domain.Thread{},
		runs:     map[string]domain.Run{},
		items:    map[string][]domain.RunItem{},
		outputs:  map[string]domain.RunOutputPage{},
		queue:    map[string][]domain.QueuedTurn{},
	}
}

func (s *transcriptStore) addProject(id, root string) domain.Project {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := domain.Project{ProjectID: id, Name: id, WorkspaceRoot: root, State: domain.ProjectStateActive}
	s.projects[id] = p
	return p
}

func (s *transcriptStore) addThread(thr domain.Thread) domain.Thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	if thr.RuntimeMode == "" {
		thr.RuntimeMode = domain.RuntimeModeAutoEdit
	}
	if thr.EnvMode == "" {
		thr.EnvMode = domain.EnvModeLocal
	}
	if thr.State == "" {
		thr.State = domain.ThreadStateActive
	}
	s.threads[thr.ThreadID] = thr
	return thr
}

func (s *transcriptStore) addCompletedRun(thr domain.Thread, attempt int, instruction string, items []domain.RunItem) domain.Run {
	return s.addRunWith(thr, "prompt-capture", attempt, instruction, domain.RunStateCompleted, nil, items)
}

func (s *transcriptStore) addRunWith(thr domain.Thread, harnessID string, attempt int, instruction string, state domain.RunState, sessionRef *string, items []domain.RunItem) domain.Run {
	s.mu.Lock()
	defer s.mu.Unlock()
	finished := int64(1000 + attempt)
	r := domain.Run{
		RunID: domain.NewUUIDv7(), ThreadID: thr.ThreadID, WorkspacePath: thr.WorkspacePath,
		Attempt: attempt, Kind: domain.RunKindAgent, HarnessID: harnessID,
		Instruction: instruction, State: state, ResourceState: domain.ResourceStateQuiescent,
		HarnessSessionRef: sessionRef,
		CreatedAt:         int64(100 + attempt), FinishedAt: &finished,
	}
	s.runs[r.RunID] = r
	if len(items) > 0 {
		stored := make([]domain.RunItem, len(items))
		for i, item := range items {
			item.RunID = r.RunID
			stored[i] = item
		}
		s.items[r.RunID] = stored
	}
	return r
}

func (s *transcriptStore) GetEnvironment(context.Context) (domain.EnvironmentMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.env, nil
}

func (s *transcriptStore) LatestEventSeq(context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seq, nil
}

func (s *transcriptStore) GetProject(_ context.Context, id string) (domain.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return domain.Project{}, domain.NewError(domain.ErrCodeNotFound, "project not found")
	}
	return p, nil
}

func (s *transcriptStore) GetThread(_ context.Context, id string) (domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[id]
	if !ok {
		return domain.Thread{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	return t, nil
}

func (s *transcriptStore) GetIdleThread(_ context.Context, id string) (domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[id]
	if !ok {
		return domain.Thread{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	for _, r := range s.runs {
		if r.ThreadID == id && r.ResourceState != domain.ResourceStateQuiescent {
			return domain.Thread{}, domain.NewError(domain.ErrCodeThreadBusy, "thread busy")
		}
	}
	return t, nil
}

func (s *transcriptStore) UpdateThread(_ context.Context, t domain.Thread) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.threads[t.ThreadID] = t
	return nil
}

func (s *transcriptStore) CreateRun(_ context.Context, r domain.Run) (domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.threads[r.ThreadID]; !ok {
		return domain.Run{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	if r.Attempt == 0 {
		maxAttempt := 0
		for _, existing := range s.runs {
			if existing.ThreadID == r.ThreadID && existing.Attempt > maxAttempt {
				maxAttempt = existing.Attempt
			}
		}
		r.Attempt = maxAttempt + 1
	}
	if r.RunID == "" {
		r.RunID = domain.NewUUIDv7()
	}
	s.runs[r.RunID] = r
	return r, nil
}

func (s *transcriptStore) CreateResumedRun(ctx context.Context, r domain.Run) (domain.Run, error) {
	s.mu.Lock()
	var ref *string
	runs := s.runsByThreadLocked(r.ThreadID)
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Kind != domain.RunKindAgent || run.HarnessID != r.HarnessID {
			continue
		}
		if run.HarnessSessionRef != nil && strings.TrimSpace(*run.HarnessSessionRef) != "" {
			v := *run.HarnessSessionRef
			ref = &v
		}
		break
	}
	s.mu.Unlock()
	if ref == nil {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "no resumable session for this thread and runner; start a new session")
	}
	r.HarnessSessionRef = ref
	return s.CreateRun(ctx, r)
}

func (s *transcriptStore) CreateThread(_ context.Context, thr domain.Thread) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if thr.OriginKind == "" {
		thr.OriginKind = "root"
	}
	s.threads[thr.ThreadID] = thr
	return nil
}

func (s *transcriptStore) BindRunSession(context.Context, string, string, string) error { return nil }

func (s *transcriptStore) GetRun(_ context.Context, id string) (domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok {
		return domain.Run{}, domain.NewError(domain.ErrCodeNotFound, "run not found")
	}
	return r, nil
}

func (s *transcriptStore) ListRunsByThread(_ context.Context, threadID string) ([]domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runsByThreadLocked(threadID), nil
}

func (s *transcriptStore) runsByThreadLocked(threadID string) []domain.Run {
	var out []domain.Run
	for _, r := range s.runs {
		if r.ThreadID == threadID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b domain.Run) int { return a.Attempt - b.Attempt })
	return out
}

func (s *transcriptStore) TransitionRun(_ context.Context, runID string, _ domain.RunState, next domain.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok {
		return domain.NewError(domain.ErrCodeNotFound, "run not found")
	}
	r.State, r.ResourceState, r.FinishedAt = next.State, next.ResourceState, next.FinishedAt
	r.ErrorCode, r.ErrorMessage = next.ErrorCode, next.ErrorMessage
	s.runs[runID] = r
	return nil
}

func (s *transcriptStore) TransitionRunWithOutput(_ context.Context, runID string, _ domain.RunState, next domain.Run, page domain.RunOutputPage, _ *domain.Revision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok {
		return domain.NewError(domain.ErrCodeNotFound, "run not found")
	}
	r.State, r.ResourceState, r.FinishedAt = next.State, next.ResourceState, next.FinishedAt
	r.ErrorCode, r.ErrorMessage = next.ErrorCode, next.ErrorMessage
	if next.HarnessSessionRef != nil {
		r.HarnessSessionRef = next.HarnessSessionRef
	}
	s.runs[runID] = r
	s.outputs[runID] = page
	if len(page.Items) > 0 {
		stored := make([]domain.RunItem, len(page.Items))
		for i, item := range page.Items {
			item.RunID = runID
			stored[i] = item
		}
		s.items[runID] = stored
	} else {
		delete(s.items, runID)
	}
	s.seq++
	return nil
}

func (s *transcriptStore) SaveRunItems(_ context.Context, threadID, runID string, items []domain.RunItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok {
		return domain.NewError(domain.ErrCodeNotFound, "run not found")
	}
	if r.ThreadID != threadID {
		return domain.NewError(domain.ErrCodeInvalidRequest, "run does not belong to thread")
	}
	stored := make([]domain.RunItem, len(items))
	for i, item := range items {
		item.RunID = runID
		stored[i] = item
	}
	s.items[runID] = stored
	return nil
}

func (s *transcriptStore) ListRunItems(_ context.Context, runID string) ([]domain.RunItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.items[runID]
	out := make([]domain.RunItem, len(items))
	copy(out, items)
	return out, nil
}

func (s *transcriptStore) GetRunOutput(_ context.Context, runID string) (domain.RunOutputPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	page, ok := s.outputs[runID]
	if !ok {
		return domain.RunOutputPage{}, domain.NewError(domain.ErrCodeNotFound, "output not found")
	}
	return page, nil
}

func (s *transcriptStore) ReadThreadTranscript(_ context.Context, threadID string, beforeAttempt, limit int) (domain.ThreadTranscript, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.threads[threadID]; !ok {
		return domain.ThreadTranscript{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	total := 0
	var matching []domain.Run
	for _, r := range s.runsByThreadLocked(threadID) {
		if r.Kind != domain.RunKindAgent {
			continue
		}
		total++
		if beforeAttempt > 0 && r.Attempt >= beforeAttempt {
			continue
		}
		matching = append(matching, r)
	}
	hasMore := false
	if len(matching) > limit {
		hasMore = true
		matching = matching[len(matching)-limit:]
	}
	tr := domain.ThreadTranscript{ThreadID: threadID, TotalRuns: total, HasMore: hasMore, Turns: make([]domain.TranscriptTurn, 0, len(matching))}
	for _, run := range matching {
		items := make([]domain.RunItem, len(s.items[run.RunID]))
		copy(items, s.items[run.RunID])
		tr.Turns = append(tr.Turns, domain.TranscriptTurn{Run: run, Items: items})
	}
	if len(tr.Turns) > 0 {
		tr.OldestAttempt = tr.Turns[0].Run.Attempt
	}
	return tr, nil
}

func (s *transcriptStore) ReadThreadDetail(_ context.Context, threadID string) (domain.ThreadDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	thr, ok := s.threads[threadID]
	if !ok {
		return domain.ThreadDetail{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	runs := s.runsByThreadLocked(threadID)
	queue := append([]domain.QueuedTurn(nil), s.queue[threadID]...)
	return domain.ThreadDetail{Thread: thr, Runs: runs, Queue: queue}, nil
}

func (s *transcriptStore) EnqueueTurn(_ context.Context, item domain.QueuedTurn) (domain.QueuedTurn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if item.CreatedAt <= 0 {
		item.CreatedAt = 100
	}
	if item.Position <= 0 {
		maxPos := 0
		for _, existing := range s.queue[item.ThreadID] {
			if existing.Position > maxPos {
				maxPos = existing.Position
			}
		}
		item.Position = maxPos + 1
	}
	s.queue[item.ThreadID] = append(s.queue[item.ThreadID], item)
	return item, nil
}

func (s *transcriptStore) ListThreadQueue(_ context.Context, threadID string) ([]domain.QueuedTurn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]domain.QueuedTurn(nil), s.queue[threadID]...)
	slices.SortFunc(out, func(a, b domain.QueuedTurn) int {
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		return strings.Compare(a.QueueID, b.QueueID)
	})
	return out, nil
}

func (s *transcriptStore) UpdateQueuedTurn(_ context.Context, item domain.QueuedTurn) (domain.QueuedTurn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.queue[item.ThreadID]
	for i := range items {
		if items[i].QueueID != item.QueueID {
			continue
		}
		items[i].HarnessID = item.HarnessID
		items[i].Model = item.Model
		items[i].ReasoningEffort = item.ReasoningEffort
		items[i].RuntimeMode = item.RuntimeMode
		items[i].Instruction = item.Instruction
		items[i].ContextRefs = item.ContextRefs
		s.queue[item.ThreadID] = items
		return items[i], nil
	}
	return domain.QueuedTurn{}, domain.NewError(domain.ErrCodeNotFound, "queued turn not found")
}

func (s *transcriptStore) DeleteQueuedTurn(_ context.Context, threadID, queueID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.queue[threadID]
	for i := range items {
		if items[i].QueueID == queueID {
			s.queue[threadID] = append(items[:i], items[i+1:]...)
			return nil
		}
	}
	return domain.NewError(domain.ErrCodeNotFound, "queued turn not found")
}

func (s *transcriptStore) PopQueuedTurn(_ context.Context, threadID, queueID string) (domain.QueuedTurn, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.queue[threadID]
	idx := -1
	for i := range items {
		if queueID == "" || items[i].QueueID == queueID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return domain.QueuedTurn{}, false, nil
	}
	popped := items[idx]
	s.queue[threadID] = append(items[:idx], items[idx+1:]...)
	return popped, true, nil
}

func (s *transcriptStore) PopNextQueuedTurn(ctx context.Context, threadID string) (domain.QueuedTurn, bool, error) {
	return s.PopQueuedTurn(ctx, threadID, "")
}

func newTranscriptService(t *testing.T, st *transcriptStore, drv *contextPromptDriver) *Service {
	t.Helper()
	profile := domain.HarnessProfile{
		ID: "prompt-capture", DisplayName: "Prompt Capture", Protocol: "prompt-capture", Executable: "unused",
		Capabilities: domain.HarnessCapabilities{Streaming: true},
	}
	svc, err := NewService(ServiceOptions{
		Store:       st,
		Adapter:     &fakeVcsAdapter{},
		Harnesses:   harness.NewRegistry([]domain.HarnessProfile{profile}, drv),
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

func waitForRunTerminal(t *testing.T, st *transcriptStore, runID string) domain.Run {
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

func TestContextRefsInjectBoundedPromptAndKeepStoredInstructionClean(t *testing.T) {
	const excerptSecret = "excerpt-secret-token-42"
	t.Setenv("CONTEXT_EXCERPT_SECRET", excerptSecret)

	st := newTranscriptStore()
	root := t.TempDir()
	p := st.addProject("p1", root)
	refThread := st.addThread(domain.Thread{
		ThreadID: "ref-thread", ProjectID: p.ProjectID, Title: "Refactor parser",
		EnvMode: domain.EnvModeLocal, WorkspacePath: root, OriginKind: "root",
	})
	run1 := st.addCompletedRun(refThread, 1, "Fix the parser bug in internal/parser.go", []domain.RunItem{
		{ItemID: "tool:1", Kind: domain.RunItemKindTool, ToolKind: domain.ToolKindEdit, Title: "Edit parser",
			Paths: []string{"internal/parser.go", "internal/parser_test.go"}, OutputPreview: "NOISY TOOL DUMP", Status: domain.ToolStatusCompleted},
		{ItemID: "reason:1", Kind: domain.RunItemKindReasoning, Text: "PRIVATE REASONING"},
		{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "First conclusion: parser fixed."},
	})
	run2 := st.addCompletedRun(refThread, 2, "Add coverage", []domain.RunItem{
		{ItemID: "msg:2", Kind: domain.RunItemKindMessage, Text: "Second conclusion: tests added."},
	})
	_ = run2
	targetRoot := t.TempDir()
	target := st.addThread(domain.Thread{
		ThreadID: "target-thread", ProjectID: p.ProjectID, Title: "Continue work",
		EnvMode: domain.EnvModeLocal, WorkspacePath: targetRoot, OriginKind: "root",
	})
	drv := &contextPromptDriver{}
	svc := newTranscriptService(t, st, drv)

	run, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID:    target.ThreadID,
		HarnessID:   "prompt-capture",
		Instruction: "please continue",
		ContextRefs: []domain.ContextRef{
			{Kind: "thread", ThreadID: refThread.ThreadID, Excerpt: "Selected quote: " + excerptSecret + " end"},
			{Kind: "turn", ThreadID: refThread.ThreadID, RunID: run1.RunID},
		},
	})
	if err != nil {
		t.Fatalf("StartRun with context_refs: %v", err)
	}
	if run.Instruction != "please continue" {
		t.Fatalf("returned run instruction = %q", run.Instruction)
	}
	done := waitForRunTerminal(t, st, run.RunID)
	if done.State != domain.RunStateCompleted {
		t.Fatalf("run state = %s, want completed", done.State)
	}
	req := drv.lastRequest()
	prompt := req.Instruction
	for _, want := range []string{
		"<referenced_threads>", "</referenced_threads>",
		`<referenced_thread id="ref-thread" kind="thread">`,
		"Title: Refactor parser", "Workspace mode: local",
		"Selected excerpt:", "[REDACTED]",
		"Turn instruction:", "Fix the parser bug in internal/parser.go",
		"Turn conclusion:", "First conclusion: parser fixed.",
		"Touched paths:", "internal/parser.go", "internal/parser_test.go",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("runner prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "Second conclusion: tests added.") {
		t.Fatalf("turn-scoped context ref leaked a later turn:\n%s", prompt)
	}
	if !strings.HasSuffix(strings.TrimSpace(prompt), "please continue") {
		t.Fatalf("runner prompt must end with the user instruction:\n%s", prompt)
	}
	for _, leaked := range []string{excerptSecret, "NOISY TOOL DUMP", "PRIVATE REASONING"} {
		if strings.Contains(prompt, leaked) {
			t.Fatalf("runner prompt leaked %q:\n%s", leaked, prompt)
		}
	}
	stored, err := st.GetRun(t.Context(), run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Instruction != "please continue" || strings.Contains(stored.Instruction, "<referenced_threads>") {
		t.Fatalf("stored run instruction was polluted: %q", stored.Instruction)
	}

	transcript, err := svc.GetThreadTranscript(t.Context(), target.ThreadID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if transcript.ThreadID != target.ThreadID || transcript.TotalRuns != 1 || len(transcript.Turns) != 1 ||
		transcript.Turns[0].Run.RunID != run.RunID || transcript.Turns[0].Run.State != domain.RunStateCompleted ||
		len(transcript.Turns[0].Items) == 0 || transcript.Turns[0].Items[0].Text != "done\n" {
		t.Fatalf("target transcript = %+v", transcript)
	}
	if _, err := svc.GetThreadTranscript(t.Context(), " ", 0, 0); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("blank thread transcript err = %v", err)
	}
}

func TestContextRefsRejectCrossProjectAndBoundCount(t *testing.T) {
	st := newTranscriptStore()
	root1, root2 := t.TempDir(), t.TempDir()
	p1 := st.addProject("p1", root1)
	p2 := st.addProject("p2", root2)
	target := st.addThread(domain.Thread{ThreadID: "t1", ProjectID: p1.ProjectID, Title: "Target", WorkspacePath: root1})
	foreign := st.addThread(domain.Thread{ThreadID: "t-foreign", ProjectID: p2.ProjectID, Title: "Foreign", WorkspacePath: root2})
	drv := &contextPromptDriver{}
	svc := newTranscriptService(t, st, drv)

	_, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: target.ThreadID, HarnessID: "prompt-capture", Instruction: "read foreign",
		ContextRefs: []domain.ContextRef{{Kind: "thread", ThreadID: foreign.ThreadID}},
	})
	if !domain.HasCode(err, domain.ErrCodeForbidden) {
		t.Fatalf("cross-project ref err = %v, want FORBIDDEN", err)
	}
	runs, err := st.ListRunsByThread(t.Context(), target.ThreadID)
	if err != nil || len(runs) != 0 || drv.requestCount() != 0 {
		t.Fatalf("cross-project ref must not create or start a run: runs=%d reqs=%d err=%v", len(runs), drv.requestCount(), err)
	}

	for _, tc := range []struct {
		name string
		refs []domain.ContextRef
		want domain.ErrorCode
	}{
		{"invalid_kind", []domain.ContextRef{{Kind: "channel", ThreadID: foreign.ThreadID}}, domain.ErrCodeInvalidRequest},
		{"missing_thread_id", []domain.ContextRef{{Kind: "thread"}}, domain.ErrCodeInvalidRequest},
		{"missing_thread", []domain.ContextRef{{Kind: "thread", ThreadID: "ghost"}}, domain.ErrCodeNotFound},
		{"too_many", func() []domain.ContextRef {
			refs := make([]domain.ContextRef, 9)
			for i := range refs {
				refs[i] = domain.ContextRef{Kind: "thread", ThreadID: target.ThreadID}
			}
			return refs
		}(), domain.ErrCodeInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.StartRun(t.Context(), domain.StartRunInput{
				ThreadID: target.ThreadID, HarnessID: "prompt-capture", Instruction: "bad refs", ContextRefs: tc.refs,
			})
			if !domain.HasCode(err, tc.want) {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
		})
	}

	// More than four valid refs are bounded to the first four and total prompt
	// context is capped.
	var refs []domain.ContextRef
	for i := 1; i <= 5; i++ {
		thr := st.addThread(domain.Thread{
			ThreadID: fmt.Sprintf("ref-%d", i), ProjectID: p1.ProjectID, Title: fmt.Sprintf("Referenced %d", i), WorkspacePath: root1,
		})
		refs = append(refs, domain.ContextRef{Kind: "thread", ThreadID: thr.ThreadID, Excerpt: strings.Repeat("x", 10000)})
	}
	preamble, err := svc.resolveContextRefs(t.Context(), target, refs)
	if err != nil {
		t.Fatalf("resolveContextRefs: %v", err)
	}
	if got := strings.Count(preamble, "<referenced_thread id="); got != maxContextRefs {
		t.Fatalf("bounded refs in preamble = %d, want %d", got, maxContextRefs)
	}
	if strings.Contains(preamble, "Referenced 5") {
		t.Fatal("fifth context ref was not dropped")
	}
	if !strings.HasPrefix(preamble, "<referenced_threads>") || !strings.HasSuffix(preamble, "</referenced_threads>") {
		t.Fatalf("preamble wrapper missing: %q", preamble[:min(len(preamble), 80)])
	}
	if got := utf8.RuneCountInString(preamble); got > maxContextTotalRunes {
		t.Fatalf("preamble runes = %d, want <= %d", got, maxContextTotalRunes)
	}
	// Each individual block is capped at the per-ref budget.
	for _, part := range strings.Split(preamble, "<referenced_thread id=")[1:] {
		block := "<referenced_thread id=" + part
		if end := strings.Index(block, "</referenced_thread>"); end > 0 {
			block = block[:end+len("</referenced_thread>")]
		}
		if got := utf8.RuneCountInString(block); got > maxContextRefRunes {
			t.Fatalf("context block runes = %d, want <= %d", got, maxContextRefRunes)
		}
	}
}

func TestQueuedTurnPreservesContextRefsThroughDispatch(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	p := st.addProject("p1", root)
	refThread := st.addThread(domain.Thread{
		ThreadID: "ref-queue", ProjectID: p.ProjectID, Title: "Source thread", WorkspacePath: root,
	})
	targetRoot := t.TempDir()
	target := st.addThread(domain.Thread{
		ThreadID: "target-queue", ProjectID: p.ProjectID, Title: "Queue target", WorkspacePath: targetRoot,
	})
	otherProject := st.addProject("p2", t.TempDir())
	foreign := st.addThread(domain.Thread{ThreadID: "foreign", ProjectID: otherProject.ProjectID, Title: "Foreign", WorkspacePath: t.TempDir()})
	drv := &contextPromptDriver{}
	svc := newTranscriptService(t, st, drv)

	if _, err := svc.EnqueueTurn(t.Context(), domain.EnqueueTurnInput{
		ThreadID: target.ThreadID, HarnessID: "prompt-capture", Instruction: "bad queued ref",
		ContextRefs: []domain.ContextRef{{Kind: "thread", ThreadID: foreign.ThreadID}},
	}); !domain.HasCode(err, domain.ErrCodeForbidden) {
		t.Fatalf("cross-project enqueue err = %v, want FORBIDDEN", err)
	}
	if queue, _ := st.ListThreadQueue(t.Context(), target.ThreadID); len(queue) != 0 {
		t.Fatalf("rejected enqueue persisted: %+v", queue)
	}

	refs := []domain.ContextRef{{Kind: "thread", ThreadID: refThread.ThreadID, Title: "Source thread", Excerpt: "selected snippet"}}
	queued, err := svc.EnqueueTurn(t.Context(), domain.EnqueueTurnInput{
		ThreadID: target.ThreadID, HarnessID: "prompt-capture", Instruction: "queued prompt", ContextRefs: refs,
	})
	if err != nil {
		t.Fatalf("EnqueueTurn: %v", err)
	}
	if len(queued.ContextRefs) != 1 || queued.ContextRefs[0].ThreadID != refThread.ThreadID || queued.ContextRefs[0].Excerpt != "selected snippet" {
		t.Fatalf("returned queued refs = %+v", queued.ContextRefs)
	}
	storedQueue, err := st.ListThreadQueue(t.Context(), target.ThreadID)
	if err != nil || len(storedQueue) != 1 || len(storedQueue[0].ContextRefs) != 1 ||
		storedQueue[0].ContextRefs[0].ThreadID != refThread.ThreadID || storedQueue[0].ContextRefs[0].Excerpt != "selected snippet" {
		t.Fatalf("stored queue = %+v err=%v", storedQueue, err)
	}
	edited := "edited queued prompt"
	updated, err := svc.UpdateQueuedTurn(t.Context(), domain.UpdateQueuedTurnInput{
		ThreadID: target.ThreadID, QueueID: queued.QueueID, Instruction: &edited,
	})
	if err != nil {
		t.Fatalf("UpdateQueuedTurn: %v", err)
	}
	if updated.Instruction != edited || len(updated.ContextRefs) != 1 || updated.ContextRefs[0].ThreadID != refThread.ThreadID {
		t.Fatalf("updated queued turn = %+v", updated)
	}

	run, err := svc.DispatchQueuedTurn(t.Context(), target.ThreadID, queued.QueueID)
	if err != nil {
		t.Fatalf("DispatchQueuedTurn: %v", err)
	}
	waitForRunTerminal(t, st, run.RunID)
	prompt := drv.lastRequest().Instruction
	if !strings.Contains(prompt, "<referenced_threads>") || !strings.Contains(prompt, `id="ref-queue"`) ||
		!strings.Contains(prompt, "Source thread") || !strings.Contains(prompt, "selected snippet") ||
		!strings.HasSuffix(strings.TrimSpace(prompt), edited) {
		t.Fatalf("dispatched prompt lost queued context: %s", prompt)
	}
	storedRun, err := st.GetRun(t.Context(), run.RunID)
	if err != nil || storedRun.Instruction != edited {
		t.Fatalf("stored dispatched instruction = %q err=%v", storedRun.Instruction, err)
	}
}

func TestExportThreadRetainsMoreThan256Items(t *testing.T) {
	st := newTranscriptStore()
	root := t.TempDir()
	p := st.addProject("p1", root)
	thr := st.addThread(domain.Thread{ThreadID: "export-thread", ProjectID: p.ProjectID, Title: "Long run", WorkspacePath: root})
	drv := &contextPromptDriver{turn: func(ctx context.Context, _ domain.TurnRequest, sink domain.TurnSink) error {
		for i := range 300 {
			if err := sink.Emit(ctx, domain.TurnEvent{
				Kind: "tool_call", CallID: fmt.Sprintf("call-%03d", i), ToolKind: domain.ToolKindRead,
				Summary: fmt.Sprintf("Read file %03d", i), Paths: []string{fmt.Sprintf("file-%03d.go", i)},
				Status: domain.ToolStatusRunning,
			}); err != nil {
				return err
			}
		}
		return sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "all steps finished"})
	}}
	svc := newTranscriptService(t, st, drv)

	run, err := svc.StartRun(t.Context(), domain.StartRunInput{
		ThreadID: thr.ThreadID, HarnessID: "prompt-capture", Instruction: "do 300 steps",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForRunTerminal(t, st, run.RunID)

	items, err := st.ListRunItems(t.Context(), run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 301 {
		t.Fatalf("durable items = %d, want 301 (300 tool steps + final message)", len(items))
	}
	if items[0].ItemID != "tool:call-000" || items[299].ItemID != "tool:call-299" || items[300].Kind != domain.RunItemKindMessage {
		t.Fatalf("item order/first/last wrong: first=%+v idx299=%+v last=%+v", items[0], items[299], items[300])
	}

	// Export must consult durable run_items even when the legacy output page
	// carries only a truncated subset.
	page, err := st.GetRunOutput(t.Context(), run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	page.Items = page.Items[:2]
	st.mu.Lock()
	st.outputs[run.RunID] = page
	st.mu.Unlock()

	exported, err := svc.ExportThread(t.Context(), thr.ThreadID, "json")
	if err != nil {
		t.Fatalf("ExportThread json: %v", err)
	}
	var decoded struct {
		Runs []struct {
			Items []domain.RunItem `json:"items"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(exported.Body, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Runs) != 1 || len(decoded.Runs[0].Items) != 301 {
		t.Fatalf("json export items = %d, want 301", len(decoded.Runs[0].Items))
	}
	if decoded.Runs[0].Items[0].ItemID != "tool:call-000" || decoded.Runs[0].Items[299].ItemID != "tool:call-299" {
		t.Fatalf("json export dropped early steps: first=%s idx299=%s", decoded.Runs[0].Items[0].ItemID, decoded.Runs[0].Items[299].ItemID)
	}
	md, err := svc.ExportThread(t.Context(), thr.ThreadID, "md")
	if err != nil {
		t.Fatalf("ExportThread md: %v", err)
	}
	body := string(md.Body)
	if !strings.Contains(body, "Read file 000") || !strings.Contains(body, "Read file 299") {
		t.Fatalf("markdown export dropped early steps")
	}

	transcript, err := svc.GetThreadTranscript(t.Context(), thr.ThreadID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(transcript.Turns) != 1 || len(transcript.Turns[0].Items) != 301 {
		t.Fatalf("transcript turns/items = %d/%d, want 1/301", len(transcript.Turns), len(transcript.Turns[0].Items))
	}
}
