// #2067: privileged-action audit hooks for session member mutations.
package session

import (
	"context"

	"github.com/TokenDanceLab/AgentHub/server/internal/service/auditport"
)

// Outcome constants mirror the shared auditport vocabulary.
const (
	auditOutcomeSuccess = auditport.OutcomeSuccess
	auditOutcomeDenied  = auditport.OutcomeDenied
)

// Action constants mirror the audit.Event* values relevant to session members.
const (
	auditActionMemberAdd    = "member.add"
	auditActionMemberRemove = "member.remove"
)

func (s *Service) recordMemberAudit(ctx context.Context, action, sessionID, actorUserID, outcome, reason string) {
	if s == nil || s.audit == nil || actorUserID == "" {
		return
	}
	s.audit.RecordPrivilegedAction(ctx, auditport.PrivilegedActionAuditInput{
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: "session_member",
		ResourceID:   sessionID,
		Outcome:      outcome,
		AuthBasis:    "member-role-owner",
		Reason:       reason,
	})
}
