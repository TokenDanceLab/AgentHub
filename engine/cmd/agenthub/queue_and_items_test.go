package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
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

func (d *scriptedDriver) turnCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.turns)
}

func (d *scriptedDriver) instructions() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.turns...)
}

func newQueueTestServer(t *testing.T, drv *scriptedDriver) (*engineService, *server.Server) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"))
	requireOK(t, err)
	t.Cleanup(func() { _ = st.Close() })
	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:           []string{dir},
		DefaultWorktreeRoot: filepath.Join(dir, "wt"),
		SnapshotRoot:        filepath.Join(dir, "snap"),
	})
	profile := domain.HarnessProfile{ID: "script", DisplayName: "Script", Protocol: "scripted", Executable: "script"}
	svc, err := newEngineService(engineServiceOptions{
		Store:        st,
		Adapter:      adapter,
		Profiles:     []domain.HarnessProfile{profile},
		ExtraDrivers: []domain.HarnessDriver{drv},
		ScratchRoot:  filepath.Join(dir, "workspace"),
	})
	requireOK(t, err)
	t.Cleanup(svc.Shutdown)
	srv, err := server.New(svc, server.Options{Addr: "127.0.0.1:0"})
	requireOK(t, err)
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	return svc, srv
}

func waitForCompletedRuns(t *testing.T, svc *engineService, threadID string, want int) domain.ThreadDetail {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var detail domain.ThreadDetail
	for time.Now().Before(deadline) {
		snap, err := svc.GetSnapshot(t.Context(), threadID)
		if err == nil && snap.Selected != nil && len(snap.Selected.Runs) == want {
			detail = *snap.Selected
			completed := true
			for _, run := range detail.Runs {
				if run.State != domain.RunStateCompleted {
					completed = false
				}
			}
			if completed {
				return detail
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d completed runs: %+v", want, detail)
	return domain.ThreadDetail{}
}

func postDispatch(addr, token, path string) (int, error) {
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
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

func TestDispatchQueuedTurnEndpointStartsRunAndRemovesItem(t *testing.T) {
	drv := &scriptedDriver{}
	svc, srv := newQueueTestServer(t, drv)
	ctx := t.Context()
	thread, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{Title: "Manual dispatch"})
	requireOK(t, err)
	queued, err := svc.EnqueueTurn(ctx, domain.EnqueueTurnInput{
		ThreadID:    thread.ThreadID,
		HarnessID:   "script",
		Instruction: "queued follow-up",
	})
	requireOK(t, err)

	status, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads/"+thread.ThreadID+"/queue/"+queued.QueueID+"/dispatch", nil)
	if status != http.StatusCreated {
		t.Fatalf("dispatch HTTP %d: %s", status, raw)
	}
	var run domain.Run
	requireOK(t, json.Unmarshal(raw, &run))
	if run.ThreadID != thread.ThreadID || run.HarnessID != "script" || run.Instruction != "queued follow-up" {
		t.Fatalf("dispatched run = %+v", run)
	}

	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads/"+thread.ThreadID+"/queue/"+queued.QueueID+"/dispatch", nil)
	if status != http.StatusNotFound {
		t.Fatalf("second dispatch HTTP %d: %s", status, raw)
	}

	detail := waitForCompletedRuns(t, svc, thread.ThreadID, 1)
	if len(detail.Runs) != 1 || detail.Runs[0].RunID != run.RunID || detail.Runs[0].State != domain.RunStateCompleted || len(detail.Queue) != 0 {
		t.Fatalf("thread after dispatch = %+v", detail)
	}
	if got := drv.instructions(); !slices.Equal(got, []string{"queued follow-up"}) {
		t.Fatalf("driver turns = %v", got)
	}
}

func TestDispatchQueuedTurnConcurrentDoubleDispatchStartsOneRun(t *testing.T) {
	drv := &scriptedDriver{}
	svc, srv := newQueueTestServer(t, drv)
	ctx := t.Context()
	thread, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{Title: "Concurrent dispatch"})
	requireOK(t, err)
	queued, err := svc.EnqueueTurn(ctx, domain.EnqueueTurnInput{
		ThreadID:    thread.ThreadID,
		HarnessID:   "script",
		Instruction: "only once",
	})
	requireOK(t, err)

	path := "/api/v1/threads/" + thread.ThreadID + "/queue/" + queued.QueueID + "/dispatch"
	statuses := make(chan int, 2)
	errs := make(chan error, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			status, err := postDispatch(srv.Addr(), srv.BearerToken(), path)
			if err != nil {
				errs <- err
				return
			}
			statuses <- status
		}()
	}
	close(start)
	wg.Wait()
	close(statuses)
	close(errs)
	for err := range errs {
		t.Fatalf("dispatch request failed: %v", err)
	}
	created, rejected := 0, 0
	for status := range statuses {
		switch status {
		case http.StatusCreated:
			created++
		case http.StatusNotFound, http.StatusConflict:
			rejected++
		default:
			t.Fatalf("unexpected dispatch status %d", status)
		}
	}
	if created != 1 || rejected != 1 {
		t.Fatalf("concurrent dispatch created=%d rejected=%d", created, rejected)
	}

	detail := waitForCompletedRuns(t, svc, thread.ThreadID, 1)
	if len(detail.Runs) != 1 || detail.Runs[0].Instruction != "only once" || len(detail.Queue) != 0 {
		t.Fatalf("thread after concurrent dispatch = %+v", detail)
	}
	if got := drv.instructions(); !slices.Equal(got, []string{"only once"}) {
		t.Fatalf("driver turns = %v", got)
	}
}

func TestDispatchQueuedTurnWhileBusyReturnsConflictAndKeepsFIFO(t *testing.T) {
	drv := &scriptedDriver{blockCh: make(chan struct{})}
	svc, srv := newQueueTestServer(t, drv)
	ctx := t.Context()
	thread, firstRun, err := svc.CreateThread(ctx, domain.CreateThreadInput{
		Title:       "Busy dispatch",
		StartRun:    true,
		HarnessID:   "script",
		Instruction: "active turn",
	})
	requireOK(t, err)
	if firstRun == nil {
		t.Fatal("expected initial run")
	}
	q1, err := svc.EnqueueTurn(ctx, domain.EnqueueTurnInput{
		ThreadID:    thread.ThreadID,
		HarnessID:   "script",
		Instruction: "first queued",
	})
	requireOK(t, err)
	q2, err := svc.EnqueueTurn(ctx, domain.EnqueueTurnInput{
		ThreadID:    thread.ThreadID,
		HarnessID:   "script",
		Instruction: "second queued",
	})
	requireOK(t, err)

	status, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads/"+thread.ThreadID+"/queue/"+q2.QueueID+"/dispatch", nil)
	if status != http.StatusConflict {
		t.Fatalf("busy dispatch HTTP %d: %s", status, raw)
	}
	if !strings.Contains(string(raw), string(domain.ErrCodeThreadBusy)) {
		t.Fatalf("busy dispatch body = %s", raw)
	}
	busy, err := svc.GetThreadDetail(ctx, thread.ThreadID)
	requireOK(t, err)
	if len(busy.Queue) != 2 || busy.Queue[0].QueueID != q1.QueueID || busy.Queue[0].Position != q1.Position ||
		busy.Queue[1].QueueID != q2.QueueID || busy.Queue[1].Position != q2.Position {
		t.Fatalf("queue after rejected dispatch = %+v", busy.Queue)
	}
	if drv.turnCount() != 1 {
		t.Fatalf("driver turns while busy = %d, want 1", drv.turnCount())
	}

	close(drv.blockCh)
	detail := waitForCompletedRuns(t, svc, thread.ThreadID, 3)
	if len(detail.Queue) != 0 {
		t.Fatalf("queue after auto-dispatch = %+v", detail.Queue)
	}
	if got := drv.instructions(); !slices.Equal(got, []string{"active turn", "first queued", "second queued"}) {
		t.Fatalf("auto-dispatch order = %v", got)
	}
}
