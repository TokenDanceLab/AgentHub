package main

import (
	"context"
	"strings"
	"testing"
)

func TestDemoHost(t *testing.T) {
	h, err := start(t.Context(), true, "")
	if err != nil {
		t.Fatal(err)
	}
	defer h.engine.Shutdown(nil)
	h.caller = func(context.Context) string { return frontend + "/" }
	h.pick = func() ([]string, error) { t.Fatal("demo opened a real picker"); return nil, nil }
	if _, err := h.PickRepoDirectory(t.Context()); err == nil {
		t.Fatal("demo allowed repo")
	}
	b, err := h.Bootstrap(t.Context())
	if err != nil || !b.DemoMode || b.DemoWorkID == "" {
		t.Fatalf("demo bootstrap: %v", err)
	}
	if !strings.Contains(snapshot(t, b, webOrigin(), b.BearerToken, 200), b.DemoWorkID) {
		t.Fatal("demo work absent")
	}
	if err := h.engine.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
}
