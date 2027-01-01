package store

import (
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func queuedTurn(threadID, queueID, instruction string, createdAt int64) domain.QueuedTurn {
	return domain.QueuedTurn{
		QueueID:       queueID,
		ThreadID:      threadID,
		HarnessID:     "harness",
		RuntimeMode:   domain.RuntimeModeAutoEdit,
		ResumeSession: true,
		Instruction:   instruction,
		CreatedAt:     createdAt,
	}
}

func TestPopQueuedTurnByIDAndFIFORestore(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	thr := thread(t, s, p)

	q1, err := s.EnqueueTurn(ctx, queuedTurn(thr.ThreadID, "q1", "first", 1000))
	must(t, err)
	equal(t, q1.CreatedAt, int64(1000))
	equal(t, q1.Position, 1)
	q2, err := s.EnqueueTurn(ctx, queuedTurn(thr.ThreadID, "q2", "second", 2000))
	must(t, err)
	equal(t, q2.Position, 2)
	_, err = s.EnqueueTurn(ctx, queuedTurn(thr.ThreadID, "q3", "third", 3000))
	must(t, err)

	popped, ok, err := s.PopQueuedTurn(ctx, thr.ThreadID, "q2")
	must(t, err)
	equal(t, ok, true)
	equal(t, popped.QueueID, "q2")
	equal(t, popped.Instruction, "second")
	equal(t, popped.CreatedAt, int64(2000))
	equal(t, popped.Position, 2)

	restored, err := s.EnqueueTurn(ctx, popped)
	must(t, err)
	equal(t, restored.Position, 2)
	equal(t, restored.CreatedAt, int64(2000))

	list, err := s.ListThreadQueue(ctx, thr.ThreadID)
	must(t, err)
	if len(list) != 3 || list[0].QueueID != "q1" || list[1].QueueID != "q2" || list[2].QueueID != "q3" {
		t.Fatalf("queue order after restore = %+v", list)
	}

	next, ok, err := s.PopQueuedTurn(ctx, thr.ThreadID, "")
	must(t, err)
	equal(t, ok, true)
	equal(t, next.QueueID, "q1")

	missing, ok, err := s.PopQueuedTurn(ctx, thr.ThreadID, "missing")
	must(t, err)
	equal(t, ok, false)
	equal(t, missing.QueueID, "")

	otherThread, ok, err := s.PopQueuedTurn(ctx, "other-thread", "q2")
	must(t, err)
	equal(t, ok, false)
	equal(t, otherThread.QueueID, "")

	again, ok, err := s.PopQueuedTurn(ctx, thr.ThreadID, "q3")
	must(t, err)
	equal(t, ok, true)
	equal(t, again.QueueID, "q3")

	_, ok, err = s.PopQueuedTurn(ctx, thr.ThreadID, "q3")
	must(t, err)
	equal(t, ok, false)

	rest, err := s.ListThreadQueue(ctx, thr.ThreadID)
	must(t, err)
	if len(rest) != 1 || rest[0].QueueID != "q2" {
		t.Fatalf("remaining queue = %+v", rest)
	}
}

func TestEnqueueTurnDefaultsZeroCreatedAt(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	thr := thread(t, s, p)
	item, err := s.EnqueueTurn(ctx, queuedTurn(thr.ThreadID, "q-zero", "no timestamp", 0))
	must(t, err)
	if item.CreatedAt <= 0 {
		t.Fatalf("created_at = %d, want positive default", item.CreatedAt)
	}
	list, err := s.ListThreadQueue(ctx, thr.ThreadID)
	must(t, err)
	if len(list) != 1 || list[0].CreatedAt != item.CreatedAt {
		t.Fatalf("stored queue = %+v", list)
	}
}
