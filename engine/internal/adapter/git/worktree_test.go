package gitadapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/worktree"
)

func TestWorktreesKeepMainCheckoutClean(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	a := New(AdapterConfig{Allowlist: []string{repo}})
	for range 2 {
		ref, err := a.PrepareWorktree(t.Context(), domain.WorktreeSpec{RepoRoot: repo, ThreadID: domain.NewUUIDv7()})
		must(t, err)
		if got := run(t, repo, "status", "--porcelain"); got != "" {
			t.Fatalf("main checkout after creating %s: %q", ref.BranchName, got)
		}
		put(t, ref.WorktreePath, "pending", "local edits")
		if got := run(t, ref.WorktreePath, "status", "--porcelain"); got != "?? pending" {
			t.Fatalf("worktree status: %q", got)
		}
		if err := a.CleanupWorktree(t.Context(), ref, false); err == nil || read(t, ref.WorktreePath, "pending") != "local edits" {
			t.Fatal("cleanup discarded pending edits")
		}
	}
	if !absent(filepath.Join(repo, ".gitignore")) {
		t.Fatal("created a root .gitignore")
	}
	run(t, repo, "add", "-A")
	if got := run(t, repo, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("git add staged managed paths: %q", got)
	}
	parent := filepath.Join(repo, worktree.WorktreesDirName)
	put(t, repo, "notes", "mine")
	names := []string{
		"notes", domain.NewUUIDv7(), "other/" + domain.NewUUIDv7() + "/nested",
		"019b76da-8000-4000-8000-000000000001/v4", "019b76da-8000-7000-0000-000000000001/variant",
	}
	want := []string{"?? notes"}
	for _, name := range names {
		must(t, os.MkdirAll(filepath.Join(parent, filepath.Dir(name)), 0700))
		put(t, parent, name, "mine")
		want = append(want, "?? "+worktree.WorktreesDirName+"/"+name)
	}
	slices.Sort(want)
	if got := run(t, repo, "status", "--porcelain", "-uall"); got != strings.Join(want, "\n") {
		t.Fatalf("unrelated files: %q, want %q", got, want)
	}
}

func TestPublishIgnorePreservesConcurrentRules(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	parent, err := os.OpenRoot(dir)
	must(t, err)
	defer parent.Close()
	put(t, dir, ".gitignore", "keep my rules\n")
	must(t, publishIgnore(parent))
	files, err := os.ReadDir(dir)
	must(t, err)
	if len(files) != 1 || read(t, dir, ".gitignore") != "keep my rules\n" {
		t.Fatal("changed existing rules or left temporary files behind")
	}
}

func TestConcurrentWorktreeCreation(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	createConcurrentWorktrees(t, repo)
}

func createConcurrentWorktrees(t *testing.T, repo string) {
	t.Helper()
	start := make(chan struct{})
	results := make(chan error, 2)
	for range cap(results) {
		go func() {
			a := New(AdapterConfig{Allowlist: []string{repo}})
			<-start
			_, err := a.PrepareWorktree(t.Context(), domain.WorktreeSpec{RepoRoot: repo, ThreadID: domain.NewUUIDv7()})
			results <- err
		}()
	}
	close(start)
	for range cap(results) {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if got := run(t, repo, "status", "--porcelain"); got != "" {
		t.Fatalf("concurrent creation left main dirty: %q", got)
	}
}

func legacyWorktree(t *testing.T, repo string) string {
	t.Helper()
	tree, err := worktree.NewManager([]string{repo}).Create(t.Context(), worktree.CreateRequest{
		RepoRoot: repo, ThreadID: domain.NewUUIDv7(),
	})
	must(t, err)
	return tree.Path
}

func TestLegacyWorktreesKeepMainCheckoutClean(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	old := legacyWorktree(t, repo)
	legacyWorktree(t, repo)
	put(t, old, "pending", "preserve")
	if got := run(t, repo, "status", "--porcelain"); got != "?? .agenthub-worktrees/" {
		t.Fatalf("expected a visible legacy directory, got %q", got)
	}
	createConcurrentWorktrees(t, repo)
	run(t, repo, "add", "-A")
	if got := run(t, repo, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("staged legacy paths: %q", got)
	}
	if run(t, old, "status", "--porcelain") != "?? pending" || read(t, old, "pending") != "preserve" {
		t.Fatal("changed or hid pending worktree edits")
	}
}

func TestLegacyWorktreeOwnership(t *testing.T) {
	for _, kind := range []string{"empty", "mixed", "unregistered", "non-uuid", "foreign", "renamed", "stale", "replaced", "user-rules", "index", "head"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			parent := filepath.Join(repo, worktree.WorktreesDirName)
			ignore := filepath.Join(parent, ".gitignore")
			must(t, os.Mkdir(parent, 0700))
			var old string
			if kind != "empty" {
				old = legacyWorktree(t, repo)
			}
			switch kind {
			case "mixed":
				put(t, parent, "notes", "mine")
			case "unregistered":
				must(t, os.Mkdir(filepath.Join(parent, domain.NewUUIDv7()), 0700))
			case "non-uuid":
				run(t, repo, "worktree", "add", "-b", worktree.BranchName("manual"), "--", filepath.Join(parent, "manual"), "HEAD")
			case "foreign":
				id := domain.NewUUIDv7()
				run(t, newRepo(t), "worktree", "add", "-b", worktree.BranchName(id), "--", filepath.Join(parent, id), "HEAD")
			case "renamed":
				run(t, old, "branch", "-m", "personal")
			case "stale", "replaced":
				must(t, os.Rename(old, filepath.Join(repo, "moved")))
				if kind == "stale" {
					must(t, os.Mkdir(old, 0700))
				} else {
					// Same registered path and branch, but another repository owns the checkout.
					run(t, newRepo(t), "worktree", "add", "-b", worktree.BranchName(filepath.Base(old)), "--", old, "HEAD")
				}
			case "user-rules":
				put(t, parent, ".gitignore", "my-rules\n")
			case "index", "head":
				put(t, parent, ".gitignore", "deleted\n")
				run(t, repo, "add", "--", ignore)
				if kind == "head" {
					run(t, repo, "commit", "-qm", "user rules")
					run(t, repo, "rm", "--", ignore)
				} else {
					must(t, os.Remove(ignore))
				}
			}
			a := New(AdapterConfig{Allowlist: []string{repo}})
			_, err := a.PrepareWorktree(t.Context(), domain.WorktreeSpec{RepoRoot: repo, ThreadID: domain.NewUUIDv7()})
			must(t, err)
			if kind == "user-rules" {
				if read(t, parent, ".gitignore") != "my-rules\n" {
					t.Fatal("changed user rules")
				}
			} else if !absent(ignore) {
				t.Fatal("added rules without a verified legacy directory")
			}
		})
	}
}

func TestWorktreePreservesExistingDirectory(t *testing.T) {
	t.Parallel()
	for _, local := range []bool{false, true} {
		repo := newRepo(t)
		parent := filepath.Join(repo, worktree.WorktreesDirName)
		must(t, os.Mkdir(parent, 0700))
		put(t, repo, ".gitignore", "/mine\n")
		put(t, parent, "notes", "mine")
		if local {
			put(t, parent, ".gitignore", "/private\n")
		}
		a := New(AdapterConfig{Allowlist: []string{repo}})
		_, err := a.PrepareWorktree(t.Context(), domain.WorktreeSpec{RepoRoot: repo, ThreadID: domain.NewUUIDv7()})
		must(t, err)
		if read(t, repo, ".gitignore") != "/mine\n" || read(t, parent, "notes") != "mine" {
			t.Fatal("changed user files")
		}
		if local && read(t, parent, ".gitignore") != "/private\n" || !local && !absent(filepath.Join(parent, ".gitignore")) {
			t.Fatal("changed local ignore rules in an existing directory")
		}
	}
}

func TestWorktreeRejectsUnsafeIgnore(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	before := run(t, repo, "show-ref")
	parent := filepath.Join(repo, worktree.WorktreesDirName)
	ignore := filepath.Join(parent, ".gitignore")
	a := New(AdapterConfig{Allowlist: []string{repo}})
	spec := domain.WorktreeSpec{RepoRoot: repo, ThreadID: domain.NewUUIDv7()}
	checkDenied := func() {
		t.Helper()
		_, err := a.PrepareWorktree(t.Context(), spec)
		checkCode(t, err, domain.ErrCodePathDenied)
		if run(t, repo, "show-ref") != before || !absent(filepath.Join(parent, spec.ThreadID)) {
			t.Fatal("created a worktree or branch despite unsafe path")
		}
	}
	if runtime.GOOS == "windows" {
		must(t, os.Mkdir(filepath.Join(repo, "other"), 0700))
		cmd := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", "mklink", "/j", worktree.WorktreesDirName, "other")
		cmd.Dir = repo
		must(t, cmd.Run())
		checkDenied()
		if !absent(filepath.Join(repo, "other", ".gitignore")) {
			t.Fatal("wrote through a junction")
		}
		must(t, os.Remove(parent))
	}
	must(t, os.Mkdir(parent, 0700))
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		cmd := exec.CommandContext(t.Context(), "mkfifo", ".gitignore")
		cmd.Dir = parent
		must(t, cmd.Run())
		checkDenied()
		must(t, os.Remove(ignore))
	}
	must(t, os.Mkdir(ignore, 0700))
	checkDenied()
	must(t, os.Remove(ignore))
	outside := t.TempDir()
	put(t, outside, "mine", "preserve")
	must(t, os.Symlink(filepath.Join(outside, "mine"), ignore))
	checkDenied()
	if read(t, outside, "mine") != "preserve" {
		t.Fatal("changed symlink target")
	}
	must(t, os.Remove(ignore))

	put(t, parent, ".gitignore", "user rules\n")
	run(t, repo, "add", "--", worktree.WorktreesDirName)
	must(t, os.Remove(ignore))
	must(t, os.Remove(parent))
	checkDenied()
	if !absent(parent) {
		t.Fatal("restored a deleted tracked directory")
	}
}

func TestMissingParentPreservesStagedRuleDeletion(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	parent := filepath.Join(repo, worktree.WorktreesDirName)
	must(t, os.Mkdir(parent, 0700))
	put(t, parent, ".gitignore", "user rules\n")
	run(t, repo, "add", "--", worktree.WorktreesDirName)
	run(t, repo, "commit", "-qm", "Add user rules")
	run(t, repo, "rm", "--", filepath.Join(parent, ".gitignore"))
	if !absent(parent) {
		must(t, os.Remove(parent))
	}
	a := New(AdapterConfig{Allowlist: []string{repo}})
	_, err := a.PrepareWorktree(t.Context(), domain.WorktreeSpec{RepoRoot: repo, ThreadID: domain.NewUUIDv7()})
	checkCode(t, err, domain.ErrCodePathDenied)
	if !absent(parent) {
		t.Fatal("recreated a staged user directory")
	}
}
