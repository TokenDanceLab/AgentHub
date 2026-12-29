package agent

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	"github.com/TokenDanceLab/AgentHub/server/internal/config"
	"github.com/TokenDanceLab/AgentHub/server/internal/errcode"
	"github.com/TokenDanceLab/AgentHub/server/internal/model"
	"github.com/TokenDanceLab/AgentHub/server/internal/repository"
	"github.com/TokenDanceLab/AgentHub/server/internal/service/agentcontrol"
	"github.com/TokenDanceLab/AgentHub/server/internal/service/agentevent"
	"github.com/TokenDanceLab/AgentHub/server/internal/service/auditport"
)

// runEventControl delivers Hub control commands to the exact Desktop/Edge device
// that owns a local Edge run. Implemented by *agentcontrol.Service.
type runEventControl interface {
	DeliverToDesktopDevice(ctx context.Context, userID, deviceID string, payload model.AgentControlPayload) error
}

// RunEventService owns task run-event list/summary/approval/artifact orchestration.
// Pure projection/validation lives in service/agentevent; control delivery is injected.
type RunEventService struct {
	db         *gorm.DB
	controlSvc runEventControl
	direct     func(context.Context, *model.TaskApprovalIntent) (*model.ApprovalReceipt, error)
	audit      auditport.PrivilegedActionAuditor
}

// NewRunEventService constructs a RunEventService. controlSvc may be nil when
// approval decisions do not need desktop/edge delivery (read-only paths).
func NewRunEventService(db *gorm.DB, controlSvc runEventControl) *RunEventService {
	return &RunEventService{db: db, controlSvc: controlSvc}
}

// SetAuditService injects the privileged-action auditor (#2067). nil disables recording.
func (s *RunEventService) SetAuditService(a auditport.PrivilegedActionAuditor) {
	if s == nil {
		return
	}
	s.audit = a
}

// ListTaskRunEvents returns run events for a pending task, filtered and paginated.
func (s *RunEventService) ListTaskRunEvents(ctx context.Context, userID, taskID string, filter model.AgentRunEventFilter) ([]model.AgentRunEvent, error) {
	task, err := repository.GetPendingTaskByID(s.db, taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errcode.AgentTaskNotFound
		}
		return nil, err
	}
	if task.TriggeredByUserID != userID {
		return nil, errcode.AgentTaskNotFound
	}
	filter.EventType = strings.TrimSpace(filter.EventType)
	if filter.Limit < 0 || filter.AfterSeq < 0 {
		return nil, errcode.ErrBadRequest
	}
	if filter.Limit > 500 {
		filter.Limit = 500
	}
	return repository.ListAgentRunEventsByTaskIDFiltered(s.db, taskID, filter)
}

// GetTaskRunEventSummary returns a rollup summary for a task's run events.
func (s *RunEventService) GetTaskRunEventSummary(ctx context.Context, userID, taskID string) (*model.AgentRunEventSummary, error) {
	task, err := repository.GetPendingTaskByID(s.db, taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errcode.AgentTaskNotFound
		}
		return nil, err
	}
	if task.TriggeredByUserID != userID {
		return nil, errcode.AgentTaskNotFound
	}
	// Each request in the callback budget can still produce one Hub receipt
	// after that budget is exhausted. Include those receipts in the rollup.
	events, err := repository.ListAgentRunEventsByTaskIDFiltered(s.db, taskID, model.AgentRunEventFilter{Limit: int(2 * config.MaxRunEventsPerTask)})
	if err != nil {
		return nil, err
	}
	summary := agentevent.SummarizeAgentRunEvents(task, events)
	return &summary, nil
}

func (s *RunEventService) ListTaskArtifacts(ctx context.Context, userID, taskID string) (*model.AgentTaskArtifactList, error) {
	task, events, err := s.taskRunEventsForOwner(userID, taskID)
	if err != nil {
		return nil, err
	}
	return agentevent.ProjectTaskArtifacts(task, events), nil
}

func (s *RunEventService) taskRunEventsForOwner(userID, taskID string) (*model.PendingAgentTask, []model.AgentRunEvent, error) {
	task, err := repository.GetPendingTaskByID(s.db, taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, errcode.AgentTaskNotFound
		}
		return nil, nil, err
	}
	if task.TriggeredByUserID != userID {
		return nil, nil, errcode.AgentTaskNotFound
	}
	events, err := repository.ListAgentRunEventsByTaskID(s.db, taskID)
	if err != nil {
		return nil, nil, err
	}
	return task, events, nil
}

// ── Service facade (wiring/handler stability) ───────────────────────────

// runEventService returns the composed RunEventService, lazily constructing one
// from Service deps when tests use struct literals without NewService.
func (s *Service) runEventService() *RunEventService {
	if s.runEvents != nil {
		return s.runEvents
	}
	var control runEventControl
	if controlCache, ok := s.cacheClient.(agentcontrol.CachePort); ok {
		control = agentcontrol.NewService(controlCache, s.mgr)
	}
	events := NewRunEventService(s.db, control)
	events.direct = s.dispatchService().DeliverDirectApproval
	return events
}

// ListTaskRunEvents returns run events for a pending task, filtered and paginated.
func (s *Service) ListTaskRunEvents(ctx context.Context, userID, taskID string, filter model.AgentRunEventFilter) ([]model.AgentRunEvent, error) {
	return s.runEventService().ListTaskRunEvents(ctx, userID, taskID, filter)
}

// GetTaskRunEventSummary returns a rollup summary for a task's run events.
func (s *Service) GetTaskRunEventSummary(ctx context.Context, userID, taskID string) (*model.AgentRunEventSummary, error) {
	return s.runEventService().GetTaskRunEventSummary(ctx, userID, taskID)
}

func (s *Service) ListTaskApprovals(ctx context.Context, userID, taskID string) (*model.AgentTaskApprovalList, error) {
	return s.runEventService().ListTaskApprovals(ctx, userID, taskID)
}

func (s *Service) DecideTaskApproval(ctx context.Context, userID, taskID, approvalID string, decision model.TeamApprovalDecision) (*model.AgentTaskApproval, error) {
	return s.runEventService().DecideTaskApproval(ctx, userID, taskID, approvalID, decision)
}

func (s *Service) ListTaskArtifacts(ctx context.Context, userID, taskID string) (*model.AgentTaskArtifactList, error) {
	return s.runEventService().ListTaskArtifacts(ctx, userID, taskID)
}
