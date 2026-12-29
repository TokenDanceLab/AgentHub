// #2067: privileged-action audit hooks for agent run events.
package agent

import (
	"context"

	"github.com/TokenDanceLab/AgentHub/server/internal/service/auditport"
)

const (
	auditOutcomeSuccess = auditport.OutcomeSuccess
	auditOutcomeDenied  = auditport.OutcomeDenied

	auditActionApprovalDecide = "approval.decide"
)

func (s *RunEventService) recordApprovalAudit(ctx context.Context, taskID, actorUserID, outcome, reason string) {
	if s == nil || s.audit == nil || actorUserID == "" {
		return
	}
	s.audit.RecordPrivilegedAction(ctx, auditport.PrivilegedActionAuditInput{
		ActorUserID:  actorUserID,
		Action:       auditActionApprovalDecide,
		ResourceType: "task",
		ResourceID:   taskID,
		Outcome:      outcome,
		AuthBasis:    "owner",
		Reason:       reason,
	})
}
