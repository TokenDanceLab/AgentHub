package worktree

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initRepo creates a temporary git repository with one commit and returns its
// real (symlink-resolved) root. The whole directory is cleaned up by t.TempDir
// after every test — any leaked git file handles fail the cleanup on Windows.
func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "Worktree Test")
	run("config", "commit.gpgsign", "false")
	run("config", "core.autocrlf", "false")
	if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatalf("write shared.txt: %v", err)
	}
	run("add", "shared.txt")
	run("commit", "-q", "-m", "initial commit")
	real, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	return real
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestCreateTwoConcurrentWorktreesAreIsolated(t *testing.T) {
	ctx := context.Background()
	repo := initRepo(t)
	mgr := NewManager([]string{filepath.Dir(repo)})

	a, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "thread-A_1"})
	if err != nil {
		t.Fatalf("Create A: %v", err)
	}
	b, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "thread-B_2"})
	if err != nil {
		t.Fatalf("Create B: %v", err)
	}

	wantA := filepath.Join(repo, WorktreesDirName, "thread-A_1")
	wantB := filepath.Join(repo, WorktreesDirName, "thread-B_2")
	if !samePath(a.Path, wantA) {
		t.Fatalf("A path = %q, want %q", a.Path, wantA)
	}
	if !samePath(b.Path, wantB) {
		t.Fatalf("B path = %q, want %q", b.Path, wantB)
	}
	if a.Branch != "refs/heads/agenthub/thread-thread-A_1" {
		t.Fatalf("A branch = %q", a.Branch)
	}
	if b.Branch != "refs/heads/agenthub/thread-thread-B_2" {
		t.Fatalf("B branch = %q", b.Branch)
	}
	if a.Head == "" || a.Head != b.Head {
		t.Fatalf("expected both worktrees at the same base HEAD, got %q and %q", a.Head, b.Head)
	}

	// Distinct directories and distinct branches.
	if samePath(a.Path, b.Path) || a.Branch == b.Branch {
		t.Fatalf("worktrees not distinct: %+v vs %+v", a, b)
	}
	if samePath(a.Path, repo) || samePath(b.Path, repo) {
		t.Fatal("worktree path aliases main working tree")
	}

	// Edits in A must not leak into B or the main working tree.
	writeFile(t, filepath.Join(a.Path, "shared.txt"), "edited in A\n")
	writeFile(t, filepath.Join(a.Path, "only-a.txt"), "a\n")

	if got := readFile(t, filepath.Join(b.Path, "shared.txt")); got != "base\n" {
		t.Fatalf("B shared.txt = %q, want untouched base", got)
	}
	if _, err := os.Stat(filepath.Join(b.Path, "only-a.txt")); !os.IsNotExist(err) {
		t.Fatalf("only-a.txt leaked into B (err=%v)", err)
	}
	if got := readFile(t, filepath.Join(repo, "shared.txt")); got != "base\n" {
		t.Fatalf("main shared.txt = %q, want untouched base", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "only-a.txt")); !os.IsNotExist(err) {
		t.Fatalf("only-a.txt leaked into main (err=%v)", err)
	}

	// Edits in B stay in B.
	writeFile(t, filepath.Join(b.Path, "only-b.txt"), "b\n")
	if _, err := os.Stat(filepath.Join(a.Path, "only-b.txt")); !os.IsNotExist(err) {
		t.Fatalf("only-b.txt leaked into A (err=%v)", err)
	}

	// Each worktree is on its own branch.
	if got := strings.TrimSpace(gitOut(t, a.Path, "rev-parse", "--abbrev-ref", "HEAD")); got != "agenthub/thread-thread-A_1" {
		t.Fatalf("A HEAD branch = %q", got)
	}
	if got := strings.TrimSpace(gitOut(t, b.Path, "rev-parse", "--abbrev-ref", "HEAD")); got != "agenthub/thread-thread-B_2" {
		t.Fatalf("B HEAD branch = %q", got)
	}
	if got := strings.TrimSpace(gitOut(t, repo, "rev-parse", "--abbrev-ref", "HEAD")); got != "main" {
		t.Fatalf("main HEAD branch = %q", got)
	}

	// The main working tree stays clean: worktrees live under .agenthub-worktrees,
	// so git status should report no untracked files other than that dir.
	status := strings.TrimSpace(gitOut(t, repo, "status", "--porcelain"))
	if status != "" && !strings.Contains(status, WorktreesDirName) {
		t.Fatalf("unexpected main status: %q", status)
	}
}

func TestCreateWithBaseRefAndBaseDir(t *testing.T) {
	ctx := context.Background()
	repo := initRepo(t)
	mgr := NewManager([]string{filepath.Dir(repo)})

	// Create a second commit on main and branch from the first one.
	baseHead := strings.TrimSpace(gitOut(t, repo, "rev-parse", "HEAD"))
	writeFile(t, filepath.Join(repo, "shared.txt"), "second\n")
	gitOut(t, repo, "add", "shared.txt")
	gitOut(t, repo, "commit", "-q", "-m", "second")

	w1, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "from-base", BaseRef: baseHead})
	if err != nil {
		t.Fatalf("Create from base ref: %v", err)
	}
	if w1.Head != baseHead {
		t.Fatalf("Head = %q, want base %q", w1.Head, baseHead)
	}
	if got := readFile(t, filepath.Join(w1.Path, "shared.txt")); got != "base\n" {
		t.Fatalf("from-base shared.txt = %q, want base content", got)
	}

	// Explicit BaseDir inside the allowlist is honored.
	customBase := filepath.Join(filepath.Dir(repo), "custom-worktrees")
	if err := os.MkdirAll(customBase, 0o755); err != nil {
		t.Fatalf("mkdir custom base: %v", err)
	}
	w2, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "custom", BaseDir: customBase})
	if err != nil {
		t.Fatalf("Create with BaseDir: %v", err)
	}
	if !samePath(w2.Path, filepath.Join(customBase, "custom")) {
		t.Fatalf("custom path = %q", w2.Path)
	}
	if got := readFile(t, filepath.Join(w2.Path, "shared.txt")); got != "second\n" {
		t.Fatalf("custom worktree shared.txt = %q, want current HEAD content", got)
	}
}

func TestCreateFailClosedRejections(t *testing.T) {
	ctx := context.Background()
	repo := initRepo(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}

	t.Run("empty allowlist Create", func(t *testing.T) {
		mgr := NewManager(nil)
		if _, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "ok"}); !errors.Is(err, ErrAllowlistEmpty) {
			t.Fatalf("err = %v, want ErrAllowlistEmpty", err)
		}
	})
	t.Run("empty allowlist List", func(t *testing.T) {
		if _, err := NewManager([]string{"  "}).List(ctx, repo); !errors.Is(err, ErrAllowlistEmpty) {
			t.Fatalf("err = %v, want ErrAllowlistEmpty", err)
		}
	})
	t.Run("empty allowlist Remove", func(t *testing.T) {
		if err := NewManager(nil).Remove(ctx, repo, repo, true); !errors.Is(err, ErrAllowlistEmpty) {
			t.Fatalf("err = %v, want ErrAllowlistEmpty", err)
		}
	})
	t.Run("empty allowlist Prune", func(t *testing.T) {
		if err := NewManager(nil).Prune(ctx, repo); !errors.Is(err, ErrAllowlistEmpty) {
			t.Fatalf("err = %v, want ErrAllowlistEmpty", err)
		}
	})

	// Allowlist contains only an unrelated temp root; repo is outside it.
	mgr := NewManager([]string{outside})

	for _, id := range []string{"../evil", "..", ".", "a/b", `a\b`, "a b", "a.b", "a\x00b", "", strings.Repeat("x", 129), "a:b"} {
		t.Run("invalid ThreadID "+id, func(t *testing.T) {
			_, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: id})
			if err == nil {
				t.Fatal("Create accepted invalid ThreadID")
			}
			// Rejection happens on the ID before repo validation so the
			// traversal never reaches git.
			if !errors.Is(err, ErrInvalidThreadID) {
				t.Fatalf("err = %v, want ErrInvalidThreadID", err)
			}
			if _, statErr := os.Stat(filepath.Join(filepath.Dir(repo), "evil")); !os.IsNotExist(statErr) {
				t.Fatalf("traversal target was created on disk")
			}
		})
	}

	t.Run("repo outside allowlist", func(t *testing.T) {
		_, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "ok"})
		if !errors.Is(err, ErrOutsideAllowlist) {
			t.Fatalf("err = %v, want ErrOutsideAllowlist", err)
		}
	})
	t.Run("repo outside allowlist List", func(t *testing.T) {
		if _, err := mgr.List(ctx, repo); !errors.Is(err, ErrOutsideAllowlist) {
			t.Fatalf("err = %v, want ErrOutsideAllowlist", err)
		}
	})

	// Allowlist the repo's parent; BaseDir escaping it must be rejected.
	parent := filepath.Dir(repo)
	allowedMgr := NewManager([]string{parent})
	t.Run("BaseDir outside allowlist", func(t *testing.T) {
		_, err := allowedMgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "ok", BaseDir: outside})
		// outside is under a different TempDir, not under parent.
		if !errors.Is(err, ErrOutsideAllowlist) {
			t.Fatalf("err = %v, want ErrOutsideAllowlist", err)
		}
	})

	t.Run("not a git repository", func(t *testing.T) {
		plain := filepath.Join(parent, "plain")
		if err := os.MkdirAll(plain, 0o755); err != nil {
			t.Fatalf("mkdir plain: %v", err)
		}
		_, err := allowedMgr.Create(ctx, CreateRequest{RepoRoot: plain, ThreadID: "ok"})
		if !errors.Is(err, ErrNotGitRepository) {
			t.Fatalf("err = %v, want ErrNotGitRepository", err)
		}
	})

	t.Run("subdirectory of git repository is rejected", func(t *testing.T) {
		sub := filepath.Join(repo, "sub")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatalf("mkdir sub: %v", err)
		}
		_, err := allowedMgr.Create(ctx, CreateRequest{RepoRoot: sub, ThreadID: "ok"})
		if !errors.Is(err, ErrNotGitRepository) {
			t.Fatalf("err = %v, want ErrNotGitRepository", err)
		}
	})

	t.Run("duplicate create rejected", func(t *testing.T) {
		first, err := allowedMgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "dup"})
		if err != nil {
			t.Fatalf("first create: %v", err)
		}
		if _, err := allowedMgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "dup"}); !errors.Is(err, ErrAlreadyExists) {
			t.Fatalf("second create err = %v, want ErrAlreadyExists", err)
		}
		if !dirExists(first.Path) {
			t.Fatal("first worktree disappeared after duplicate attempt")
		}
	})
}

func TestListRemovePrune(t *testing.T) {
	ctx := context.Background()
	repo := initRepo(t)
	mgr := NewManager([]string{filepath.Dir(repo)})

	w1, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "one"})
	if err != nil {
		t.Fatalf("Create one: %v", err)
	}
	w2, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "two"})
	if err != nil {
		t.Fatalf("Create two: %v", err)
	}

	entries, err := mgr.List(ctx, repo)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("List returned %d entries, want 3 (main + 2): %+v", len(entries), entries)
	}
	if !entries[0].Main {
		t.Fatalf("first entry is not marked Main: %+v", entries[0])
	}
	if !samePath(entries[0].Path, repo) {
		t.Fatalf("main entry path = %q, want %q", entries[0].Path, repo)
	}
	if entries[0].BranchShort() != "main" {
		t.Fatalf("main branch = %q", entries[0].Branch)
	}
	byPath := map[string]WorktreeInfo{}
	for _, e := range entries[1:] {
		if e.Main {
			t.Fatalf("non-first entry marked Main: %+v", e)
		}
		byPath[strings.ToLower(e.Path)] = e
	}
	e1, ok := byPath[strings.ToLower(w1.Path)]
	if !ok {
		t.Fatalf("w1 %q missing from List: %+v", w1.Path, entries)
	}
	if e1.Branch != w1.Branch || e1.Head != w1.Head {
		t.Fatalf("w1 entry mismatch: %+v vs %+v", e1, w1)
	}
	if _, ok := byPath[strings.ToLower(w2.Path)]; !ok {
		t.Fatalf("w2 %q missing from List", w2.Path)
	}

	// Refuse removing the main repo working tree itself.
	if err := mgr.Remove(ctx, repo, repo, true); !errors.Is(err, ErrMainWorktree) {
		t.Fatalf("Remove main err = %v, want ErrMainWorktree", err)
	}
	if !dirExists(repo) {
		t.Fatal("main repo removed despite refusal")
	}

	// Refuse removing a directory that is not a registered worktree.
	stray := filepath.Join(filepath.Dir(repo), "stray")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatalf("mkdir stray: %v", err)
	}
	if err := mgr.Remove(ctx, repo, stray, true); !errors.Is(err, ErrNotManagedWorktree) {
		t.Fatalf("Remove stray err = %v, want ErrNotManagedWorktree", err)
	}
	if !dirExists(stray) {
		t.Fatal("stray directory removed despite refusal")
	}

	// Without force, dirty worktrees are refused and preserved.
	writeFile(t, filepath.Join(w1.Path, "untracked.txt"), "dirty\n")
	if err := mgr.Remove(ctx, repo, w1.Path, false); err == nil {
		t.Fatal("Remove dirty worktree without force succeeded, want refusal")
	}
	if !dirExists(w1.Path) {
		t.Fatal("dirty worktree removed despite non-force refusal")
	}
	// With force it is removed and the thread branch is cleaned up.
	if err := mgr.Remove(ctx, repo, w1.Path, true); err != nil {
		t.Fatalf("Remove force: %v", err)
	}
	if dirExists(w1.Path) {
		t.Fatalf("worktree directory still exists: %s", w1.Path)
	}
	if branchList(t, repo) != "" && strings.Contains(branchList(t, repo), "agenthub/thread-one") {
		t.Fatalf("branch agenthub/thread-one still exists: %s", branchList(t, repo))
	}

	// Clean worktree can be removed without force; its branch is deleted.
	if err := mgr.Remove(ctx, repo, w2.Path, false); err != nil {
		t.Fatalf("Remove clean: %v", err)
	}
	if dirExists(w2.Path) {
		t.Fatalf("worktree directory still exists: %s", w2.Path)
	}
	if strings.Contains(branchList(t, repo), "agenthub/thread-two") {
		t.Fatalf("branch agenthub/thread-two still exists: %s", branchList(t, repo))
	}

	entries, err = mgr.List(ctx, repo)
	if err != nil {
		t.Fatalf("List after removes: %v", err)
	}
	if len(entries) != 1 || !entries[0].Main {
		t.Fatalf("List after removes = %+v, want only main", entries)
	}

	// Simulate a vanished worktree directory (e.g. manual deletion): List
	// reports it prunable and Prune clears its admin record.
	w3, err := mgr.Create(ctx, CreateRequest{RepoRoot: repo, ThreadID: "three"})
	if err != nil {
		t.Fatalf("Create three: %v", err)
	}
	if err := os.RemoveAll(w3.Path); err != nil {
		t.Fatalf("manually remove worktree dir: %v", err)
	}
	entries, err = mgr.List(ctx, repo)
	if err != nil {
		t.Fatalf("List with missing dir: %v", err)
	}
	sawPrunable := false
	for _, e := range entries {
		if samePath(e.Path, w3.Path) && e.Prunable {
			sawPrunable = true
		}
	}
	if !sawPrunable {
		t.Fatalf("missing worktree not reported prunable: %+v", entries)
	}
	if err := mgr.Prune(ctx, repo); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	entries, err = mgr.List(ctx, repo)
	if err != nil {
		t.Fatalf("List after prune: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("List after Prune = %+v, want only main", entries)
	}
	// Cleanup the orphan thread branch left from pruning.
	if out, err := runGit(ctx, repo, "branch", "-D", "agenthub/thread-three"); err != nil {
		t.Fatalf("cleanup orphan branch: %v (%s)", err, out)
	}
}

func TestPruneRejectsOutsideAllowlist(t *testing.T) {
	ctx := context.Background()
	repo := initRepo(t)
	mgr := NewManager([]string{filepath.Join(t.TempDir(), "elsewhere")})
	if err := mgr.Prune(ctx, repo); !errors.Is(err, ErrOutsideAllowlist) {
		t.Fatalf("Prune outside allowlist err = %v, want ErrOutsideAllowlist", err)
	}
}

func TestParsePorcelain(t *testing.T) {
	sample := "worktree /tmp/repo\nHEAD abc123\nbranch refs/heads/main\n\n" +
		"worktree /tmp/repo/.agenthub-worktrees/a\nHEAD def456\nbranch refs/heads/agenthub/thread-a\nlocked reason\n\n" +
		"worktree /tmp/repo/.agenthub-worktrees/gone\nHEAD 000000\ndetached\nprunable gitdir file points to non-existent location\n\n" +
		"worktree /tmp/bare.git\nbare\n\n"
	entries := parsePorcelain(sample)
	if len(entries) != 4 {
		t.Fatalf("entries = %d, want 4: %+v", len(entries), entries)
	}
	if entries[0].Path != "/tmp/repo" || entries[0].Head != "abc123" || entries[0].Branch != "refs/heads/main" {
		t.Fatalf("entry 0 = %+v", entries[0])
	}
	if entries[1].Path != "/tmp/repo/.agenthub-worktrees/a" || !entries[1].Locked || entries[1].BranchShort() != "agenthub/thread-a" {
		t.Fatalf("entry 1 = %+v", entries[1])
	}
	if !entries[2].Detached || !entries[2].Prunable {
		t.Fatalf("entry 2 = %+v", entries[2])
	}
	if !entries[3].Bare || entries[3].Branch != "" {
		t.Fatalf("entry 3 = %+v", entries[3])
	}
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func branchList(t *testing.T, repo string) string {
	t.Helper()
	return gitOut(t, repo, "branch", "--list")
}
