package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "text/event-stream")
		return
	}
	ctl := http.NewResponseController(w)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// Let net/http finish the chunked response on shutdown, but bound the
	// wait if a stalled client has already blocked a flush.
	done := make(chan struct{})
	stop := context.AfterFunc(s.streams, func() {
		cancel()
		_ = ctl.SetWriteDeadline(time.Now().Add(time.Second))
		close(done)
	})
	defer func() {
		if !stop() {
			<-done // The controller cannot outlive this handler.
		}
	}()

	events, err := s.svc.SubscribeEvents(ctx)
	if err != nil {
		writeJSON(w, 0, nil, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	// Forwarding proxies may buffer headers until the first body bytes arrive.
	if _, err := io.WriteString(w, ": connected\n\n"); err != nil || ctl.Flush() != nil {
		return
	}
	ticker := time.NewTicker(s.heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, err = io.WriteString(w, ": keepalive\n\n")
		case event, open := <-events:
			if !open {
				return
			}
			if event.Kind != "delta" && event.Kind != "change" {
				continue
			}
			data, marshalErr := json.Marshal(event)
			if marshalErr != nil {
				return
			}
			_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Kind, data)
		}
		if err != nil || ctl.Flush() != nil {
			return
		}
	}
}
