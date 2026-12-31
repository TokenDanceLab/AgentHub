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
	h.pick = func(string) ([]string, error) { t.Fatal("demo opened a real picker"); return nil, nil }
	if _, err := h.PickProjectDirectory(t.Context()); err == nil {
		t.Fatal("demo allowed adding project")
	}
	b, err := h.Bootstrap(t.Context())
	if err != nil || !b.DemoMode || b.DemoThreadID == "" {
		t.Fatalf("demo bootstrap: %v", err)
	}
	body := snapshot(t, b, webOrigin(), b.BearerToken, 200)
	if !strings.Contains(body, b.DemoThreadID) {
		t.Fatal("demo thread absent")
	}
	if profiles := harnessProtocols(t, body); len(profiles) != 1 || profiles["demo"] != "demo" {
		t.Fatal("expected only the scripted demo harness")
	}
}
