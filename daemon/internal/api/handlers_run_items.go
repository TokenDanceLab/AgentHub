package api

import (
	"net/http"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/errcode"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
)

// GetRunItems projects the retained run log through the same ownership gate
// as run details. A permission decision may have only a run ID in its scope.
func (h *Handler) GetRunItems(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		errcode.Write(w, errcode.ErrMethodNotAllowed)
		return
	}
	runID := r.PathValue("runId")
	run, ok := h.Store.GetRun(runID)
	if !ok || !isRunOwnedBy(h.Store, runID, h.ownerUserID(r)) {
		errcode.Write(w, errcode.ErrNotFound.WithMessage("run not found"))
		return
	}
	frames, err := h.Bus.RunEvents(runID)
	if err != nil {
		errcode.Write(w, errcode.ErrInternal.WithMessage("failed to read run events"))
		return
	}
	visible := frames[:0]
	for _, frame := range frames {
		if id := frame.Scope["projectId"]; id != nil && id != "" && id != run.ProjectID {
			continue
		}
		if id := frame.Scope["threadId"]; id != nil && id != "" && id != run.ThreadID {
			continue
		}
		visible = append(visible, frame)
	}
	items := events.NormalizeEvents(visible)
	for i := range items {
		items[i].ThreadID = run.ThreadID
	}
	writeSuccess(w, http.StatusOK, map[string]any{
		"runId": run.ID, "threadId": run.ThreadID, "items": items,
	})
}
