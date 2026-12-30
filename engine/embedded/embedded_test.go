package embedded_test

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
)

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "init")
	return dir
}

func TestEmbeddedStartAllowRepoAndCORS(t *testing.T) {
	ctx := context.Background()
	repoDir := initRepo(t)
	dataDir := t.TempDir()

	inst, err := embedded.Start(ctx, embedded.Options{
		DataDir:        dataDir,
		Addr:           "127.0.0.1:0",
		AllowedOrigins: []string{"http://mygo.localhost"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := inst.Shutdown(shut); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
	}()

	// Runtime host-authorized directory allow + register.
	repo, err := inst.AllowAndRegisterRepo(ctx, repoDir, "main")
	if err != nil {
		t.Fatalf("AllowAndRegisterRepo: %v", err)
	}
	if repo.RepoID == "" || repo.DefaultBranch != "main" {
		t.Fatalf("unexpected repo: %+v", repo)
	}

	// Verify MyGo-origin Bearer snapshot works cleanly.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, inst.URL()+"/v2/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+inst.BearerToken())
	req.Header.Set("Origin", "http://mygo.localhost")
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("snapshot request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("snapshot status=%d want 200", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "http://mygo.localhost" {
		t.Fatalf("missing ACAO: %q", resp.Header.Get("Access-Control-Allow-Origin"))
	}
}
