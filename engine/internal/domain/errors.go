package domain

import (
	"errors"
	"fmt"
)

// ErrorCode is a stable machine-readable domain error code shared across
// storage, reconciliation, execution, delivery, and transport layers.
type ErrorCode string

const (
	// Storage & startup errors
	ErrCodeEngineLocked       ErrorCode = "ENGINE_LOCKED"
	ErrCodeStoreConfigInvalid ErrorCode = "STORE_CONFIG_INVALID"
	ErrCodeSchemaUnsupported  ErrorCode = "SCHEMA_UNSUPPORTED"
	ErrCodeStoreCorrupt       ErrorCode = "STORE_CORRUPT"
	ErrCodeStoreBusy          ErrorCode = "STORE_BUSY"

	// Request & lookup errors
	ErrCodeInvalidRequest   ErrorCode = "INVALID_REQUEST"
	ErrCodeUnauthorized     ErrorCode = "UNAUTHORIZED"
	ErrCodeNotFound         ErrorCode = "NOT_FOUND"
	ErrCodeForbidden        ErrorCode = "FORBIDDEN"
	ErrCodeHostDenied       ErrorCode = "HOST_DENIED"
	ErrCodeOriginDenied     ErrorCode = "ORIGIN_DENIED"
	ErrCodeCSRFRequired     ErrorCode = "CSRF_REQUIRED"
	ErrCodeRequestTooLarge  ErrorCode = "REQUEST_TOO_LARGE"
	ErrCodeSnapshotTooLarge ErrorCode = "SNAPSHOT_TOO_LARGE"

	// Snapshot, target & env validation errors (HTTP 422)
	ErrCodeUnsupportedSnapshot     ErrorCode = "UNSUPPORTED_SNAPSHOT"
	ErrCodeEmptyDelivery           ErrorCode = "EMPTY_DELIVERY"
	ErrCodeInvalidTarget           ErrorCode = "INVALID_TARGET"
	ErrCodeEnvDenied               ErrorCode = "ENV_DENIED"
	ErrCodeMCPConfigInvalid        ErrorCode = "mcp_config_invalid"
	ErrCodeMCPConfigSecretLiteral  ErrorCode = "mcp_config_secret_literal" // #nosec G101 -- stable error code name, not a credential.
	ErrCodeGitRequired             ErrorCode = "GIT_REQUIRED"
	ErrCodeCommandApprovalRequired ErrorCode = "COMMAND_APPROVAL_REQUIRED"

	// Concurrency, staleness & delivery gate errors (HTTP 409)
	ErrCodeConflict            ErrorCode = "CONFLICT"
	ErrCodeThreadBusy          ErrorCode = "THREAD_BUSY"
	ErrCodeWorkspaceDirty      ErrorCode = "WORKSPACE_DIRTY"
	ErrCodeInteractionClosed   ErrorCode = "INTERACTION_CLOSED"
	ErrCodeStaleRevision       ErrorCode = "STALE_REVISION"
	ErrCodeChecksRequired      ErrorCode = "CHECKS_REQUIRED"
	ErrCodeApprovalRequired    ErrorCode = "APPROVAL_REQUIRED"
	ErrCodeTargetDirty         ErrorCode = "TARGET_DIRTY"
	ErrCodeTargetMoved         ErrorCode = "TARGET_MOVED"
	ErrCodeTargetBusy          ErrorCode = "TARGET_BUSY"
	ErrCodeIdempotencyConflict ErrorCode = "IDEMPOTENCY_KEY_CONFLICT"
	ErrCodeDeliveryUncertain   ErrorCode = "DELIVERY_UNCERTAIN"

	// Recovery & process containment errors
	ErrCodeEngineRestarted        ErrorCode = "ENGINE_RESTARTED"
	ErrCodeDeliveryNotStarted     ErrorCode = "DELIVERY_NOT_STARTED"
	ErrCodeDeliveryNotApplied     ErrorCode = "DELIVERY_NOT_APPLIED"
	ErrCodeProcessTreeUnconfirmed ErrorCode = "PROCESS_TREE_UNCONFIRMED"

	// Path & harness errors
	ErrCodePathDenied             ErrorCode = "PATH_DENIED"
	ErrCodeMainWorktreeProtected  ErrorCode = "MAIN_WORKTREE_PROTECTED"
	ErrCodeHarnessUnavailable     ErrorCode = "HARNESS_UNAVAILABLE"
	ErrCodeHarnessAuthUnavailable ErrorCode = "HARNESS_AUTH_UNAVAILABLE"
	ErrCodeHarnessUnfinishedTurn  ErrorCode = "HARNESS_UNFINISHED_TURN"
	ErrCodeWorktreeSetupFailed    ErrorCode = "WORKTREE_SETUP_FAILED"
	ErrCodeAuthRequired           ErrorCode = "AUTH_REQUIRED"
	ErrCodeRateLimited            ErrorCode = "RATE_LIMITED"
)

type Error struct {
	Code    ErrorCode
	Message string
	Details map[string]any
	Err     error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message != "" && e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Code, e.Err)
	}
	return string(e.Code)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func NewError(code ErrorCode, message string) *Error {
	return &Error{Code: code, Message: message}
}

func WrapError(code ErrorCode, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

func CodeOf(err error) ErrorCode {
	var de *Error
	if errors.As(err, &de) && de != nil {
		return de.Code
	}
	return ""
}

func HasCode(err error, code ErrorCode) bool {
	return CodeOf(err) == code
}
