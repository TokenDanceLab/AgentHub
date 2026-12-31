package main

import (
	"flag"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
	"github.com/TokenDanceLab/AgentHub/engine/internal/reconcile"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

func checkEvent(t *testing.T, events <-chan domain.LiveEvent, id string) string {
	t.Helper()
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("check did not settle")
		case e, ok := <-events:
			if !ok {
				t.Fatal("closed before check settled")
			}
			if e.RunID == id && (strings.HasPrefix(e.EventType, "check.") || e.EventType == "run.storage_blocked") {
				return e.EventType
			}
		}
	}
}

func TestGoChecksStayInsideTheSelectedWorktree(t *testing.T) {
	f := setupReview(t)
	ctx := t.Context()
	events, err := f.svc.SubscribeEvents(ctx)
	requireOK(t, err)
	root := f.work.WorkspacePath
	write := func(dir, name, body string) {
		t.Helper()
		requireOK(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0600))
	}
	// A different checkout can enclose both a managed repository and its
	// worktrees. Its workspace file is outside the reviewed revision.
	write(filepath.Dir(root), "go.work", "go 1.22\nuse ./unrelated\n")
	write(root, "go.mod", "module example.org/standalone\n\ngo 1.22\n")
	write(root, "standalone.go", "package standalone\n")
	check := func(name, want string) {
		t.Helper()
		rev, err := f.svc.CaptureRevision(ctx, f.work.ThreadID)
		requireOK(t, err)
		c, err := f.svc.StartCheck(ctx, domain.StartCheckInput{ThreadID: f.work.ThreadID, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, CheckName: name})
		requireOK(t, err)
		if got := checkEvent(t, events, *c.RunID); got != want {
			t.Fatalf("%s: got %s, want %s, checks=%+v", name, got, want, f.selected(t).Checks)
		}
	}
	check("go-test", "check.passed")
	check("go-vet", "check.passed")
	// An invalid workspace inside the revision must still fail the check.
	write(root, "go.work", "go 1.22\nuse ./missing\n")
	check("go-test", "check.failed")
}

func TestCheckRegistrationRollsBackWithRun(t *testing.T) {
	f := newRunFixture(t, nil)
	ctx := t.Context()
	id := f.work.ThreadID
	requireOK(t, os.WriteFile(filepath.Join(f.work.WorkspacePath, "hello.txt"), []byte("edit"), 0600))
	rev, err := f.svc.CaptureRevision(ctx, id)
	requireOK(t, err)
	input := domain.StartCheckInput{ThreadID: id, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, CheckName: "status"}
	pass := func() {
		t.Helper()
		check, err := f.svc.StartCheck(ctx, input)
		requireOK(t, err)
		if got := checkEvent(t, f.events, *check.RunID); got != "check.passed" {
			t.Fatalf("check did not complete: %s", got)
		}
	}
	pass()
	before, err := f.st.ReadSnapshot(ctx, id)
	requireOK(t, err)
	f.execSQL(t, "CREATE TRIGGER no_compensation BEFORE UPDATE OF state ON runs BEGIN SELECT RAISE(ABORT,'blocked'); END")
	for _, fault := range []string{
		"BEFORE INSERT ON runs BEGIN SELECT RAISE(IGNORE); END",
		"BEFORE INSERT ON checks BEGIN SELECT RAISE(ABORT,'rejected'); END",
		"BEFORE INSERT ON checks BEGIN SELECT RAISE(IGNORE); END",
		"BEFORE INSERT ON events WHEN NEW.event_type='check.created' BEGIN SELECT RAISE(ABORT,'rejected'); END",
	} {
		f.execSQL(t, "CREATE TRIGGER no_registration "+fault)
		if check, err := f.svc.StartCheck(ctx, input); err == nil || check.RunID != nil {
			t.Fatalf("registration returned a live check: %+v, %v", check, err)
		}
		after, err := f.st.ReadSnapshot(ctx, id)
		requireOK(t, err)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("registration changed the run, prior evidence or audit cursor: runs=%d checks=%d seq=%d", len(after.Selected.Runs), len(after.Selected.Checks), after.Seq)
		}
		_, err = f.st.GetIdleThread(ctx, id)
		requireOK(t, err)
		f.execSQL(t, "DROP TRIGGER no_registration")
	}
	f.execSQL(t, "DROP TRIGGER no_compensation")
	pass()
	after, err := f.svc.GetSnapshot(ctx, id)
	requireOK(t, err)
	if len(after.Selected.Runs) != 2 || after.Selected.Runs[1].Attempt != 2 || !after.Selected.Review.ChecksPassed {
		t.Fatalf("retry did not restore a passing check: %+v", after.Selected)
	}
}

func TestCheckSettlementStorageFailure(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		blocked      bool
	}{
		{"check", "status ON checks", true},
		{"run", "state ON runs", true},
		{"pass", "status ON checks WHEN NEW.status='passed'", false},
		{"restart", "state ON runs", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRunFixture(t, nil)
			ctx := t.Context()
			id := f.work.ThreadID
			requireOK(t, os.WriteFile(filepath.Join(f.work.WorkspacePath, "hello.txt"), []byte("edit"), 0600))
			rev, err := f.svc.CaptureRevision(ctx, id)
			requireOK(t, err)
			input := domain.StartCheckInput{ThreadID: id, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, CheckName: "status"}
			f.execSQL(t, "CREATE TRIGGER reject_result BEFORE UPDATE OF "+tc.target+" BEGIN SELECT RAISE(ABORT,'private-error'); END")
			check, err := f.svc.StartCheck(ctx, input)
			requireOK(t, err)
			runID := *check.RunID
			event := checkEvent(t, f.events, runID)
			if tc.blocked {
				if event != "run.storage_blocked" {
					t.Fatalf("published %s before durable settlement", event)
				}
				snap, err := f.svc.GetSnapshot(ctx, id)
				requireOK(t, err)
				d := snap.Selected
				r := d.Runs[0]
				if r.State != domain.RunStateRunning || r.ResourceState != domain.ResourceStateActive || r.ErrorCode == nil ||
					*r.ErrorCode != "CHECK_RESULT_UNAVAILABLE" || r.ErrorMessage == nil || strings.Contains(*r.ErrorMessage, "private-error") ||
					len(d.Checks) != 1 || d.Checks[0].Status != domain.CheckStatusRunning || d.Checks[0].Stale ||
					d.Review.ChecksPassed || slices.Contains(d.AllowedActions, "record_decision") {
					t.Fatalf("partial settlement or missing recovery: %+v", d)
				}
				if err := f.svc.CancelRun(ctx, runID); err == nil {
					t.Fatal("Stop reported success with storage still blocked")
				}
				if _, err := f.svc.CaptureRevision(ctx, id); !domain.HasCode(err, domain.ErrCodeThreadBusy) {
					t.Fatalf("lost worktree ownership: %v", err)
				}
			}
			f.execSQL(t, "DROP TRIGGER reject_result")
			if tc.name == "restart" {
				f.svc.Shutdown()
				requireOK(t, f.st.Close())
				report, err := recoverDir(ctx, f.data, reconcile.Options{Inspector: proc.NewInspector()})
				requireOK(t, err)
				if report.InterruptedChecks != 1 || report.InterruptedRuns != 1 || report.QuiescentRuns != 1 {
					t.Fatalf("restart recovery: %+v", report)
				}
				st, err := store.Open(f.data)
				requireOK(t, err)
				defer st.Close()
				_, err = st.GetIdleThread(ctx, id)
				requireOK(t, err)
				checks, err := st.ListChecksByRevision(ctx, rev.RevisionID)
				requireOK(t, err)
				review := domain.ReviewChecks(rev, checks)
				if review.ChecksPassed || !slices.Equal(review.RerunChecks, []string{input.CheckName}) {
					t.Fatalf("lost rerun requirement after restart: %+v", review)
				}
				return
			}
			if tc.blocked {
				requireOK(t, f.svc.CancelRun(ctx, runID))
				event = checkEvent(t, f.events, runID)
				requireOK(t, f.svc.CancelRun(ctx, runID))
			}
			snap, err := f.svc.GetSnapshot(ctx, id)
			requireOK(t, err)
			d := snap.Selected
			if event != "check.failed" || d.Runs[0].State != domain.RunStateFailed || d.Runs[0].ResourceState != domain.ResourceStateQuiescent ||
				d.Checks[0].Status != domain.CheckStatusFailed || d.Checks[0].Stale || d.Review.ChecksPassed ||
				!slices.Contains(d.AllowedActions, "start_check") {
				t.Fatalf("failed result did not release work: %s, %+v", event, d)
			}
			audit, err := f.st.ListEventsSince(ctx, id, 0, 0)
			requireOK(t, err)
			var terminal []string
			for _, ev := range audit {
				if ev.RunID != nil && *ev.RunID == runID && (ev.EventType == "check.failed" || ev.EventType == "run.failed" ||
					ev.EventType == "check.passed" || ev.EventType == "run.completed") {
					terminal = append(terminal, ev.EventType)
				}
			}
			slices.Sort(terminal)
			if !slices.Equal(terminal, []string{"check.failed", "run.failed"}) {
				t.Fatalf("terminal audit: %v", terminal)
			}
			retry, err := f.svc.StartCheck(ctx, input)
			requireOK(t, err)
			if got := checkEvent(t, f.events, *retry.RunID); got != "check.passed" {
				t.Fatalf("retry: %s", got)
			}
			snap, err = f.svc.GetSnapshot(ctx, id)
			requireOK(t, err)
			if !snap.Selected.Review.ChecksPassed || !slices.Contains(snap.Selected.AllowedActions, "record_decision") {
				t.Fatalf("fresh retry did not enable approval: %+v", snap.Selected)
			}
		})
	}
}

// Signal readiness only after the supervisor has started the real child.
func TestHoldingCheckHelper(t *testing.T) {
	args := flag.Args()
	if len(args) != 2 || args[0] != "hold-check" {
		return
	}
	requireOK(t, os.WriteFile("progress.tmp", []byte("running"), 0600))
	conn, err := net.DialTimeout("tcp", args[1], 5*time.Second)
	requireOK(t, err)
	defer conn.Close()
	_, err = io.Copy(io.Discard, conn)
	requireOK(t, err)
}

func TestCheckDriftKeepsParallelStopAvailable(t *testing.T) {
	f := setupReview(t)
	ctx := t.Context()
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	requireOK(t, err)
	defer listener.Close()
	bin, err := os.Executable()
	requireOK(t, err)
	svc, err := newEngineService(engineServiceOptions{
		Store: f.st, Adapter: f.adapter,
		Checks: map[string]checkTemplate{
			"hold":  {Name: "hold", Executable: bin, Args: []string{"-test.run=^TestHoldingCheckHelper$", "--", "hold-check", listener.Addr().String()}},
			"write": {Name: "write", Executable: "git", Args: []string{"diff", "--output=untracked.patch"}},
		},
	})
	requireOK(t, err)
	defer svc.Shutdown()
	events, err := svc.SubscribeEvents(ctx)
	requireOK(t, err)
	start := func(name string) (domain.Check, error) {
		return svc.StartCheck(ctx, domain.StartCheckInput{ThreadID: f.work.ThreadID, RevisionID: f.rev.RevisionID, ExpectedRevisionDigest: f.rev.ContentDigest, CheckName: name})
	}
	hold, err := start("hold")
	requireOK(t, err)
	requireOK(t, listener.SetDeadline(time.Now().Add(15*time.Second)))
	conn, err := listener.Accept()
	requireOK(t, err)
	defer conn.Close()
	if _, err := start("go-vet"); !domain.HasCode(err, domain.ErrCodeThreadBusy) {
		t.Fatalf("captured an active check's temporary edit: %v", err)
	}
	requireOK(t, os.Remove(filepath.Join(f.work.WorkspacePath, "progress.tmp")))
	write, err := start("write")
	requireOK(t, err)
	event := checkEvent(t, events, *write.RunID)
	if _, err := os.Stat(filepath.Join(f.work.WorkspacePath, "untracked.patch")); err != nil {
		t.Fatal(err)
	}
	if _, err := start("go-vet"); !domain.HasCode(err, domain.ErrCodeThreadBusy) {
		t.Errorf("admitted a check on a drifting worktree: %v", err)
	}
	snap, err := svc.GetSnapshot(ctx, f.work.ThreadID)
	requireOK(t, err)
	d := snap.Selected
	if event != "check.failed" || len(d.Revisions) != 1 || d.Review.RevisionID != f.rev.RevisionID || d.Review.ChecksPassed ||
		!slices.ContainsFunc(d.Checks, func(c domain.Check) bool {
			return c.RunID != nil && *c.RunID == *hold.RunID && c.Status == domain.CheckStatusRunning && !c.Stale
		}) {
		t.Fatalf("lost the active check during drift: %s, %+v", event, d)
	}
	requireOK(t, svc.CancelRun(ctx, *hold.RunID))
	if got := checkEvent(t, events, *hold.RunID); got != "check.cancelled" {
		t.Fatalf("Stop: %s", got)
	}
	snap, err = svc.GetSnapshot(ctx, f.work.ThreadID)
	requireOK(t, err)
	if len(snap.Selected.Revisions) != 2 || snap.Selected.Revisions[0].State != domain.RevisionStateStale ||
		snap.Selected.Revisions[1].ContentDigest == f.rev.ContentDigest {
		t.Fatalf("last check did not capture drift: %+v", snap.Selected.Revisions)
	}
}
