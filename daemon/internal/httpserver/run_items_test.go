package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/api"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
	"github.com/stretchr/testify/require"
)

func TestRunItemsAuthenticationAndOwnership(t *testing.T) {
	const secret = testHubJWTSecret
	repo := store.New()
	defer repo.Close()
	_, err := repo.CreateProject("p", "Project", "owner")
	require.NoError(t, err)
	_, err = repo.CreateThread("t", "p", "Thread", "", "", "")
	require.NoError(t, err)
	_, err = repo.CreateRun("r", "p", "t")
	require.NoError(t, err)
	bus := events.NewBus(8)
	defer bus.Close()
	bus.Publish("run.agent.text_delta", map[string]any{"runId": "r"}, map[string]any{"content": "private answer"})
	h := &api.Handler{Store: repo, Bus: bus, HubJWTSecret: secret, EdgeDeviceID: "test-device"}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	handler := localAuthMiddleware(mux, "", secret, h.EdgeDeviceID)
	owner := newHubJWT(secret, "owner", time.Minute)
	other := newHubJWT(secret, "other", time.Minute)
	for _, tc := range []struct {
		name, method, run, token string
		want                     int
	}{
		{"missing", "GET", "r", "", 401},
		{"invalid", "GET", "r", "invalid", 401},
		{"unknown", "GET", "missing", owner, 404},
		{"foreign", "GET", "r", other, 404},
		{"write", "POST", "r", owner, 405},
		{"owner", "GET", "r", owner, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/v1/runs/"+tc.run+"/items", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			if tc.want == http.StatusOK {
				require.Contains(t, w.Body.String(), "private answer")
			} else {
				require.NotContains(t, w.Body.String(), "private answer")
			}
		})
	}
}
