package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

// The driver reports the session handed to it so this test exercises the
// workbench's choice across different works, harnesses and engine lifetimes.
type sessionDriver struct {
	domain.HarnessDriver
	turn     chan context.Context
	notified bool
}

func (*sessionDriver) Protocol() string { return "sessions" }
func (d *sessionDriver) Cancel(context.Context, domain.RunIdentity) error {
	select {
	case turn := <-d.turn:
		d.notified = turn.Err() == nil
	default:
	}
	return nil
}

func (d *sessionDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	if req.Instruction == "launcher unavailable" {
		return domain.TurnResult{Quiescent: true}, domain.NewError(domain.ErrCodeHarnessUnavailable, "missing executable")
	}
	result := domain.TurnResult{Quiescent: true, SessionResume: req.Instruction != "unsupported", SessionID: req.Owner.RunID}
	if req.Instruction == "cancel" {
		d.turn <- ctx
	}
	if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "loaded=" + req.ResumeSessionID}); err != nil {
		return result, err
	}
	switch req.Instruction {
	case "cancel":
		<-ctx.Done()
		return result, ctx.Err()
	case "fail":
		return result, errors.New("turn failed")
	}
	return result, nil
}

func TestContinuationAndReplayAfterRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	root, data := initTempGitRepo(t), t.TempDir()
	driver := &sessionDriver{turn: make(chan context.Context, 1)}
	open := func() (*engineService, *store.Store) {
		t.Helper()
		st, err := store.Open(data)
		requireOK(t, err)
		t.Cleanup(func() { _ = st.Close() })
		caps := domain.HarnessCapabilities{SessionResume: true}
		svc, err := newEngineService(engineServiceOptions{Store: st,
			Adapter: gitadapter.New(gitadapter.AdapterConfig{Allowlist: []string{root}, SnapshotRoot: filepath.Join(data, "snapshots")}),
			Profiles: []domain.HarnessProfile{
				{ID: "one", Protocol: "sessions", Capabilities: caps},
				{ID: "two", Protocol: "sessions", Capabilities: caps},
			},
			ExtraDrivers: []domain.HarnessDriver{driver},
		})
		requireOK(t, err)
		t.Cleanup(svc.Shutdown)
		return svc, st
	}
	svc, st := open()
	repo, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: root})
	requireOK(t, err)
	w, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{ProjectID: repo.ProjectID, Title: "First", EnvMode: domain.EnvModeWorktree})
	requireOK(t, err)
	other, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{ProjectID: repo.ProjectID, Title: "Second", EnvMode: domain.EnvModeWorktree})
	requireOK(t, err)
	turn := func(id, instruction string, resume bool, want domain.RunState) string {
		t.Helper()
		sub, stop := context.WithCancel(ctx)
		defer stop()
		events, err := svc.SubscribeEvents(sub)
		requireOK(t, err)
		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: w.ThreadID, HarnessID: id, Instruction: instruction, ResumeSession: resume})
		requireOK(t, err)
		for ev := range events {
			if ev.RunID != run.RunID {
				continue
			}
			if ev.Kind == "delta" && want == domain.RunStateCancelled {
				requireOK(t, svc.CancelRun(ctx, run.RunID))
			}
			if ev.EventType == "run."+string(want) {
				return run.RunID
			}
			if ev.EventType == "run.failed" || ev.EventType == "run.completed" || ev.EventType == "run.cancelled" {
				t.Fatalf("%s ended in %s", instruction, ev.EventType)
			}
		}
		t.Fatal("timed out waiting for terminal event")
		return ""
	}
	first := turn("one", "start", false, domain.RunStateCompleted)
	failed := turn("two", "fail", false, domain.RunStateFailed)
	cancelled := turn("two", "cancel", false, domain.RunStateCancelled)
	if !driver.notified {
		t.Fatal("process cancelled before the driver could notify the agent")
	}
	svc.Shutdown()
	requireOK(t, st.Close())
	svc, st = open()
	for _, id := range []string{first, failed, cancelled} {
		got, err := svc.GetRunOutput(ctx, id, "")
		requireOK(t, err)
		if got.Content != "loaded=" || got.Unavailable || got.NextCursor != "1" {
			t.Fatalf("checkpoint %+v", got)
		}
		current, err := svc.GetRunOutput(ctx, id, got.NextCursor)
		requireOK(t, err)
		if current.Content != "" || current.Reset {
			t.Fatalf("duplicated output %+v", current)
		}
		stale, err := svc.GetRunOutput(ctx, id, "0")
		requireOK(t, err)
		if stale.Content != got.Content || !stale.Reset {
			t.Fatalf("missing reset %+v", stale)
		}
	}
	if _, err := svc.GetRunOutput(ctx, "unknown", ""); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("unknown run: %v", err)
	}
	if _, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: other.ThreadID, HarnessID: "one", ResumeSession: true}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("cross-work resume: %v", err)
	}
	turn("one", "launcher unavailable", true, domain.RunStateFailed)
	snapshot, err := svc.GetSnapshot(ctx, w.ThreadID)
	requireOK(t, err)
	newest := snapshot.Selected.Runs[len(snapshot.Selected.Runs)-1]
	if newest.HarnessSessionRef == nil || *newest.HarnessSessionRef != first {
		t.Fatal("failed launch hid the last confirmed session from the workbench")
	}
	svc.Shutdown()
	requireOK(t, st.Close())
	svc, st = open()
	resumed := turn("one", "continue", true, domain.RunStateCompleted)
	page, err := svc.GetRunOutput(ctx, resumed, "")
	requireOK(t, err)
	if page.Content != "loaded="+first {
		t.Fatalf("wrong session: %q", page.Content)
	}
	unsupported := turn("one", "unsupported", false, domain.RunStateCompleted)
	last, err := st.GetRun(ctx, unsupported)
	requireOK(t, err)
	if last.HarnessSessionRef != nil {
		t.Fatal("session ID alone does not imply resumability")
	}
	// The latest run negotiated no resumable session: a resume request starts
	// a fresh session with handoff context instead of resurrecting an older ref.
	handoff := turn("one", "continue after unsupported", true, domain.RunStateCompleted)
	handoffPage, err := svc.GetRunOutput(ctx, handoff, "")
	requireOK(t, err)
	if handoffPage.Content != "loaded=" {
		t.Fatalf("resume reused an older session: %q", handoffPage.Content)
	}
}

func TestRunOutputWriteFailureReleasesWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	root, data := initTempGitRepo(t), t.TempDir()
	st, err := store.Open(data)
	requireOK(t, err)
	defer func() { _ = st.Close() }()
	svc, err := newEngineService(engineServiceOptions{
		Store: st, Adapter: gitadapter.New(gitadapter.AdapterConfig{Allowlist: []string{root}, SnapshotRoot: filepath.Join(data, "snapshots")}),
		Profiles:     []domain.HarnessProfile{{ID: "test", Protocol: "sessions"}},
		ExtraDrivers: []domain.HarnessDriver{&sessionDriver{}},
	})
	requireOK(t, err)
	defer svc.Shutdown()
	repo, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: root})
	requireOK(t, err)
	work, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{ProjectID: repo.ProjectID, Title: "Recover after storage failure", EnvMode: domain.EnvModeWorktree})
	requireOK(t, err)
	peer, err := sql.Open("sqlite", filepath.Join(data, "engine.db"))
	requireOK(t, err)
	defer func() { _ = peer.Close() }()
	exec := func(q string) {
		t.Helper()
		_, err := peer.ExecContext(ctx, q)
		requireOK(t, err)
	}
	events, err := svc.SubscribeEvents(ctx)
	requireOK(t, err)
	start := func(want string) string {
		t.Helper()
		r, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: work.ThreadID, HarnessID: "test"})
		requireOK(t, err)
		for event := range events {
			if event.RunID == r.RunID && event.EventType == want {
				return r.RunID
			}
		}
		t.Fatalf("missing %s", want)
		return ""
	}
	checkFailed := func(id string) {
		t.Helper()
		r, err := st.GetRun(ctx, id)
		requireOK(t, err)
		if r.State != domain.RunStateFailed || r.ResourceState != domain.ResourceStateQuiescent || r.ErrorCode == nil || *r.ErrorCode != "RUN_OUTPUT_UNAVAILABLE" {
			t.Fatalf("did not finalize failed run: %+v", r)
		}
		page, err := svc.GetRunOutput(ctx, id, "")
		requireOK(t, err)
		if !page.Unavailable {
			t.Fatal("uncommitted output still visible")
		}
	}
	exec("CREATE TRIGGER no_output BEFORE INSERT ON run_outputs BEGIN SELECT RAISE(ABORT,'no space'); END")
	checkFailed(start("run.failed"))
	exec("CREATE TRIGGER no_receipt BEFORE UPDATE OF state ON runs WHEN NEW.state='failed' BEGIN SELECT RAISE(ABORT,'no space'); END")
	id := start("run.storage_blocked")
	snap, err := svc.GetSnapshot(ctx, work.ThreadID)
	requireOK(t, err)
	if snap.Selected.Runs[1].ErrorMessage == nil || len(snap.Selected.Revisions) != 0 {
		t.Fatal("missing retry notice or unexpected automatic capture")
	}
	if err := svc.CancelRun(ctx, id); err == nil {
		t.Fatal("reported success while storage was blocked")
	}
	exec("DROP TRIGGER no_receipt")
	requireOK(t, svc.CancelRun(ctx, id))
	checkFailed(id)
	exec("DROP TRIGGER no_output")
	start("run.completed")
}
