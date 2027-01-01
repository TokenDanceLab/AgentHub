package gitadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestInspectProjectUniversalFolders(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	// 1. Plain empty directory -> vcs=none.
	plain := t.TempDir()
	a := New(AdapterConfig{Allowlist: []string{plain}})
	vcs, err := a.InspectProject(ctx, plain, nil)
	must(t, err)
	if vcs.Kind != domain.VcsKindNone || vcs.HasCommits || len(vcs.Repositories) != 0 {
		t.Fatalf("plain folder vcs = %+v, want kind=none", vcs)
	}

	// 2. InitGit upgrades plain folder into an unborn Git repo (HasCommits=false).
	vcs, err = a.InitGit(ctx, plain)
	must(t, err)
	if vcs.Kind != domain.VcsKindGit || vcs.HasCommits {
		t.Fatalf("after InitGit vcs = %+v, want git without commits", vcs)
	}
	if _, err := os.Stat(filepath.Join(plain, ".git")); err != nil {
		t.Fatalf("expected .git directory: %v", err)
	}

	// 3. Multi-repo parent folder discovers 1-level child repos and skips linked worktrees + ignored repos.
	parent := t.TempDir()
	r1 := filepath.Join(parent, "api")
	r2 := filepath.Join(parent, "web")
	must(t, os.MkdirAll(r1, 0o755))
	must(t, os.MkdirAll(r2, 0o755))
	for _, dir := range []string{r1, r2} {
		run(t, dir, "init", "-b", "main")
		run(t, dir, "config", "user.name", "Tester")
		run(t, dir, "config", "user.email", "tester@example.com")
		put(t, dir, "README.md", "hi\n")
		run(t, dir, "add", ".")
		run(t, dir, "commit", "-m", "init")
	}
	// Create a linked worktree inside parent (has .git file, not .git dir) — must be skipped.
	wt := filepath.Join(parent, "api-wt")
	run(t, r1, "worktree", "add", "-b", "linked", wt)

	aMulti := New(AdapterConfig{Allowlist: []string{parent}})
	vcs, err = aMulti.InspectProject(ctx, parent, nil)
	must(t, err)
	if vcs.Kind != domain.VcsKindMultiRepo || len(vcs.Repositories) != 2 {
		t.Fatalf("multi-repo vcs = %+v, want 2 child repos", vcs)
	}
	vcsIgnored, err := aMulti.InspectProject(ctx, parent, []string{"web"})
	must(t, err)
	if len(vcsIgnored.Repositories) != 1 || vcsIgnored.Repositories[0].RelPath != "api" {
		t.Fatalf("ignoreRepositories failed: %+v", vcsIgnored.Repositories)
	}
}

func TestReadProjectConfigHashesMultiArgChecks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "agenthub.json", `{"checks":[{"name":"test","command":["pnpm","test"]},{"name":"lint","command":["go","vet","./..."]}]}`)
	a := New(AdapterConfig{Allowlist: []string{dir}})
	cfg, err := a.ReadProjectConfig(dir)
	if err != nil || cfg == nil || len(cfg.Checks) != 2 {
		t.Fatalf("cfg = %+v, err = %v", cfg, err)
	}
	if got, want := cfg.Checks[0].CommandHash, domain.CommandHash("pnpm\x00test"); got != want {
		t.Fatalf("multi-arg check hash = %s, want %s", got, want)
	}
	if got, want := cfg.Checks[1].CommandHash, domain.CommandPartsHash([]string{"go", "vet", "./..."}); got != want {
		t.Fatalf("lint check hash = %s, want %s", got, want)
	}
}

func TestLiveDiffAndExternalWorktreeRoot(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	repo := newRepo(t)
	wtRoot := filepath.Join(t.TempDir(), "ext-wt")
	a := New(AdapterConfig{
		Allowlist: []string{repo},
	})
	wtRoot, err := a.AddManagedWorktreeRoot(wtRoot)
	must(t, err)

	ref, err := a.PrepareWorktree(ctx, domain.WorktreeSpec{
		RepoRoot:      repo,
		ProjectID:     "proj1",
		ThreadID:      "thr1",
		WorktreeRoot:  wtRoot,
		BranchPrefix:  "feat/",
		AllowlistRoot: repo,
	})
	must(t, err)
	if !strings.HasPrefix(ref.BranchName, "feat/thread-") {
		t.Fatalf("branch = %q, want feat/thread- prefix", ref.BranchName)
	}
	if !strings.HasPrefix(ref.WorktreePath, wtRoot) {
		t.Fatalf("worktree path = %q, want under %q", ref.WorktreePath, wtRoot)
	}

	// Edit tracked file + add untracked file and inspect LiveDiff without Capture.
	put(t, ref.WorktreePath, "file", "one\nchanged\nthree\n")
	put(t, ref.WorktreePath, "notes.txt", "hello\nworld\n")
	diff, err := a.LiveDiff(ctx, domain.LiveDiffRequest{ThreadID: "thr1", WorkspacePath: ref.WorktreePath, BaseCommit: ref.BaseCommit})
	must(t, err)
	if diff.Summary.Modified != 1 || diff.Summary.Added != 1 || len(diff.Files) != 2 {
		t.Fatalf("unexpected live diff summary: %+v files=%d", diff.Summary, len(diff.Files))
	}

	// Dirty cleanup must be refused unless force=true.
	checkCode(t, a.CleanupWorktree(ctx, ref, false), domain.ErrCodeWorkspaceDirty)
	must(t, a.CleanupWorktree(ctx, ref, true))
	if !absent(ref.WorktreePath) {
		t.Fatalf("force cleanup did not remove %s", ref.WorktreePath)
	}
}
