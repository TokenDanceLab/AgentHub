package app

import (
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestSummaryAfterUnterminatedText(t *testing.T) {
	ch := make(chan domain.LiveEvent, 4)
	svc := &Service{runOut: map[string]*strings.Builder{}, runSeq: map[string]int64{}, runTrunc: map[string]bool{}, subs: map[chan domain.LiveEvent]struct{}{ch: {}}}
	sink := runSink{svc: svc, runID: "r"}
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
