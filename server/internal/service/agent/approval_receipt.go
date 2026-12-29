package agent

import (
	"context"
	"encoding/json"
	"time"

	"github.com/TokenDanceLab/AgentHub/server/internal/errcode"
	"github.com/TokenDanceLab/AgentHub/server/internal/model"
	"github.com/TokenDanceLab/AgentHub/server/internal/repository"
	"github.com/TokenDanceLab/AgentHub/server/internal/service/agentevent"
	"gorm.io/gorm"
)

// The existing stream carries Edge's receipt data unchanged. Ordinary adapter
// observations lack controlId and cannot confirm a Hub-issued control.
func (s *EdgeCallbackService) approvalStream(ctx context.Context, task *model.PendingAgentTask, userID, deviceID, runID, payload string) (bool, error) {
	var fields map[string]any
	if err := json.Unmarshal([]byte(payload), &fields); err != nil {
		return true, errcode.ErrBadRequest
	}
	for _, key := range []string{"controlId", "control_id", "hubTaskId", "applied"} {
		if _, provided := fields[key]; provided {
			var receipt model.ApprovalReceipt
			if json.Unmarshal([]byte(payload), &receipt) != nil {
				return true, errcode.ErrBadRequest
			}
			_, err := applyApprovalReceipt(ctx, s.db, userID, deviceID, task.ID, runID, &receipt)
			return true, err
		}
	}
	// Edge also emits an uncorrelated adapter notification for a modern control.
	// Leave independent local approvals on the normal runtime path.
	requestID := agentevent.FirstJSONString(fields, "requestId", "request_id")
	intent, err := repository.TaskApprovalIntent(s.db.WithContext(ctx), task.ID, requestID)
	if err != nil {
		return true, err
	}
	if intent == nil {
		return false, nil
	}
	if !intent.MatchesTask(task) || intent.Decision != agentevent.FirstJSONString(fields, "decision") {
		return true, errcode.ApprovalConflict
	}
	return true, nil
}

// A decision can commit between inspecting an uncorrelated observation and
// acquiring the event sequence lock. Check again in the event transaction.
func checkLocalApproval(tx *gorm.DB, event *model.AgentRunEvent) error {
	if event.EventType != "run.agent.permission_decided" {
		return nil
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(event.Payload), &fields); err != nil {
		return errcode.ErrBadRequest
	}
	requestID := agentevent.FirstJSONString(fields, "requestId", "request_id")
	intent, err := repository.TaskApprovalIntent(tx, event.TaskID, requestID)
	if err != nil {
		return err
	}
	if intent != nil {
		return errcode.ApprovalConflict
	}
	return nil
}

// An already issued control may report after completion. This transition
// records evidence only; it can never create an intent or restart delivery.
func applyApprovalReceipt(ctx context.Context, db *gorm.DB, userID, deviceID, taskID, runID string, receipt *model.ApprovalReceipt) (*model.TaskApprovalIntent, error) {
	if receipt == nil || !receipt.Applied || receipt.ControlID == "" || receipt.HubTaskID != taskID || receipt.RunID != runID || runID == "" || deviceID == "" || receipt.RequestID == "" {
		return nil, errcode.ErrBadRequest
	}
	var intent *model.TaskApprovalIntent
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		task, err := repository.LockApprovalTask(tx, taskID)
		if err != nil {
			return err
		}
		if task.EdgeDeviceID != deviceID || task.TriggeredByUserID != userID || task.EdgeRunID != runID {
			return errcode.AgentTaskNotFound
		}
		intent, err = repository.TaskApprovalIntent(tx, taskID, receipt.RequestID)
		if err != nil {
			return err
		}
		if intent == nil || !intent.MatchesTask(task) || !intent.MatchesReceipt(receipt) {
			return errcode.ApprovalConflict
		}
		if intent.State == model.ApprovalApplied {
			return nil
		}
		ai, err := repository.GetAgentInstanceByID(tx, task.AgentInstanceID)
		if err != nil {
			return err
		}
		payload, err := json.Marshal(map[string]any{
			"controlId": intent.ControlID, "hubTaskId": taskID, "runId": runID, "requestId": intent.RequestID, "applied": true,
			"decision": intent.Decision, "reason": intent.Reason, "decided_by": intent.DecidedBy,
			"target_id": intent.TargetID, "edge_device_id": deviceID, "edge_control": intent.Control(),
		})
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		event := &model.AgentRunEvent{
			TaskID: taskID, EdgeRunID: runID, SessionID: ai.SessionID, AgentInstanceID: ai.ID,
			EventType: "run.agent.permission_decided", Payload: string(payload), CreatedAt: now,
		}
		return repository.ApplyTaskApprovalIntent(tx, intent, event, now)
	})
	return intent, err
}
