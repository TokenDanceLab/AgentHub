package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
	"github.com/stretchr/testify/require"
)

func TestRunItemsReplaysPersistedRunAfterRestart(t *testing.T) {
	repo := store.New()
	defer repo.Close()
	_, err := repo.CreateProject("p", "Project", "")
	require.NoError(t, err)
	_, err = repo.CreateThread("t", "p", "Thread", "", "", "")
	require.NoError(t, err)
	_, err = repo.CreateRun("r", "p", "t")
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "events.jsonl")
	bus := events.NewBus(1, events.WithEventLogPath(path))
	scope := map[string]any{"projectId": "p", "threadId": "t", "runId": "r"}
	bus.Publish("run.started", scope, map[string]any{"status": "started"})
	bus.Publish("run.agent.text_delta", map[string]any{"runId": "other"}, map[string]any{"runId": "r", "content": "foreign"})
	bus.Publish("run.agent.text_delta", map[string]any{"runId": "r", "threadId": "other"}, nil)
	bus.Publish("run.agent.text_delta", map[string]any{"runId": "r", "projectId": "other"}, nil)
	bus.Publish("run.agent.context_usage", scope, nil)
	delta := bus.Publish("run.agent.text_delta", scope, map[string]any{"content": " hello "})
	bus.Publish("run.agent.permission_requested", scope, map[string]any{"requestId": "perm"})
	bus.Publish("run.agent.permission_decided", map[string]any{"runId": "r"}, map[string]any{"requestId": "perm", "decision": "allow"})
	bus.Close()

	restarted := events.NewBus(1, events.WithEventLogPath(path))
	defer restarted.Close()
	restarted.Publish("run.finished", scope, map[string]any{"status": "completed"})
	mux := http.NewServeMux()
	h := &Handler{Bus: restarted, Store: repo}
	h.RegisterRoutes(mux)
	get := func() []byte {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/runs/r/items", nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	got := get()
	require.Equal(t, got, get())
	var response struct {
		Data struct {
			RunID    string             `json:"runId"`
			ThreadID string             `json:"threadId"`
			Items    []events.ItemEvent `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(got, &response))
	require.Equal(t, "r", response.Data.RunID)
	require.Equal(t, "t", response.Data.ThreadID)
	items := response.Data.Items
	require.Len(t, items, 5)
	for i, seq := range []int64{1, 6, 7, 8, 9} {
		require.Equal(t, seq, items[i].Seq)
		require.Equal(t, "r", items[i].TurnID)
		require.Equal(t, "t", items[i].ThreadID)
	}
	require.Equal(t, "message", items[1].Kind)
	require.Equal(t, delta.SentAt, items[1].Timestamp)
	require.Equal(t, delta.Payload, items[1].Payload)
	require.Equal(t, items[2].ItemID, items[3].ItemID)
	require.Equal(t, "completed", items[4].Phase)
	require.Equal(t, 1, restarted.HistoryLen())
	require.Equal(t, int64(10), restarted.Publish("run.agent.context_usage", scope, nil).Seq)
}

func TestRunItemsMemoryOnly(t *testing.T) {
	h := newTestHandler()
	defer h.Store.Close()
	defer h.Bus.Close()
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	_, err := h.Store.CreateRun("r", "proj_local", "thread_local")
	require.NoError(t, err)
	h.Bus.Publish("run.failed", map[string]any{"runId": "other"}, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/runs/r/items", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.JSONEq(t, `{"code":"ok","data":{"runId":"r","threadId":"thread_local","items":[]}}`, w.Body.String())
	h.Bus.Publish("run.cancelled", map[string]any{"runId": "r"}, map[string]any{"status": "cancelled"})
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/runs/r/items", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var response struct {
		Data struct{ Items []events.ItemEvent }
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Len(t, response.Data.Items, 1)
	require.Equal(t, "status", response.Data.Items[0].Kind)
	require.Equal(t, int64(2), response.Data.Items[0].Seq)
}
