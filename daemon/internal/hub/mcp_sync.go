package hub

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/mcpconfig"
)

// mcpSyncMaxResponseBodyBytes is the fail-closed cap on the Hub /web/mcp-servers
// response body (64 KiB, matching the outbound policy default #1593). Oversize
// responses fail the sync without retaining body content past the cap.
const mcpSyncMaxResponseBodyBytes = 64 * 1024

// HubMCPSyncer periodically fetches MCP server configs from the Hub server's
// /web/mcp-servers endpoint and updates the local mcpconfig.MCPConfigStore.
type HubMCPSyncer struct {
	hubURL    string
	authToken string
	store     *mcpconfig.MCPConfigStore
	client    *http.Client

	// mu guards cancelFunc: Run assigns it from its own goroutine while
	// Stop reads it from the shutdown-hook goroutine (#2154).
	mu         sync.Mutex
	cancelFunc context.CancelFunc
}

// NewHubMCPSyncer creates a new syncer. The syncer does not start until Run()
// is called. client is the shared outbound client built at the composition
// root (edgehttp.NewClient); a nil client is a wiring bug and fails fast
// (#1593). Redirect refusal and the bounded timeout come from the injected
// client; the response body is capped fail-closed inside syncOnce.
func NewHubMCPSyncer(hubURL, authToken string, store *mcpconfig.MCPConfigStore, client *http.Client) *HubMCPSyncer {
	if client == nil {
		panic("hub: NewHubMCPSyncer requires a non-nil *http.Client (construct it at the composition root, e.g. edgehttp.NewClient)")
	}
	return &HubMCPSyncer{
		hubURL:    strings.TrimRight(hubURL, "/"),
		authToken: authToken,
		store:     store,
		client:    client,
	}
}

// Run starts the periodic sync loop. It blocks until ctx is cancelled.
// The first sync happens immediately; subsequent syncs happen every syncInterval.
func (s *HubMCPSyncer) Run(ctx context.Context, syncInterval time.Duration) {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancelFunc = cancel
	s.mu.Unlock()
	defer cancel()

	// Initial sync
	s.syncOnce(ctx)

	ticker := time.NewTicker(syncInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.syncOnce(ctx)
		}
	}
}

// Stop cancels the sync loop. Safe to call multiple times.
func (s *HubMCPSyncer) Stop() {
	s.mu.Lock()
	cancel := s.cancelFunc
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *HubMCPSyncer) syncOnce(ctx context.Context) {
	url := s.hubURL + "/web/mcp-servers"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		slog.Warn("mcp-sync: failed to create request", "error", err)
		return
	}
	if s.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.authToken)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		slog.Warn("mcp-sync: request failed", "error", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Warn("mcp-sync: unexpected status", "status", resp.StatusCode)
		return
	}

	// Fail-closed response cap (#1593): read at most mcpSyncMaxResponseBodyBytes
	// and reject oversize bodies without retaining content past the limit.
	body, err := io.ReadAll(io.LimitReader(resp.Body, mcpSyncMaxResponseBodyBytes+1))
	if err != nil {
		slog.Warn("mcp-sync: read body failed", "error", err)
		return
	}
	if int64(len(body)) > mcpSyncMaxResponseBodyBytes {
		slog.Warn("mcp-sync: response body exceeds limit", "max_bytes", mcpSyncMaxResponseBodyBytes)
		return
	}

	var result struct {
		Code string `json:"code"`
		Data struct {
			Items []struct {
				Name      string `json:"name"`
				Transport string `json:"transport"`
				Command   string `json:"command"`
				Args      string `json:"args"`     // JSON array string
				EnvVars   string `json:"env_vars"` // JSON object string
				URL       string `json:"url"`
				IsPublic  bool   `json:"is_public"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		slog.Warn("mcp-sync: decode failed", "error", err)
		return
	}

	servers := make(map[string]mcpconfig.MCPServerConfig, len(result.Data.Items))
	for _, item := range result.Data.Items {
		if item.Name == "" {
			continue
		}
		cfg := mcpconfig.MCPServerConfig{
			Name:      item.Name,
			Transport: item.Transport,
			Command:   item.Command,
			URL:       item.URL,
		}
		if item.Args != "" && item.Args != "[]" {
			_ = json.Unmarshal([]byte(item.Args), &cfg.Args)
		}
		if item.EnvVars != "" && item.EnvVars != "{}" {
			_ = json.Unmarshal([]byte(item.EnvVars), &cfg.Env)
		}
		servers[item.Name] = cfg
	}

	s.store.Set(servers)
	slog.Info("mcp-sync: synced MCP server configs from Hub", "count", len(servers))
}
