package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type editDriver struct{ domain.HarnessDriver }

func (editDriver) Protocol() string { return "edit" }

func (editDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func (editDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	result := domain.TurnResult{Quiescent: true, SessionResume: true, SessionID: req.Owner.RunID}
	if req.Instruction != "" {
		if err := os.WriteFile(filepath.Join(req.WorkspacePath, "result.txt"), []byte(req.Instruction), 0600); err != nil {
			return result, err
		}
	}
	return result, sink.Emit(ctx, domain.TurnEvent{Delta: "turn finished"})
}

type runFixture struct {
	svc             *engineService
	st              *store.Store
	work            domain.Thread
	data, snapshots string
	events          <-chan domain.LiveEvent
}

func newRunFixture(t *testing.T, pauseCapture chan struct{}) runFixture {
	t.Helper()
	ctx := t.Context()
	root, data := initTempGitRepo(t), t.TempDir()
	st, err := store.Open(data)
	requireOK(t, err)
	t.Cleanup(func() { _ = st.Close() })
	snapshots := filepath.Join(data, "private-snapshots")
	var adapter domain.DomainAdapter = gitadapter.New(gitadapter.AdapterConfig{Allowlist: []string{root}, SnapshotRoot: snapshots})
	if pauseCapture != nil {
		adapter = slowCapture{adapter, pauseCapture}
	}
	svc, err := newEngineService(engineServiceOptions{
		Store:        st,
		Adapter:      adapter,
		Profiles:     []domain.HarnessProfile{{ID: "test", Protocol: "edit", Capabilities: domain.HarnessCapabilities{SessionResume: true}}},
		ExtraDrivers: []domain.HarnessDriver{editDriver{}},
		Checks:       map[string]checkTemplate{"status": {Name: "status", Executable: "git", Args: []string{"status", "--porcelain"}}},
	})
	requireOK(t, err)
	t.Cleanup(svc.Shutdown)
	repo, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: root})
	requireOK(t, err)
	work, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{ProjectID: repo.ProjectID, Title: "Edit", EnvMode: domain.EnvModeWorktree})
	requireOK(t, err)
	events, err := svc.SubscribeEvents(ctx)
	requireOK(t, err)
	return runFixture{svc, st, work, data, snapshots, events}
}

func (f runFixture) execSQL(t *testing.T, q string) {
	t.Helper()
	peer, err := sql.Open("sqlite", filepath.Join(f.data, "engine.db"))
	requireOK(t, err)
	defer peer.Close()
	_, err = peer.ExecContext(t.Context(), q)
	requireOK(t, err)
}

func (f runFixture) turn(t *testing.T, workID, instruction string, want domain.RunState) domain.Run {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	run, err := f.svc.StartRun(ctx, domain.StartRunInput{ThreadID: workID, HarnessID: "test", Instruction: instruction})
	requireOK(t, err)
	for {
		select {
		case <-ctx.Done():
			t.Fatal("missing terminal event")
		case ev := <-f.events:
			if ev.RunID != run.RunID || ev.Kind != "change" || ev.EventType == "run.started" {
				continue
			}
			saved, err := f.st.GetRun(ctx, run.RunID)
			requireOK(t, err)
			if ev.EventType != "run."+string(want) || saved.State != want || saved.ResourceState != domain.ResourceStateQuiescent {
				t.Fatalf("event %s, persisted %s/%s, want %s/quiescent", ev.EventType, saved.State, saved.ResourceState, want)
			}
			return saved
		}
	}
}

func TestCaptureFailureKeepsOutputAndAllowsManualRetry(t *testing.T) {
	for _, stage := range []string{"snapshot", "revision"} {
		t.Run(stage, func(t *testing.T) {
			f := newRunFixture(t, nil)
			ctx := t.Context()
			if stage == "snapshot" {
				requireOK(t, os.WriteFile(f.snapshots, []byte("blocked"), 0600))
			} else {
				f.execSQL(t, "CREATE TRIGGER reject_capture BEFORE INSERT ON revisions BEGIN SELECT RAISE(ABORT,'private-database-error'); END")
			}
			r := f.turn(t, f.work.ThreadID, "saved edit", domain.RunStateFailed)
			if r.ErrorCode == nil || *r.ErrorCode != "REVISION_CAPTURE_FAILED" || r.ErrorMessage == nil || *r.ErrorMessage == "" ||
				strings.Contains(*r.ErrorMessage, "private-") || r.HarnessSessionRef == nil || *r.HarnessSessionRef != r.RunID {
				t.Fatalf("missing capture failure, safe explanation or resumable session: %+v", r)
			}
			output, err := f.st.GetRunOutput(ctx, r.RunID)
			requireOK(t, err)
			if output.Content != "turn finished" || output.NextCursor != "1" {
				t.Fatalf("lost output: %+v", output)
			}
			events, err := f.st.ListEventsSince(ctx, f.work.ThreadID, 0, 0)
			requireOK(t, err)
			for _, ev := range events {
				if ev.EventType == "run.completed" || ev.EventType == "revision.captured" {
					t.Fatalf("false success: %s", ev.EventType)
				}
			}
			snap, err := f.svc.GetSnapshot(ctx, f.work.ThreadID)
			requireOK(t, err)
			if snap.Selected.Review != nil || !slices.Contains(snap.Selected.AllowedActions, "capture_revision") {
				t.Fatalf("cannot recover: %+v", snap.Selected)
			}
			if stage == "snapshot" {
				requireOK(t, os.Remove(f.snapshots))
			} else {
				f.execSQL(t, "DROP TRIGGER reject_capture")
			}
			rev, err := f.svc.CaptureRevision(ctx, f.work.ThreadID)
			requireOK(t, err)
			diff, err := f.svc.GetRevisionDiff(ctx, domain.DiffRequest{RevisionID: rev.RevisionID})
			requireOK(t, err)
			if rev.Source != domain.RevisionSourceSubmit || rev.SourceRunID != nil || rev.Seq != 1 || len(diff.Files) != 1 || !strings.Contains(diff.Files[0].Patch, "saved edit") {
				t.Fatalf("manual retry: %+v, diff %+v", rev, diff)
			}
		})
	}
}

func TestAutoCaptureSkipsUnchangedWork(t *testing.T) {
	f := newRunFixture(t, nil)
	id := f.work.ThreadID
	f.turn(t, id, "", domain.RunStateCompleted)
	revs, err := f.st.ListRevisionsByThread(t.Context(), id)
	requireOK(t, err)
	if len(revs) != 0 {
		t.Fatal("empty run created a review candidate")
	}
	first := f.turn(t, id, "edit", domain.RunStateCompleted)
	f.turn(t, id, "", domain.RunStateCompleted)
	revs, err = f.st.ListRevisionsByThread(t.Context(), id)
	requireOK(t, err)
	if len(revs) != 1 || revs[0].SourceRunID == nil || *revs[0].SourceRunID != first.RunID {
		t.Fatalf("unchanged digest replaced the previous revision: %+v", revs)
	}
}

func TestOutputFailureDoesNotPublishChangedRevision(t *testing.T) {
	f := newRunFixture(t, nil)
	f.execSQL(t, "CREATE TRIGGER reject_output BEFORE INSERT ON run_outputs BEGIN SELECT RAISE(ABORT,'no space'); END")
	run := f.turn(t, f.work.ThreadID, "edited", domain.RunStateFailed)
	revs, err := f.st.ListRevisionsByThread(t.Context(), f.work.ThreadID)
	requireOK(t, err)
	if run.ErrorCode == nil || *run.ErrorCode != "RUN_OUTPUT_UNAVAILABLE" || len(revs) != 0 {
		t.Fatalf("output failure left a published revision: %+v, %+v", run, revs)
	}
}

type slowCapture struct {
	domain.DomainAdapter
	started chan struct{}
}

func (a slowCapture) ComputeRevision(ctx context.Context, _ domain.WorktreeRef) (domain.Snapshot, error) {
	close(a.started)
	<-ctx.Done()
	return domain.Snapshot{}, ctx.Err()
}

func TestStopDuringCapturePreservesTerminalState(t *testing.T) {
	for _, want := range []domain.RunState{domain.RunStateCancelled, domain.RunStateInterrupted} {
		t.Run(string(want), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			started := make(chan struct{})
			f := newRunFixture(t, started)
			run, err := f.svc.StartRun(ctx, domain.StartRunInput{ThreadID: f.work.ThreadID, HarnessID: "test", Instruction: "edit"})
			requireOK(t, err)
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("capture did not start")
			}
			pending, err := f.st.GetRun(ctx, run.RunID)
			requireOK(t, err)
			if pending.State != domain.RunStateRunning {
				t.Fatalf("published %s before capture finished", pending.State)
			}
			if want == domain.RunStateInterrupted {
				_, err = f.st.FailInflightOnBoot(ctx, "boot", domain.NowMillis())
				requireOK(t, err)
			}
			requireOK(t, f.svc.CancelRun(ctx, run.RunID))
			f.svc.Shutdown()
			saved, err := f.st.GetRun(ctx, run.RunID)
			requireOK(t, err)
			output, err := f.svc.GetRunOutput(ctx, run.RunID, "")
			requireOK(t, err)
			if saved.State != want {
				t.Fatalf("got %s, want %s", saved.State, want)
			}
			if want == domain.RunStateCancelled {
				if saved.ErrorCode != nil || saved.ResourceState != domain.ResourceStateQuiescent || output.Content != "turn finished" {
					t.Fatalf("cancelled run: %+v, %+v", saved, output)
				}
			} else if saved.ResourceState != domain.ResourceStateDraining || !output.Unavailable {
				t.Fatalf("interrupted run: %+v, %+v", saved, output)
			}
			for len(f.events) > 0 {
				ev := <-f.events
				if ev.EventType == "run.failed" || ev.EventType == "run.completed" || ev.EventType == "revision.captured" {
					t.Fatalf("unexpected event after stop: %s", ev.EventType)
				}
			}
		})
	}
}

func TestCheckExcludesWritersUntilQuiescent(t *testing.T) {
	f := newRunFixture(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	id := f.work.ThreadID
	f.turn(t, id, "edit", domain.RunStateCompleted)
	rev, err := f.st.GetActiveRevision(ctx, id)
	requireOK(t, err)
	// Keep a persisted check active even without an in-memory supervisor.
	check, err := f.st.CreateRun(ctx, domain.Run{
		RunID: domain.NewUUIDv7(), ThreadID: id, WorkspacePath: f.work.WorkspacePath, Kind: domain.RunKindCheck, HarnessID: "check:compile",
		State: domain.RunStateRunning, ResourceState: domain.ResourceStateActive, CreatedAt: domain.NowMillis(), StartedAt: new(domain.NowMillis()),
	})
	requireOK(t, err)
	blocked := func(allowCheck bool) {
		t.Helper()
		if _, err := f.svc.StartRun(ctx, domain.StartRunInput{ThreadID: id, HarnessID: "test"}); !domain.HasCode(err, domain.ErrCodeThreadBusy) {
			t.Fatalf("agent admitted during check: %v", err)
		}
		if _, err := f.svc.SyncBase(ctx, id); !domain.HasCode(err, domain.ErrCodeThreadBusy) {
			t.Fatalf("sync admitted during check: %v", err)
		}
		if _, err := f.svc.CaptureRevision(ctx, id); !domain.HasCode(err, domain.ErrCodeThreadBusy) {
			t.Fatalf("capture admitted during check: %v", err)
		}
		snap, err := f.svc.GetSnapshot(ctx, id)
		requireOK(t, err)
		if slices.Contains(snap.Selected.AllowedActions, "start_check") != allowCheck {
			t.Fatalf("check admission: %v, want allowed=%v", snap.Selected.AllowedActions, allowCheck)
		}
		for _, action := range []string{"start_run", "sync_base", "capture_revision"} {
			if slices.Contains(snap.Selected.AllowedActions, action) {
				t.Fatalf("offered %s during check", action)
			}
		}
	}
	blocked(true)
	other, _, err := f.svc.CreateThread(ctx, domain.CreateThreadInput{ProjectID: f.work.ProjectID, Title: "Other", EnvMode: domain.EnvModeWorktree})
	requireOK(t, err)
	f.turn(t, other.ThreadID, "independent edit", domain.RunStateCompleted)
	parallel, err := f.svc.StartCheck(ctx, domain.StartCheckInput{
		ThreadID: id, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, CheckName: "status",
	})
	requireOK(t, err)
	for {
		select {
		case <-ctx.Done():
			t.Fatal("independent check did not finish")
		case ev := <-f.events:
			if ev.RunID != *parallel.RunID {
				continue
			}
			if ev.EventType != "check.passed" {
				t.Fatalf("parallel check: %s", ev.EventType)
			}
		}
		break
	}
	_, err = f.st.FailInflightOnBoot(ctx, "boot", domain.NowMillis())
	requireOK(t, err)
	blocked(false)
	drained, err := f.st.MarkRunQuiescent(ctx, check.RunID, "boot", "{}", domain.NowMillis())
	requireOK(t, err)
	if !drained {
		t.Fatal("interrupted check was not draining")
	}
	f.turn(t, id, "after recovery", domain.RunStateCompleted)
}

type cancelCheckRegistration struct {
	domain.Store
	cancel context.CancelFunc
}

func (s cancelCheckRegistration) CreateCheckRun(ctx context.Context, run domain.Run, check domain.Check) error {
	s.cancel()
	return s.Store.CreateCheckRun(ctx, run, check)
}

func TestCancelledCheckRegistrationReleasesWork(t *testing.T) {
	f := setupReview(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	svc, err := newEngineService(engineServiceOptions{Store: cancelCheckRegistration{f.st, cancel}, Adapter: f.adapter})
	requireOK(t, err)
	defer svc.Shutdown()
	_, err = svc.StartCheck(ctx, domain.StartCheckInput{
		ThreadID: f.work.ThreadID, RevisionID: f.rev.RevisionID, ExpectedRevisionDigest: f.rev.ContentDigest, CheckName: "go-test",
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled registration: %v", err)
	}
	if d := f.selected(t); len(d.Runs) != 0 || len(d.Checks) != 0 {
		t.Fatalf("cancelled registration left %d runs and %d checks", len(d.Runs), len(d.Checks))
	}
	if _, err := svc.CaptureRevision(t.Context(), f.work.ThreadID); err != nil {
		t.Fatalf("abandoned check still owns worktree: %v", err)
	}
}

func TestManualRetryReturningToReviewedContent(t *testing.T) {
	f := newRunFixture(t, nil)
	ctx := t.Context()
	id := f.work.ThreadID
	f.turn(t, id, "original", domain.RunStateCompleted)
	original, err := f.st.GetActiveRevision(ctx, id)
	requireOK(t, err)
	f.execSQL(t, "CREATE TRIGGER reject_capture BEFORE INSERT ON revisions BEGIN SELECT RAISE(ABORT,'storage issue'); END")
	f.turn(t, id, "temporary", domain.RunStateFailed)
	snap, err := f.svc.GetSnapshot(ctx, "")
	requireOK(t, err)
	if snap.ThreadSummaries[id].Badge != "capture_failed" {
		t.Fatal("missing failure")
	}
	f.execSQL(t, "DROP TRIGGER reject_capture")
	requireOK(t, os.WriteFile(filepath.Join(f.work.WorkspacePath, "result.txt"), []byte("original"), 0600))
	rev, err := f.svc.CaptureRevision(ctx, id)
	requireOK(t, err)
	after, err := f.svc.GetSnapshot(ctx, id)
	requireOK(t, err)
	if rev.RevisionID != original.RevisionID || len(after.Selected.Revisions) != 1 || after.Selected.Runs[1].State != domain.RunStateFailed || after.ThreadSummaries[id].Badge != "draft" || after.Seq <= snap.Seq {
		t.Fatalf("retry result: %v, revisions=%d", after.ThreadSummaries[id], len(after.Selected.Revisions))
	}
}
