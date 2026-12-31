package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestWorkbenchRecovery(t *testing.T) {
	ctx := t.Context()
	origin := workbenchURL
	h, err := startHost(t, "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return origin }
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
	before := WorkbenchState{ThreadID: "a", Drafts: []PromptDraft{{ThreadID: "a", Text: "old"}}}
	after := WorkbenchState{ThreadID: "b", Drafts: []PromptDraft{
		{ThreadID: "a", Text: "edited"},
		{ThreadID: "b", Text: "  继续\n第二行 ", HarnessID: "codex-acp", FreshSessions: []string{"codex-acp"}},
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
	save(next.Page, 1, WorkbenchState{ThreadID: "b"})
	save(p, 101, before)
	cleared := restore()
	if cleared.State.ThreadID != "b" || len(cleared.State.Drafts) != 0 {
		t.Fatal("old renderer revived a cleared draft")
	}
	save(cleared.Page, 1, after)
	h = &HostService{caller: h.caller}
	if r := restore(); r.State.ThreadID != "" || len(r.State.Drafts) != 0 {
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
			s := WorkbenchState{ThreadID: strconv.Itoa(n)}
			if err := h.SaveWorkbench(ctx, r.Page, uint64(n), s); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if latest, err := h.RestoreWorkbench(ctx); err != nil || latest.State.ThreadID != "32" {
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
	state := WorkbenchState{ThreadID: "0"}
	for i := range maxDrafts + 1 {
		state.Drafts = append(state.Drafts, PromptDraft{ThreadID: strconv.Itoa(i), Text: "text"})
	}
	if saved := roundTrip(state); len(saved.Drafts) != maxDrafts || saved.Drafts[0].ThreadID != "0" {
		t.Fatal("expected only the first bounded set of drafts")
	}
	long := strings.Repeat("a", maxThreadIDBytes+1)
	full := strings.Repeat("a", maxDraftBytes)
	want := PromptDraft{ThreadID: "keep", Text: full}
	saved := roundTrip(WorkbenchState{ThreadID: long, Drafts: []PromptDraft{
		{ThreadID: "0", Text: full + "界"}, {ThreadID: long}, {ThreadID: "1", HarnessID: long},
		{ThreadID: "2", FreshSessions: []string{long}}, {ThreadID: "3", FreshSessions: []string{"unknown"}},
		want,
	}})
	if saved.ThreadID != "" || !reflect.DeepEqual(saved.Drafts, []PromptDraft{want}) {
		t.Fatal("oversized entries should be dropped without truncating or retaining stale text")
	}
}

func TestWorkbenchUsesConfiguredRunnerIDsWithoutLosingDrafts(t *testing.T) {
	var ids []string
	var profiles []map[string]string
	for i := range 17 {
		id := "runner-" + strconv.Itoa(i)
		ids = append(ids, id)
	}
	longID := strings.Repeat("界", 85) + "ab" // 257 bytes
	for _, id := range append(ids, longID) {
		profiles = append(profiles, map[string]string{"id": id, "protocol": "acp", "executable": "example-runner"})
	}
	raw, err := json.Marshal(profiles)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "profiles.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	h, err := startHost(t, "--data-dir", t.TempDir(), "--harnesses", path)
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return workbenchURL }
	ctx := t.Context()
	r, err := h.RestoreWorkbench(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state := WorkbenchState{ThreadID: "many", Drafts: []PromptDraft{
		{ThreadID: "many", Text: "  independent choices\n", HarnessID: ids[16], FreshSessions: slices.Clone(ids)},
		{ThreadID: "long", Text: "保留输入", HarnessID: longID, FreshSessions: []string{longID}},
		{ThreadID: "mixed", Text: "still here", HarnessID: "missing", FreshSessions: []string{"missing", ids[1], ids[1], ids[2]}},
	}}
	if err := h.SaveWorkbench(ctx, r.Page, 1, state); err != nil {
		t.Fatal(err)
	}
	restored, err := h.RestoreWorkbench(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := restored.State
	if got.ThreadID != "many" || len(got.Drafts) != 3 {
		t.Fatalf("restored %d of 3 drafts", len(got.Drafts))
	}
	if !reflect.DeepEqual(got.Drafts[:2], state.Drafts[:2]) {
		t.Fatal("configured preferences or text lost")
	}
	if d := got.Drafts[2]; d.ThreadID != "mixed" || d.Text != "still here" || d.HarnessID != "" || !slices.Equal(d.FreshSessions, ids[1:3]) {
		t.Fatalf("unknown or duplicate IDs affected the draft: %+v", d)
	}
}
