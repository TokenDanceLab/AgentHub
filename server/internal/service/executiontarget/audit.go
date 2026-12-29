// #2067: privileged-action audit hooks for execution target mutations.
package executiontarget

import (
	"context"

	"github.com/TokenDanceLab/AgentHub/server/internal/service/auditport"
)

const (
	auditOutcomeSuccess = auditport.OutcomeSuccess
	auditOutcomeDenied  = auditport.OutcomeDenied

	auditActionTargetCreate = "target.create"
	auditActionTargetUpdate = "target.update"
	auditActionTargetDelete = "target.delete"
)

func (s *Service) recordTargetAudit(ctx context.Context, action, targetID, actorUserID, outcome, reason string) {
	if s == nil || s.audit == nil || actorUserID == "" {
		return
	}
	s.audit.RecordPrivilegedAction(ctx, auditport.PrivilegedActionAuditInput{
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: "execution_target",
		ResourceID:   targetID,
		Outcome:      outcome,
		AuthBasis:    "owner",
		Reason:       reason,
	})
}
