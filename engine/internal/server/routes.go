package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

var okResponse = map[string]bool{"ok": true}

func isHTMLFile(relPath string) bool {
	ext := strings.ToLower(filepath.Ext(strings.ReplaceAll(relPath, "\\", "/")))
	return ext == ".html" || ext == ".htm"
}

func attachmentDisposition(relPath string) string {
	name := filepath.Base(strings.ReplaceAll(relPath, "\\", "/"))
	var b strings.Builder
	for _, r := range name {
		if r == '"' || r == '\\' || r == '/' || r < 0x20 || r == 0x7f {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	safe := strings.TrimSpace(b.String())
	if safe == "" || safe == "." || safe == ".." {
		safe = "download"
	}
	return `attachment; filename="` + safe + `"`
}

func rejectBody(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		reject(w, domain.ErrCodeRequestTooLarge)
	} else {
		reject(w, domain.ErrCodeInvalidRequest)
	}
}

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

func decodeOptional(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		rejectBody(w, err)
		return false
	}
	body = bytes.Trim(body, " \r\n\t")
	if len(body) == 0 {
		return true
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if body[0] != '{' || dec.Decode(dst) != nil || dec.InputOffset() != int64(len(body)) {
		reject(w, domain.ErrCodeInvalidRequest)
		return false
	}
	return true
}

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

	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.GetHealth(r.Context())
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/snapshot", func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.GetSnapshot(r.Context(), r.URL.Query().Get("thread_id"))
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit := 0
		if raw := q.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				reject(w, domain.ErrCodeInvalidRequest)
				return
			}
			limit = n
		}
		out, err := svc.SearchHistory(r.Context(), q.Get("q"), q.Get("project_id"), limit)
		if err == nil && out.Matches == nil {
			out.Matches = []domain.HistorySearchMatch{}
		}
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/skills", func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.ListSkills(r.Context(), r.URL.Query().Get("project_id"))
		if list == nil {
			list = []domain.SkillSummary{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"skills": list}, err)
	})
	mux.HandleFunc("PATCH /api/v1/environment/settings", command(http.StatusOK, svc.UpdateEnvironmentSettings))

	mux.HandleFunc("GET /api/v1/threads/{id}", func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.GetThreadDetail(r.Context(), r.PathValue("id"))
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/threads/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		out, err := svc.ExportThread(r.Context(), r.PathValue("id"), q.Get("format"))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, nil, err)
			return
		}
		w.Header().Set("Content-Type", out.ContentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if q.Get("download") == "1" {
			w.Header().Set("Content-Disposition", attachmentDisposition(out.Filename))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Body)
	})
	mux.HandleFunc("GET /api/v1/threads/{id}/transcript", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		beforeAttempt, limit := 0, 0
		if raw := q.Get("before_attempt"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 {
				reject(w, domain.ErrCodeInvalidRequest)
				return
			}
			beforeAttempt = n
		}
		if raw := q.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				reject(w, domain.ErrCodeInvalidRequest)
				return
			}
			limit = n
		}
		out, err := svc.GetThreadTranscript(r.Context(), r.PathValue("id"), beforeAttempt, limit)
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/threads/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		out, err := svc.GetLiveDiff(r.Context(), r.PathValue("id"), q.Get("repo"), q.Get("cursor"))
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/threads/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		out, err := svc.ListFiles(r.Context(), "thread", r.PathValue("id"), q.Get("q"), limit)
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/projects/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		out, err := svc.ListFiles(r.Context(), "project", r.PathValue("id"), q.Get("q"), limit)
		writeJSON(w, http.StatusOK, out, err)
	})
	serveRaw := func(w http.ResponseWriter, r *http.Request, scope, rel string) {
		abs, mimeType, size, err := svc.ResolveWorkspaceFile(r.Context(), scope, r.PathValue("id"), rel)
		if err != nil {
			writeJSON(w, http.StatusOK, nil, err)
			return
		}
		f, err := os.Open(abs) // #nosec G304,G703 -- resolved inside authorized workspace by service.
		if err != nil {
			reject(w, domain.ErrCodeNotFound)
			return
		}
		defer func() { _ = f.Close() }()
		// HTML previews run in an opaque origin (no allow-same-origin) so inline
		// scripts/styles work without exposing the parent app or its CSP.
		q := r.URL.Query()
		if q.Get("preview") == "html" && isHTMLFile(rel) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "sandbox allow-scripts")
		} else {
			w.Header().Set("Content-Type", mimeType)
			w.Header().Set("Content-Security-Policy", "sandbox")
			if q.Get("download") == "1" && q.Get("preview") != "html" {
				w.Header().Set("Content-Disposition", attachmentDisposition(rel))
			}
		}
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, io.LimitReader(f, size))
	}
	serveWorkspaceFile := func(scope string, forceRaw bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			rel := q.Get("path")
			if forceRaw || q.Get("raw") == "1" {
				serveRaw(w, r, scope, rel)
				return
			}
			out, err := svc.ReadFilePreview(r.Context(), scope, r.PathValue("id"), rel)
			writeJSON(w, http.StatusOK, out, err)
		}
	}
	mux.HandleFunc("GET /api/v1/threads/{id}/file", serveWorkspaceFile("thread", false))
	mux.HandleFunc("GET /api/v1/projects/{id}/file", serveWorkspaceFile("project", false))
	mux.HandleFunc("GET /api/v1/threads/{id}/files/raw", serveWorkspaceFile("thread", true))
	mux.HandleFunc("GET /api/v1/projects/{id}/files/raw", serveWorkspaceFile("project", true))
	uploadAttachment := func(scope string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mr, err := r.MultipartReader()
			if err != nil {
				reject(w, domain.ErrCodeInvalidRequest)
				return
			}
			const maxFileBytes = 16 << 20
			for {
				part, err := mr.NextPart()
				if errors.Is(err, io.EOF) {
					reject(w, domain.ErrCodeInvalidRequest)
					return
				}
				if err != nil {
					rejectBody(w, err)
					return
				}
				if part.FormName() != "file" {
					_ = part.Close()
					continue
				}
				data, readErr := io.ReadAll(io.LimitReader(part, maxFileBytes+1))
				filename := part.FileName()
				_ = part.Close()
				if readErr != nil {
					rejectBody(w, readErr)
					return
				}
				if len(data) > maxFileBytes {
					reject(w, domain.ErrCodeRequestTooLarge)
					return
				}
				out, saveErr := svc.SaveAttachment(r.Context(), scope, r.PathValue("id"), filename, data)
				writeJSON(w, http.StatusCreated, out, saveErr)
				return
			}
		}
	}
	mux.HandleFunc("POST /api/v1/threads/{id}/attachments", uploadAttachment("thread"))
	mux.HandleFunc("POST /api/v1/projects/{id}/attachments", uploadAttachment("project"))
	serveAttachment := func(scope string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			abs, mimeType, size, err := svc.OpenAttachment(r.Context(), scope, r.PathValue("id"), r.PathValue("name"))
			if err != nil {
				writeJSON(w, http.StatusOK, nil, err)
				return
			}
			f, err := os.Open(abs) // #nosec G304,G703 -- resolved inside isolated engine attachment store.
			if err != nil {
				reject(w, domain.ErrCodeNotFound)
				return
			}
			defer func() { _ = f.Close() }()
			w.Header().Set("Content-Type", mimeType)
			w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Security-Policy", "sandbox")
			w.WriteHeader(http.StatusOK)
			_, _ = io.Copy(w, io.LimitReader(f, size))
		}
	}
	mux.HandleFunc("GET /api/v1/threads/{id}/attachments/{name}", serveAttachment("thread"))
	mux.HandleFunc("GET /api/v1/projects/{id}/attachments/{name}", serveAttachment("project"))
	mux.HandleFunc("GET /api/v1/revisions/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		out, err := svc.GetRevisionDiff(r.Context(), domain.DiffRequest{
			ThreadID: q.Get("thread_id"), RevisionID: r.PathValue("id"),
			ContentDigest: q.Get("content_digest"), Cursor: q.Get("cursor"),
		})
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/runs/{id}/output", func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.GetRunOutput(r.Context(), r.PathValue("id"), r.URL.Query().Get("cursor"))
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /api/v1/events", s.events)
	mux.HandleFunc("GET /api/v1/harnesses", func(w http.ResponseWriter, r *http.Request) {
		profiles, err := svc.ListHarnesses(r.Context())
		if profiles == nil {
			profiles = []domain.HarnessProfile{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"harnesses": profiles}, err)
	})
	mux.HandleFunc("POST /api/v1/harnesses/{id}/probe", action(http.StatusOK, svc.ProbeHarness))
	mux.HandleFunc("POST /api/v1/harnesses/{id}/install", action(http.StatusOK, svc.InstallHarness))

	// Projects
	mux.HandleFunc("POST /api/v1/projects", command(http.StatusCreated, svc.RegisterProject))
	mux.HandleFunc("PATCH /api/v1/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in domain.UpdateProjectInput
		if !decode(w, r, &in) {
			return
		}
		if in.ProjectID != "" && in.ProjectID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ProjectID = r.PathValue("id")
		out, err := svc.UpdateProject(r.Context(), in)
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("DELETE /api/v1/projects/{id}", action(http.StatusOK, func(ctx context.Context, id string) (any, error) {
		return okResponse, svc.DeleteProject(ctx, id)
	}))
	mux.HandleFunc("POST /api/v1/projects/{id}/git-init", action(http.StatusOK, svc.InitProjectGit))
	mux.HandleFunc("POST /api/v1/projects/{id}/approve-command", func(w http.ResponseWriter, r *http.Request) {
		var in domain.ApproveCommandInput
		if !decode(w, r, &in) {
			return
		}
		if in.ProjectID != "" && in.ProjectID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ProjectID = r.PathValue("id")
		out, err := svc.ApproveProjectCommand(r.Context(), in)
		writeJSON(w, http.StatusOK, out, err)
	})

	// Threads
	mux.HandleFunc("POST /api/v1/threads", func(w http.ResponseWriter, r *http.Request) {
		var in domain.CreateThreadInput
		if !decode(w, r, &in) {
			return
		}
		thread, run, err := svc.CreateThread(r.Context(), in)
		writeJSON(w, http.StatusCreated, map[string]any{"thread": thread, "run": run}, err)
	})
	mux.HandleFunc("PATCH /api/v1/threads/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in domain.UpdateThreadInput
		if !decode(w, r, &in) {
			return
		}
		if in.ThreadID != "" && in.ThreadID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ThreadID = r.PathValue("id")
		out, err := svc.UpdateThread(r.Context(), in)
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("DELETE /api/v1/threads/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !decode(w, r, nil) {
			return
		}
		force := r.URL.Query().Get("force") == "true" || r.URL.Query().Get("force") == "1"
		writeJSON(w, http.StatusOK, okResponse, svc.DeleteThread(r.Context(), r.PathValue("id"), force))
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/fork", func(w http.ResponseWriter, r *http.Request) {
		var in domain.ForkThreadInput
		if !decodeOptional(w, r, &in) {
			return
		}
		if in.SourceThreadID != "" && in.SourceThreadID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.SourceThreadID = r.PathValue("id")
		thread, err := svc.ForkThread(r.Context(), in)
		writeJSON(w, http.StatusCreated, map[string]any{"thread": thread}, err)
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/merge-back", func(w http.ResponseWriter, r *http.Request) {
		var in domain.MergeBackInput
		if !decodeOptional(w, r, &in) {
			return
		}
		if in.SourceThreadID != "" && in.SourceThreadID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.SourceThreadID = r.PathValue("id")
		out, err := svc.MergeBackContext(r.Context(), in)
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/delegate", func(w http.ResponseWriter, r *http.Request) {
		var in domain.DelegateTaskInput
		if !decode(w, r, &in) {
			return
		}
		if in.ParentThreadID != "" && in.ParentThreadID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ParentThreadID = r.PathValue("id")
		out, err := svc.DelegateTask(r.Context(), in)
		writeJSON(w, http.StatusCreated, out, err)
	})
	mux.HandleFunc("GET /api/v1/threads/{id}/children", func(w http.ResponseWriter, r *http.Request) {
		children, err := svc.ListChildDelegations(r.Context(), r.PathValue("id"))
		if children == nil {
			children = []domain.DelegationSummary{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"children": children}, err)
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/children/rollup", func(w http.ResponseWriter, r *http.Request) {
		var in domain.RollupDelegationsInput
		if !decodeOptional(w, r, &in) {
			return
		}
		if in.ParentThreadID != "" && in.ParentThreadID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ParentThreadID = r.PathValue("id")
		out, err := svc.RollupChildDelegations(r.Context(), in)
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/send", func(w http.ResponseWriter, r *http.Request) {
		var in domain.SendToThreadInput
		if !decode(w, r, &in) {
			return
		}
		if in.ThreadID != "" && in.ThreadID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ThreadID = r.PathValue("id")
		out, err := svc.SendToThread(r.Context(), in)
		writeJSON(w, http.StatusCreated, out, err)
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/cancel-tree", func(w http.ResponseWriter, r *http.Request) {
		if !decode(w, r, nil) {
			return
		}
		cancelled, err := svc.CancelThreadTree(r.Context(), r.PathValue("id"))
		writeJSON(w, http.StatusOK, map[string]any{"cancelled_runs": cancelled}, err)
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/runs", func(w http.ResponseWriter, r *http.Request) {
		var in domain.StartRunInput
		if !decode(w, r, &in) {
			return
		}
		if in.ThreadID != "" && in.ThreadID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ThreadID = r.PathValue("id")
		out, err := svc.StartRun(r.Context(), in)
		writeJSON(w, http.StatusAccepted, out, err)
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/queue", func(w http.ResponseWriter, r *http.Request) {
		var in domain.EnqueueTurnInput
		if !decode(w, r, &in) {
			return
		}
		if in.ThreadID != "" && in.ThreadID != r.PathValue("id") {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ThreadID = r.PathValue("id")
		out, err := svc.EnqueueTurn(r.Context(), in)
		writeJSON(w, http.StatusCreated, out, err)
	})
	mux.HandleFunc("PATCH /api/v1/threads/{id}/queue/{qid}", func(w http.ResponseWriter, r *http.Request) {
		var in domain.UpdateQueuedTurnInput
		if !decode(w, r, &in) {
			return
		}
		if (in.ThreadID != "" && in.ThreadID != r.PathValue("id")) || (in.QueueID != "" && in.QueueID != r.PathValue("qid")) {
			reject(w, domain.ErrCodeInvalidRequest)
			return
		}
		in.ThreadID = r.PathValue("id")
		in.QueueID = r.PathValue("qid")
		out, err := svc.UpdateQueuedTurn(r.Context(), in)
		writeJSON(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("DELETE /api/v1/threads/{id}/queue/{qid}", func(w http.ResponseWriter, r *http.Request) {
		if !decode(w, r, nil) {
			return
		}
		writeJSON(w, http.StatusOK, okResponse, svc.DeleteQueuedTurn(r.Context(), r.PathValue("id"), r.PathValue("qid")))
	})
	mux.HandleFunc("POST /api/v1/threads/{id}/queue/{qid}/dispatch", func(w http.ResponseWriter, r *http.Request) {
		if !decode(w, r, nil) {
			return
		}
		out, err := svc.DispatchQueuedTurn(r.Context(), r.PathValue("id"), r.PathValue("qid"))
		writeJSON(w, http.StatusCreated, out, err)
	})
	mux.HandleFunc("POST /api/v1/runs/{id}/cancel", action(http.StatusAccepted, func(ctx context.Context, id string) (any, error) {
		return okResponse, svc.CancelRun(ctx, id)
	}))
	mux.HandleFunc("POST /api/v1/threads/{id}/revisions", action(http.StatusCreated, svc.CaptureRevision))
	mux.HandleFunc("POST /api/v1/threads/{id}/sync-base", action(http.StatusCreated, svc.SyncBase))
	mux.HandleFunc("POST /api/v1/interactions/{id}/decide", func(w http.ResponseWriter, r *http.Request) {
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
	mux.HandleFunc("POST /api/v1/checks", command(http.StatusAccepted, svc.StartCheck))
	mux.HandleFunc("POST /api/v1/decisions", command(http.StatusCreated, svc.RecordDecision))
	mux.HandleFunc("POST /api/v1/deliveries", func(w http.ResponseWriter, r *http.Request) {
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
