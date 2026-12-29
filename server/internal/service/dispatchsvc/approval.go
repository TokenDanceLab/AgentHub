package dispatchsvc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/server/internal/errcode"
	"github.com/TokenDanceLab/AgentHub/server/internal/model"
	"github.com/TokenDanceLab/AgentHub/server/internal/repository"
	"github.com/TokenDanceLab/AgentHub/server/internal/service/dispatch"
)

// DeliverDirectApproval never falls back to another executor after a direct
// reservation. An old Edge may consume a decision and only return {status:ok};
// require receipt support before sending it any control.
func (s *DispatchService) DeliverDirectApproval(ctx context.Context, intent *model.TaskApprovalIntent) (*model.ApprovalReceipt, error) {
	deviceID, base, err := s.resolveDirectApprovalEdge(ctx, intent)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, dispatch.EdgeHTTPClientTimeoutSeconds*time.Second)
	defer cancel()
	if err := s.verifyDirectEdgeReceiptSupport(ctx, base, deviceID); err != nil {
		return nil, err
	}
	// Health I/O may race cancellation or completion.
	task, err := repository.GetPendingTaskByID(s.db.WithContext(ctx), intent.TaskID)
	if err != nil || !intent.MatchesTask(task) || !task.CanReceiveApproval(time.Now()) {
		return nil, errcode.ApprovalPending
	}
	return s.postDirectApprovalDecision(ctx, base, intent)
}

func (s *DispatchService) resolveDirectApprovalEdge(ctx context.Context, intent *model.TaskApprovalIntent) (string, string, error) {
	deviceID := strings.TrimSpace(s.edgeCfg.DeviceID)
	base := strings.TrimRight(dispatch.ResolveEdgeHTTPURL(s.edgeCfg.URL), "/")
	if intent.TargetID != "" || deviceID == "" || deviceID != intent.EdgeDeviceID || s.edgeClient == nil || dispatch.IsInsecureNonLoopbackEdge(base) {
		return "", "", errcode.ApprovalPending
	}
	if s.paired != nil {
		paired, err := s.paired.IsPairedDevice(ctx, deviceID)
		if err != nil || paired {
			return "", "", errcode.ApprovalPending
		}
	}
	owned, err := repository.DirectCallbackDeviceMatchesTask(s.db.WithContext(ctx), intent.TaskID, deviceID)
	if err != nil || !owned {
		return "", "", errcode.ApprovalPending
	}
	return deviceID, base, nil
}

func (s *DispatchService) verifyDirectEdgeReceiptSupport(ctx context.Context, base, deviceID string) error {
	var health struct {
		EdgeID       string `json:"edgeId"`
		Capabilities struct {
			Receipts bool `json:"permissionDecisionReceipts"`
		} `json:"capabilities"`
	}
	if err := s.callDirectEdgeJSON(ctx, base, http.MethodGet, "/v1/health", nil, &health); err != nil {
		return err
	}
	if health.EdgeID != deviceID || !health.Capabilities.Receipts {
		return errcode.ApprovalPending
	}
	return nil
}

func (s *DispatchService) postDirectApprovalDecision(ctx context.Context, base string, intent *model.TaskApprovalIntent) (*model.ApprovalReceipt, error) {
	body, err := json.Marshal(intent.Control())
	if err != nil {
		return nil, err
	}
	var response struct {
		Code string `json:"code"`
		Data struct {
			model.ApprovalReceipt
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := s.callDirectEdgeJSON(ctx, base, http.MethodPost, "/v1/permissions/decide", body, &response); err != nil {
		return nil, err
	}
	receipt := response.Data.ApprovalReceipt
	if response.Code != "ok" || response.Data.Status != "ok" || !intent.MatchesReceipt(&receipt) {
		return nil, errcode.ApprovalPending
	}
	return &receipt, nil
}

// Only run creation uses the run-start capability. Permission controls use
// Edge's authenticated run owner and exact hubTaskId check.
func (s *DispatchService) callDirectEdgeJSON(ctx context.Context, base, method, path string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
	if err != nil {
		return errcode.ApprovalPending
	}
	req.Header = dispatch.EdgeHTTPHeaders(dispatch.EdgeAuthBearerToken(s.edgeCfg.AuthToken), "")
	resp, err := s.edgeClient.Do(req)
	if err != nil {
		return errcode.ApprovalPending
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		return errcode.ApprovalConflict
	}
	if resp.StatusCode != http.StatusOK {
		return errcode.ApprovalPending
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, dispatch.EdgeHTTPResponseBodyLimit+1))
	if err != nil || len(data) > dispatch.EdgeHTTPResponseBodyLimit || json.Unmarshal(data, out) != nil {
		return errcode.ApprovalPending
	}
	return nil
}
