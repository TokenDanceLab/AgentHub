package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestSummaryAfterUnterminatedText(t *testing.T) {
	ch := make(chan domain.LiveEvent, 4)
	sink := liveSink(ch)
	svc := sink.svc
	var live strings.Builder
	for _, ev := range []domain.TurnEvent{{Kind: "text_delta", Delta: "Inspecting."}, {Kind: "tool_call", Summary: "Read sum.go"}, {Kind: "tool_result", Summary: "ok"}} {
		if err := sink.Emit(t.Context(), ev); err != nil {
			t.Fatal(err)
		}
		select {
		case frame := <-ch:
			live.WriteString(frame.Delta)
		default:
			t.Fatal("missing live frame")
		}
	}
	out, err := svc.GetRunOutput(t.Context(), "r", "")
	if err != nil || out.Content != "Inspecting.\n[tool_call] Read sum.go\n[tool_result] ok\n" || live.String() != out.Content || out.NextCursor != "3" {
		t.Fatalf("live %q replay %+v err %v", live.String(), out, err)
	}
}

type chanBus struct{ ch chan domain.LiveEvent }

func (b chanBus) Publish(ev domain.LiveEvent) {
	if b.ch != nil {
		select {
		case b.ch <- ev:
		default:
		}
	}
}

func (b chanBus) Subscribe(context.Context) (<-chan domain.LiveEvent, error) { return b.ch, nil }

func liveSink(ch chan domain.LiveEvent) *runSink {
	s := &Service{events: chanBus{ch: ch}}
	sink := &runSink{svc: s, runID: "r"}
	s.runs = map[string]activeRun{"r": {output: sink}}
	return sink
}

func TestReplayRetainsUTF8TailAndRepairsGaps(t *testing.T) {
	sink := liveSink(nil)
	for _, text := range []string{"lost", strings.Repeat("文", 90000), "FINAL"} {
		if err := sink.Emit(t.Context(), domain.TurnEvent{Delta: text}); err != nil {
			t.Fatal(err)
		}
	}
	page := func(cursor string) domain.RunOutputPage {
		t.Helper()
		p, err := sink.svc.GetRunOutput(t.Context(), "r", cursor)
		if err != nil || !p.Truncated || p.NextCursor != "3" {
			t.Fatalf("cursor %q: truncated=%v, next=%s, err=%v", cursor, p.Truncated, p.NextCursor, err)
		}
		return p
	}
	tail := page("")
	if tail.Reset || !utf8.ValidString(tail.Content) || len(tail.Content) > 256<<10 ||
		len(tail.Content) < (256<<10)-2 || !strings.HasSuffix(tail.Content, "文FINAL") {
		t.Fatalf("invalid replay tail of %d bytes", len(tail.Content))
	}
	if stale := page("1"); !stale.Reset || stale.Content != tail.Content {
		t.Fatal("partially retained frame needs a fresh window")
	}
	if delta := page("2"); delta.Reset || delta.Content != "FINAL" {
		t.Fatal("lost incremental tail")
	}
	if current := page("3"); current.Reset || current.Content != "" {
		t.Fatal("replayed acknowledged frames")
	}
	for _, cursor := range []string{"-1", "bad", "4", "99999999999999999999999"} {
		if _, err := sink.svc.GetRunOutput(t.Context(), "r", cursor); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
			t.Errorf("cursor %q: %v", cursor, err)
		}
	}
}

func TestOutputMasksSplitValuesBeforeReplayAndLiveEvents(t *testing.T) {
	ch := make(chan domain.LiveEvent, 10)
	sink := liveSink(ch)
	if err := sink.configure([]string{"CUSTOM=private-value", "OTHER=private"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []domain.TurnEvent{
		{Delta: "hello pri"}, {Delta: "vate"}, {Delta: "-value"},
		{Kind: "tool_call", Summary: "read private-value"}, {Delta: "priv"},
	} {
		if err := sink.Emit(t.Context(), e); err != nil {
			t.Fatal(err)
		}
		page, err := sink.svc.GetRunOutput(t.Context(), "r", "")
		if err != nil || strings.Contains(page.Content, "pri") {
			t.Fatalf("incomplete redaction before completion: %q, %v", page.Content, err)
		}
	}
	saved := sink.finish(false)
	close(ch)
	var live strings.Builder
	for frame := range ch {
		live.WriteString(frame.Delta)
		if strings.Contains(frame.Summary, "private") {
			t.Fatal("raw value in live summary")
		}
	}
	if live.String() != "hello [REDACTED]\n[tool_call] read [REDACTED]\npriv" || saved.Content != live.String() {
		t.Fatalf("live %q saved %q", live.String(), saved.Content)
	}
}

func TestReplayExpiresFrameIndexIndependentlyOfText(t *testing.T) {
	sink := liveSink(nil)
	for range maxFrameSizes + 2 {
		if err := sink.Emit(t.Context(), domain.TurnEvent{Delta: "."}); err != nil {
			t.Fatal(err)
		}
	}
	old, err := sink.svc.GetRunOutput(t.Context(), "r", "1")
	if err != nil || !old.Reset || old.Truncated || len(old.Content) != maxFrameSizes+2 {
		t.Fatalf("cursor outside index: %v, reset=%v, bytes=%d", err, old.Reset, len(old.Content))
	}
	current, err := sink.svc.GetRunOutput(t.Context(), "r", "2")
	if err != nil || current.Reset || len(current.Content) != maxFrameSizes {
		t.Fatalf("cursor at boundary: %v, reset=%v, bytes=%d", err, current.Reset, len(current.Content))
	}
}

type sessionBindingStore struct {
	domain.Store
	work, run, session string
	failure            error
}

func (s *sessionBindingStore) BindRunSession(_ context.Context, work, run, session string) error {
	s.work, s.run, s.session = work, run, session
	return s.failure
}

func TestBindingPersistsOnlyNegotiatedNonSecretReferences(t *testing.T) {
	const secret = "private-session-credential"
	for _, tc := range []struct {
		name                  string
		permitted, negotiated bool
		id, want              string
	}{
		{"enabled", true, true, "session-1", "session-1"},
		{"disabled profile", false, true, "session-1", ""},
		{"no capability", true, false, "session-1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := &sessionBindingStore{}
			sink := liveSink(nil)
			sink.threadID = "work"
			sink.svc.store = recorder
			sink.canResume = tc.permitted
			if err := sink.configure([]string{"TEST_API_KEY=" + secret}); err != nil {
				t.Fatal(err)
			}
			if err := sink.Emit(t.Context(), domain.TurnEvent{Kind: "session_bound", SessionID: tc.id, SessionResume: tc.negotiated}); err != nil {
				t.Fatal(err)
			}
			if recorder.session != tc.want || (tc.want != "" && (recorder.work != "work" || recorder.run != "r")) {
				t.Fatal("unexpected session binding")
			}
			if got := sink.finish(false); got.Content != "" || got.NextCursor != "" {
				t.Fatal("binding leaked into run output")
			}
		})
	}
	for _, id := range []string{"", "ref-" + secret} {
		recorder := &sessionBindingStore{}
		sink := liveSink(nil)
		sink.svc.store = recorder
		sink.canResume = true
		if err := sink.configure([]string{"AGENT_MODEL=" + secret}); err != nil {
			t.Fatal(err)
		}
		err := sink.Emit(t.Context(), domain.TurnEvent{Kind: "session_bound", SessionID: id, SessionResume: true})
		if !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) || strings.Contains(err.Error(), secret) || recorder.run != "" || sink.finish(true).Content != "" {
			t.Fatal("unsafe session reference must stop the prompt without recording or disclosing it")
		}
	}
	recorder := &sessionBindingStore{failure: errors.New(secret)}
	sink := liveSink(nil)
	sink.svc.store = recorder
	sink.canResume = true
	err := sink.Emit(t.Context(), domain.TurnEvent{Kind: "session_bound", SessionID: "id", SessionResume: true})
	if !domain.HasCode(err, domain.ErrCodeStoreBusy) || strings.Contains(err.Error(), secret) {
		t.Fatal("binding failure must stop the prompt without exposing storage details")
	}
}
