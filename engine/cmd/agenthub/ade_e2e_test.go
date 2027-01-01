package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
	"github.com/TokenDanceLab/AgentHub/engine/internal/server"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

func TestADE_PlainFolderLocalThread_GitInit_LiveDiff_OneClickDelivery(t *testing.T) {
	plainDir := t.TempDir()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	requireOK(t, err)
	t.Cleanup(func() { _ = st.Close() })

	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    []string{plainDir},
		SnapshotRoot: filepath.Join(dataDir, "snapshots"),
	})
	svc, err := newEngineService(engineServiceOptions{
		Store:       st,
		Adapter:     adapter,
		Supervisors: proc.NewSupervisor,
	})
	requireOK(t, err)
	t.Cleanup(svc.Shutdown)

	srv, err := server.New(svc, server.Options{Addr: "127.0.0.1:0"})
	requireOK(t, err)
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	// 1. Register a plain non-Git directory: succeeds with vcs.kind="none".
	status, raw := apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/projects", domain.RegisterProjectInput{
		WorkspaceRoot: plainDir,
	})
	if status != http.StatusCreated {
		t.Fatalf("register plain folder HTTP %d: %s", status, raw)
	}
	var proj domain.Project
	requireOK(t, json.Unmarshal(raw, &proj))
	if proj.Vcs.Kind != domain.VcsKindNone {
		t.Fatalf("plain folder vcs.kind = %q, want none", proj.Vcs.Kind)
	}

	// 2. Creating a local thread in the plain folder succeeds; explicit worktree fails with GIT_REQUIRED.
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads", domain.CreateThreadInput{
		ProjectID: proj.ProjectID, EnvMode: domain.EnvModeWorktree, Instruction: "should fail",
	})
	if status != http.StatusUnprocessableEntity && status != http.StatusConflict && !strings.Contains(string(raw), string(domain.ErrCodeGitRequired)) {
		t.Fatalf("expected GIT_REQUIRED for worktree on plain folder, got HTTP %d: %s", status, raw)
	}

	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads", domain.CreateThreadInput{
		ProjectID: proj.ProjectID, Instruction: "Draft notes in plain folder",
	})
	if status != http.StatusCreated {
		t.Fatalf("create local thread HTTP %d: %s", status, raw)
	}
	var created struct {
		Thread domain.Thread `json:"thread"`
	}
	requireOK(t, json.Unmarshal(raw, &created))
	if created.Thread.EnvMode != domain.EnvModeLocal || created.Thread.Title != "Draft notes in plain folder" {
		t.Fatalf("unexpected local thread: %+v", created.Thread)
	}

	// 3. Upgrade the plain folder to Git via POST /api/v1/projects/{id}/git-init and inspect live diff.
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/projects/"+proj.ProjectID+"/git-init", nil)
	if status != http.StatusOK {
		t.Fatalf("git-init HTTP %d: %s", status, raw)
	}
	var upgraded domain.Project
	requireOK(t, json.Unmarshal(raw, &upgraded))
	if upgraded.Vcs.Kind != domain.VcsKindGit {
		t.Fatalf("after git-init vcs.kind = %q, want git", upgraded.Vcs.Kind)
	}
	requireOK(t, os.WriteFile(filepath.Join(plainDir, "notes.md"), []byte("# Hello ADE\n"), 0o600))
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodGet, "/api/v1/threads/"+created.Thread.ThreadID+"/diff", nil)
	if status != http.StatusOK {
		t.Fatalf("live diff HTTP %d: %s", status, raw)
	}
	var diff domain.LiveDiffResult
	requireOK(t, json.Unmarshal(raw, &diff))
	if diff.Summary.Added != 1 || len(diff.Files) != 1 || diff.Files[0].Path != "notes.md" {
		t.Fatalf("unexpected unborn live diff: %+v", diff)
	}

	// 4. One-click delivery on a Git worktree thread without manual capture or mandatory decision.
	gitDir := initTempGitRepo(t)
	_, err = adapter.AddAllowRoot(context.Background(), gitDir)
	requireOK(t, err)
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/projects", domain.RegisterProjectInput{
		WorkspaceRoot: gitDir,
	})
	if status != http.StatusCreated {
		t.Fatalf("register git repo HTTP %d: %s", status, raw)
	}
	var gitProj domain.Project
	requireOK(t, json.Unmarshal(raw, &gitProj))
	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/threads", domain.CreateThreadInput{
		ProjectID: gitProj.ProjectID, EnvMode: domain.EnvModeWorktree, Title: "One-click ship",
	})
	if status != http.StatusCreated {
		t.Fatalf("create worktree thread HTTP %d: %s", status, raw)
	}
	var wtCreated struct {
		Thread domain.Thread `json:"thread"`
	}
	requireOK(t, json.Unmarshal(raw, &wtCreated))
	requireOK(t, os.WriteFile(filepath.Join(wtCreated.Thread.WorkspacePath, "hello.txt"), []byte("one-click\n"), 0o600))

	status, raw = apiJSON(t, srv.Addr(), srv.BearerToken(), http.MethodPost, "/api/v1/deliveries", domain.DeliverInput{
		Op: "deliver", Mode: domain.DeliveryModeBranch, ThreadID: wtCreated.Thread.ThreadID,
	})
	if status != http.StatusAccepted {
		t.Fatalf("one-click deliver HTTP %d: %s", status, raw)
	}
	var del domain.Delivery
	requireOK(t, json.Unmarshal(raw, &del))
	if del.State != domain.DeliveryStateCommitted {
		t.Fatalf("delivery state = %q, want committed", del.State)
	}
}
