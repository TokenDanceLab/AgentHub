package main

import (
	"context"
	"sync"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
)

type PromptDraft struct {
	ThreadID      string   `json:"thread_id"`
	Text          string   `json:"text"`
	HarnessID     string   `json:"harness_id"`
	FreshSessions []string `json:"fresh_sessions"`
}

type WorkbenchState struct {
	ThreadID string        `json:"thread_id"`
	Drafts   []PromptDraft `json:"drafts"`
}

type RestoredWorkbench struct {
	Page  uint64         `json:"page"`
	State WorkbenchState `json:"state"`
}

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
	if !h.isTrustedCaller(h.caller(ctx)) {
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
	maxDrafts        = 16
	maxDraftBytes    = 64 << 10
	maxThreadIDBytes = 256
)

func (h *HostService) SaveWorkbench(ctx context.Context, page, sequence uint64, state WorkbenchState) error {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return errCaller
	}
	m := &h.input
	m.mu.Lock()
	defer m.mu.Unlock()
	if page == 0 || page != m.page || sequence <= m.sequence || ctx.Err() != nil {
		return nil
	}
	m.sequence = sequence
	m.state = WorkbenchState{}
	if len(state.ThreadID) <= maxThreadIDBytes {
		m.state.ThreadID = state.ThreadID
	}
	for _, draft := range state.Drafts[:min(len(state.Drafts), maxDrafts)] {
		if draft.ThreadID == "" || len(draft.ThreadID) > maxThreadIDBytes || len(draft.Text) > maxDraftBytes {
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
