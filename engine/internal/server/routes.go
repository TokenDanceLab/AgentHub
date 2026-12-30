package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

var okResponse = map[string]bool{"ok": true}

func rejectBody(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		reject(w, domain.ErrCodeRequestTooLarge)
	} else {
		reject(w, domain.ErrCodeInvalidRequest)
	}
}

// Read through MaxBytesReader before decoding. A large body with a malformed
// prefix must still return 413, including when sent with chunked encoding.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		rejectBody(w, err)
		return false
	}
	if dst == nil {
		if len(body) == 0 {
			return true
		}
		dst = &struct{}{}
	}
	body = bytes.Trim(body, " \r\n\t")
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if len(body) == 0 || body[0] != '{' || dec.Decode(dst) != nil || dec.InputOffset() != int64(len(body)) {
		reject(w, domain.ErrCodeInvalidRequest)
		return false
	}
	return true
}

// action accepts an empty body or {} for commands with only a path parameter.
func action[T any](status int, call func(context.Context, string) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !decode(w, r, nil) {
			return
		}
		out, err := call(r.Context(), r.PathValue("id"))
		writeJSON(w, status, out, err)
	}
}

func command[In, Out any](status int, call func(context.Context, In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in In
		if !decode(w, r, &in) {
			return
		}
		out, err := call(r.Context(), in)
		writeJSON(w, status, out, err)
	}
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	svc := s.svc
	mux.HandleFunc("GET /v2/snapshot", func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.GetSnapshot(r.Context(), r.URL.Query().Get("work_id"))
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /v2/revisions/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		out, err := svc.GetRevisionDiff(r.Context(), domain.DiffRequest{
			WorkID: q.Get("work_id"), RevisionID: r.PathValue("id"),
			ContentDigest: q.Get("content_digest"), Cursor: q.Get("cursor"),
		})
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /v2/runs/{id}/output", func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.GetRunOutput(r.Context(), r.PathValue("id"), r.URL.Query().Get("cursor"))
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /v2/events", s.events)
	mux.HandleFunc("GET /v2/harnesses", func(w http.ResponseWriter, r *http.Request) {
		profiles, err := svc.ListHarnesses(r.Context())
		if profiles == nil {
			profiles = []domain.HarnessProfile{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"harnesses": profiles}, err)
	})
	mux.HandleFunc("POST /v2/harnesses/{id}/probe", action(http.StatusOK, svc.ProbeHarness))
	mux.HandleFunc("POST /v2/repos", command(http.StatusCreated, svc.RegisterRepo))
	mux.HandleFunc("POST /v2/works", func(w http.ResponseWriter, r *http.Request) {
		var in domain.CreateWorkInput
		if !decode(w, r, &in) {
			return
		}
		work, run, err := svc.CreateWork(r.Context(), in)
		writeJSON(w, http.StatusCreated, map[string]any{"work": work, "run": run}, err)
	})
	mux.HandleFunc("POST /v2/works/{id}/runs", func(w http.ResponseWriter, r *http.Request) {
		var in domain.StartRunInput
		if !decode(w, r, &in) {
			return
		}
		if in.WorkID != "" && in.WorkID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.WorkID = r.PathValue("id")
		out, err := svc.StartRun(r.Context(), in)
		writeJSON(w, http.StatusAccepted, out, err)
	})
	mux.HandleFunc("POST /v2/runs/{id}/cancel", action(http.StatusAccepted, func(ctx context.Context, id string) (any, error) {
		return okResponse, svc.CancelRun(ctx, id)
	}))
	mux.HandleFunc("POST /v2/works/{id}/revisions", action(http.StatusCreated, svc.CaptureRevision))
	mux.HandleFunc("POST /v2/works/{id}/sync-base", action(http.StatusCreated, svc.SyncBase))
	mux.HandleFunc("POST /v2/interactions/{id}/decide", func(w http.ResponseWriter, r *http.Request) {
		var in domain.DecideInteractionInput
		if !decode(w, r, &in) {
			return
		}
		if in.InteractionID != "" && in.InteractionID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.InteractionID = r.PathValue("id")
		writeJSON(w, http.StatusOK, okResponse, svc.DecideInteraction(r.Context(), in))
	})
	mux.HandleFunc("POST /v2/checks", command(http.StatusAccepted, svc.StartCheck))
	mux.HandleFunc("POST /v2/decisions", command(http.StatusCreated, svc.RecordDecision))
	mux.HandleFunc("POST /v2/deliveries", func(w http.ResponseWriter, r *http.Request) {
		var in domain.DeliverInput
		if !decode(w, r, &in) {
			return
		}
		status := http.StatusAccepted
		switch in.Op {
		case "probe":
			status = http.StatusOK
		case "deliver":
		default:
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		out, err := svc.Deliver(r.Context(), in)
		writeJSON(w, status, out, err)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		reject(w, domain.ErrCodeNotFound)
	})
	return mux
}
