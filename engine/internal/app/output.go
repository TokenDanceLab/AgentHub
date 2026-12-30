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

func (s *runSink) RequestPermission(ctx context.Context, req domain.PermissionRequest) (domain.InteractionOutcome, error) {
	return s.svc.broker.RequestPermission(ctx, req)
}

func (s *runSink) Emit(_ context.Context, ev domain.TurnEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return context.Canceled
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
		WorkID: s.workID, RunID: s.runID, Delta: text, Summary: s.filter.Text(ev.Summary),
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
	if err != nil || since < 0 || since > seq {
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
	if out := s.activeRun(runID).output; out != nil {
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
