package errcode

import (
	"net/http"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/resputil"
	sharederr "github.com/TokenDanceLab/AgentHub/pkg/errcode"
)

// Error re-exports the shared error type.
type Error = sharederr.Error

// New re-exports the shared constructor for domain-specific codes.
func New(code, message string, httpStatus int) *Error {
	return sharederr.New(code, message, httpStatus)
}

// NewTraceID generates a unique trace ID for error responses.
func NewTraceID() string {
	return sharederr.NewTraceID()
}

// --- Common codes (re-exported from shared pkg/errcode) ---

var (
	OK                  = &Error{Code: "ok", Message: "", HTTPStatus: http.StatusOK}
	ErrInternal         = sharederr.ErrInternal
	ErrBadRequest       = sharederr.ErrBadRequest
	ErrNotFound         = sharederr.ErrNotFound
	ErrMethodNotAllowed = sharederr.ErrMethodNotAllowed
	ErrTooManyRequests  = sharederr.ErrTooManyRequests
	ErrInvalidJSON      = sharederr.ErrInvalidJSON
	ErrContentRequired  = sharederr.ErrContentRequired
	ErrForbidden        = sharederr.ErrForbidden
	ErrUnauthorized     = sharederr.ErrUnauthorized
	ErrConflict         = sharederr.ErrConflict
)

// --- Edge domain-specific codes ---

var (
	// Workspace security
	ErrWorkspaceNotAllowed = New("workspace_not_allowed", "workDir is outside the workspace allowlist", http.StatusForbidden)
	// ErrWorkDirRequired rejects adapter runs that omit workDir.
	ErrWorkDirRequired = New("workdir_required", "workDir is required for adapter runs", http.StatusBadRequest)

	// Git worktree isolation (GET/POST/DELETE /v1/worktrees, POST /v1/worktrees:prune)
	ErrWorktreeAllowlistEmpty   = New("worktree_allowlist_empty", "workspace allowlist is not configured; worktree isolation is unavailable", http.StatusForbidden)
	ErrWorktreeOutsideAllowlist = New("worktree_outside_allowlist", "path is outside the Edge workspace allowlist", http.StatusForbidden)
	ErrWorktreeInvalidThreadID  = New("worktree_invalid_thread_id", "threadId must match [a-zA-Z0-9_-]+ and be at most 128 characters", http.StatusBadRequest)
	ErrWorktreeNotGitRepository = New("worktree_not_git_repository", "repoRoot must be the root of a git repository inside the workspace allowlist", http.StatusBadRequest)
	ErrWorktreeMainProtected    = New("worktree_main_protected", "refusing to remove the main repository working tree", http.StatusForbidden)
	ErrWorktreeNotManaged       = New("worktree_not_managed", "path is not a managed linked worktree of the repository", http.StatusNotFound)
	ErrWorktreeAlreadyExists    = New("worktree_already_exists", "a worktree or branch already exists for this thread", http.StatusConflict)
	ErrWorktreeDirty            = New("worktree_dirty", "worktree has modified or untracked files; pass force=true to remove it", http.StatusConflict)
	ErrWorktreeOperationFailed  = New("worktree_operation_failed", "git worktree operation failed", http.StatusInternalServerError)

	// Permission mode / decision
	ErrInvalidPermissionMode = New("invalid_permission_mode", "invalid permission mode", http.StatusBadRequest)
	ErrInvalidDecision       = New("invalid_decision", "decision must be allow or deny", http.StatusBadRequest)

	// Executor lifecycle
	ErrExecutorUnavailable   = New("executor_unavailable", "no executor configured", http.StatusServiceUnavailable)
	ErrExecutorStartFailed   = New("executor_start_failed", "executor failed to start", http.StatusInternalServerError)
	ErrTooManyConcurrentRuns = New("too_many_concurrent_runs", "too many concurrent runs", http.StatusTooManyRequests)

	// Run
	ErrActiveRunExists        = New("active_run_exists", "thread already has an active run", http.StatusConflict)
	ErrDeliveryBusy           = New("delivery_busy", "delivery admission is busy; retry later", http.StatusServiceUnavailable)
	ErrDeliveryConflict       = New("delivery_conflict", "delivery id belongs to another task or legacy scope", http.StatusConflict)
	ErrAdmissionPersistFailed = New("admission_persist_failed", "run admission evidence could not be persisted; retry later", http.StatusServiceUnavailable)
	ErrAdmissionUncertain     = New("admission_uncertain", "run admission outcome requires reconciliation; do not restart automatically", http.StatusConflict)

	ErrCallbackUnavailable = New("callback_unavailable", "Edge direct Hub callbacks are not configured; route through Desktop", http.StatusServiceUnavailable)

	// Agent discovery
	ErrInvalidAgentID             = New("invalid_agent_id", "unknown agent adapter", http.StatusBadRequest)
	ErrAgentRegistryNotConfigured = New("agent_registry_not_configured", "agent registry not configured", http.StatusServiceUnavailable)
	ErrAgentInstanceNotFound      = New("agent_instance_not_found", "agent instance not found", http.StatusNotFound)

	// Permissions
	ErrPermissionRequestNotFound = New("permission_request_not_found", "permission request not found", http.StatusNotFound)

	// Validation
	ErrRunIDRequired     = New("run_id_required", "runId is required", http.StatusBadRequest)
	ErrRequestIDRequired = New("request_id_required", "requestId is required", http.StatusBadRequest)

	// Plan approval
	ErrPlanNotFound        = New("plan_not_found", "no pending plan found for this run", http.StatusNotFound)
	ErrInvalidPlanDecision = New("invalid_plan_decision", "decision must be approve or reject", http.StatusBadRequest)

	// Deploy
	ErrDeployInvalidSlug    = New("deploy_invalid_slug", "slug must be lowercase alphanumeric with hyphens, 2-63 chars", http.StatusBadRequest)
	ErrDeployNoArtifacts    = New("deploy_no_artifacts", "run has no deployable artifacts", http.StatusBadRequest)
	ErrDeployRunNotFinished = New("deploy_run_not_finished", "run must be finished, failed, or cancelled before deploying", http.StatusBadRequest)

	// Capability token (dual-token auth)
	ErrCapabilityTokenInvalid = New("capability_token_invalid", "capability token is missing or invalid", http.StatusForbidden)

	// Metrics
	ErrNotConfigured = New("not_configured", "resource not configured", http.StatusServiceUnavailable)

	// MCP tool sentinels (used by edge-server/internal/mcp/tools.go)
	ErrStoreNotConfigured              = New("store_not_configured", "store is not configured", http.StatusServiceUnavailable)
	ErrExecutorNotConfigured           = New("executor_not_configured", "executor is not configured", http.StatusServiceUnavailable)
	ErrProjectIDRequired               = New("project_id_required", "projectId is required", http.StatusBadRequest)
	ErrThreadIDRequired                = New("thread_id_required", "threadId is required", http.StatusBadRequest)
	ErrPromptRequired                  = New("prompt_required", "prompt is required", http.StatusBadRequest)
	ErrWorkspaceAllowlistNotConfigured = New("workspace_allowlist_not_configured", "workspace allowlist is not configured; cannot accept workDir", http.StatusForbidden)
	ErrPermissionRegistryNotConfigured = New("permission_registry_not_configured", "permission registry is not configured", http.StatusServiceUnavailable)
	ErrInvalidRole                     = New("invalid_role", "role must be 'user' or 'system'", http.StatusBadRequest)
)

// ErrorBody returns the JSON error envelope for use with writeJSON.
// It produces the standard format:
//
//	{"error": {"code": "not_found", "message": "...", "traceId": "trace_000001"}}
func ErrorBody(e *Error) map[string]any {
	return map[string]any{
		"error": map[string]any{
			"code":    e.Code,
			"message": e.Message,
			"traceId": NewTraceID(),
		},
	}
}

// Write sends e as the standard error envelope, taking the HTTP status from
// e.HTTPStatus. It is the single place where an Edge error response's status is
// decided: the signature deliberately has no status parameter, so a call site
// cannot disagree with the code it is sending.
//
// Before this helper, ~160 call sites hand-copied the status next to
// ErrorBody(e), and two of them drifted into mutually exclusive responses —
// handlers_delivery_journal.go answered 503 with code bad_request (status says
// "server side not configured", code says "your request is illegal") and 500
// with code bad_request. Clients branching on status retried and alerted;
// clients branching on code treated the call as invalid.
//
// Wire behavior is byte-identical to writeJSON(w, e.HTTPStatus, ErrorBody(e)):
// internal/api's writeJSON is itself a thin delegate to resputil.WriteJSON.
func Write(w http.ResponseWriter, e *Error) {
	// Every 429 must carry Retry-After (api/conventions.md). Call sites with a
	// more precise value set the header before calling Write.
	if e.HTTPStatus == http.StatusTooManyRequests && w.Header().Get("Retry-After") == "" {
		w.Header().Set("Retry-After", "1")
	}
	resputil.WriteJSON(w, e.HTTPStatus, ErrorBody(e))
}
