package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "text/event-stream")
		return
	}
	var since int64
	if raw := r.URL.Query().Get("since"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		since = n
	} else if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n >= 0 {
			since = n
		}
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

	events, err := s.svc.SubscribeEventsSince(ctx, since)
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
			if event.Kind != "delta" && event.Kind != "change" && event.Kind != "reset" {
				continue
			}
			data, marshalErr := json.Marshal(event)
			if marshalErr != nil {
				return
			}
			if (event.Kind == "change" || event.Kind == "reset") && event.Seq > 0 {
				_, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.Seq, event.Kind, data)
			} else {
				_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Kind, data)
			}
		}
		if err != nil || ctl.Flush() != nil {
			return
		}
	}
}
