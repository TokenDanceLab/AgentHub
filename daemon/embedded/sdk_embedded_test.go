package embedded_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/embedded"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmbeddedSDKRunLifecycle(t *testing.T) {
	for _, provider := range []string{"openai", "anthropic"} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			workspace := t.TempDir()
			stopped := make(chan struct{})
			var calls atomic.Int32
			upstream := sdkUpstream(t, provider, stopped, &calls)
			agent := provider + "-sdk"
			srv, err := embedded.Start(context.Background(), embedded.Options{
				WorkspaceAllowlist: []string{workspace}, DefaultAgent: agent, AgentModel: "fixture-model",
				OpenAIAPIKey: "fixture-openai", OpenAIBaseURL: upstream,
				AnthropicAPIKey: "fixture-anthropic", AnthropicBaseURL: upstream,
			})
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, srv.Close(nil)) })
			counts := make(map[string]int)
			wait := sdkEventReader(t, srv, provider, counts)
			submit := func(delivery string) sdkReceipt {
				t.Helper()
				return sdkRequest(t, srv, http.MethodPost, "/v1/runs", map[string]string{
					"threadId": "thread_local", "sessionId": "sdk-session", "workDir": workspace,
					"agentId": agent, "prompt": "hello", "deliveryId": delivery,
				}, http.StatusAccepted)
			}

			first := submit("blocked")
			require.NotEmpty(t, first.RunID)
			wait(first.RunID, "run.agent.text_delta")
			select {
			case <-stopped:
				t.Fatal("upstream ended before cancel")
			default:
			}
			replay := submit("blocked")
			require.True(t, replay.Deduplicated)
			require.Equal(t, first.RunID, replay.RunID)
			require.Equal(t, int32(1), calls.Load())
			sdkRequest(t, srv, http.MethodPost, "/v1/runs/"+first.RunID+":cancel", nil, http.StatusAccepted, http.StatusOK)
			wait(first.RunID, "run.cancelled")
			select {
			case <-stopped:
			case <-time.After(5 * time.Second):
				t.Fatal("upstream still running after cancellation")
			}

			second := submit("success")
			require.NotEqual(t, first.RunID, second.RunID)
			wait(second.RunID, "run.agent.text_delta")
			wait(second.RunID, "run.finished")
			replay = submit("success")
			require.True(t, replay.Deduplicated)
			require.Equal(t, second.RunID, replay.RunID)
			require.Equal(t, "finished", replay.Status)

			failed := submit("bad-request")
			wait(failed.RunID, "run.failed")
			redirect := submit("redirect")
			wait(redirect.RunID, "run.failed")

			require.Equal(t, int32(4), calls.Load())
			require.Equal(t, 4, counts["run.queued"])
			require.Equal(t, 4, counts["run.started"])
			require.Equal(t, 2, counts["run.agent.text_delta"])
			require.Equal(t, 1, counts["run.cancelled"])
			require.Equal(t, 1, counts["run.finished"])
			require.Equal(t, 2, counts["run.failed"])
			runs := sdkRequest(t, srv, http.MethodGet, "/v1/runs?threadId=thread_local", nil, http.StatusOK)
			require.Len(t, runs.Items, 4)
			statuses := make(map[string]string)
			for _, item := range runs.Items {
				statuses[item.RunID] = item.Status
			}
			require.Equal(t, map[string]string{first.RunID: "cancelled", second.RunID: "finished", failed.RunID: "failed", redirect.RunID: "failed"}, statuses)
		})
	}
}

func sdkUpstream(t *testing.T, provider string, stopped chan<- struct{}, calls *atomic.Int32) string {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		var req struct {
			Model  string
			Stream bool
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		assert.Equal(t, "fixture-model", req.Model)
		assert.True(t, req.Stream)
		if provider == "openai" {
			assert.Equal(t, "/v1/chat/completions", r.URL.Path)
			assert.Equal(t, "Bearer fixture-openai", r.Header.Get("Authorization"))
		} else {
			assert.Equal(t, "/v1/messages", r.URL.Path)
			assert.Equal(t, "fixture-anthropic", r.Header.Get("x-api-key"))
		}
		call := calls.Add(1)
		switch call {
		case 1, 2:
			w.Header().Set("Content-Type", "text/event-stream")
			if provider == "openai" {
				fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"first"}}]}`)
			} else {
				fmt.Fprintln(w, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"first"}}`)
			}
			fmt.Fprintln(w)
			w.(http.Flusher).Flush()
			if call == 1 {
				// No EOF until Edge cancels. Buffering the response would deadlock.
				select {
				case <-r.Context().Done():
					close(stopped)
				case <-t.Context().Done():
				}
				return
			}
			if provider == "openai" {
				fmt.Fprintln(w, "data: [DONE]")
			} else {
				fmt.Fprintln(w, `data: {"type":"message_stop"}`)
			}
			fmt.Fprintln(w)
		case 3:
			http.Error(w, "private-fixture-body", http.StatusBadRequest)
		case 4:
			http.Redirect(w, r, "/must-not-follow", http.StatusTemporaryRedirect)
		default:
			t.Errorf("unexpected upstream request %d", call)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(upstream.Close)
	return upstream.URL + "/v1/"
}

func sdkEventReader(t *testing.T, srv *embedded.Server, provider string, counts map[string]int) func(string, string) {
	t.Helper()
	headers := http.Header{"Authorization": {"Bearer " + srv.AuthToken()}}
	ws, _, err := websocket.DefaultDialer.Dial("ws://"+srv.Addr()+"/v1/events", headers)
	require.NoError(t, err)
	t.Cleanup(func() { ws.Close() })

	// A pong confirms that the server has subscribed before admission.
	require.NoError(t, ws.WriteJSON(map[string]string{"type": "ping"}))

	wait := func(id, want string) {
		t.Helper()
		require.NoError(t, ws.SetReadDeadline(time.Now().Add(5*time.Second)))
		for {
			var event struct {
				Type    string
				Scope   struct{ RunID string }
				Payload json.RawMessage
			}
			require.NoError(t, ws.ReadJSON(&event), "waiting for %s on %s", want, id)
			require.NotContains(t, string(event.Payload), "private-fixture-body")
			counts[event.Type]++
			if event.Scope.RunID != id {
				continue
			}
			if event.Type == "run.agent.text_delta" {
				var delta struct{ Content, Provider string }
				require.NoError(t, json.Unmarshal(event.Payload, &delta))
				require.Equal(t, "first", delta.Content)
				require.Equal(t, provider, delta.Provider)
			}
			if event.Type == want {
				return
			}
			switch event.Type {
			case "run.cancelled", "run.failed", "run.finished":
				t.Fatalf("waiting for %s, got %s: %s", want, event.Type, event.Payload)
			}
		}
	}
	wait("", "pong")
	return wait
}

type sdkReceipt struct {
	RunID, Status string
	Deduplicated  bool
	Items         []struct{ RunID, Status string }
}

func sdkRequest(t *testing.T, srv *embedded.Server, method, path string, data map[string]string, statuses ...int) sdkReceipt {
	t.Helper()
	var body bytes.Buffer
	if data != nil {
		require.NoError(t, json.NewEncoder(&body).Encode(data))
	}
	req, err := http.NewRequestWithContext(t.Context(), method, srv.BaseURL()+path, &body)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+srv.AuthToken())
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, statuses, resp.StatusCode, "%s %s: %s", method, path, raw)
	var envelope struct{ Data sdkReceipt }
	require.NoError(t, json.Unmarshal(raw, &envelope))
	return envelope.Data
}
