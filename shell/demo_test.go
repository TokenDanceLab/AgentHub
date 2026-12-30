package main

import (
	"context"
	"strings"
	"testing"
)

func TestDemoHost(t *testing.T) {
	h, err := startHost(t, "--demo")
	if err != nil {
		t.Fatal(err)
	}
	h.caller = func(context.Context) string { return frontend + "/" }
	h.pick = func() ([]string, error) { t.Fatal("demo opened a real picker"); return nil, nil }
	if _, err := h.PickRepoDirectory(t.Context()); err == nil {
		t.Fatal("demo allowed repo")
	}
	b, err := h.Bootstrap(t.Context())
	if err != nil || !b.DemoMode || b.DemoWorkID == "" {
		t.Fatalf("demo bootstrap: %v", err)
	}
	body := snapshot(t, b, webOrigin(), b.BearerToken, 200)
	if !strings.Contains(body, b.DemoWorkID) {
		t.Fatal("demo work absent")
	}
	if profiles := harnessProtocols(t, body); len(profiles) != 1 || profiles["demo"] != "demo" {
		t.Fatal("expected only the scripted demo harness")
	}
}
