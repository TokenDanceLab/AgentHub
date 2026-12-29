// Package auditport defines the shared privileged-action audit port used by
// Hub services to record per-action audit trails (#2067). It is a pure,
// zero-dependency port so services stay decoupled from service/audit while
// sharing one input shape and outcome vocabulary.
package auditport

import "context"

// PrivilegedActionAuditor is the port for recording privileged-action audits.
// *audit.Service satisfies it directly.
type PrivilegedActionAuditor interface {
	RecordPrivilegedAction(ctx context.Context, in PrivilegedActionAuditInput)
}

// PrivilegedActionAuditInput carries the fields common to every privileged-
// action audit record. Zero values are omitted from the persisted details map.
type PrivilegedActionAuditInput struct {
	ActorUserID  string
	Action       string
	ResourceType string
	ResourceID   string
	Outcome      string
	AuthBasis    string
	Reason       string
}

// Outcome values recorded in details.outcome.
const (
	OutcomeSuccess = "success"
	OutcomeDenied  = "denied"
	OutcomeError   = "error"
)
