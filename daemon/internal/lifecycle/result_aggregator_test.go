package lifecycle

import (
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/agents"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
)

func newTestBus(t *testing.T) *events.Bus {
	t.Helper()
	return events.NewBus(128)
}

func TestResultAggregator_AllChildrenComplete(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	// Register parent orchestrator agent.
	_ = reg.Register(&agents.AgentInstance{
		ID:        "parent-1",
		AdapterID: "orchestrator",
		Status:    agents.StatusBusy,
	})

	// Register two child sub-agents.
	_ = reg.Register(&agents.AgentInstance{
		ID:        "child-a",
		AdapterID: "codex",
		ParentID:  "parent-1",
		Status:    agents.StatusBusy,
	})
	reg.SetRunID("child-a", "run-child-a")

	_ = reg.Register(&agents.AgentInstance{
		ID:        "child-b",
		AdapterID: "claude-code",
		ParentID:  "parent-1",
		Status:    agents.StatusBusy,
	})
	reg.SetRunID("child-b", "run-child-b")

	ra := NewResultAggregator(bus, reg)
	stop := ra.Start()
	defer stop()

	// Subscribe to capture emitted events.
	subID, ch, _ := bus.Subscribe(0)
	defer bus.Unsubscribe(subID)

	// Drain replay events.
drainReplay:
	for {
		select {
		case <-ch:
		case <-time.After(10 * time.Millisecond):
			break drainReplay
		}
	}

	// First child completes — not all children done yet.
	bus.Publish("run.finished", map[string]any{"runId": "run-child-a"}, nil)

	// Second child completes — now all children are done.
	bus.Publish("run.finished", map[string]any{"runId": "run-child-b"}, nil)

	// Wait for sub_agents_complete event, skipping intermediate events.
	timeout := time.After(500 * time.Millisecond)
	for {
		select {
		case evt := <-ch:
			if evt.Type == "run.agent.sub_agents_complete" {
				payload, ok := evt.Payload.(map[string]any)
				if !ok {
					t.Fatal("payload is not a map")
				}
				if payload["parentId"] != "parent-1" {
					t.Fatalf("parentId = %q, want parent-1", payload["parentId"])
				}
				if payload["allComplete"] != true {
					t.Fatal("allComplete should be true")
				}
				return // success
			}
		case <-timeout:
			t.Fatal("timed out waiting for sub_agents_complete")
		}
	}
}

func TestResultAggregator_FailedChildCompletes(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	_ = reg.Register(&agents.AgentInstance{
		ID:        "parent-2",
		AdapterID: "orchestrator",
		Status:    agents.StatusBusy,
	})
	_ = reg.Register(&agents.AgentInstance{
		ID:        "child-x",
		AdapterID: "codex",
		ParentID:  "parent-2",
		Status:    agents.StatusBusy,
	})
	reg.SetRunID("child-x", "run-child-x")

	ra := NewResultAggregator(bus, reg)
	stop := ra.Start()
	defer stop()

	subID, ch, _ := bus.Subscribe(0)
	defer bus.Unsubscribe(subID)

	// Drain replay.
drainReplay2:
	for {
		select {
		case <-ch:
		case <-time.After(10 * time.Millisecond):
			break drainReplay2
		}
	}

	// Child fails — only child, so all should be complete.
	bus.Publish("run.failed", map[string]any{"runId": "run-child-x"}, nil)

	timeout := time.After(500 * time.Millisecond)
	for {
		select {
		case evt := <-ch:
			if evt.Type == "run.agent.sub_agents_complete" {
				return
			}
		case <-timeout:
			t.Fatal("timed out waiting for sub_agents_complete after failed child")
		}
	}
}

func TestResultAggregator_CancelledChildCompletes(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	_ = reg.Register(&agents.AgentInstance{
		ID:        "parent-3",
		AdapterID: "orchestrator",
		Status:    agents.StatusBusy,
	})
	_ = reg.Register(&agents.AgentInstance{
		ID:        "child-c",
		AdapterID: "opencode",
		ParentID:  "parent-3",
		Status:    agents.StatusBusy,
	})
	reg.SetRunID("child-c", "run-child-c")

	ra := NewResultAggregator(bus, reg)
	stop := ra.Start()
	defer stop()

	subID, ch, _ := bus.Subscribe(0)
	defer bus.Unsubscribe(subID)

drainReplay3:
	for {
		select {
		case <-ch:
		case <-time.After(10 * time.Millisecond):
			break drainReplay3
		}
	}

	bus.Publish("run.cancelled", map[string]any{"runId": "run-child-c"}, nil)

	timeout := time.After(500 * time.Millisecond)
	for {
		select {
		case evt := <-ch:
			if evt.Type == "run.agent.sub_agents_complete" {
				return
			}
		case <-timeout:
			t.Fatal("timed out waiting for sub_agents_complete")
		}
	}
}

func TestResultAggregator_IgnoresNonSubAgent(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	// Register a top-level agent (no parent).
	_ = reg.Register(&agents.AgentInstance{
		ID:        "top-level",
		AdapterID: "claude-code",
		ParentID:  "",
		Status:    agents.StatusBusy,
	})
	reg.SetRunID("top-level", "run-top-level")

	ra := NewResultAggregator(bus, reg)
	stop := ra.Start()
	defer stop()

	subID, ch, _ := bus.Subscribe(0)
	defer bus.Unsubscribe(subID)

drainReplay4:
	for {
		select {
		case <-ch:
		case <-time.After(10 * time.Millisecond):
			break drainReplay4
		}
	}

	bus.Publish("run.finished", map[string]any{"runId": "run-top-level"}, nil)

	// No sub_agents_complete should be emitted for non-sub-agent.
	select {
	case evt := <-ch:
		if evt.Type == "run.agent.sub_agents_complete" {
			t.Fatal("sub_agents_complete emitted for non-sub-agent run")
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func TestResultAggregator_DuplicateEventIgnored(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	_ = reg.Register(&agents.AgentInstance{
		ID:        "parent-5",
		AdapterID: "orchestrator",
		Status:    agents.StatusBusy,
	})
	_ = reg.Register(&agents.AgentInstance{
		ID:        "child-dup",
		AdapterID: "codex",
		ParentID:  "parent-5",
		Status:    agents.StatusBusy,
	})
	reg.SetRunID("child-dup", "run-dup")

	ra := NewResultAggregator(bus, reg)
	stop := ra.Start()
	defer stop()

	subID, ch, _ := bus.Subscribe(0)
	defer bus.Unsubscribe(subID)

drainReplay5:
	for {
		select {
		case <-ch:
		case <-time.After(10 * time.Millisecond):
			break drainReplay5
		}
	}

	// First completion.
	bus.Publish("run.finished", map[string]any{"runId": "run-dup"}, nil)

	// Should receive one sub_agents_complete.
	timeout1 := time.After(500 * time.Millisecond)
waitFirst:
	for {
		select {
		case evt := <-ch:
			if evt.Type == "run.agent.sub_agents_complete" {
				break waitFirst
			}
		case <-timeout1:
			t.Fatal("timed out waiting for first sub_agents_complete")
		}
	}

	// Duplicate completion for same run — should be ignored.
	bus.Publish("run.finished", map[string]any{"runId": "run-dup"}, nil)

	// No second sub_agents_complete should be emitted.
	select {
	case evt := <-ch:
		if evt.Type == "run.agent.sub_agents_complete" {
			t.Fatal("duplicate sub_agents_complete emitted for already-processed run")
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func TestResultAggregator_ExtractRunID(t *testing.T) {
	// Scope takes priority.
	evt := events.EventEnvelope{
		Scope:   map[string]any{"runId": "from-scope"},
		Payload: map[string]any{"runId": "from-payload"},
	}
	if got := extractRunID(evt); got != "from-scope" {
		t.Fatalf("extractRunID = %q, want from-scope", got)
	}

	// Falls back to payload.
	evt2 := events.EventEnvelope{
		Payload: map[string]any{"runId": "from-payload"},
	}
	if got := extractRunID(evt2); got != "from-payload" {
		t.Fatalf("extractRunID = %q, want from-payload", got)
	}

	// Empty event.
	if got := extractRunID(events.EventEnvelope{}); got != "" {
		t.Fatalf("extractRunID = %q, want empty", got)
	}
}

func TestResultAggregator_IsTerminalStatus(t *testing.T) {
	if !isTerminalStatus(agents.StatusCompleted) {
		t.Fatal("completed should be terminal")
	}
	if !isTerminalStatus(agents.StatusError) {
		t.Fatal("error should be terminal")
	}
	if !isTerminalStatus(agents.StatusDisconnected) {
		t.Fatal("disconnected should be terminal")
	}
	if isTerminalStatus(agents.StatusBusy) {
		t.Fatal("busy should not be terminal")
	}
	if isTerminalStatus(agents.StatusIdle) {
		t.Fatal("idle should not be terminal")
	}
}

func TestResultAggregator_NoChildrenNoEvent(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	_ = reg.Register(&agents.AgentInstance{
		ID:        "parent-empty",
		AdapterID: "orchestrator",
		Status:    agents.StatusBusy,
	})

	ra := NewResultAggregator(bus, reg)
	stop := ra.Start()
	defer stop()

	subID, ch, _ := bus.Subscribe(0)
	defer bus.Unsubscribe(subID)

	// Publish an event for a run that maps to a parent with no children.
	// The parent agent exists but has no run ID mapping, so FindByRunID returns nil.
	bus.Publish("run.finished", map[string]any{"runId": "nonexistent-run"}, nil)

	select {
	case evt := <-ch:
		if evt.Type == "run.agent.sub_agents_complete" {
			t.Fatal("sub_agents_complete emitted for unmapped run")
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func TestResultAggregator_RecordSubAgentSpawnKeyDomain(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	// Parent agent instance ID differs from its run ID, mirroring production
	// where the orchestrator parent run ID != parent agent instance ID.
	_ = reg.Register(&agents.AgentInstance{
		ID:        "parent-agent-id",
		AdapterID: "orchestrator",
		Status:    agents.StatusBusy,
	})
	reg.SetRunID("parent-agent-id", "parent-run-id")

	collector := NewSubAgentResultCollector(time.Minute)
	ra := NewResultAggregator(bus, reg).WithCollector(collector)

	ra.RecordSubAgentSpawn("parent-run-id")

	// The collector key must be the parent RUN ID (the same domain used by
	// StoreSubAgentResult / checkAllChildrenComplete), not the parent agent
	// instance ID.
	if _, ok := collector.firstSpawn["parent-run-id"]; !ok {
		t.Fatal("RecordSubAgentSpawn did not record under parent run ID")
	}
	if _, ok := collector.firstSpawn["parent-agent-id"]; ok {
		t.Fatal("RecordSubAgentSpawn recorded under parent agent instance ID, want parent run ID")
	}
}

func TestResultAggregator_GapReconcilesTerminalChildren(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	_ = reg.Register(&agents.AgentInstance{
		ID:        "parent-gap",
		AdapterID: "orchestrator",
		Status:    agents.StatusBusy,
	})
	// Child already reached terminal state via the direct sendSubAgentResult
	// path; only its run.finished event was dropped (gap).
	_ = reg.Register(&agents.AgentInstance{
		ID:        "child-gap",
		AdapterID: "codex",
		ParentID:  "parent-gap",
		RunID:     "run-child-gap",
		Status:    agents.StatusCompleted,
	})

	collector := NewSubAgentResultCollector(time.Minute)
	ra := NewResultAggregator(bus, reg).WithCollector(collector)
	stop := ra.Start()
	defer stop()

	subID, ch, _ := bus.Subscribe(0)
	defer bus.Unsubscribe(subID)

drainGap:
	for {
		select {
		case <-ch:
		case <-time.After(10 * time.Millisecond):
			break drainGap
		}
	}

	bus.Publish(events.GapEventType, map[string]any{}, &events.GapPayload{
		FirstDroppedSeq: 1,
		LastDroppedSeq:  5,
		DroppedCount:    5,
	})

	timeout := time.After(500 * time.Millisecond)
	for {
		select {
		case evt := <-ch:
			if evt.Type != "run.agent.sub_agents_complete" {
				continue
			}
			payload, ok := evt.Payload.(*SubAgentAggregatedResult)
			if !ok {
				t.Fatalf("payload type = %T, want *SubAgentAggregatedResult", evt.Payload)
			}
			if payload.ParentID != "parent-gap" {
				t.Fatalf("parentId = %q, want parent-gap", payload.ParentID)
			}
			return
		case <-timeout:
			t.Fatal("timed out waiting for sub_agents_complete after gap")
		}
	}
}

func TestResultAggregator_ParentsWithChildren(t *testing.T) {
	bus := newTestBus(t)
	reg := agents.NewRegistry()

	_ = reg.Register(&agents.AgentInstance{ID: "p1", AdapterID: "orchestrator"})
	_ = reg.Register(&agents.AgentInstance{ID: "p2", AdapterID: "orchestrator"})
	_ = reg.Register(&agents.AgentInstance{ID: "c1", AdapterID: "codex", ParentID: "p1", RunID: "r1"})
	_ = reg.Register(&agents.AgentInstance{ID: "c2", AdapterID: "codex", ParentID: "p1", RunID: "r2"})
	_ = reg.Register(&agents.AgentInstance{ID: "c3", AdapterID: "codex", ParentID: "p2", RunID: "r3"})
	// Top-level instance with no parent must not appear as a parent.
	_ = reg.Register(&agents.AgentInstance{ID: "top", AdapterID: "codex", ParentID: "", RunID: "r4"})

	ra := NewResultAggregator(bus, reg)
	got := ra.parentsWithChildren()
	if len(got) != 2 {
		t.Fatalf("parentsWithChildren = %#v, want exactly 2 unique parents", got)
	}
	gotSet := map[string]bool{}
	for _, p := range got {
		gotSet[p] = true
	}
	if !gotSet["p1"] || !gotSet["p2"] {
		t.Fatalf("parentsWithChildren = %#v, want p1 and p2", got)
	}
}
