package model

import "time"

const (
	ApprovalPending = "pending"
	ApprovalApplied = "applied"
)

// TaskApprovalIntent freezes the first human choice and its execution binding.
// Only State and AppliedAt may change, together with the executor event.
type TaskApprovalIntent struct {
	TaskID       string    `gorm:"primaryKey;type:uuid"`
	RequestID    string    `gorm:"primaryKey"`
	ControlID    string    `gorm:"type:uuid;not null;uniqueIndex"`
	EdgeRunID    string    `gorm:"not null"`
	EdgeDeviceID string    `gorm:"type:uuid;not null"`
	TargetID     string    `gorm:"type:uuid;default:null"`
	DecidedBy    string    `gorm:"type:uuid;not null"`
	Decision     string    `gorm:"not null"`
	Reason       string    `gorm:"not null"`
	State        string    `gorm:"not null"`
	DecidedAt    time.Time `gorm:"not null"`
	AppliedAt    *time.Time
}

func (i *TaskApprovalIntent) Control() *TeamApprovalEdgeControl {
	return &TeamApprovalEdgeControl{
		ControlID: i.ControlID, HubTaskID: i.TaskID, RunID: i.EdgeRunID,
		RequestID: i.RequestID, Decision: i.Decision, Reason: i.Reason,
	}
}

func (i *TaskApprovalIntent) MatchesTask(t *PendingAgentTask) bool {
	return i.TaskID == t.ID && i.EdgeDeviceID == t.EdgeDeviceID && i.EdgeRunID == t.EdgeRunID && i.TargetID == t.TargetID && i.DecidedBy == t.TriggeredByUserID
}

func (i *TaskApprovalIntent) MatchesReceipt(r *ApprovalReceipt) bool {
	return r != nil && r.Applied && r.ControlID == i.ControlID && r.HubTaskID == i.TaskID &&
		r.RunID == i.EdgeRunID && r.RequestID == i.RequestID && r.Decision == i.Decision
}

func (t *PendingAgentTask) CanReceiveApproval(now time.Time) bool {
	return t.Status == TaskStatusRunning && t.CancelRequestedAt == nil && t.FinishedAt == nil && t.ExpireAt.After(now)
}

// ApprovalReceipt is the data object returned by Edge /v1/permissions/decide.
// Desktop forwards the same object via the task's authenticated stream.
type ApprovalReceipt struct {
	ControlID string `json:"controlId"`
	HubTaskID string `json:"hubTaskId"`
	RunID     string `json:"runId"`
	RequestID string `json:"requestId"`
	Decision  string `json:"decision"`
	Applied   bool   `json:"applied"`
}
