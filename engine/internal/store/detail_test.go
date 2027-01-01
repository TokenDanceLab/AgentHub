package store

import (
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func completeRun(t *testing.T, s *Store, thr domain.Thread, sessionID string) domain.Run {
	t.Helper()
	ctx := t.Context()
	r, err := s.CreateRun(ctx, run(thr, domain.RunKindAgent))
	must(t, err)
	if sessionID != "" {
		must(t, s.BindRunSession(ctx, thr.ThreadID, r.RunID, sessionID))
	}
	finished := int64(10)
	next := domain.Run{
		State:         domain.RunStateCompleted,
		ResourceState: domain.ResourceStateQuiescent,
		FinishedAt:    &finished,
	}
	if sessionID != "" {
		next.HarnessSessionRef = &sessionID
	}
	must(t, s.TransitionRun(ctx, r.RunID, domain.RunStateRunning, next))
	return r
}

func TestActiveSessionRefComesFromLatestNonEmptyRun(t *testing.T) {
	s := open(t, t.TempDir())
	p := project(t, s)
	thr := localThread(t, s, p)
	completeRun(t, s, thr, "session-1")
	completeRun(t, s, thr, "session-2")
	completeRun(t, s, thr, "")

	detail, err := s.ReadThreadDetail(t.Context(), thr.ThreadID)
	must(t, err)
	if detail.ActiveSessionRef != "session-2" {
		t.Fatalf("detail active_session_ref = %q, want session-2", detail.ActiveSessionRef)
	}
	if len(detail.Runs) != 3 || detail.Runs[0].HarnessSessionRef == nil || *detail.Runs[0].HarnessSessionRef != "session-1" {
		t.Fatalf("run session refs = %+v", detail.Runs)
	}
	snap, err := s.ReadSnapshot(t.Context(), thr.ThreadID)
	must(t, err)
	if snap.Selected == nil || snap.Selected.ActiveSessionRef != "session-2" {
		t.Fatalf("snapshot selected active_session_ref = %+v", snap.Selected)
	}
	// Unknown threads return NOT_FOUND.
	_, err = s.ReadThreadDetail(t.Context(), "missing")
	code(t, err, domain.ErrCodeNotFound)
}
