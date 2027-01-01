package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

type unavailableRunStore struct{ domain.Store }

func (unavailableRunStore) CreateRun(context.Context, domain.Run) (domain.Run, error) {
	return domain.Run{}, domain.NewError(domain.ErrCodeStoreBusy, "run insert busy")
}

func TestFirstRunFailureRecovery(t *testing.T) {
	root := initTempGitRepo(t)
	data := t.TempDir()
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	adapter := gitadapter.New(gitadapter.AdapterConfig{Allowlist: []string{root}, SnapshotRoot: filepath.Join(data, "snapshots")})
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	svc, err := newEngineService(engineServiceOptions{Store: unavailableRunStore{st}, Adapter: adapter, Profiles: []domain.HarnessProfile{{ID: "local", Protocol: "cli", Executable: exe}}})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown()
	repo, err := svc.RegisterProject(t.Context(), domain.RegisterProjectInput{WorkspaceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(svc, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	defer func() { _ = srv.Shutdown(context.Background()) }()
	in := domain.CreateThreadInput{ProjectID: repo.ProjectID, Title: "First work", EnvMode: domain.EnvModeWorktree, StartRun: true}
	for _, id := range []string{"", "unknown"} {
		in.HarnessID = id
		status, _ := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads", in)
		works, err := st.ListThreads(t.Context(), repo.ProjectID)
		if status < 400 || err != nil || len(works) != 0 {
			t.Fatalf("invalid harness %q left %d works, HTTP %d, err %v", id, len(works), status, err)
		}
	}
	in.HarnessID = "local"
	status, body := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads", in)
	var problem struct {
		Code    string
		Details map[string]string
	}
	if status != 503 || json.Unmarshal(body, &problem) != nil || problem.Code != "STORE_BUSY" {
		t.Fatalf("HTTP %d: %s", status, body)
	}
	works, err := st.ListThreads(t.Context(), repo.ProjectID)
	if err != nil || len(works) != 1 || problem.Details["created_thread_id"] != works[0].ThreadID {
		t.Fatalf("cannot recover work: %s, works=%d err=%v", body, len(works), err)
	}
	if _, err := os.Stat(filepath.Join(works[0].WorkspacePath, "hello.txt")); err != nil {
		t.Fatal(err)
	}
}
