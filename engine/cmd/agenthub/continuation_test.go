package main

import (
	"context"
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
type sessionDriver struct{ domain.HarnessDriver }

func (sessionDriver) Protocol() string                                 { return "sessions" }
func (sessionDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }
func (sessionDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	result := domain.TurnResult{Quiescent: true, SessionResume: req.Instruction != "unsupported", SessionID: req.Owner.RunID}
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
			}, ExtraDrivers: []domain.HarnessDriver{sessionDriver{}},
		})
		requireOK(t, err)
		t.Cleanup(svc.Shutdown)
		return svc, st
	}
	svc, st := open()
	repo, err := svc.RegisterRepo(ctx, domain.RegisterRepoInput{RootPath: root})
	requireOK(t, err)
	w, _, err := svc.CreateWork(ctx, domain.CreateWorkInput{RepoID: repo.RepoID, Title: "First"})
	requireOK(t, err)
	other, _, err := svc.CreateWork(ctx, domain.CreateWorkInput{RepoID: repo.RepoID, Title: "Second"})
	requireOK(t, err)
	turn := func(id, instruction string, resume bool, want domain.RunState) string {
		t.Helper()
		sub, stop := context.WithCancel(ctx)
		defer stop()
		events, err := svc.SubscribeEvents(sub)
		requireOK(t, err)
		run, err := svc.StartRun(ctx, domain.StartRunInput{WorkID: w.WorkID, HarnessID: id, Instruction: instruction, ResumeSession: resume})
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
	if _, err := svc.StartRun(ctx, domain.StartRunInput{WorkID: other.WorkID, HarnessID: "one", ResumeSession: true}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("cross-work resume: %v", err)
	}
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
	if _, err := svc.StartRun(ctx, domain.StartRunInput{WorkID: w.WorkID, HarnessID: "one", ResumeSession: true}); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("unexpected fallback to older session: %v", err)
	}
}
