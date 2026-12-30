package main

import (
	"context"
	"slices"
	"sync"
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
	mu       sync.Mutex
	page     uint64
	sequence uint64
	state    WorkbenchState
}

func (h *HostService) RestoreWorkbench(ctx context.Context) (RestoredWorkbench, error) {
	if !trusted(h.caller(ctx)) {
		return RestoredWorkbench{}, errCaller
	}
	m := &h.input
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return RestoredWorkbench{}, err
	}
	m.page++
	m.sequence = 0
	return RestoredWorkbench{Page: m.page, State: m.state}, nil
}

const (
	maxDrafts        = 16
	maxDraftBytes    = 64 << 10
	maxIDBytes       = 256
	maxFreshSessions = 16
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
	if len(state.WorkID) <= maxIDBytes {
		m.state.WorkID = state.WorkID
	}
	for _, draft := range state.Drafts[:min(len(state.Drafts), maxDrafts)] {
		if draft.WorkID == "" || len(draft.WorkID) > maxIDBytes || len(draft.Text) > maxDraftBytes ||
			len(draft.HarnessID) > maxIDBytes || len(draft.FreshSessions) > maxFreshSessions ||
			slices.ContainsFunc(draft.FreshSessions, func(id string) bool { return len(id) > maxIDBytes }) {
			continue
		}
		m.state.Drafts = append(m.state.Drafts, draft)
	}
	return nil
}
