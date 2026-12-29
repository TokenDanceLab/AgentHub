package agent

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/server/internal/errcode"
	"github.com/TokenDanceLab/AgentHub/server/internal/metrics"
	"github.com/TokenDanceLab/AgentHub/server/internal/model"
	"github.com/TokenDanceLab/AgentHub/server/internal/repository"
	"github.com/TokenDanceLab/AgentHub/server/internal/service/agentevent"
	"github.com/TokenDanceLab/AgentHub/server/internal/uuidv7"
	"gorm.io/gorm"
)

func (s *RunEventService) ListTaskApprovals(ctx context.Context, userID, taskID string) (*model.AgentTaskApprovalList, error) {
	// A receipt commits its event and intent together. Read both from one
	// snapshot so an applied decision never carries a pre-receipt watermark.
	var task *model.PendingAgentTask
	var events []model.AgentRunEvent
	var intents []model.TaskApprovalIntent
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		task, err = repository.GetPendingTaskByID(tx, taskID)
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (userID == "" || task.TriggeredByUserID != userID)) {
			return errcode.AgentTaskNotFound
		}
		if err != nil {
			return err
		}
		events, err = repository.TaskApprovalEvents(tx, taskID)
		if err != nil {
			return err
		}
		intents, err = repository.TaskApprovalIntents(tx, taskID)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return agentevent.ProjectTaskApprovalsWithIntents(task, events, intents), nil
}

// The task lock covers authorization and first-writer selection only. Delivery
// runs after commit so even a lost response can be retried with the same ID.
func (s *RunEventService) DecideTaskApproval(ctx context.Context, userID, taskID, approvalID string, decision model.TeamApprovalDecision) (*model.AgentTaskApproval, error) {
	approvalID = strings.TrimSpace(approvalID)
	decision.Decision = strings.ToLower(strings.TrimSpace(decision.Decision))
	decision.Reason = strings.TrimSpace(decision.Reason)
	if approvalID == "" || !agentevent.ValidApprovalDecision(decision.Decision) {
		return nil, errcode.ErrBadRequest
	}
	var approval *model.AgentTaskApproval
	var intent *model.TaskApprovalIntent
	var created bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var txErr error
		approval, intent, created, txErr = reserveApprovalIntentTx(tx, userID, taskID, approvalID, decision)
		return txErr
	})
	if err != nil {
		if errors.Is(err, errcode.AgentTaskNotFound) || errors.Is(err, errcode.ApprovalConflict) {
			s.recordApprovalAudit(ctx, taskID, userID, auditOutcomeDenied, "approval not authorized or conflicting")
		}
		return nil, err
	}
	if created {
		s.recordApprovalAudit(ctx, taskID, userID, auditOutcomeSuccess, "")
		if metrics.HubTaskApprovalDecisionsTotal != nil {
			metrics.HubTaskApprovalDecisionsTotal.WithLabelValues(intent.Decision).Inc()
		}
	}
	return s.deliverApproval(ctx, approval, intent)
}

func reserveApprovalIntentTx(tx *gorm.DB, userID, taskID, approvalID string, decision model.TeamApprovalDecision) (*model.AgentTaskApproval, *model.TaskApprovalIntent, bool, error) {
	task, err := lockOwnedApprovalTask(tx, userID, taskID)
	if err != nil {
		return nil, nil, false, err
	}
	approval, err := approvalForDecision(tx, task, approvalID)
	if err != nil {
		return nil, nil, false, err
	}
	intent, err := repository.TaskApprovalIntent(tx, taskID, approval.RequestID)
	if err != nil {
		return nil, nil, false, err
	}
	if intent != nil {
		if err := validateExistingApprovalIntent(task, approval, intent, decision); err != nil {
			return nil, nil, false, err
		}
		return approval, intent, false, nil
	}
	if !task.CanReceiveApproval(time.Now()) || !agentevent.PendingApprovalStatus(approval.Status) {
		return nil, nil, false, errcode.ErrBadRequest
	}
	if err := ensureDirectApprovalDeviceOwnership(tx, task); err != nil {
		return nil, nil, false, err
	}
	intent, err = createApprovalIntentTx(tx, task, approval, userID, decision)
	if err != nil {
		return nil, nil, false, err
	}
	return approval, intent, true, nil
}

func lockOwnedApprovalTask(tx *gorm.DB, userID, taskID string) (*model.PendingAgentTask, error) {
	task, err := repository.LockApprovalTask(tx, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (userID == "" || task.TriggeredByUserID != userID)) {
		return nil, errcode.AgentTaskNotFound
	}
	return task, err
}

func validateExistingApprovalIntent(task *model.PendingAgentTask, approval *model.AgentTaskApproval, intent *model.TaskApprovalIntent, decision model.TeamApprovalDecision) error {
	if !intent.MatchesTask(task) || intent.Decision != decision.Decision || intent.Reason != decision.Reason {
		return errcode.ApprovalConflict
	}
	if intent.State == model.ApprovalApplied {
		return nil
	}
	if !task.CanReceiveApproval(time.Now()) || !agentevent.PendingApprovalStatus(approval.Status) {
		return errcode.ErrBadRequest
	}
	return nil
}

func ensureDirectApprovalDeviceOwnership(tx *gorm.DB, task *model.PendingAgentTask) error {
	if task.TargetID != "" {
		return nil
	}
	owned, err := repository.DirectCallbackDeviceMatchesTask(tx, task.ID, task.EdgeDeviceID)
	if err != nil {
		return err
	}
	if !owned {
		return errcode.AuthDeviceMismatch
	}
	return nil
}

func createApprovalIntentTx(tx *gorm.DB, task *model.PendingAgentTask, approval *model.AgentTaskApproval, userID string, decision model.TeamApprovalDecision) (*model.TaskApprovalIntent, error) {
	id, err := uuidv7.New()
	if err != nil {
		return nil, err
	}
	intent := &model.TaskApprovalIntent{
		TaskID: task.ID, RequestID: approval.RequestID, ControlID: id,
		EdgeRunID: task.EdgeRunID, EdgeDeviceID: task.EdgeDeviceID, TargetID: task.TargetID,
		DecidedBy: userID, Decision: decision.Decision, Reason: decision.Reason,
		State: model.ApprovalPending, DecidedAt: time.Now().UTC(),
	}
	if err := repository.CreateTaskApprovalIntent(tx, intent); err != nil {
		return nil, err
	}
	return intent, nil
}

func (s *RunEventService) deliverApproval(ctx context.Context, approval *model.AgentTaskApproval, intent *model.TaskApprovalIntent) (*model.AgentTaskApproval, error) {
	userID, taskID := intent.DecidedBy, intent.TaskID
	agentevent.ApplyApprovalIntent(approval, intent)
	if intent.State == model.ApprovalApplied {
		return approval, nil
	}
	if intent.TargetID == "" {
		if s.direct == nil {
			return nil, errcode.ApprovalPending
		}
		receipt, err := s.direct(ctx, intent)
		if err != nil {
			return nil, err
		}
		applied, err := applyApprovalReceipt(ctx, s.db, userID, intent.EdgeDeviceID, taskID, intent.EdgeRunID, receipt)
		if err != nil {
			return nil, err
		}
		agentevent.ApplyApprovalIntent(approval, applied)
		return approval, nil
	}
	if s.controlSvc == nil {
		return nil, errcode.ApprovalPending
	}
	err := s.controlSvc.DeliverToDesktopDevice(ctx, userID, intent.EdgeDeviceID, model.AgentControlPayload{
		Kind: model.AgentControlKindPermissionDecide, ControlID: intent.ControlID,
		AgentTaskID: taskID, TargetID: intent.TargetID, EdgeDeviceID: intent.EdgeDeviceID,
		CorrelationID: approval.CorrelationID, ApprovalID: approval.ApprovalID, EdgeControl: intent.Control(),
	})
	if err != nil {
		return nil, errcode.ApprovalPending
	}
	return approval, nil
}

// Projection tolerates absent run IDs for display. Authority requires the
// actual request event on this task's current executor run.
func approvalForDecision(tx *gorm.DB, task *model.PendingAgentTask, approvalID string) (*model.AgentTaskApproval, error) {
	events, err := repository.TaskApprovalEvents(tx, task.ID)
	if err != nil {
		return nil, err
	}
	approval := agentevent.FindTaskApproval(agentevent.ProjectTaskApprovals(task, events).Approvals, approvalID)
	if approval == nil {
		return nil, errcode.AgentTaskNotFound
	}
	if approval.RequestID == "" || strings.TrimSpace(task.EdgeRunID) == "" || strings.TrimSpace(task.EdgeDeviceID) == "" {
		return nil, errcode.ErrBadRequest
	}
	for _, event := range events {
		if event.ID != approval.SourceEventID {
			continue
		}
		if event.EventType != "run.agent.permission_requested" || event.EdgeRunID != task.EdgeRunID || event.AgentInstanceID != task.AgentInstanceID {
			return nil, errcode.ApprovalConflict
		}
		return approval, nil
	}
	return nil, errcode.AgentTaskNotFound
}
