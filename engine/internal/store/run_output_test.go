package store

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestLegacyV2ResetAndRejection(t *testing.T) {
	// Empty legacy v2 database upgrades seamlessly by recreating v3 tables.
	emptyDir := t.TempDir()
	db := snapshotPeer(t, emptyDir)
	_, err := db.Exec(`CREATE TABLE repos (repo_id TEXT PRIMARY KEY) STRICT;
		CREATE TABLE works (work_id TEXT PRIMARY KEY) STRICT;
		PRAGMA user_version=2;`)
	must(t, err)
	must(t, db.Close())

	s := open(t, emptyDir)
	equal(t, scalar[int](t, s, "PRAGMA user_version"), 3)
	equal(t, scalar[int](t, s, "SELECT count(*) FROM pragma_table_list WHERE schema='main' AND strict=1"), 13)
	must(t, s.Close())

	// Non-empty legacy v2 database is refused with SCHEMA_UNSUPPORTED so user data is never silently lost.
	populatedDir := t.TempDir()
	db2 := snapshotPeer(t, populatedDir)
	_, err = db2.Exec(`CREATE TABLE repos (repo_id TEXT PRIMARY KEY) STRICT;
		CREATE TABLE works (work_id TEXT PRIMARY KEY) STRICT;
		INSERT INTO repos VALUES('r1');
		PRAGMA user_version=2;`)
	must(t, err)
	must(t, db2.Close())

	_, err = Open(populatedDir)
	code(t, err, domain.ErrCodeSchemaUnsupported)
}

func TestRunOutputPersistsOnlyWithTerminalTransition(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s := open(t, dir)
	w := thread(t, s, project(t, s))
	r, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	must(t, s.CreateInteraction(ctx, interaction(r, domain.PermissionTierT1)))
	before := seq(t, s)
	next := domain.Run{State: domain.RunStateCancelled, ResourceState: domain.ResourceStateDraining, FinishedAt: new(int64(6))}
	out := domain.RunOutputPage{RunID: r.RunID, Content: "tail-only [REDACTED] 尾行\n", Truncated: true, NextCursor: "42"}
	code(t, s.TransitionRunWithOutput(ctx, r.RunID, r.State, next, out, nil), domain.ErrCodeThreadBusy)
	_, err = s.GetRunOutput(ctx, r.RunID)
	code(t, err, domain.ErrCodeNotFound)
	must(t, s.TransitionRunWithOutput(ctx, r.RunID, domain.RunStateWaitingInteraction, next, out, nil))
	must(t, s.Close())

	s = open(t, dir)
	late := domain.RunOutputPage{RunID: r.RunID, Content: "late"}
	for _, expected := range []domain.RunState{domain.RunStateWaitingInteraction, next.State} {
		code(t, s.TransitionRunWithOutput(ctx, r.RunID, expected, next, late, nil), domain.ErrCodeThreadBusy)
	}
	got, err := s.GetRunOutput(ctx, r.RunID)
	must(t, err)
	if !reflect.DeepEqual(got, out) {
		t.Fatalf("got %+v, want %+v", got, out)
	}
	snap := snapshot(t, s, w.ThreadID)
	equal(t, snap.Selected.Runs[0].State, next.State)
	equal(t, len(snap.Selected.Interactions), 0)
	events, err := s.ListEventsSince(ctx, "", before, 0)
	must(t, err)
	equal(t, len(events), 2)
	equal(t, events[0].EventType, "interaction.cancelled")
	equal(t, events[1].EventType, "run.cancelled")
	data, err := json.Marshal(snap)
	must(t, err)
	if strings.Contains(string(data), "tail-only") || strings.Contains(events[0].PayloadJSON+events[1].PayloadJSON, "tail-only") {
		t.Fatal("run output leaked into the snapshot or audit history")
	}
}

func TestRunOutputRollback(t *testing.T) {
	for _, tc := range []struct{ name, target string }{
		{"output", "run_outputs"},
		{"terminal_event", "events WHEN NEW.event_type='run.failed'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s := open(t, t.TempDir())
			w := thread(t, s, project(t, s))
			r, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
			must(t, err)
			must(t, s.CreateInteraction(ctx, interaction(r, domain.PermissionTierT1)))
			before := snapshot(t, s, w.ThreadID)
			_, err = s.db.Exec(`CREATE TRIGGER reject_insert BEFORE INSERT ON ` + tc.target + ` BEGIN SELECT RAISE(ABORT,'rejected'); END`)
			must(t, err)
			next := domain.Run{State: domain.RunStateFailed, ResourceState: domain.ResourceStateQuiescent, FinishedAt: new(int64(6))}
			out := domain.RunOutputPage{RunID: r.RunID, Content: "partial", NextCursor: "1"}
			err = s.TransitionRunWithOutput(ctx, r.RunID, domain.RunStateWaitingInteraction, next, out, nil)
			code(t, err, domain.ErrCodeInvalidRequest)
			if !reflect.DeepEqual(before, snapshot(t, s, w.ThreadID)) {
				t.Fatal("failed transition changed run, pending interaction or event cursor")
			}
			_, err = s.GetRunOutput(ctx, r.RunID)
			code(t, err, domain.ErrCodeNotFound)
		})
	}
}

func TestRunCaptureCommitsTogetherWithOutput(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	w, other := thread(t, s, p), thread(t, s, p)
	approved := candidate(t, s, w)
	r, err := s.CreateRun(ctx, run(w, domain.RunKindAgent))
	must(t, err)
	next := domain.Run{State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent, FinishedAt: new(int64(12))}
	out := domain.RunOutputPage{RunID: r.RunID, Content: "saved", NextCursor: "1"}
	rev := revision(w, digestB)
	rev.Source, rev.SourceRunID = domain.RevisionSourceRun, &r.RunID
	commit := func(revision domain.Revision) error {
		return s.TransitionRunWithOutput(ctx, r.RunID, r.State, next, out, &revision)
	}
	before := snapshot(t, s, w.ThreadID)
	wrong := rev
	wrong.ThreadID = other.ThreadID
	code(t, commit(wrong), domain.ErrCodeInvalidRequest)
	wrong = rev
	wrong.SourceRunID = new(domain.NewUUIDv7())
	code(t, commit(wrong), domain.ErrCodeInvalidRequest)
	_, err = s.db.Exec("CREATE TRIGGER reject_event BEFORE INSERT ON events WHEN NEW.event_type='revision.captured' BEGIN SELECT RAISE(ABORT,'rejected'); END")
	must(t, err)
	code(t, commit(rev), domain.ErrCodeInvalidRequest)
	if !reflect.DeepEqual(before, snapshot(t, s, w.ThreadID)) {
		t.Fatal("capture failure changed the run, approval or event cursor")
	}
	_, err = s.GetRunOutput(ctx, r.RunID)
	code(t, err, domain.ErrCodeNotFound)
	_, err = s.db.Exec("DROP TRIGGER reject_event")
	must(t, err)
	must(t, commit(rev))
	after := snapshot(t, s, w.ThreadID).Selected
	equal(t, after.Runs[0].State, domain.RunStateCompleted)
	equal(t, len(after.Revisions), 2)
	equal(t, after.Revisions[0].State, domain.RevisionStateStale)
	equal(t, *after.Revisions[1].ParentRevisionID, approved.RevisionID)
	equal(t, *after.Revisions[1].SourceRunID, r.RunID)
	got, err := s.GetRunOutput(ctx, r.RunID)
	must(t, err)
	if !reflect.DeepEqual(got, out) {
		t.Fatalf("got %+v, want %+v", got, out)
	}
}

func TestRunOutputBoundaries(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	r, err := s.CreateRun(ctx, run(thread(t, s, project(t, s)), domain.RunKindAgent))
	must(t, err)
	before := seq(t, s)
	next := r
	next.State, next.ResourceState, next.FinishedAt = domain.RunStateInterrupted, domain.ResourceStateDraining, new(int64(6))
	other := next
	other.RunID = "other"
	out := domain.RunOutputPage{RunID: r.RunID}
	code(t, s.TransitionRunWithOutput(ctx, r.RunID, r.State, r, out, nil), domain.ErrCodeInvalidRequest)
	code(t, s.TransitionRunWithOutput(ctx, r.RunID, r.State, other, out, nil), domain.ErrCodeInvalidRequest)
	maxTail := "\x00" + strings.Repeat("界", (256<<10)/3)
	for _, bad := range []domain.RunOutputPage{
		{}, {RunID: "other"}, {RunID: r.RunID, Reset: true}, {RunID: r.RunID, Unavailable: true}, {RunID: r.RunID, Content: "\xff"}, {RunID: r.RunID, Content: maxTail + "!"},
	} {
		code(t, s.TransitionRunWithOutput(ctx, r.RunID, r.State, next, bad, nil), domain.ErrCodeInvalidRequest)
	}
	for _, cursor := range []string{"0", "01", "-1", "+1", " 1", "1.0", "1x", "1\x00", "9223372036854775808"} {
		out.NextCursor = cursor
		code(t, s.TransitionRunWithOutput(ctx, r.RunID, r.State, next, out, nil), domain.ErrCodeInvalidRequest)
	}
	equal(t, seq(t, s), before)
	_, err = s.GetRunOutput(ctx, r.RunID)
	code(t, err, domain.ErrCodeNotFound)
	out.NextCursor, out.Content = "9223372036854775807", maxTail
	must(t, s.TransitionRunWithOutput(ctx, r.RunID, r.State, next, out, nil))
	got, err := s.GetRunOutput(ctx, r.RunID)
	must(t, err)
	if !reflect.DeepEqual(got, out) {
		t.Fatalf("boundary output changed: got %d bytes, cursor %q", len(got.Content), got.NextCursor)
	}
}
