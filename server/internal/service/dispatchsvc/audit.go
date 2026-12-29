// #2067: privileged-action audit hooks for dispatch operations.
package dispatchsvc

import (
	"context"

	"github.com/TokenDanceLab/AgentHub/server/internal/service/auditport"
)

const (
	auditOutcomeSuccess = auditport.OutcomeSuccess
	auditOutcomeDenied  = auditport.OutcomeDenied

	auditActionTaskDispatch   = "task.dispatch"
	auditActionTaskCancel     = "task.cancel"
	auditActionTaskRegenerate = "task.regenerate"
)

func (s *DispatchService) recordDispatchAudit(ctx context.Context, action, resourceID, actorUserID, outcome, reason string) {
	if s == nil || s.audit == nil || actorUserID == "" {
		return
	}
	s.audit.RecordPrivilegedAction(ctx, auditport.PrivilegedActionAuditInput{
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: "task",
		ResourceID:   resourceID,
		Outcome:      outcome,
		AuthBasis:    "owner",
		Reason:       reason,
	})
}
