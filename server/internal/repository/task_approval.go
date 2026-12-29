package repository

import (
	"time"

	"github.com/TokenDanceLab/AgentHub/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LockApprovalTask serializes decisions, receipts and terminal transitions.
func LockApprovalTask(tx *gorm.DB, taskID string) (*model.PendingAgentTask, error) {
	return GetPendingTaskByID(tx.Clauses(clause.Locking{Strength: "UPDATE"}), taskID)
}

// Approval history must include decisions beyond the default event page.
func TaskApprovalEvents(db *gorm.DB, taskID string) ([]model.AgentRunEvent, error) {
	var events []model.AgentRunEvent
	// Keep the task watermark and session even when the final event is unrelated.
	last := db.Model(&model.AgentRunEvent{}).Select("MAX(event_seq)").Where("task_id = ?", taskID)
	err := db.Where("task_id = ? AND (event_type IN ? OR event_seq = (?))", taskID,
		[]string{"run.agent.permission_requested", "run.agent.permission_decided"}, last).
		Order("event_seq").Find(&events).Error
	return events, err
}

func TaskApprovalIntents(db *gorm.DB, taskID string) ([]model.TaskApprovalIntent, error) {
	var intents []model.TaskApprovalIntent
	err := db.Where("task_id = ?", taskID).Find(&intents).Error
	return intents, err
}

func TaskApprovalIntent(db *gorm.DB, taskID, requestID string) (*model.TaskApprovalIntent, error) {
	var intent model.TaskApprovalIntent
	result := db.Where("task_id = ? AND request_id = ?", taskID, requestID).Limit(1).Find(&intent)
	if result.RowsAffected == 0 {
		return nil, result.Error
	}
	return &intent, result.Error
}

func CreateTaskApprovalIntent(tx *gorm.DB, intent *model.TaskApprovalIntent) error {
	return tx.Create(intent).Error
}

func ApplyTaskApprovalIntent(tx *gorm.DB, intent *model.TaskApprovalIntent, event *model.AgentRunEvent, now time.Time) error {
	result := tx.Model(intent).Where("control_id = ? AND state = ?", intent.ControlID, model.ApprovalPending).
		Updates(map[string]any{"state": model.ApprovalApplied, "applied_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return CreateAgentRunEventWithNextSeq(tx, event)
}
