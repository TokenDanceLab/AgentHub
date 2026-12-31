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
	maxRunOutput  = 256 << 10
	maxFrameSizes = 1024
)

type runSink struct {
	svc             *Service
	threadID, runID string
	canResume       bool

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
		if err := s.svc.store.BindRunSession(ctx, s.threadID, s.runID, ev.SessionID); err != nil {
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
		ThreadID: s.threadID, RunID: s.runID, Delta: text, Summary: s.Redact(ev.Summary),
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
			return domain.RunOutputPage{RunID: runID, Unavailable: true}, nil
		}
		if err != nil {
			return domain.RunOutputPage{}, err
		}
	}
	return replay(page, nil, cursor)
}

func (s *Service) saveAgentResult(ctx context.Context, run, next domain.Run, page domain.RunOutputPage, capture *domain.Revision) {
	save := func(state domain.RunState) error {
		return s.store.TransitionRunWithOutput(ctx, run.RunID, state, next, page, capture)
	}
	err := save(domain.RunStateRunning)
	if err != nil {
		if current, readErr := s.store.GetRun(ctx, run.RunID); readErr == nil {
			if current.State.IsTerminal() {
				return
			}
			err = save(current.State)
			if err != nil && capture != nil {
				failCapture(&next, err)
				capture = nil
				err = save(current.State)
			}
		}
	}
	if err == nil {
		if capture != nil {
			s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.captured", ThreadID: run.ThreadID})
		}
		s.publish(domain.LiveEvent{Kind: "change", EventType: "run." + string(next.State), ThreadID: run.ThreadID, RunID: run.RunID})
		return
	}

	next.State = domain.RunStateFailed
	next.ErrorCode = new("RUN_OUTPUT_UNAVAILABLE")
	next.ErrorMessage = new("Could not save run output. Check storage before retrying.")
	s.saveFailure(ctx, run, pendingFailure{run: next})
}

func (s *Service) saveFailure(ctx context.Context, run domain.Run, failure pendingFailure) {
	if s.recordFailure(ctx, run.RunID, failure) != nil {
		s.runsMu.Lock()
		s.runs[run.RunID] = activeRun{pending: &failure}
		s.runsMu.Unlock()
		s.publish(domain.LiveEvent{Kind: "change", EventType: "run.storage_blocked", ThreadID: run.ThreadID, RunID: run.RunID})
	}
}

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
		s.publish(domain.LiveEvent{Kind: "change", EventType: event, ThreadID: current.ThreadID, RunID: id})
	}
	return nil
}
