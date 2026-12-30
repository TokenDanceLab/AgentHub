package app

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

const (
	maxRunOutput = 256 << 10
	// Retain enough frame boundaries to repair short gaps without building a
	// token log. Older cursors receive a replacement window.
	maxFrameSizes = 1024
)

// A runSink belongs to one live agent. The final page and the terminal state
// commit together. SQLite never sees individual deltas or the frame index.
type runSink struct {
	svc           *Service
	workID, runID string
	canResume     bool

	mu                sync.Mutex
	filter            proc.OutputFilter
	tail              []byte
	sizes             []int
	seq               int64
	truncated, closed bool
	needsBreak        bool
}

func (s *runSink) configure(env []string) error {
	filter, err := proc.NewOutputFilter(env)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.filter = filter
	return nil
}

func (s *runSink) Redact(text string) string { return s.filter.Text(text) }

func (s *runSink) RequestPermission(ctx context.Context, req domain.PermissionRequest) (domain.InteractionOutcome, error) {
	return s.svc.broker.RequestPermission(ctx, req)
}

func (s *runSink) Emit(ctx context.Context, ev domain.TurnEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return context.Canceled
	}
	if ev.Kind == "session_bound" {
		if !s.canResume || !ev.SessionResume {
			return nil
		}
		if ev.SessionID == "" || s.Redact(ev.SessionID) != ev.SessionID {
			return domain.NewError(domain.ErrCodeHarnessUnavailable, "The runner returned a session reference that cannot be saved safely. Check the runner configuration. No prompt was sent.")
		}
		if err := s.svc.store.BindRunSession(ctx, s.workID, s.runID, ev.SessionID); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return domain.NewError(domain.ErrCodeStoreBusy, "Could not save the session. Check local storage and retry. No prompt was sent.")
		}
		return nil
	}
	text := ev.Delta
	if text == "" && ev.Summary != "" {
		text = "[" + ev.Kind + "] " + ev.Summary + "\n"
		if s.needsBreak {
			text = "\n" + text
		}
	}
	if text != "" {
		s.needsBreak = !strings.HasSuffix(text, "\n")
		s.append(s.filter.Chunk(text, false), ev)
	}
	return nil
}

// Publish while holding the per-run lock so concurrent callbacks cannot reorder
// the SSE stream relative to the replay cursor.
func (s *runSink) append(text string, ev domain.TurnEvent) {
	if text == "" {
		return
	}
	text = strings.ToValidUTF8(text, "\uFFFD")
	s.seq++
	s.sizes = append(s.sizes, len(text))
	if len(s.sizes) > maxFrameSizes {
		s.sizes = s.sizes[1:]
	}
	if len(text) >= maxRunOutput {
		s.truncated = s.truncated || len(s.tail) > 0 || len(text) > maxRunOutput
		s.tail = append(s.tail[:0], text[len(text)-maxRunOutput:]...)
	} else {
		s.tail = append(s.tail, text...)
		if excess := len(s.tail) - maxRunOutput; excess > 0 {
			s.truncated = true
			s.tail = s.tail[excess:]
		}
	}
	for len(s.tail) > 0 && !utf8.RuneStart(s.tail[0]) {
		s.tail = s.tail[1:]
	}
	s.svc.publish(domain.LiveEvent{
		Kind: "delta", Seq: s.seq, EventType: "run." + cmp.Or(ev.Kind, "text_delta"),
		WorkID: s.workID, RunID: s.runID, Delta: text, Summary: s.Redact(ev.Summary),
	})
}

func (s *runSink) finish() domain.RunOutputPage {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.append(s.filter.Chunk("", true), domain.TurnEvent{Kind: "text_delta"})
	s.sizes = nil
	return s.snapshot()
}

func (s *runSink) snapshot() domain.RunOutputPage {
	page := domain.RunOutputPage{RunID: s.runID, Content: string(s.tail), Truncated: s.truncated}
	if s.seq > 0 {
		page.NextCursor = strconv.FormatInt(s.seq, 10)
	}
	return page
}

// A cursor identifies the last frame the caller has already displayed. When
// its boundary is gone, reset tells the caller to replace, not append.
func replay(page domain.RunOutputPage, sizes []int, cursor string) (domain.RunOutputPage, error) {
	if cursor == "" {
		return page, nil
	}
	since, err := strconv.ParseInt(cursor, 10, 64)
	seq, _ := strconv.ParseInt(page.NextCursor, 10, 64)
	if err != nil || since < 0 || since > seq || strconv.FormatInt(since, 10) != cursor {
		return domain.RunOutputPage{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid run output cursor")
	}
	count := seq - since
	if count <= int64(len(sizes)) {
		n := 0
		for _, size := range sizes[len(sizes)-int(count):] {
			n += size
			if n > len(page.Content) {
				break
			}
		}
		if n <= len(page.Content) {
			page.Content = page.Content[len(page.Content)-n:]
			return page, nil
		}
	}
	page.Reset = true
	return page, nil
}

func (s *Service) GetRunOutput(ctx context.Context, runID, cursor string) (domain.RunOutputPage, error) {
	active := s.activeRun(runID)
	if active.pending != nil {
		return domain.RunOutputPage{RunID: runID, Unavailable: true}, nil
	}
	if out := active.output; out != nil {
		out.mu.Lock()
		defer out.mu.Unlock()
		return replay(out.snapshot(), out.sizes, cursor)
	}
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return domain.RunOutputPage{}, err
	}
	page := domain.RunOutputPage{RunID: runID}
	if run.State.IsTerminal() {
		page, err = s.store.GetRunOutput(ctx, runID)
		if domain.HasCode(err, domain.ErrCodeNotFound) {
			// Legacy runs and runs interrupted before finalization have no checkpoint.
			return domain.RunOutputPage{RunID: runID, Unavailable: true}, nil
		}
		if err != nil {
			return domain.RunOutputPage{}, err
		}
	}
	return replay(page, nil, cursor)
}

// Caller holds the work lock through settlement and any automatic capture.
func (s *Service) saveAgentResult(ctx context.Context, run, next domain.Run, page domain.RunOutputPage, capture *domain.Revision) {
	save := func(state domain.RunState) error {
		return s.store.TransitionRunWithOutput(ctx, run.RunID, state, next, page, capture)
	}
	err := save(domain.RunStateRunning)
	if err != nil {
		// A permission request may have raced the last frame. Never replace
		// a terminal result already recorded by recovery.
		if current, readErr := s.store.GetRun(ctx, run.RunID); readErr == nil {
			if current.State.IsTerminal() {
				return
			}
			err = save(current.State)
			if err != nil && capture != nil {
				// The transaction rolled back. Keep the output even if a new
				// revision cannot be committed alongside it.
				failCapture(&next, err)
				capture = nil
				err = save(current.State)
			}
		}
	}
	if err == nil {
		if capture != nil {
			s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.captured", WorkID: run.WorkID})
		}
		s.publish(domain.LiveEvent{Kind: "change", EventType: "run." + string(next.State), WorkID: run.WorkID, RunID: run.RunID})
		return
	}

	// A full page can exceed remaining disk capacity. A small failure receipt
	// can still release the work without implying successful capture.
	next.State = domain.RunStateFailed
	next.ErrorCode = new("RUN_OUTPUT_UNAVAILABLE")
	next.ErrorMessage = new("Could not save run output. Check storage and inspect the worktree before retrying.")
	s.saveFailure(ctx, run, pendingFailure{run: next})
}

func (s *Service) saveFailure(ctx context.Context, run domain.Run, failure pendingFailure) {
	if s.recordFailure(ctx, run.RunID, failure) != nil {
		// Stop retries the receipt after storage recovers. Drop process output
		// and environment filters now that the child has exited.
		s.runsMu.Lock()
		s.runs[run.RunID] = activeRun{pending: &failure}
		s.runsMu.Unlock()
		s.publish(domain.LiveEvent{Kind: "change", EventType: "run.storage_blocked", WorkID: run.WorkID, RunID: run.RunID})
	}
}

// Preserve resource_state so an unconfirmed process tree still blocks writers.
func (s *Service) recordFailure(ctx context.Context, id string, failure pendingFailure) error {
	current, err := s.store.GetRun(ctx, id)
	if err != nil {
		return err
	}
	event := "run.failed"
	if !current.State.IsTerminal() {
		if failure.check != nil {
			event = "check.failed"
			err = s.store.FinishCheck(ctx, *failure.check, failure.run, nil)
		} else {
			err = s.store.TransitionRun(ctx, id, current.State, failure.run)
		}
		if err != nil {
			return err
		}
	}
	s.runsMu.Lock()
	delete(s.runs, id)
	s.runsMu.Unlock()
	if !current.State.IsTerminal() {
		s.publish(domain.LiveEvent{Kind: "change", EventType: event, WorkID: current.WorkID, RunID: id})
	}
	return nil
}
