package eventbus

import (
	"context"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestHubFanOutAndOverflowSignal(t *testing.T) {
	hub := NewWithBuffer(2)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ch, err := hub.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Fill buffer + trigger overflow.
	hub.Publish(domain.LiveEvent{Kind: "change", EventType: "e1"})
	hub.Publish(domain.LiveEvent{Kind: "change", EventType: "e2"})
	hub.Publish(domain.LiveEvent{Kind: "change", EventType: "e3"}) // dropped -> marks overflow

	if got := <-ch; got.EventType != "e1" {
		t.Fatalf("expected e1, got %+v", got)
	}
	if got := <-ch; got.EventType != "e2" {
		t.Fatalf("expected e2, got %+v", got)
	}

	// Next publish must emit events.overflow before the new event so clients re-sync.
	hub.Publish(domain.LiveEvent{Kind: "change", EventType: "e4"})
	select {
	case got := <-ch:
		if got.EventType != "events.overflow" {
			t.Fatalf("expected events.overflow after drop, got %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for overflow signal")
	}
	select {
	case got := <-ch:
		if got.EventType != "e4" {
			t.Fatalf("expected e4 after overflow, got %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for e4")
	}

	// Cancellation closes subscriber channel cleanly.
	cancel()
	select {
	case _, open := <-ch:
		if open {
			t.Fatal("expected channel closed after cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for close")
	}
}
