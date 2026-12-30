package main

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestWorkbenchRecovery(t *testing.T) {
	ctx := t.Context()
	origin := workbenchURL
	h := &HostService{caller: func(context.Context) string { return origin }}
	restore := func() RestoredWorkbench {
		t.Helper()
		r, err := h.RestoreWorkbench(ctx)
		if err != nil || r.Page == 0 {
			t.Fatalf("restore: %v", err)
		}
		return r
	}
	save := func(page, seq uint64, state WorkbenchState) {
		t.Helper()
		if err := h.SaveWorkbench(ctx, page, seq, state); err != nil {
			t.Fatal(err)
		}
	}
	before := WorkbenchState{WorkID: "a", Drafts: []PromptDraft{{WorkID: "a", Text: "old"}}}
	after := WorkbenchState{WorkID: "b", Drafts: []PromptDraft{
		{WorkID: "a", Text: "edited"},
		{WorkID: "b", Text: "  继续\n第二行 ", HarnessID: "second", FreshSessions: []string{"second"}},
	}}
	p := restore().Page
	save(p, 1, before)
	origin = "mygo://localhost.evil/"
	if r, err := h.RestoreWorkbench(ctx); !errors.Is(err, errCaller) || len(r.State.Drafts) != 0 {
		t.Fatal("untrusted read")
	}
	if err := h.SaveWorkbench(ctx, p, 100, after); !errors.Is(err, errCaller) {
		t.Fatal("untrusted write")
	}
	origin = workbenchURL
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.RestoreWorkbench(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal("a discarded page claimed the workbench")
	}
	save(p, 3, after)
	save(p, 2, before)
	save(p, 3, before)
	next := restore()
	if next.Page == p || !reflect.DeepEqual(next.State, after) {
		t.Fatal("late or duplicate save replaced the latest input")
	}
	save(next.Page, 1, WorkbenchState{WorkID: "b"})
	save(p, 101, before)
	cleared := restore()
	if cleared.State.WorkID != "b" || len(cleared.State.Drafts) != 0 {
		t.Fatal("old renderer revived a cleared draft")
	}
	save(cleared.Page, 1, after)
	h = &HostService{caller: h.caller}
	if r := restore(); r.State.WorkID != "" || len(r.State.Drafts) != 0 {
		t.Fatal("new host inherited the prior host's input")
	}
}

func TestConcurrentWorkbenchSaves(t *testing.T) {
	ctx := t.Context()
	h := HostService{caller: func(context.Context) string { return workbenchURL }}
	r, err := h.RestoreWorkbench(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for n := 1; n <= 32; n++ {
		wg.Go(func() {
			s := WorkbenchState{WorkID: strconv.Itoa(n)}
			if err := h.SaveWorkbench(ctx, r.Page, uint64(n), s); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if latest, err := h.RestoreWorkbench(ctx); err != nil || latest.State.WorkID != "32" {
		t.Fatal("concurrent saves lost the newest selection")
	}
}

func TestWorkbenchLimits(t *testing.T) {
	ctx := t.Context()
	h := HostService{caller: func(context.Context) string { return workbenchURL }}
	r, err := h.RestoreWorkbench(ctx)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip := func(state WorkbenchState) WorkbenchState {
		t.Helper()
		if err := h.SaveWorkbench(ctx, r.Page, 1, state); err != nil {
			t.Fatal(err)
		}
		r, err = h.RestoreWorkbench(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return r.State
	}
	state := WorkbenchState{WorkID: "0"}
	for i := range maxDrafts + 1 {
		state.Drafts = append(state.Drafts, PromptDraft{WorkID: strconv.Itoa(i), Text: "text"})
	}
	if saved := roundTrip(state); len(saved.Drafts) != maxDrafts || saved.Drafts[0].WorkID != "0" {
		t.Fatal("expected only the first bounded set of drafts")
	}
	long := strings.Repeat("a", maxIDBytes+1)
	full := strings.Repeat("a", maxDraftBytes)
	want := PromptDraft{WorkID: "keep", Text: full}
	saved := roundTrip(WorkbenchState{WorkID: long, Drafts: []PromptDraft{
		{WorkID: "0", Text: full + "界"}, {WorkID: long}, {WorkID: "1", HarnessID: long},
		{WorkID: "2", FreshSessions: []string{long}}, {WorkID: "3", FreshSessions: make([]string, maxFreshSessions+1)},
		want,
	}})
	if saved.WorkID != "" || !reflect.DeepEqual(saved.Drafts, []PromptDraft{want}) {
		t.Fatal("oversized entries should be dropped without truncating or retaining stale text")
	}
}
