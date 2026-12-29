package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/TokenDanceLab/AgentHub/server/internal/config"
	"github.com/TokenDanceLab/AgentHub/server/internal/errcode"
	"github.com/TokenDanceLab/AgentHub/server/internal/model"
	"github.com/TokenDanceLab/AgentHub/server/internal/repository"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func approvalDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := newAgentRunEventTestDB(t)
	require.NoError(t, db.Exec("CREATE TABLE devices(id TEXT PRIMARY KEY, user_id TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO devices VALUES('dev-1','user-1')").Error)
	require.NoError(t, db.Create(&model.AgentRunEvent{TaskID: "task-1", EdgeRunID: "run-1", AgentInstanceID: "agent-1", SessionID: "sess-1", EventSeq: 1, EventType: "run.agent.permission_requested", Payload: `{"requestId":"req-1","toolUseId":"tool-1"}`}).Error)
	return db
}

func sendReceipt(t *testing.T, svc *Service, device string, receipt model.ApprovalReceipt) error {
	t.Helper()
	data, err := json.Marshal(receipt)
	require.NoError(t, err)
	return svc.HandleTaskStream(t.Context(), "user-1", device, "task-1", "run-1", model.AgentRunEventInput{EventType: "run.agent.permission_decided", Payload: data})
}

type approvalDelivery struct {
	mu    sync.Mutex
	calls []model.AgentControlPayload
	fail  bool
}

func (d *approvalDelivery) DeliverToDesktopDevice(_ context.Context, _, _ string, payload model.AgentControlPayload) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, payload)
	if d.fail {
		return errors.New("device unreachable")
	}
	return nil
}

func TestApprovalRetryAfterDeliveryFailure(t *testing.T) {
	db := approvalDB(t)
	control := &approvalDelivery{fail: true}
	choose := func(d runEventControl, choice, reason string) (*model.AgentTaskApproval, error) {
		return NewRunEventService(db, d).DecideTaskApproval(t.Context(), "user-1", "task-1", "tool-1", model.TeamApprovalDecision{Decision: choice, Reason: reason})
	}
	_, err := choose(control, "allow", "safe")
	require.ErrorIs(t, err, errcode.ApprovalPending)
	require.Len(t, control.calls, 1)
	first := control.calls[0]
	require.NotEmpty(t, first.ControlID)
	_, err = choose(nil, "allow", "safe")
	require.ErrorIs(t, err, errcode.ApprovalPending)
	for _, d := range []model.TeamApprovalDecision{{Decision: "deny", Reason: "safe"}, {Decision: "allow", Reason: "different"}} {
		_, err = choose(control, d.Decision, d.Reason)
		require.ErrorIs(t, err, errcode.ApprovalConflict)
		require.Equal(t, http.StatusConflict, errcode.ApprovalConflict.HTTPStatus)
	}
	control.fail = false
	a, err := choose(control, "allow", "safe")
	require.NoError(t, err)
	require.Equal(t, model.ApprovalPending, a.ApplicationState)
	require.Equal(t, []model.AgentControlPayload{first, first}, control.calls)
	intents, err := repository.TaskApprovalIntents(db, "task-1")
	require.NoError(t, err)
	require.Len(t, intents, 1)
	require.Equal(t, first.ControlID, intents[0].ControlID)
	require.Equal(t, "user-1", intents[0].DecidedBy)
	require.Equal(t, "safe", intents[0].Reason)
	require.Equal(t, "allow", intents[0].Decision)
	require.Equal(t, model.ApprovalPending, intents[0].State)
	events, err := repository.TaskApprovalEvents(db, "task-1")
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.NoError(t, db.Exec("UPDATE pending_agent_tasks SET edge_device_id='dev-2'").Error)
	_, err = choose(control, "allow", "safe")
	require.ErrorIs(t, err, errcode.ApprovalConflict)
	require.Len(t, control.calls, 2)
}

func TestApprovalConcurrentOppositeChoices(t *testing.T) {
	db := approvalDB(t)
	delivery := &approvalDelivery{}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, choice := range []string{"allow", "deny"} {
		go func() {
			<-start
			_, err := NewRunEventService(db, delivery).DecideTaskApproval(t.Context(), "user-1", "task-1", "req-1", model.TeamApprovalDecision{Decision: choice})
			results <- err
		}()
	}
	close(start)
	require.ElementsMatch(t, []error{nil, errcode.ApprovalConflict}, []error{<-results, <-results})
	require.Len(t, delivery.calls, 1)
	intents, err := repository.TaskApprovalIntents(db, "task-1")
	require.NoError(t, err)
	require.Len(t, intents, 1)
	require.Equal(t, intents[0].Control(), delivery.calls[0].EdgeControl)
}

func TestApprovalReceiptIsBoundAndAtomic(t *testing.T) {
	db := approvalDB(t)
	cache := &mockAgentRunControlCache{}
	svc := &Service{db: db, cacheClient: cache}
	decide := func(choice string) (*model.AgentTaskApproval, error) {
		return svc.DecideTaskApproval(t.Context(), "user-1", "task-1", "req-1", model.TeamApprovalDecision{Decision: choice})
	}
	a, err := decide("deny")
	require.NoError(t, err)
	receipt := model.ApprovalReceipt{ControlID: a.ControlID, HubTaskID: "task-1", RunID: "run-1", RequestID: "req-1", Decision: "deny", Applied: true}
	require.ErrorIs(t, sendReceipt(t, svc, "dev-2", receipt), errcode.AgentTaskNotFound)
	for _, mutate := range []func(*model.ApprovalReceipt){
		func(r *model.ApprovalReceipt) { r.HubTaskID = "other" },
		func(r *model.ApprovalReceipt) { r.ControlID = "other" },
		func(r *model.ApprovalReceipt) { r.RunID = "other" },
		func(r *model.ApprovalReceipt) { r.RequestID = "other" },
		func(r *model.ApprovalReceipt) { r.Decision = "allow" },
		func(r *model.ApprovalReceipt) { r.Applied = false },
	} {
		bad := receipt
		mutate(&bad)
		require.Error(t, sendReceipt(t, svc, "dev-1", bad))
	}
	require.NoError(t, svc.HandleTaskStream(t.Context(), "user-1", "dev-1", "task-1", "run-1", model.AgentRunEventInput{EventType: "run.agent.permission_decided", Payload: json.RawMessage(`{"requestId":"req-1","decision":"deny"}`)}))
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_event BEFORE INSERT ON agent_run_events BEGIN SELECT RAISE(ABORT,'injected event failure'); END`).Error)
	require.Error(t, sendReceipt(t, svc, "dev-1", receipt))
	pending, err := svc.ListTaskApprovals(t.Context(), "user-1", "task-1")
	require.NoError(t, err)
	require.Len(t, pending.Pending, 1)
	require.Nil(t, pending.Pending[0].AppliedAt)
	require.NoError(t, db.Exec("DROP TRIGGER reject_event").Error)
	// Completion prevents another delivery but cannot invalidate a receipt
	// for the control already sent to this executor.
	require.NoError(t, db.Exec("UPDATE pending_agent_tasks SET status='done'").Error)
	_, err = decide("deny")
	require.ErrorIs(t, err, errcode.ErrBadRequest)
	require.NoError(t, sendReceipt(t, svc, "dev-1", receipt))
	require.NoError(t, sendReceipt(t, svc, "dev-1", receipt))
	applied, err := decide("deny")
	require.NoError(t, err)
	require.Equal(t, model.ApprovalApplied, applied.ApplicationState)
	require.NotNil(t, applied.AppliedAt)
	_, err = decide("allow")
	require.ErrorIs(t, err, errcode.ApprovalConflict)
	require.Len(t, cache.controls, 1)
	// A replay of the original request must not reopen a decided approval.
	require.NoError(t, db.Create(&model.AgentRunEvent{TaskID: "task-1", EdgeRunID: "run-1", AgentInstanceID: "agent-1", SessionID: "sess-1", EventSeq: 3, EventType: "run.agent.permission_requested", Payload: `{"requestId":"req-1"}`}).Error)
	list, err := svc.ListTaskApprovals(t.Context(), "user-1", "task-1")
	require.NoError(t, err)
	require.Len(t, list.Approvals, 1)
	require.Len(t, list.Decided, 1)
	require.Equal(t, a.ControlID, list.Decided[0].ControlID)
	summary, err := svc.GetTaskRunEventSummary(t.Context(), "user-1", "task-1")
	require.NoError(t, err)
	require.Equal(t, 1, summary.EventTypeCounts["run.agent.permission_decided"])
	require.Equal(t, 1, summary.DecidedApprovals)
}

func TestApprovalReceiptAfterEventLimit(t *testing.T) {
	db := approvalDB(t)
	svc := &Service{db: db, cacheClient: &mockAgentRunControlCache{}}
	a, err := svc.DecideTaskApproval(t.Context(), "user-1", "task-1", "req-1", model.TeamApprovalDecision{Decision: "allow"})
	require.NoError(t, err)
	// Fill the callback budget while the approval is still pending.
	require.NoError(t, db.Exec(`WITH RECURSIVE seq(n) AS (SELECT 2 UNION ALL SELECT n+1 FROM seq WHERE n < ?)
		INSERT INTO agent_run_events (id,task_id,edge_run_id,session_id,agent_instance_id,event_seq,event_type,payload,created_at)
		SELECT 'event-' || n,task_id,edge_run_id,session_id,agent_instance_id,n,'run.agent.text_delta','{}',created_at
		FROM agent_run_events,seq WHERE event_seq=1`, config.MaxRunEventsPerTask).Error)
	receipt := model.ApprovalReceipt{ControlID: a.ControlID, HubTaskID: "task-1", RunID: "run-1", RequestID: "req-1", Decision: "allow", Applied: true}
	require.NoError(t, sendReceipt(t, svc, "dev-1", receipt))
	list, err := svc.ListTaskApprovals(t.Context(), "user-1", "task-1")
	require.NoError(t, err)
	require.Len(t, list.Decided, 1)
	require.Equal(t, config.MaxRunEventsPerTask+1, list.LastEventSeq)
	summary, err := svc.GetTaskRunEventSummary(t.Context(), "user-1", "task-1")
	require.NoError(t, err)
	require.Equal(t, list.LastEventSeq, summary.LastEventSeq)
	require.Equal(t, 1, summary.DecidedApprovals)
}

func TestApprovalDirectHTTP(t *testing.T) {
	for _, test := range []struct {
		name       string
		identity   string
		receipts   bool
		badReceipt bool
		post       bool
	}{
		{"wrong health identity", "other", true, false, false},
		{"unsupported", "dev-1", false, false, false},
		{"wrong receipt", "dev-1", true, true, true},
		{"lost reply", "dev-1", true, false, true},
		{"confirmed", "dev-1", true, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := approvalDB(t)
			require.NoError(t, db.Exec("UPDATE pending_agent_tasks SET target_id=NULL").Error)
			var attempts atomic.Int32
			posted := make(chan model.TeamApprovalEdgeControl, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer fixture" {
					http.Error(w, "missing bearer", http.StatusUnauthorized)
					return
				}
				if r.Method == "GET" && r.URL.Path == "/v1/health" {
					_ = json.NewEncoder(w).Encode(map[string]any{"edgeId": test.identity, "capabilities": map[string]bool{"permissionDecisionReceipts": test.receipts}})
					return
				}
				if r.Method != "POST" || r.URL.Path != "/v1/permissions/decide" {
					http.NotFound(w, r)
					return
				}
				var c model.TeamApprovalEdgeControl
				if json.NewDecoder(r.Body).Decode(&c) != nil {
					http.Error(w, "invalid control", 400)
					return
				}
				posted <- c
				if test.name == "lost reply" && attempts.Add(1) == 1 {
					http.Error(w, "unconfirmed", http.StatusBadGateway)
					return
				}
				if test.badReceipt {
					c.ControlID = "another"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "ok", "data": map[string]any{"status": "ok", "controlId": c.ControlID, "hubTaskId": c.HubTaskID, "runId": c.RunID, "requestId": c.RequestID, "decision": c.Decision, "applied": true}})
			}))
			defer server.Close()
			svc := NewService(db, nil, nil, nil, nil, config.EdgeDispatchConfig{URL: server.URL, DeviceID: "dev-1", AuthToken: "fixture"}, server.Client(), "")
			decide := func(owner string) (*model.AgentTaskApproval, error) {
				return svc.DecideTaskApproval(t.Context(), owner, "task-1", "req-1", model.TeamApprovalDecision{Decision: "allow"})
			}
			_, err := decide("other")
			require.ErrorIs(t, err, errcode.AgentTaskNotFound)
			a, err := decide("user-1")
			if test.name == "lost reply" {
				require.ErrorIs(t, err, errcode.ApprovalPending)
				require.Len(t, posted, 1)
				original := <-posted
				pending, readErr := svc.ListTaskApprovals(t.Context(), "user-1", "task-1")
				require.NoError(t, readErr)
				require.Len(t, pending.Pending, 1)
				require.Equal(t, original.ControlID, pending.Pending[0].ControlID)
				svc = NewService(db, nil, nil, nil, nil, config.EdgeDispatchConfig{URL: server.URL, DeviceID: "dev-1", AuthToken: "fixture"}, server.Client(), "")
				a, err = decide("user-1")
				require.NoError(t, err)
				require.Equal(t, original, *a.EdgeControl)
			}
			if !test.post || test.badReceipt {
				require.ErrorIs(t, err, errcode.ApprovalPending)
			} else {
				require.NoError(t, err)
				require.Equal(t, model.ApprovalApplied, a.ApplicationState)
				require.Equal(t, "allow", a.Status)
			}
			intent, err := repository.TaskApprovalIntent(db, "task-1", "req-1")
			require.NoError(t, err)
			require.NotNil(t, intent)
			require.Equal(t, test.post && !test.badReceipt, intent.AppliedAt != nil)
			if test.post {
				require.Len(t, posted, 1)
				require.Equal(t, *intent.Control(), <-posted)
			} else {
				require.Empty(t, posted)
			}
			if intent.State == model.ApprovalApplied {
				replay, err := decide("user-1")
				require.NoError(t, err)
				require.Equal(t, a.ControlID, replay.ControlID)
				require.Equal(t, model.ApprovalApplied, replay.ApplicationState)
				require.Empty(t, replay.TargetID)
				require.Empty(t, posted)
			}
		})
	}
}

func TestApprovalCannotGrantAuthority(t *testing.T) {
	for _, change := range []string{"status='done'", "status='timeout'", "status='failed'", "status='cancelled'", "edge_run_id='different'", "edge_device_id=NULL", "edge_device_id='wrong-device'", "cancel_requested_at=CURRENT_TIMESTAMP"} {
		t.Run(change, func(t *testing.T) {
			db := approvalDB(t)
			require.NoError(t, db.Exec("UPDATE pending_agent_tasks SET target_id=NULL, "+change).Error)
			_, err := NewRunEventService(db, nil).DecideTaskApproval(t.Context(), "user-1", "task-1", "req-1", model.TeamApprovalDecision{Decision: "allow"})
			require.Error(t, err)
			intents, err := repository.TaskApprovalIntents(db, "task-1")
			require.NoError(t, err)
			require.Empty(t, intents)
		})
	}
}
