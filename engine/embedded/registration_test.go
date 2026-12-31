package embedded

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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

func TestRegisterUniversalProjects(t *testing.T) {
	// 1. Plain empty non-Git folder opens cleanly with vcs=none.
	plain := t.TempDir()
	inst := registrationInstance(t, t.TempDir(), plain)
	pInfo, err := inst.AllowAndRegisterProject(t.Context(), plain)
	if err != nil || pInfo.VcsKind != string(domain.VcsKindNone) || pInfo.ProjectID == "" {
		t.Fatalf("plain folder registration failed: %+v %v", pInfo, err)
	}

	// 2. Multi-repo workspace discovers child repos 1-level down.
	multi := t.TempDir()
	childA := filepath.Join(multi, "alpha")
	childB := filepath.Join(multi, "beta")
	_ = os.Mkdir(childA, 0700)
	_ = os.Mkdir(childB, 0700)
	registrationGit(t, childA, "init", "-b", "main")
	registrationGit(t, childA, "commit", "--allow-empty", "-m", "init")
	registrationGit(t, childB, "init", "-b", "dev")
	multiInfo, err := inst.AllowAndRegisterProject(t.Context(), multi)
	if err != nil || multiInfo.VcsKind != string(domain.VcsKindMultiRepo) {
		t.Fatalf("multi-repo registration failed: %+v %v", multiInfo, err)
	}

	// 3. Unborn Git repo (0 commits) opens cleanly as vcs=git without failing.
	unborn := t.TempDir()
	registrationGit(t, unborn, "init", "-b", "main")
	unbornInfo, err := inst.AllowAndRegisterProject(t.Context(), unborn)
	if err != nil || unbornInfo.VcsKind != string(domain.VcsKindGit) || unbornInfo.DefaultBranch != "main" {
		t.Fatalf("unborn git repo registration failed: %+v %v", unbornInfo, err)
	}
}

func TestRegisterProjectConcurrentAndAuthorized(t *testing.T) {
	dir, data := t.TempDir(), t.TempDir()
	registrationGit(t, dir, "init", "-b", "dev/topic")
	registrationGit(t, dir, "commit", "--allow-empty", "-m", "initial")
	inst := registrationInstance(t, data, dir)
	input := domain.RegisterProjectInput{WorkspaceRoot: dir}
	type result struct {
		project domain.Project
		err     error
	}
	results := make(chan result, 4)
	for range cap(results) {
		go func() { p, err := inst.svc.RegisterProject(t.Context(), input); results <- result{p, err} }()
	}
	var first domain.Project
	for i := range cap(results) {
		r := <-results
		if i == 0 {
			first = r.project
		}
		if r.err != nil || r.project.ProjectID != first.ProjectID || r.project.Vcs.DefaultBranch != "dev/topic" || r.project.ProjectID == "" {
			t.Errorf("registration: %+v %v", r.project, r.err)
		}
	}
	if got, err := inst.svc.RegisterProject(t.Context(), input); err != nil || got.ProjectID != first.ProjectID {
		t.Fatalf("retry: %+v %v", got, err)
	}
	projects, err := inst.store.ListProjects(t.Context())
	if err != nil || len(projects) != 1 || projects[0].ProjectID != first.ProjectID {
		t.Fatalf("projects: %v %v", projects, err)
	}
	events, err := inst.store.ListEventsSince(t.Context(), "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	created := 0
	for _, event := range events {
		if event.EventType == "project.created" {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("got %d project.created events", created)
	}
	if err := inst.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	restricted := registrationInstance(t, data, t.TempDir())
	if _, err := restricted.svc.RegisterProject(t.Context(), input); !domain.HasCode(err, domain.ErrCodePathDenied) {
		t.Fatalf("denied retry: %v", err)
	}
}
