// #2067: privileged-action audit hooks for agent team operations.
package agentteam

import (
	"context"

	"github.com/TokenDanceLab/AgentHub/server/internal/service/auditport"
)

const (
	auditOutcomeSuccess = auditport.OutcomeSuccess
	auditOutcomeDenied  = auditport.OutcomeDenied

	auditActionApprovalDecide = "approval.decide"
	auditActionRouteDecide    = "route.decide"
	auditActionReviewDecide   = "review.decide"
)

func (s *AgentTeamService) recordTeamAudit(ctx context.Context, action, resourceID, actorUserID, outcome, reason string) {
	if s == nil || s.audit == nil || actorUserID == "" {
		return
	}
	s.audit.RecordPrivilegedAction(ctx, auditport.PrivilegedActionAuditInput{
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: "team_run",
		ResourceID:   resourceID,
		Outcome:      outcome,
		AuthBasis:    "owner",
		Reason:       reason,
	})
}
