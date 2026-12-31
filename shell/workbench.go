package main

import (
	"context"
	"sync"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
)

type PromptDraft struct {
	WorkID        string   `json:"work_id"`
	Text          string   `json:"text"`
	HarnessID     string   `json:"harness_id"`
	FreshSessions []string `json:"fresh_sessions"`
}

type WorkbenchState struct {
	WorkID string        `json:"work_id"`
	Drafts []PromptDraft `json:"drafts"`
}

type RestoredWorkbench struct {
	Page  uint64         `json:"page"`
	State WorkbenchState `json:"state"`
}

// One window, one in-memory copy. MyGo dispatches calls on separate goroutines.
type workbenchMemory struct {
	mu         sync.Mutex
	page       uint64
	sequence   uint64
	state      WorkbenchState
	engine     *embedded.Instance
	harnessIDs map[string]string
}

func (m *workbenchMemory) reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.page++
	m.sequence = 0
	m.state = WorkbenchState{}
	m.engine = nil
	m.harnessIDs = nil
}

func (h *HostService) RestoreWorkbench(ctx context.Context) (RestoredWorkbench, error) {
	if !trusted(h.caller(ctx)) {
		return RestoredWorkbench{}, errCaller
	}
	eng := h.activeEngine()
	m := &h.input
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return RestoredWorkbench{}, err
	}
	if eng != nil && (m.harnessIDs == nil || m.engine != eng) {
		ids, err := eng.HarnessIDs(ctx)
		if err != nil {
			return RestoredWorkbench{}, err
		}
		m.engine = eng
		m.harnessIDs = make(map[string]string, len(ids))
		for _, id := range ids {
			m.harnessIDs[id] = id
		}
	}
	m.page++
	m.sequence = 0
	return RestoredWorkbench{Page: m.page, State: m.state}, nil
}

const (
	maxDrafts      = 16
	maxDraftBytes  = 64 << 10
	maxWorkIDBytes = 256
)

func (h *HostService) SaveWorkbench(ctx context.Context, page, sequence uint64, state WorkbenchState) error {
	if !trusted(h.caller(ctx)) {
		return errCaller
	}
	m := &h.input
	m.mu.Lock()
	defer m.mu.Unlock()
	if page == 0 || page != m.page || sequence <= m.sequence || ctx.Err() != nil {
		return nil
	}
	// Replace even when empty or oversized. A late call must never revive a
	// cleared or submitted draft. Don't retain the caller's unbounded slice.
	m.sequence = sequence
	m.state = WorkbenchState{}
	if len(state.WorkID) <= maxWorkIDBytes {
		m.state.WorkID = state.WorkID
	}
	for _, draft := range state.Drafts[:min(len(state.Drafts), maxDrafts)] {
		if draft.WorkID == "" || len(draft.WorkID) > maxWorkIDBytes || len(draft.Text) > maxDraftBytes {
			continue
		}
		draft.HarnessID = m.harnessIDs[draft.HarnessID]
		seen := make(map[string]bool)
		var fresh []string
		for _, raw := range draft.FreshSessions {
			if id := m.harnessIDs[raw]; id != "" && !seen[id] {
				seen[id] = true
				fresh = append(fresh, id)
			}
		}
		draft.FreshSessions = fresh
		if draft.Text == "" && draft.HarnessID == "" && len(fresh) == 0 {
			continue
		}
		m.state.Drafts = append(m.state.Drafts, draft)
	}
	return nil
}
