package app

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/eventbus"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

func TestRunSinkPlanUsageAndEphemeralCommands(t *testing.T) {
	svc := &Service{events: eventbus.New(), harnessCommands: make(map[string][]domain.AgentCommand)}
	sink := &runSink{svc: svc, threadID: "t1", runID: "r1", harnessID: "h1"}
	if err := sink.configure([]string{"TEST_TOKEN=plan-secret"}); err != nil {
		t.Fatal(err)
	}
	emit := func(ev domain.TurnEvent) {
		t.Helper()
		if err := sink.Emit(t.Context(), ev); err != nil {
			t.Fatal(err)
		}
	}
	emit(domain.TurnEvent{Kind: "plan", PlanEntries: []domain.PlanEntry{
		{Content: "Inspect plan-secret", Priority: "high", Status: "pending"},
		{Content: "Edit", Priority: "medium", Status: "pending"},
	}})
	emit(domain.TurnEvent{Kind: "plan", PlanEntries: []domain.PlanEntry{
		{Content: "Inspect plan-secret", Priority: "high", Status: "completed"},
		{Content: "Edit", Priority: "medium", Status: "in_progress"},
	}})
	emit(domain.TurnEvent{Kind: "usage", Usage: &domain.TokenUsage{Used: 100, Size: 200000, CostAmount: 0.25, CostCurrency: "USD"}})
	emit(domain.TurnEvent{Kind: "usage", Usage: &domain.TokenUsage{Used: 150, Size: 200000, CostAmount: 0.5, CostCurrency: "USD"}})
	emit(domain.TurnEvent{Kind: "available_commands", Commands: []domain.AgentCommand{
		{Name: "compact", Description: "Compact plan-secret", InputHint: "focus area"},
		{Name: "plan", Description: "Toggle plan mode"},
	}})
	commands := svc.harnessCommandsSnapshot()
	if len(commands["h1"]) != 2 || commands["h1"][0].Name != "compact" || commands["h1"][0].InputHint != "focus area" ||
		strings.Contains(commands["h1"][0].Description, "plan-secret") {
		t.Fatalf("ephemeral commands = %+v", commands)
	}
	emit(domain.TurnEvent{Kind: "available_commands", Commands: nil})
	if _, ok := svc.harnessCommandsSnapshot()["h1"]; ok {
		t.Fatal("empty available_commands did not clear the harness command list")
	}
	emit(domain.TurnEvent{Kind: "available_commands", Commands: []domain.AgentCommand{{Name: "plan", Description: "Toggle plan mode"}}})

	page := sink.finish(false)
	if page.Content != "" {
		t.Fatalf("structured signals polluted text content: %q", page.Content)
	}
	if len(page.Items) != 2 {
		t.Fatalf("expected plan + usage items, got %+v", page.Items)
	}
	plan, usage := page.Items[0], page.Items[1]
	if plan.Kind != domain.RunItemKindPlan || plan.ItemID != "plan" || len(plan.PlanEntries) != 2 ||
		plan.PlanEntries[0].Status != "completed" || plan.PlanEntries[0].Content != "Inspect [REDACTED]" ||
		plan.PlanEntries[1].Status != "in_progress" {
		t.Fatalf("plan item = %+v", plan)
	}
	if usage.Kind != domain.RunItemKindUsage || usage.ItemID != "usage" || usage.Usage == nil ||
		usage.Usage.Used != 150 || usage.Usage.Size != 200000 || usage.Usage.CostAmount != 0.5 || usage.Usage.CostCurrency != "USD" {
		t.Fatalf("usage item = %+v", usage)
	}
	encoded, err := json.Marshal(page.Items)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"compact", "focus area", "Toggle plan mode"} {
		if strings.Contains(string(encoded), leaked) {
			t.Fatalf("ephemeral commands were persisted in items_json: %s", encoded)
		}
	}
}

type snapshotStore struct {
	domain.Store
	snap domain.EngineSnapshot
}

func (s *snapshotStore) ReadSnapshot(context.Context, string) (domain.EngineSnapshot, error) {
	return s.snap, nil
}

func (*snapshotStore) GetEnvironment(context.Context) (domain.EnvironmentMeta, error) {
	return domain.EnvironmentMeta{}, nil
}

func (*snapshotStore) LatestEventSeq(context.Context) (int64, error) {
	return 0, nil
}

func TestSnapshotExposesHarnessCommandsInMemory(t *testing.T) {
	st := &snapshotStore{snap: domain.EngineSnapshot{Seq: 1}}
	svc, err := NewService(ServiceOptions{
		Store:     st,
		Adapter:   &fakeVcsAdapter{},
		Harnesses: harness.NewRegistry([]domain.HarnessProfile{{ID: "h1", Protocol: "acp"}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.AgentCommand{{Name: "compact", Description: "Compact", InputHint: "focus"}}
	svc.setHarnessCommands("h1", want)
	svc.setHarnessCommands("ghost", []domain.AgentCommand{{Name: "stale"}})
	svc.pruneStaleProbeCache()
	snap, err := svc.GetSnapshot(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(snap.HarnessCommands, map[string][]domain.AgentCommand{"h1": want}) {
		t.Fatalf("snapshot harness_commands = %+v", snap.HarnessCommands)
	}
	raw, err := json.Marshal(snap)
	if err != nil || !strings.Contains(string(raw), `"harness_commands":{"h1":[{"name":"compact","description":"Compact","input_hint":"focus"}]}`) {
		t.Fatalf("snapshot JSON = %s err=%v", raw, err)
	}
}

type decisionStore struct {
	domain.Store

	mu           sync.Mutex
	run          domain.Run
	thread       domain.Thread
	approvals    map[string]map[string]bool
	approvalText map[string]string
	approveCalls int
	interactions map[string]domain.Interaction
	created      chan domain.Interaction
	queued       []domain.QueuedTurn
	enqueues     int
	deletes      int
}

func newDecisionStore(run domain.Run, thread domain.Thread) *decisionStore {
	return &decisionStore{
		run:          run,
		thread:       thread,
		approvals:    make(map[string]map[string]bool),
		approvalText: make(map[string]string),
		interactions: make(map[string]domain.Interaction),
		created:      make(chan domain.Interaction, 4),
	}
}

func (*decisionStore) GetEnvironment(context.Context) (domain.EnvironmentMeta, error) {
	return domain.EnvironmentMeta{}, nil
}

func (*decisionStore) LatestEventSeq(context.Context) (int64, error) {
	return 0, nil
}

func (s *decisionStore) HasRunGrant(context.Context, string, string) (bool, error) {
	return false, nil
}

func (s *decisionStore) CreateInteraction(_ context.Context, i domain.Interaction) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interactions[i.InteractionID] = i
	s.created <- i
	return nil
}

func (s *decisionStore) DecideInteraction(ctx context.Context, id, runID string, state domain.InteractionState, decision string, _ int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.interactions[id]
	if !ok || i.RunID != runID || i.State != domain.InteractionStatePending {
		return domain.NewError(domain.ErrCodeInteractionClosed, "closed")
	}
	i.State = state
	i.DecisionJSON = &decision
	s.interactions[id] = i
	return nil
}

func (s *decisionStore) GetRun(_ context.Context, id string) (domain.Run, error) {
	if s.run.RunID != id {
		return domain.Run{}, domain.NewError(domain.ErrCodeNotFound, "run not found")
	}
	return s.run, nil
}

func (s *decisionStore) GetThread(_ context.Context, id string) (domain.Thread, error) {
	if s.thread.ThreadID != id {
		return domain.Thread{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	return s.thread, nil
}

func (s *decisionStore) EnqueueTurn(_ context.Context, item domain.QueuedTurn) (domain.QueuedTurn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enqueues++
	item.Position = len(s.queued) + 1
	s.queued = append(s.queued, item)
	return item, nil
}

func (s *decisionStore) DeleteQueuedTurn(_ context.Context, threadID, queueID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletes++
	for idx, item := range s.queued {
		if item.ThreadID == threadID && item.QueueID == queueID {
			s.queued = append(s.queued[:idx], s.queued[idx+1:]...)
			return nil
		}
	}
	return domain.NewError(domain.ErrCodeNotFound, "queued turn not found")
}

func (s *decisionStore) ListProjectCommandApprovals(_ context.Context, projectID string) (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.approvals[projectID], nil
}

func (s *decisionStore) ApproveProjectCommand(_ context.Context, projectID, hash, text string, _ int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.approvals[projectID] == nil {
		s.approvals[projectID] = make(map[string]bool)
	}
	s.approvals[projectID][hash] = true
	s.approvalText[projectID+"\x00"+hash] = text
	s.approveCalls++
	return nil
}

func newDecisionService(t *testing.T, st *decisionStore) *Service {
	t.Helper()
	svc, err := NewService(ServiceOptions{
		Store:   st,
		Adapter: &fakeVcsAdapter{},
		Harnesses: harness.NewRegistry([]domain.HarnessProfile{{
			ID: "acp-h", Protocol: "demo", Executable: "acp-h",
			Capabilities: domain.HarnessCapabilities{Streaming: true, SessionResume: true},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	return svc
}

func startPendingInteraction(t *testing.T, svc *Service, st *decisionStore, req domain.PermissionRequest) (domain.Interaction, chan domain.InteractionOutcome) {
	t.Helper()
	outcome := make(chan domain.InteractionOutcome, 1)
	go func() {
		o, err := svc.broker.RequestPermission(t.Context(), req)
		if err != nil {
			t.Error(err)
		}
		outcome <- o
	}()
	select {
	case inter := <-st.created:
		return inter, outcome
	case <-time.After(3 * time.Second):
		t.Fatal("permission interaction was not created")
		return domain.Interaction{}, nil
	}
}

func TestDecideInteractionRejectWithFeedbackQueuesFollowUp(t *testing.T) {
	sessionRef := "session-1"
	st := newDecisionStore(
		domain.Run{RunID: "run-1", ThreadID: "p1", HarnessID: "acp-h", Model: "model-x", ReasoningEffort: "high", HarnessSessionRef: &sessionRef},
		domain.Thread{ThreadID: "p1", ProjectID: "proj", RuntimeMode: domain.RuntimeModeSupervised},
	)
	svc := newDecisionService(t, st)
	inter, outcome := startPendingInteraction(t, svc, st, domain.PermissionRequest{
		Owner: domain.RunIdentity{ThreadID: "p1", RunID: "run-1"}, ProjectID: "proj",
		RuntimeMode: domain.RuntimeModeSupervised, Tier: domain.PermissionTierT1, ScopeKey: "file:write",
	})
	if err := svc.DecideInteraction(t.Context(), domain.DecideInteractionInput{
		InteractionID: inter.InteractionID, RunID: "run-1", Decision: domain.InteractionStateRejected,
		Comment: "  Use the staging directory instead.  ",
	}); err != nil {
		t.Fatal(err)
	}
	if o := <-outcome; o.Allow || o.State != domain.InteractionStateRejected {
		t.Fatalf("outcome = %+v", o)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.queued) != 1 || st.enqueues != 1 {
		t.Fatalf("queued feedback = %+v", st.queued)
	}
	q := st.queued[0]
	if q.ThreadID != "p1" || q.HarnessID != "acp-h" || q.Model != "model-x" || q.ReasoningEffort != "high" ||
		q.RuntimeMode != domain.RuntimeModeSupervised || !q.ResumeSession ||
		q.Instruction != "Use the staging directory instead." {
		t.Fatalf("queued feedback turn = %+v", q)
	}
	decided := st.interactions[inter.InteractionID]
	if decided.State != domain.InteractionStateRejected || decided.DecisionJSON == nil {
		t.Fatalf("stored interaction = %+v", decided)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(*decided.DecisionJSON), &payload); err != nil ||
		payload["allow"] != false || payload["comment"] != "Use the staging directory instead." {
		t.Fatalf("stored decision payload = %q err=%v", *decided.DecisionJSON, err)
	}
}

func TestDecideInteractionFeedbackStartsFreshSessionWithoutBoundRef(t *testing.T) {
	st := newDecisionStore(
		domain.Run{RunID: "run-1", ThreadID: "p1", HarnessID: "acp-h"},
		domain.Thread{ThreadID: "p1", ProjectID: "proj", RuntimeMode: domain.RuntimeModeSupervised},
	)
	svc := newDecisionService(t, st)
	inter, outcome := startPendingInteraction(t, svc, st, domain.PermissionRequest{
		Owner: domain.RunIdentity{ThreadID: "p1", RunID: "run-1"}, ProjectID: "proj",
		RuntimeMode: domain.RuntimeModeSupervised, Tier: domain.PermissionTierT1, ScopeKey: "file:write",
	})
	if err := svc.DecideInteraction(t.Context(), domain.DecideInteractionInput{
		InteractionID: inter.InteractionID, RunID: "run-1", Decision: domain.InteractionStateRejected, Comment: "Try another path",
	}); err != nil {
		t.Fatal(err)
	}
	if o := <-outcome; o.Allow {
		t.Fatalf("outcome = %+v", o)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.queued) != 1 || st.queued[0].ResumeSession {
		t.Fatalf("feedback should not resume an unbound session: %+v", st.queued)
	}
}

func TestDecideInteractionRejectWithoutCommentDoesNotQueue(t *testing.T) {
	st := newDecisionStore(
		domain.Run{RunID: "run-1", ThreadID: "p1", HarnessID: "acp-h"},
		domain.Thread{ThreadID: "p1", ProjectID: "proj", RuntimeMode: domain.RuntimeModeSupervised},
	)
	svc := newDecisionService(t, st)
	inter, outcome := startPendingInteraction(t, svc, st, domain.PermissionRequest{
		Owner: domain.RunIdentity{ThreadID: "p1", RunID: "run-1"}, ProjectID: "proj",
		RuntimeMode: domain.RuntimeModeSupervised, Tier: domain.PermissionTierT1, ScopeKey: "file:write",
	})
	if err := svc.DecideInteraction(t.Context(), domain.DecideInteractionInput{
		InteractionID: inter.InteractionID, RunID: "run-1", Decision: domain.InteractionStateRejected, Comment: "   ",
	}); err != nil {
		t.Fatal(err)
	}
	if o := <-outcome; o.Allow || o.State != domain.InteractionStateRejected {
		t.Fatalf("outcome = %+v", o)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.queued) != 0 || st.enqueues != 0 {
		t.Fatalf("blank comment queued feedback: %+v", st.queued)
	}
	decided := st.interactions[inter.InteractionID]
	var payload map[string]any
	if decided.DecisionJSON == nil || json.Unmarshal([]byte(*decided.DecisionJSON), &payload) != nil || payload["allow"] != false {
		t.Fatalf("stored decision payload = %v", decided.DecisionJSON)
	}
	if _, present := payload["comment"]; present {
		t.Fatalf("blank comment persisted in decision payload: %q", *decided.DecisionJSON)
	}
}

func TestDecideInteractionRollsBackQueuedFeedbackWhenDecisionFails(t *testing.T) {
	st := newDecisionStore(
		domain.Run{RunID: "run-1", ThreadID: "p1", HarnessID: "acp-h"},
		domain.Thread{ThreadID: "p1", ProjectID: "proj", RuntimeMode: domain.RuntimeModeSupervised},
	)
	svc := newDecisionService(t, st)
	err := svc.DecideInteraction(t.Context(), domain.DecideInteractionInput{
		InteractionID: "missing", RunID: "run-1", Decision: domain.InteractionStateRejected, Comment: "Use staging",
	})
	if !domain.HasCode(err, domain.ErrCodeInteractionClosed) {
		t.Fatalf("err = %v, want INTERACTION_CLOSED", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.enqueues != 1 || st.deletes != 1 || len(st.queued) != 0 {
		t.Fatalf("feedback not rolled back: enqueues=%d deletes=%d queued=%+v", st.enqueues, st.deletes, st.queued)
	}
}

func TestDecideInteractionRememberForProjectPersistsExactCommand(t *testing.T) {
	st := newDecisionStore(
		domain.Run{RunID: "run-2", ThreadID: "p1", HarnessID: "acp-h"},
		domain.Thread{ThreadID: "p1", ProjectID: "proj", RuntimeMode: domain.RuntimeModeSupervised},
	)
	svc := newDecisionService(t, st)
	hash := harness.CommandHash("go test ./...")
	req := domain.PermissionRequest{
		Owner: domain.RunIdentity{ThreadID: "p1", RunID: "run-2"}, ProjectID: "proj",
		RuntimeMode: domain.RuntimeModeSupervised, Tier: domain.PermissionTierT1, ScopeKey: "command:test",
		CommandHash: hash, CommandText: "go test ./...",
	}
	inter, outcome := startPendingInteraction(t, svc, st, req)
	if err := svc.DecideInteraction(t.Context(), domain.DecideInteractionInput{
		InteractionID: inter.InteractionID, RunID: "run-2",
		Decision: domain.InteractionStateApprovedOnce, RememberForProject: true,
	}); err != nil {
		t.Fatal(err)
	}
	if o := <-outcome; !o.Allow {
		t.Fatalf("outcome = %+v", o)
	}
	st.mu.Lock()
	if !st.approvals["proj"][hash] || st.approveCalls != 1 || st.approvalText["proj\x00"+hash] != "go test ./..." {
		st.mu.Unlock()
		t.Fatalf("project approval = %+v calls=%d", st.approvals, st.approveCalls)
	}
	raw := *st.interactions[inter.InteractionID].DecisionJSON
	st.mu.Unlock()
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil || payload["allow"] != true || payload["remember_for_project"] != true {
		t.Fatalf("decision payload = %q", raw)
	}

	// Same project and command on a later run auto-approves without a prompt.
	req.Owner.RunID = "run-3"
	o, err := svc.broker.RequestPermission(t.Context(), req)
	if err != nil || !o.Allow || o.State != domain.InteractionStateApprovedOnce {
		t.Fatalf("reused approval outcome = %+v err=%v", o, err)
	}
	st.mu.Lock()
	createdCount := len(st.interactions)
	st.mu.Unlock()
	if createdCount != 1 {
		t.Fatalf("reused approval created a new interaction: %d", createdCount)
	}

	// A changed argument must still prompt.
	req.Owner.RunID = "run-4"
	req.CommandHash = harness.CommandHash("go test ./... -v")
	req.CommandText = "go test ./... -v"
	inter2, outcome2 := startPendingInteraction(t, svc, st, req)
	if err := svc.DecideInteraction(t.Context(), domain.DecideInteractionInput{
		InteractionID: inter2.InteractionID, RunID: "run-4", Decision: domain.InteractionStateRejected,
	}); err != nil {
		t.Fatal(err)
	}
	if o := <-outcome2; o.Allow {
		t.Fatalf("changed argument was auto-approved: %+v", o)
	}
}
