package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

type testRenderer struct {
	*renderRecovery
	queue   []func()
	loads   []string
	loadErr error
	prompts int
	answer  bool
}

func newTestRenderer() *testRenderer {
	w := &testRenderer{}
	w.renderRecovery = newRenderRecovery(
		func(f func()) { w.queue = append(w.queue, f) },
		func(target string) error {
			w.loads = append(w.loads, target)
			return w.loadErr
		},
		func() bool { w.prompts++; return w.answer },
	)
	return w
}

func (w *testRenderer) step(t *testing.T) {
	t.Helper()
	if len(w.queue) != 1 {
		t.Fatalf("expected one queued UI callback, got %d", len(w.queue))
	}
	next := w.queue[0]
	w.queue = nil
	next()
}

func TestRenderRecovery(t *testing.T) {
	w := newTestRenderer()
	for i, reason := range []string{"browser-exited", "crashed"} {
		w.gone(reason)
		w.gone(reason)
		if len(w.loads) != i {
			t.Fatal("navigated inside the process failure callback")
		}
		w.step(t)
		if len(w.loads) != i+1 || !w.retry.IsVisible() || w.prompts != 0 {
			t.Fatalf("expected a single automatic recovery for %s", reason)
		}
		w.loaded()
		if w.retry.IsVisible() {
			t.Fatal("retry still offered after load")
		}
	}

	// Even a successful navigation followed by another crash must not reset the limit.
	w.gone("crashed")
	w.step(t)
	w.gone("browser-exited")
	w.failed(nil)
	if w.prompts != 1 || len(w.loads) != 2 || !w.retry.IsVisible() || len(w.queue) != 0 {
		t.Fatal("dismissal must leave the page alone and allow a later retry")
	}
	w.retry.Click(w.retry, nil)
	if len(w.loads) != 3 {
		t.Fatal("tray retry did not navigate")
	}
	w.answer = true
	w.gone("browser-exited")
	w.step(t)
	if w.prompts != 2 || len(w.loads) != 4 {
		t.Fatal("expected one navigation per automatic or confirmed retry")
	}
	for _, target := range w.loads {
		if target != frontend+"/" {
			t.Fatal("recovery navigated away from the workbench entry point")
		}
	}
}

func TestRenderRecoveryFiltersAndFailures(t *testing.T) {
	w := newTestRenderer()
	var output bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&output)
	const private = "https://example.invalid/?code=private-marker"
	failure := &mygo.LoadError{URL: private, Description: private}
	for _, reason := range []string{"unresponsive", "normal", "terminated by API", private} {
		w.gone(reason)
	}
	w.failed(failure)
	w.retry.Click(w.retry, nil)
	if len(w.queue) != 0 || len(w.loads) != 0 || w.retry.IsVisible() {
		t.Fatal("unexpected recovery without a renderer loss")
	}

	w.loadErr = errors.New(private)
	w.gone("browser-exited")
	w.step(t)
	w.loadErr = nil
	w.step(t)
	w.failed(failure)
	w.step(t)
	if len(w.loads) != 2 || w.prompts != 1 || len(w.queue) != 0 {
		t.Fatal("synchronous and asynchronous failures must share the reload limit")
	}
	if output.Len() == 0 || strings.Contains(output.String(), "private-marker") {
		t.Fatal("missing or unsafe renderer diagnostics")
	}
}

func TestRenderRecoveryStopsOnClose(t *testing.T) {
	w := newTestRenderer()
	w.gone("browser-exited")
	w.stop()
	w.step(t)
	w.gone("crashed")
	w.retry.Click(w.retry, nil)
	if len(w.loads) != 0 || w.prompts != 0 || len(w.queue) != 0 {
		t.Fatal("shutdown must suppress queued and late recovery")
	}
}

func TestRenderRecoveryPlatformCrashReasons(t *testing.T) {
	for _, reason := range []string{"browser-exited", "crashed", "exceeded memory limit", "terminated"} {
		w := newTestRenderer()
		w.gone(reason)
		w.step(t)
		if len(w.loads) != 1 || w.loads[0] != workbenchURL {
			t.Fatalf("%q should trigger recovery, got loads %q", reason, w.loads)
		}
	}
}

func TestRenderRecoveryUsesConfiguredEntry(t *testing.T) {
	w := newTestRenderer()
	w.entry = "http://127.0.0.1:5173/"
	w.gone("crashed")
	w.step(t)
	if len(w.loads) != 1 || w.loads[0] != w.entry {
		t.Fatalf("recovery reloaded %q instead of the configured entry %q", w.loads, w.entry)
	}
}

func TestRenderRecoveryQuitDuringPrompt(t *testing.T) {
	w := newTestRenderer()
	w.confirm = func() bool {
		w.gone("crashed")
		w.stop()
		return true
	}
	for range 3 {
		w.gone("crashed")
		w.step(t)
	}
	if len(w.loads) != 2 || len(w.queue) != 0 {
		t.Fatal("a nested event or user response restarted a closing window")
	}
}

func TestRenderRecoveryKeepsPendingDemo(t *testing.T) {
	w := newTestRenderer()
	h, err := startHost(t, "--demo")
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return frontend + "/old" }
	b, err := h.Bootstrap(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	var before string
	for {
		before = snapshot(t, b, webOrigin(), b.BearerToken, 200)
		var snap struct {
			Selected struct {
				Runs         []struct{ State string }
				Interactions []struct{ State string }
			}
		}
		if err := json.Unmarshal([]byte(before), &snap); err != nil {
			t.Fatal(err)
		}
		d := snap.Selected
		if len(d.Runs) == 1 && d.Runs[0].State == "waiting_interaction" &&
			len(d.Interactions) == 1 && d.Interactions[0].State == "pending" {
			break
		}
		select {
		case <-tick.C:
		case <-timeout.C:
			t.Fatal("timed out waiting for the demo approval")
		}
	}
	w.gone("browser-exited")
	w.step(t)
	if len(w.loads) != 1 {
		t.Fatal("expected one navigation")
	}
	h.caller = func(context.Context) string { return w.loads[0] }
	after, err := h.Bootstrap(t.Context())
	if err != nil || after != b || snapshot(t, after, webOrigin(), after.BearerToken, 200) != before {
		t.Fatal("recovery changed the demo engine, work, run or pending approval")
	}
}
