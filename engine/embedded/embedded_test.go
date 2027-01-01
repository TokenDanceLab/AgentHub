package embedded_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
)

func testGitEnv() []string {
	env := []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
	for _, key := range []string{"PATH", "SystemRoot", "TMPDIR", "TEMP", "TMP"} {
		if v, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+v)
		}
	}
	return env
}

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
		cmd.Dir = dir
		cmd.Env = testGitEnv()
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
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "foreign.git"))
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	repoDir := initRepo(t)
	if _, err := os.Stat(filepath.Join(repoDir, ".git", "HEAD")); err != nil {
		t.Fatal(err)
	}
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

	// Plain non-Git folders are valid universal projects when authorized by host.
	plain, err := inst.AllowAndRegisterProject(ctx, t.TempDir())
	if err != nil || plain.ProjectID == "" || plain.VcsKind != "none" {
		t.Fatalf("plain folder AllowAndRegisterProject: %+v %v", plain, err)
	}
	// An HTTP registration cannot grant itself access, including after a restart.
	body, err := json.Marshal(map[string]string{"workspace_root": repoDir})
	if err != nil {
		t.Fatal(err)
	}
	denied, err := http.NewRequestWithContext(ctx, http.MethodPost, inst.URL()+"/api/v1/projects", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	denied.Header.Set("Authorization", "Bearer "+inst.BearerToken())
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	res, err := client.Do(denied)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthorized registration: %d", res.StatusCode)
	}
	// Runtime host-authorized directory allow + register.
	project, err := inst.AllowAndRegisterProject(ctx, repoDir)
	if err != nil {
		t.Fatalf("AllowAndRegisterProject: %v", err)
	}
	if project.ProjectID == "" || project.DefaultBranch != "main" || project.VcsKind != "git" {
		t.Fatalf("unexpected project: %+v", project)
	}

	// Verify MyGo-origin Bearer snapshot works cleanly.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, inst.URL()+"/api/v1/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+inst.BearerToken())
	req.Header.Set("Origin", "http://mygo.localhost")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("snapshot request: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("snapshot status=%d want 200", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "http://mygo.localhost" {
		t.Fatalf("missing ACAO: %q", resp.Header.Get("Access-Control-Allow-Origin"))
	}
}
