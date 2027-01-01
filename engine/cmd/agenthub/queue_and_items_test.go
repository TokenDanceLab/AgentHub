package main

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type scriptedDriver struct {
	mu      sync.Mutex
	turns   []string
	blockCh chan struct{}
}

func (*scriptedDriver) Protocol() string { return "scripted" }
func (*scriptedDriver) Probe(_ context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{HarnessID: p.ID, Protocol: "scripted", Available: true}, nil
}
func (*scriptedDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }
func (d *scriptedDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	d.mu.Lock()
	d.turns = append(d.turns, req.Instruction)
	turnNum := len(d.turns)
	block := d.blockCh
	d.mu.Unlock()

	_ = sink.Emit(ctx, domain.TurnEvent{Kind: "thinking", Delta: "Inspecting workspace"})
	_ = sink.Emit(ctx, domain.TurnEvent{Kind: "tool_call", CallID: "c1", ToolKind: domain.ToolKindRead, Summary: "Read main.go", Paths: []string{"main.go"}, Status: domain.ToolStatusRunning})
	_ = sink.Emit(ctx, domain.TurnEvent{Kind: "tool_update", CallID: "c1", ToolKind: domain.ToolKindRead, Summary: "Read main.go", Paths: []string{"main.go"}, Status: domain.ToolStatusRunning})
	_ = sink.Emit(ctx, domain.TurnEvent{Kind: "tool_result", CallID: "c1", ToolKind: domain.ToolKindRead, Summary: "completed", OutputPreview: "package main", Status: domain.ToolStatusCompleted})
	_ = sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "Done: " + req.Instruction})

	if turnNum == 1 && block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return domain.TurnResult{Quiescent: true}, ctx.Err()
		}
	}
	return domain.TurnResult{Quiescent: true, StopReason: "end_turn"}, nil
}

func TestStructuredRunItemsAndQueueAutoDispatch(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	workDir := filepath.Join(dir, "workspace")
	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:           []string{dir},
		DefaultWorktreeRoot: filepath.Join(dir, "wt"),
		SnapshotRoot:        filepath.Join(dir, "snap"),
	})
	drv := &scriptedDriver{blockCh: make(chan struct{})}
	profile := domain.HarnessProfile{ID: "script", DisplayName: "Script", Protocol: "scripted", Executable: "script"}
	svc, err := newEngineService(engineServiceOptions{
		Store:        st,
		Adapter:      adapter,
		Profiles:     []domain.HarnessProfile{profile},
		ExtraDrivers: []domain.HarnessDriver{drv},
		ScratchRoot:  workDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)

	ctx := t.Context()
	thread, firstRun, err := svc.CreateThread(ctx, domain.CreateThreadInput{
		Title:       "Queue test",
		StartRun:    true,
		HarnessID:   "script",
		Instruction: "first turn",
	})
	if err != nil || firstRun == nil {
		t.Fatalf("CreateThread failed: %v", err)
	}

	q1, err := svc.EnqueueTurn(ctx, domain.EnqueueTurnInput{
		ThreadID:    thread.ThreadID,
		HarnessID:   "script",
		Instruction: "second turn draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	updatedText := "second turn edited"
	q1, err = svc.UpdateQueuedTurn(ctx, domain.UpdateQueuedTurnInput{
		ThreadID:    thread.ThreadID,
		QueueID:     q1.QueueID,
		Instruction: &updatedText,
	})
	if err != nil || q1.Instruction != updatedText {
		t.Fatalf("UpdateQueuedTurn failed: %+v %v", q1, err)
	}
	q2, err := svc.EnqueueTurn(ctx, domain.EnqueueTurnInput{
		ThreadID:    thread.ThreadID,
		HarnessID:   "script",
		Instruction: "will be deleted",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteQueuedTurn(ctx, thread.ThreadID, q2.QueueID); err != nil {
		t.Fatal(err)
	}

	snap, err := svc.GetSnapshot(ctx, thread.ThreadID)
	if err != nil || snap.Selected == nil || len(snap.Selected.Queue) != 1 || snap.Selected.Queue[0].Instruction != updatedText {
		t.Fatalf("expected 1 queued turn in snapshot, got %+v err=%v", snap.Selected, err)
	}

	close(drv.blockCh)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap, err = svc.GetSnapshot(ctx, thread.ThreadID)
		if err == nil && snap.Selected != nil && len(snap.Selected.Runs) == 2 &&
			snap.Selected.Runs[1].State == domain.RunStateCompleted && len(snap.Selected.Queue) == 0 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if snap.Selected == nil || len(snap.Selected.Runs) != 2 || snap.Selected.Runs[1].State != domain.RunStateCompleted {
		t.Fatalf("expected queued turn to auto-dispatch and complete, got runs=%+v queue=%+v", snap.Selected.Runs, snap.Selected.Queue)
	}

	page, err := svc.GetRunOutput(ctx, firstRun.RunID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 3 {
		t.Fatalf("expected 3 structured items (reasoning, single upserted tool, message), got %d: %+v", len(page.Items), page.Items)
	}
	if page.Items[0].Kind != domain.RunItemKindReasoning ||
		page.Items[1].Kind != domain.RunItemKindTool ||
		page.Items[1].Status != domain.ToolStatusCompleted ||
		page.Items[1].OutputPreview != "package main" ||
		page.Items[2].Kind != domain.RunItemKindMessage {
		t.Fatalf("unexpected structured items: %+v", page.Items)
	}

	_, err = svc.UpdateEnvironmentSettings(ctx, domain.EnvironmentSettingsPatch{
		DefaultEnvMode:     new(domain.EnvModeLocal),
		DefaultRuntimeMode: new(domain.RuntimeModeAutoEdit),
		BranchPrefix:       new("agenthub/"),
		CustomHarnesses: &[]domain.HarnessProfile{
			{ID: "my-custom", DisplayName: "My Custom", Protocol: "acp", Executable: "custom-agent", Args: []string{"acp"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	profiles, _ := svc.ListHarnesses(ctx)
	foundCustom := false
	for _, p := range profiles {
		if p.ID == "my-custom" && p.Custom {
			foundCustom = true
		}
	}
	if !foundCustom {
		t.Fatalf("expected hot-reloaded custom harness in registry, got %+v", profiles)
	}
}
