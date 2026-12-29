package adapters

import (
	"context"
	"strings"
	"sync"
)

// PermissionRequest carries a tool permission request.
type PermissionRequest struct {
	RequestID string
	ToolName  string
	ToolUseID string
	Input     any
}

// PermissionScope binds a CLI permission request to the Edge run that owns it.
type PermissionScope struct {
	ProjectID string
	ThreadID  string
	RunID     string
}

// PendingPermissionRequest records a permission request waiting for a Desktop
// or Hub control decision.
type PendingPermissionRequest struct {
	ProjectID string
	ThreadID  string
	RunID     string
	RequestID string
	ToolName  string
	ToolUseID string
	Input     any
}

// PermissionDecision is the response to a permission request.
type PermissionDecision struct {
	Behavior      string // "allow" or "deny"
	UpdatedInput  any    // modified tool input (optional)
	Message       string // explanation for deny
	DecisionClass string // optional classification (e.g. "user_approved")
}

type permissionDecisionKey struct {
	runID     string
	requestID string
}

type brokeredPermission struct {
	pending  PendingPermissionRequest
	decision chan PermissionDecision
}

// PermissionDecisionBroker connects a live tool permission request to a later
// /v1/permissions/decide call. Requests are keyed by runId + requestId.
type PermissionDecisionBroker struct {
	mu      sync.Mutex
	pending map[permissionDecisionKey]brokeredPermission
}

func NewPermissionDecisionBroker() *PermissionDecisionBroker {
	return &PermissionDecisionBroker{
		pending: make(map[permissionDecisionKey]brokeredPermission),
	}
}

// Begin registers a pending permission request and returns a waiter. The waiter
// returns a safe deny decision if the run context is cancelled before a user
// decision arrives.
func (b *PermissionDecisionBroker) Begin(scope PermissionScope, req PermissionRequest) (func(context.Context) PermissionDecision, bool) {
	if b == nil {
		return nil, false
	}
	scope.RunID = strings.TrimSpace(scope.RunID)
	req.RequestID = strings.TrimSpace(req.RequestID)
	if scope.RunID == "" || req.RequestID == "" {
		return nil, false
	}
	key := permissionDecisionKey{runID: scope.RunID, requestID: req.RequestID}
	waiter := brokeredPermission{
		pending: PendingPermissionRequest{
			ProjectID: strings.TrimSpace(scope.ProjectID),
			ThreadID:  strings.TrimSpace(scope.ThreadID),
			RunID:     scope.RunID,
			RequestID: req.RequestID,
			ToolName:  strings.TrimSpace(req.ToolName),
			ToolUseID: strings.TrimSpace(req.ToolUseID),
			Input:     req.Input,
		},
		decision: make(chan PermissionDecision, 1),
	}

	b.mu.Lock()
	if _, exists := b.pending[key]; exists {
		b.mu.Unlock()
		return nil, false
	}
	b.pending[key] = waiter
	b.mu.Unlock()

	return func(ctx context.Context) PermissionDecision {
		select {
		case decision := <-waiter.decision:
			return NormalizePermissionDecision(decision)
		case <-ctx.Done():
			b.mu.Lock()
			delete(b.pending, key)
			b.mu.Unlock()
			return PermissionDecision{
				Behavior: "deny",
				Message:  "permission decision cancelled before approval was received",
			}
		}
	}, true
}

// Decide resolves and removes a pending permission request.
func (b *PermissionDecisionBroker) Decide(runID, requestID string, decision PermissionDecision) (PendingPermissionRequest, bool) {
	if b == nil {
		return PendingPermissionRequest{}, false
	}
	key := permissionDecisionKey{
		runID:     strings.TrimSpace(runID),
		requestID: strings.TrimSpace(requestID),
	}
	if key.runID == "" || key.requestID == "" {
		return PendingPermissionRequest{}, false
	}
	b.mu.Lock()
	waiter, ok := b.pending[key]
	if ok {
		delete(b.pending, key)
	}
	b.mu.Unlock()
	if !ok {
		return PendingPermissionRequest{}, false
	}
	waiter.decision <- NormalizePermissionDecision(decision)
	return waiter.pending, true
}

// NormalizePermissionDecision trims and validates a decision's behavior:
// only "allow"/"deny" survive; anything else (including empty) becomes a
// deny with a reason message. Exported so the acp subpackage can normalize
// broker decisions through the same SSOT path.
func NormalizePermissionDecision(decision PermissionDecision) PermissionDecision {
	decision.Behavior = strings.TrimSpace(decision.Behavior)
	switch decision.Behavior {
	case "allow", "deny":
		return decision
	default:
		if strings.TrimSpace(decision.Message) == "" {
			decision.Message = "invalid or missing permission decision"
		}
		decision.Behavior = "deny"
		return decision
	}
}

// PendingPermission reports whether a permission request is currently parked
// for the given run/request pair. Read-only: it never resolves or recycles
// the parked entry. Exported so the acp subpackage can assert broker
// lifecycle (register/recycle on cancel) without white-box access.
func (b *PermissionDecisionBroker) PendingPermission(runID, requestID string) bool {
	if b == nil {
		return false
	}
	key := permissionDecisionKey{
		runID:     strings.TrimSpace(runID),
		requestID: strings.TrimSpace(requestID),
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.pending[key]
	return ok
}
