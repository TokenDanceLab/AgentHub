package gitadapter

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/worktree"
)

// Use a separate process so the file-size limit cannot affect other tests.
func TestWorktreeIgnoreRetryAfterShortWrite(t *testing.T) {
	const child = "AGENTHUB_TEST_SHORT_IGNORE"
	if os.Getenv(child) != "1" {
		exe, err := os.Executable()
		must(t, err)
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestWorktreeIgnoreRetryAfterShortWrite$") // #nosec G204 -- this test executable only.
		cmd.Env = append(os.Environ(), child+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("short write: %v\n%s", err, output)
		}
		return
	}
	signal.Ignore(syscall.SIGXFSZ)
	var before syscall.Rlimit
	must(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &before))
	limited := before
	limited.Cur = 12
	for _, legacy := range []bool{false, true} {
		repo := newRepo(t)
		if legacy {
			legacyWorktree(t, repo)
		}
		a := New(AdapterConfig{Allowlist: []string{repo}})
		spec := domain.WorktreeSpec{RepoRoot: repo, ThreadID: domain.NewUUIDv7()}
		dir := filepath.Join(repo, worktree.WorktreesDirName)
		must(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limited))
		_, err := a.PrepareWorktree(t.Context(), spec)
		must(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &before))
		if !errors.Is(err, syscall.EFBIG) {
			t.Fatalf("expected a short write, got %v", err)
		}
		if !absent(filepath.Join(dir, ".gitignore")) {
			t.Error("partial ignore rules left in the repository")
		}
		_, err = a.PrepareWorktree(t.Context(), spec)
		must(t, err)
		if got := run(t, repo, "status", "--porcelain"); got != "" {
			t.Fatalf("parent dirty after retry: %s", got)
		}
		entries, err := os.ReadDir(dir)
		must(t, err)
		for _, entry := range entries {
			if !entry.IsDir() && entry.Name() != ".gitignore" {
				t.Errorf("temporary file left behind: %s", entry.Name())
			}
		}
	}
}
