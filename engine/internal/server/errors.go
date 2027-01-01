package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func statusFor(code domain.ErrorCode) int {
	switch code {
	case domain.ErrCodeInvalidRequest:
		return http.StatusBadRequest
	case domain.ErrCodeUnauthorized:
		return http.StatusUnauthorized
	case domain.ErrCodeHostDenied, domain.ErrCodeOriginDenied, domain.ErrCodeCSRFRequired,
		domain.ErrCodePathDenied, domain.ErrCodeMainWorktreeProtected, domain.ErrCodeForbidden:
		return http.StatusForbidden
	case domain.ErrCodeNotFound:
		return http.StatusNotFound
	case domain.ErrCodeConflict, domain.ErrCodeThreadBusy, domain.ErrCodeWorkspaceDirty, domain.ErrCodeInteractionClosed, domain.ErrCodeStaleRevision,
		domain.ErrCodeChecksRequired, domain.ErrCodeApprovalRequired, domain.ErrCodeTargetDirty,
		domain.ErrCodeTargetMoved, domain.ErrCodeTargetBusy, domain.ErrCodeIdempotencyConflict,
		domain.ErrCodeDeliveryUncertain, domain.ErrCodeDeliveryNotStarted, domain.ErrCodeDeliveryNotApplied:
		return http.StatusConflict
	case domain.ErrCodeRequestTooLarge, domain.ErrCodeSnapshotTooLarge:
		return http.StatusRequestEntityTooLarge
	case domain.ErrCodeUnsupportedSnapshot, domain.ErrCodeEmptyDelivery,
		domain.ErrCodeInvalidTarget, domain.ErrCodeEnvDenied,
		domain.ErrCodeMCPConfigInvalid, domain.ErrCodeMCPConfigSecretLiteral,
		domain.ErrCodeGitRequired, domain.ErrCodeCommandApprovalRequired:
		return http.StatusUnprocessableEntity
	case domain.ErrCodeRateLimited:
		return http.StatusTooManyRequests
	case domain.ErrCodeStoreBusy, domain.ErrCodeHarnessUnavailable, domain.ErrCodeHarnessAuthUnavailable,
		domain.ErrCodeAuthRequired, domain.ErrCodeEngineLocked, domain.ErrCodeStoreConfigInvalid,
		domain.ErrCodeSchemaUnsupported, domain.ErrCodeStoreCorrupt, domain.ErrCodeEngineRestarted,
		domain.ErrCodeProcessTreeUnconfirmed:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

type problem struct {
	Code    domain.ErrorCode `json:"code"`
	Message string           `json:"message"`
	Details map[string]any   `json:"details"`
}

func reject(w http.ResponseWriter, code domain.ErrorCode) {
	status := statusFor(code)
	writeJSON(w, status, problem{Code: code, Message: http.StatusText(status)}, nil)
}

func writeJSON(w http.ResponseWriter, status int, result any, err error) {
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) && de != nil {
			status = statusFor(de.Code)
			result = problem{Code: de.Code, Message: de.Message, Details: de.Details}
		} else {
			status = http.StatusInternalServerError
			result = problem{Code: "INTERNAL_ERROR", Message: http.StatusText(status)}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}
