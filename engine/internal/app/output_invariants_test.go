package app

import (
	"strconv"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/eventbus"
)

func TestRunSinkUpsertAndCursorReplayInvariants(t *testing.T) {
	svc := &Service{events: eventbus.New()}
	sink := &runSink{svc: svc, threadID: "t1", runID: "r1"}

	ctx := t.Context()
	// Emit interleaved reasoning, multiple updates for same CallID, zero-delta tool_update, and message deltas.
	events := []domain.TurnEvent{
		{Kind: "thinking", Delta: "Plan step 1"},
		{Kind: "thinking", Delta: " and 2"},
		{Kind: "tool_call", CallID: "call-1", ToolKind: domain.ToolKindEdit, Summary: "Edit a.go", Paths: []string{"a.go"}, Status: domain.ToolStatusRunning},
		{Kind: "tool_update", CallID: "call-1", ToolKind: domain.ToolKindEdit, Summary: "Edit a.go", Paths: []string{"a.go", "b.go"}, Status: domain.ToolStatusRunning},
		{Kind: "tool_result", CallID: "call-1", ToolKind: domain.ToolKindEdit, Summary: "completed", OutputPreview: "updated 2 files", Status: domain.ToolStatusCompleted},
		{Kind: "text_delta", Delta: "Hello "},
		{Kind: "text_delta", Delta: "world!"},
	}
	for _, ev := range events {
		if err := sink.Emit(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}

	sink.mu.Lock()
	snap := sink.snapshot()
	sizes := append([]int(nil), sink.sizes...)
	sink.mu.Unlock()

	// Invariant 1: Exactly 3 items (1 coalesced reasoning, 1 upserted tool, 1 coalesced message).
	if len(snap.Items) != 3 {
		t.Fatalf("expected 3 deduplicated items, got %d: %+v", len(snap.Items), snap.Items)
	}
	if snap.Items[0].Text != "Plan step 1 and 2" {
		t.Fatalf("reasoning not coalesced: %+v", snap.Items[0])
	}
	if snap.Items[1].ItemID != "tool:call-1" || len(snap.Items[1].Paths) != 2 || snap.Items[1].Status != domain.ToolStatusCompleted {
		t.Fatalf("tool not upserted cleanly: %+v", snap.Items[1])
	}
	if snap.Items[2].Text != "Hello world!" {
		t.Fatalf("message not coalesced: %+v", snap.Items[2])
	}

	// Invariant 2: Replay from EVERY valid cursor reconstructs exact tail suffix without Reset.
	totalSeq, err := strconv.ParseInt(snap.NextCursor, 10, 64)
	if err != nil || totalSeq != int64(len(sizes)) {
		t.Fatalf("cursor=%q sizes=%d err=%v", snap.NextCursor, len(sizes), err)
	}
	for since := int64(0); since <= totalSeq; since++ {
		page, err := replay(snap, sizes, strconv.FormatInt(since, 10))
		if err != nil || page.Reset {
			t.Fatalf("since=%d: unexpected err=%v reset=%v", since, err, page.Reset)
		}
	}
}

func TestRunSinkTerminalSettlementClosesDanglingTools(t *testing.T) {
	svc := &Service{events: eventbus.New()}
	sink := &runSink{svc: svc, threadID: "t1", runID: "r2"}
	if err := sink.Emit(t.Context(), domain.TurnEvent{
		Kind: "tool_call", CallID: "call-orphan", ToolKind: domain.ToolKindExecute, Summary: "go test", Status: domain.ToolStatusRunning,
	}); err != nil {
		t.Fatal(err)
	}
	page := sink.finish(true)
	if len(page.Items) != 1 || page.Items[0].Status != domain.ToolStatusFailed || page.Items[0].FinishedAt == 0 {
		t.Fatalf("expected dangling tool settled to failed on terminal exit, got %+v", page.Items)
	}
}
