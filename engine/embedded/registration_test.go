package embedded

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func registrationGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
	for _, k := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func registrationInstance(t *testing.T, data, root string) *Instance {
	t.Helper()
	inst, err := Start(t.Context(), Options{DataDir: data, Addr: "127.0.0.1:0", AllowRoots: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := inst.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return inst
}

func TestRegisterRepoBranch(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string { return registrationGit(t, dir, args...) }
	git("init", "-b", "team/trunk")
	inst := registrationInstance(t, t.TempDir(), dir)
	reject := func(branch, hint string) {
		t.Helper()
		_, err := inst.AllowAndRegisterRepo(t.Context(), dir, branch)
		if !domain.HasCode(err, domain.ErrCodeInvalidRequest) || !strings.Contains(err.Error(), hint) {
			t.Fatalf("branch %q: want actionable error mentioning %q, got %v", branch, hint, err)
		}
		repos, err := inst.store.ListRepos(t.Context())
		if err != nil || len(repos) != 0 {
			t.Fatalf("unexpected repos %v: %v", repos, err)
		}
	}
	reject("", "commit")
	git("commit", "--allow-empty", "-m", "initial")
	git("tag", "release")
	git("tag", "refs/heads/impostor")
	for _, name := range []string{"impostor", "missing", "release", "HEAD", "team/trunk~0", "--help", "refs/tags/release", git("rev-parse", "HEAD")} {
		reject(name, "branch")
	}
	git("switch", "--detach")
	reject("", "detached")
	repo, err := inst.AllowAndRegisterRepo(t.Context(), dir, "refs/heads/team/trunk")
	if err != nil || repo.DefaultBranch != "team/trunk" {
		t.Fatalf("explicit branch: %+v %v", repo, err)
	}
}

func TestRegisterRepoConcurrentAndAuthorized(t *testing.T) {
	dir, data := t.TempDir(), t.TempDir()
	registrationGit(t, dir, "init", "-b", "dev/topic")
	registrationGit(t, dir, "commit", "--allow-empty", "-m", "initial")
	inst := registrationInstance(t, data, dir)
	input := domain.RegisterRepoInput{RootPath: dir}
	type result struct {
		repo domain.Repo
		err  error
	}
	results := make(chan result, 4)
	for range cap(results) {
		go func() { repo, err := inst.svc.RegisterRepo(t.Context(), input); results <- result{repo, err} }()
	}
	var first domain.Repo
	for i := range cap(results) {
		r := <-results
		if i == 0 {
			first = r.repo
		}
		if r.err != nil || r.repo != first || r.repo.DefaultBranch != "dev/topic" || r.repo.RepoID == "" {
			t.Errorf("registration: %+v %v", r.repo, r.err)
		}
	}
	registrationGit(t, dir, "switch", "-c", "other")
	input.DefaultBranch = "other"
	if got, err := inst.svc.RegisterRepo(t.Context(), input); err != nil || got != first {
		t.Fatalf("retry: %+v %v", got, err)
	}
	repos, err := inst.store.ListRepos(t.Context())
	if err != nil || len(repos) != 1 || repos[0] != first {
		t.Fatalf("repos: %v %v", repos, err)
	}
	events, err := inst.store.ListEventsSince(t.Context(), "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	created := 0
	for _, event := range events {
		if event.EventType == "repo.created" {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("got %d repo.created events", created)
	}
	if err := inst.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	restricted := registrationInstance(t, data, t.TempDir())
	if _, err := restricted.svc.RegisterRepo(t.Context(), input); !domain.HasCode(err, domain.ErrCodePathDenied) {
		t.Fatalf("denied retry: %v", err)
	}
}
