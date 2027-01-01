// Package eventbus provides a bounded, non-blocking fan-out hub for domain
// LiveEvents with explicit overflow signaling so slow consumers re-sync cleanly.
package eventbus

import (
	"context"
	"sync"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const defaultBufferSize = 64

type subscriber struct {
	ch       chan domain.LiveEvent
	overflow bool
}

// Hub implements domain.EventBus with per-subscriber bounded queues.
type Hub struct {
	bufSize int
	mu      sync.Mutex
	subs    map[*subscriber]struct{}
}

var _ domain.EventBus = (*Hub)(nil)

func New() *Hub {
	return NewWithBuffer(defaultBufferSize)
}

func NewWithBuffer(bufSize int) *Hub {
	if bufSize <= 0 {
		bufSize = defaultBufferSize
	}
	return &Hub{
		bufSize: bufSize,
		subs:    make(map[*subscriber]struct{}),
	}
}

func (h *Hub) Publish(ev domain.LiveEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs {
		if sub.overflow {
			select {
			case sub.ch <- domain.LiveEvent{Kind: "change", EventType: "events.overflow"}:
				sub.overflow = false
			default:
				continue
			}
		}
		select {
		case sub.ch <- ev:
		default:
			sub.overflow = true
		}
	}
}

func (h *Hub) Subscribe(ctx context.Context) (<-chan domain.LiveEvent, error) {
	sub := &subscriber{ch: make(chan domain.LiveEvent, h.bufSize)}
	h.mu.Lock()
	h.subs[sub] = struct{}{}
	h.mu.Unlock()

	go func() {
		<-ctx.Done()
		h.mu.Lock()
		delete(h.subs, sub)
		close(sub.ch)
		h.mu.Unlock()
	}()
	return sub.ch, nil
}
