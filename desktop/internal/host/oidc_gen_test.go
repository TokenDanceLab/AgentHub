package host

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestOidcNewStartDoesNotKillPreviousCallbackFlow locks down the race where
// starting a second callback server must never be shut down by the first
// server's post-callback stop.
func TestOidcNewStartDoesNotKillPreviousCallbackFlow(t *testing.T) {
	rec := newEventRecorder()
	firstPort := freePort(t)
	secondPort := freePort(t)
	secondBind := fmt.Sprintf("127.0.0.1:%d", secondPort)
	svc := &OidcService{
		BindAddr: fmt.Sprintf("127.0.0.1:%d", firstPort),
		Emit:     rec.emit,
		Getenv:   func(string) string { return "" },
	}

	// First server receives a real callback (generation 1), which triggers
	// its self-stop asynchronously.
	if _, err := svc.StartOidcCallbackServer(context.Background()); err != nil {
		t.Fatalf("first start: %v", err)
	}
	firstBind := fmt.Sprintf("127.0.0.1:%d", firstPort)
	resp1, _ := doCallbackRequest(t, firstPort, firstBind, "/callback?code=c1&state=s1&iss=https%3A%2F%2Faccount.example")
	if resp1.StatusCode != 200 {
		t.Fatalf("first callback status = %d", resp1.StatusCode)
	}
	firstEv := rec.wait(t, 2*time.Second)
	if p := firstEv.payload.(OidcCallbackPayload); p.Code != "c1" {
		t.Fatalf("first payload = %+v", p)
	}

	// Start a second server before the first server's post-callback stop has
	// necessarily run (generation 2). The first server's stop must not affect it.
	svc.BindAddr = secondBind
	if _, err := svc.StartOidcCallbackServer(context.Background()); err != nil {
		t.Fatalf("second start: %v", err)
	}
	t.Cleanup(svc.Stop)

	resp2, _ := doCallbackRequest(t, secondPort, secondBind, "/callback?code=c2&state=s2&iss=https%3A%2F%2Faccount.example")
	if resp2.StatusCode != 200 {
		t.Fatalf("second callback status = %d", resp2.StatusCode)
	}
	ev := rec.wait(t, 2*time.Second)
	payload := ev.payload.(OidcCallbackPayload)
	if payload.Code != "c2" {
		t.Fatalf("payload = %+v", payload)
	}
}
