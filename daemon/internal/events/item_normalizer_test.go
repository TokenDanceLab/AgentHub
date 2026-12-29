package events_test

import (
	"slices"
	"testing"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/orchestration"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/surfacing"
	"github.com/stretchr/testify/require"
)

func TestNormalizeEvent(t *testing.T) {
	for _, tc := range []struct {
		typ, status, kind, phase string
	}{
		{"run.queued", "queued", "status", "started"},
		{"run.started", "running", "status", "started"},
		{orchestration.BusEventTextDelta, "", "message", "delta"},
		{orchestration.BusEventTextBlock, "", "message", "completed"},
		{orchestration.BusEventThinking, "started", "reasoning", "started"},
		{orchestration.BusEventThinking, "", "reasoning", "delta"},
		{orchestration.BusEventThinking, "delta", "reasoning", "delta"},
		{orchestration.BusEventThinking, "completed", "reasoning", "completed"},
		{orchestration.BusEventToolCall, "pending", "tool", "started"},
		{orchestration.BusEventMCPToolCall, "", "tool", "started"},
		{orchestration.BusEventToolCall, "blocked", "tool", "completed"},
		{orchestration.BusEventToolResult, "failed", "tool", "completed"},
		{orchestration.BusEventToolRejected, "", "tool", "completed"},
		{orchestration.BusEventFileChange, "", "file_change", "completed"},
		{surfacing.BusEventSurfacedDiff, "", "file_change", "completed"},
		{"artifact.created", "", "artifact", "completed"},
		{surfacing.BusEventSurfacedArtifact, "", "artifact", "completed"},
		{surfacing.BusEventSurfacedDeploy, "ready", "artifact", "completed"},
		{surfacing.BusEventSurfacedPreview, "ready", "artifact", "completed"},
		{orchestration.BusEventPermissionRequested, "", "approval", "started"},
		{orchestration.BusEventPermissionDecided, "", "approval", "completed"},
		{orchestration.BusEventPlanProposed, "", "approval", "started"},
		{orchestration.BusEventPlanApproved, "", "approval", "completed"},
		{orchestration.BusEventPlanRejected, "", "approval", "completed"},
		{orchestration.BusEventStatusChange, "running", "status", "delta"},
		{orchestration.BusEventResult, "", "status", "completed"},
		{"run.finished", "completed", "status", "completed"},
		{"run.failed", "failed", "status", "completed"},
		{"run.cancelled", "cancelled", "status", "completed"},
	} {
		t.Run(tc.typ+"/"+tc.status, func(t *testing.T) {
			ev := events.EventEnvelope{Seq: 17, SentAt: "2026-12-29T01:02:03Z", Type: tc.typ,
				Scope:   map[string]any{"threadId": "thread", "runId": "run"},
				Payload: map[string]any{"status": tc.status, "content": "  \n", "runId": "spoofed", "threadId": "spoofed"},
			}
			got, ok := events.NormalizeEvent(ev)
			require.True(t, ok)
			require.NotEmpty(t, got.ItemID)
			require.Equal(t, events.ItemEvent{ThreadID: "thread", TurnID: "run", ItemID: got.ItemID, Kind: tc.kind, Phase: tc.phase, Seq: 17, Timestamp: ev.SentAt, Payload: ev.Payload}, got)
		})
	}
}

func TestNormalizeEventFiltersNoise(t *testing.T) {
	for _, typ := range []string{events.GapEventType, "run.agent.future", "run.output.batch", "run.checkpoint", orchestration.BusEventContextUsage, orchestration.BusEventSessionMetrics, orchestration.BusEventAPIRetry, orchestration.BusEventCLIInvocationPlan} {
		_, ok := events.NormalizeEvent(events.EventEnvelope{Type: typ, Scope: map[string]any{"runId": "run"}})
		require.False(t, ok, typ)
	}
	_, ok := events.NormalizeEvent(events.EventEnvelope{Type: "run.started", Scope: map[string]any{"runId": 42}})
	require.False(t, ok)
	require.Equal(t, []events.ItemEvent{}, events.NormalizeEvents(nil))
	got, ok := events.NormalizeEvent(events.EventEnvelope{Type: "run.agent.text_delta", Payload: map[string]any{"runId": "run", "threadId": "thread", "itemId": "explicit"}})
	require.True(t, ok)
	require.Equal(t, "run", got.TurnID)
	require.Equal(t, "thread", got.ThreadID)
	require.Equal(t, "explicit", got.ItemID)
}

func TestNormalizeEventsFoldsInterleavedStreams(t *testing.T) {
	frame := func(seq int64, run, typ string, payload map[string]any) events.EventEnvelope {
		return events.EventEnvelope{Seq: seq, Type: "run.agent." + typ, Scope: map[string]any{"runId": run, "threadId": "thread"}, Payload: payload}
	}
	frames := []events.EventEnvelope{
		frame(1, "a", "thinking", map[string]any{"status": "started"}),
		frame(2, "a", "thinking", map[string]any{"content": "reason"}),
		frame(3, "a", "text_delta", map[string]any{"content": "a"}),
		frame(4, "b", "text_delta", map[string]any{"content": "b"}),
		frame(5, "a", "context_usage", nil),
		frame(6, "a", "text_delta", map[string]any{"content": " "}),
		frame(7, "a", "text_block", map[string]any{"content": "a "}),
		frame(8, "a", "text_block", map[string]any{"content": "next"}),
		frame(9, "a", "tool_call", map[string]any{"tool_call_id": "one"}),
		frame(10, "a", "tool_call", map[string]any{"callId": "two"}),
		frame(11, "a", "tool_call", map[string]any{"tool_call_id": "one", "status": "in_progress"}),
		frame(12, "a", "tool_result", map[string]any{"tool_call_id": "one"}),
		frame(13, "a", "tool_result", map[string]any{"callId": "two"}),
	}
	want := events.NormalizeEvents(frames)
	slices.Reverse(frames)
	got := events.NormalizeEvents(frames)
	require.Equal(t, want, got)
	require.Equal(t, int64(13), frames[0].Seq)
	require.Len(t, got, 12)
	for i, seq := range []int64{1, 2, 3, 4, 6, 7, 8, 9, 10, 11, 12, 13} {
		require.Equal(t, seq, got[i].Seq)
	}
	require.Equal(t, got[0].ItemID, got[1].ItemID)
	require.NotEqual(t, got[2].ItemID, got[3].ItemID)
	require.Equal(t, got[2].ItemID, got[4].ItemID)
	require.Equal(t, got[2].ItemID, got[5].ItemID)
	require.NotEqual(t, got[5].ItemID, got[6].ItemID)
	require.Equal(t, got[7].ItemID, got[9].ItemID)
	require.Equal(t, "delta", got[9].Phase)
	require.Equal(t, got[7].ItemID, got[10].ItemID)
	require.Equal(t, got[8].ItemID, got[11].ItemID)
	require.NotEqual(t, got[7].ItemID, got[8].ItemID)
}

func TestNormalizeEventDomainIdentities(t *testing.T) {
	for _, tc := range []struct{ first, last, key string }{
		{"run.agent.permission_requested", "run.agent.permission_decided", "requestId"},
		{"run.agent.plan_proposed", "run.agent.plan_rejected", "planId"},
		{"run.agent.surfaced_artifact", "run.agent.surfaced_preview", "artifactId"},
		{"run.agent.surfaced_diff", "run.agent.file_change", "path"},
		{"run.agent.text_delta", "run.agent.text_block", "messageId"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			normalize := func(typ, id, evID string) string {
				item, ok := events.NormalizeEvent(events.EventEnvelope{ID: evID, Type: typ, Scope: map[string]any{"runId": "run"}, Payload: map[string]any{tc.key: id}})
				require.True(t, ok)
				return item.ItemID
			}
			a := normalize(tc.first, "a", "evt1")
			require.Equal(t, a, normalize(tc.last, "a", "evt2"))
			require.NotEqual(t, a, normalize(tc.first, "b", "evt3"))
		})
	}
}
