package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/app"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/eventbus"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

func newReplayTestService(t *testing.T) (*app.Service, *store.Store, *eventbus.Hub) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	bus := eventbus.New()
	svc, err := app.NewService(app.ServiceOptions{
		Store:       st,
		Adapter:     gitadapter.New(gitadapter.AdapterConfig{}),
		Events:      bus,
		Harnesses:   harness.NewRegistry([]domain.HarnessProfile{{ID: "h1", Protocol: "cli"}}),
		DataDir:     t.TempDir(),
		UserHome:    t.TempDir(),
		ScratchRoot: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	return svc, st, bus
}

func readEventWithTimeout(t *testing.T, ch <-chan domain.LiveEvent, timeout time.Duration) (domain.LiveEvent, bool) {
	t.Helper()
	select {
	case ev, ok := <-ch:
		return ev, ok
	case <-time.After(timeout):
		t.Fatal("timed out waiting for live event")
		return domain.LiveEvent{}, false
	}
}

func TestSubscribeEventsSinceReplaysAndDeduplicates(t *testing.T) {
	ctx := t.Context()
	svc, st, bus := newReplayTestService(t)

	proj := domain.Project{
		ProjectID:     "p1",
		Name:          "demo",
		WorkspaceRoot: t.TempDir(),
		State:         domain.ProjectStateActive,
		CreatedAt:     1,
		UpdatedAt:     1,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	cursor, err := st.LatestEventSeq(ctx)
	if err != nil || cursor <= 0 {
		t.Fatalf("cursor = %d, err = %v", cursor, err)
	}

	// Persist three events after cursor.
	th1 := domain.Thread{
		ThreadID: "t1", ProjectID: "p1", Title: "first",
		EnvMode: domain.EnvModeLocal, RuntimeMode: domain.RuntimeModeAutoEdit,
		WorkspacePath: proj.WorkspaceRoot, State: domain.ThreadStateActive,
		CreatedAt: 2, UpdatedAt: 2,
	}
	if err := st.CreateThread(ctx, th1); err != nil {
		t.Fatal(err)
	}
	th1.Title = "first-updated"
	th1.UpdatedAt = 3
	if err := st.UpdateThread(ctx, th1); err != nil {
		t.Fatal(err)
	}
	th2 := domain.Thread{
		ThreadID: "t2", ProjectID: "p1", Title: "second",
		EnvMode: domain.EnvModeLocal, RuntimeMode: domain.RuntimeModeAutoEdit,
		WorkspacePath: proj.WorkspaceRoot, State: domain.ThreadStateActive,
		CreatedAt: 4, UpdatedAt: 4,
	}
	if err := st.CreateThread(ctx, th2); err != nil {
		t.Fatal(err)
	}
	afterMissed, err := st.LatestEventSeq(ctx)
	if err != nil || afterMissed != cursor+3 {
		t.Fatalf("afterMissed = %d, want %d (err=%v)", afterMissed, cursor+3, err)
	}

	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch, err := svc.SubscribeEventsSince(subCtx, cursor)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate an overlapping live change event with seq <= afterMissed, a
	// transient delta event (whose per-run seq=1 must NOT be deduplicated),
	// and a genuinely newer change persisted via Service.UpdateThread.
	bus.Publish(domain.LiveEvent{Kind: "change", Seq: afterMissed, ThreadID: "t2", EventType: "thread.created"})
	bus.Publish(domain.LiveEvent{Kind: "delta", Seq: 1, ThreadID: "t1", RunID: "r1", EventType: "run.text_delta", Delta: "hi"})
	newTitle := "first-live"
	if _, err := svc.UpdateThread(ctx, domain.UpdateThreadInput{ThreadID: "t1", Title: &newTitle}); err != nil {
		t.Fatal(err)
	}

	// 1-3: replayed events in ascending seq order.
	wantReplayed := []struct {
		seq       int64
		threadID  string
		eventType string
	}{
		{cursor + 1, "t1", "thread.created"},
		{cursor + 2, "t1", "thread.updated"},
		{cursor + 3, "t2", "thread.created"},
	}
	for i, want := range wantReplayed {
		ev, ok := readEventWithTimeout(t, ch, 2*time.Second)
		if !ok {
			t.Fatalf("channel closed early at replay %d", i)
		}
		if ev.Kind != "change" || ev.Seq != want.seq || ev.ThreadID != want.threadID || ev.EventType != want.eventType {
			t.Fatalf("replay[%d] = %+v, want %+v", i, ev, want)
		}
	}

	// 4: delta event with per-run Seq=1 must pass through untouched (duplicate change seq=afterMissed skipped).
	ev, ok := readEventWithTimeout(t, ch, 2*time.Second)
	if !ok || ev.Kind != "delta" || ev.Seq != 1 || ev.Delta != "hi" {
		t.Fatalf("got %+v (ok=%v), want delta seq=1", ev, ok)
	}

	// 5: newer live change event gets populated Seq = afterMissed + 1 via s.publish.
	ev, ok = readEventWithTimeout(t, ch, 2*time.Second)
	if !ok || ev.Kind != "change" || ev.Seq != afterMissed+1 || ev.ThreadID != "t1" || ev.EventType != "thread.updated" {
		t.Fatalf("got %+v (ok=%v), want live change seq=%d", ev, ok, afterMissed+1)
	}
}

func TestSubscribeEventsSinceReplayWindowExceeded(t *testing.T) {
	ctx := t.Context()
	svc, st, _ := newReplayTestService(t)

	proj := domain.Project{
		ProjectID: "p1", Name: "demo", WorkspaceRoot: t.TempDir(),
		State: domain.ProjectStateActive, CreatedAt: 1, UpdatedAt: 1,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	startSeq, err := st.LatestEventSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	th := domain.Thread{
		ThreadID: "t1", ProjectID: "p1", Title: "t",
		EnvMode: domain.EnvModeLocal, RuntimeMode: domain.RuntimeModeAutoEdit,
		WorkspacePath: proj.WorkspaceRoot, State: domain.ThreadStateActive,
		CreatedAt: 2, UpdatedAt: 2,
	}
	if err := st.CreateThread(ctx, th); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200+2; i++ {
		th.Title = fmt.Sprintf("t-%d", i)
		th.UpdatedAt = int64(3 + i)
		if err := st.UpdateThread(ctx, th); err != nil {
			t.Fatal(err)
		}
	}
	latestSeq, err := st.LatestEventSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}

	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch, err := svc.SubscribeEventsSince(subCtx, startSeq)
	if err != nil {
		t.Fatal(err)
	}

	ev, ok := readEventWithTimeout(t, ch, 2*time.Second)
	if !ok || ev.Kind != "reset" || ev.Seq != latestSeq || ev.Summary != "replay_window_exceeded" {
		t.Fatalf("got %+v (ok=%v), want reset replay_window_exceeded seq=%d", ev, ok, latestSeq)
	}

	// Subsequent live changes continue streaming after reset.
	nextTitle := "after-reset"
	if _, err := svc.UpdateThread(ctx, domain.UpdateThreadInput{ThreadID: "t1", Title: &nextTitle}); err != nil {
		t.Fatal(err)
	}
	ev, ok = readEventWithTimeout(t, ch, 2*time.Second)
	if !ok || ev.Kind != "change" || ev.Seq != latestSeq+1 || ev.ThreadID != "t1" {
		t.Fatalf("got %+v (ok=%v), want change seq=%d", ev, ok, latestSeq+1)
	}
}

func TestSubscribeEventsSinceCursorAhead(t *testing.T) {
	ctx := t.Context()
	svc, st, _ := newReplayTestService(t)

	// Case 1: empty DB (latestSeq == 0), client has since=10.
	subCtx1, cancel1 := context.WithCancel(ctx)
	ch1, err := svc.SubscribeEventsSince(subCtx1, 10)
	if err != nil {
		t.Fatal(err)
	}
	ev, ok := readEventWithTimeout(t, ch1, 2*time.Second)
	if !ok || ev.Kind != "reset" || ev.Seq != 0 || ev.Summary != "cursor_ahead" {
		t.Fatalf("empty DB cursor_ahead got %+v (ok=%v)", ev, ok)
	}
	cancel1()

	// Case 2: non-empty DB, client has since > latestSeq.
	proj := domain.Project{
		ProjectID: "p1", Name: "demo", WorkspaceRoot: t.TempDir(),
		State: domain.ProjectStateActive, CreatedAt: 1, UpdatedAt: 1,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	latestSeq, err := st.LatestEventSeq(ctx)
	if err != nil || latestSeq <= 0 {
		t.Fatalf("latestSeq = %d, err = %v", latestSeq, err)
	}

	subCtx2, cancel2 := context.WithCancel(ctx)
	defer cancel2()
	ch2, err := svc.SubscribeEventsSince(subCtx2, latestSeq+50)
	if err != nil {
		t.Fatal(err)
	}
	ev, ok = readEventWithTimeout(t, ch2, 2*time.Second)
	if !ok || ev.Kind != "reset" || ev.Seq != latestSeq || ev.Summary != "cursor_ahead" {
		t.Fatalf("non-empty DB cursor_ahead got %+v (ok=%v), want seq=%d", ev, ok, latestSeq)
	}
}

func TestSubscribeEventsSinceCancelClosesCleanly(t *testing.T) {
	ctx := t.Context()
	svc, st, _ := newReplayTestService(t)

	proj := domain.Project{
		ProjectID: "p1", Name: "demo", WorkspaceRoot: t.TempDir(),
		State: domain.ProjectStateActive, CreatedAt: 1, UpdatedAt: 1,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	startSeq, err := st.LatestEventSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	th := domain.Thread{
		ThreadID: "t1", ProjectID: "p1", Title: "t",
		EnvMode: domain.EnvModeLocal, RuntimeMode: domain.RuntimeModeAutoEdit,
		WorkspacePath: proj.WorkspaceRoot, State: domain.ThreadStateActive,
		CreatedAt: 2, UpdatedAt: 2,
	}
	if err := st.CreateThread(ctx, th); err != nil {
		t.Fatal(err)
	}
	// Create more missed events than the output channel buffer (64) so the replay
	// goroutine blocks on channel send until ctx is cancelled.
	for i := 0; i < 80; i++ {
		th.Title = fmt.Sprintf("t-%d", i)
		th.UpdatedAt = int64(3 + i)
		if err := st.UpdateThread(ctx, th); err != nil {
			t.Fatal(err)
		}
	}

	subCtx, cancel := context.WithCancel(ctx)
	ch, err := svc.SubscribeEventsSince(subCtx, startSeq)
	if err != nil {
		t.Fatal(err)
	}
	cancel()

	// Drain buffered events and ensure the channel closes promptly (proving the
	// replay goroutine exited without leaking).
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("replay channel did not close after context cancellation")
		}
	}
}
