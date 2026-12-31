// Package worktree provides first-class Git worktree isolation for concurrent
// Agent threads.
//
// A Manager owns one invariant: every worktree it creates or removes lives
// inside a configured workspace allowlist and never aliases the main
// repository working tree. All Git access goes through the git CLI (zero
// external Go dependencies) and all path decisions are validated against
// real, symlink-resolved paths.
package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
)

const (
	// WorktreesDirName is the directory under a repository root that holds
	// isolated thread worktrees unless CreateRequest.BaseDir overrides it.
	WorktreesDirName = ".agenthub-worktrees"

	// branchPrefix prefixes every branch created by Create.
	branchPrefix = "agenthub/thread-"
)

var (
	// ErrAllowlistEmpty rejects every operation when the Manager has no roots.
	ErrAllowlistEmpty = errors.New("worktree: workspace allowlist is empty")
	// ErrOutsideAllowlist rejects a path not contained by any allowlisted root.
	ErrOutsideAllowlist = errors.New("worktree: path is outside the workspace allowlist")
	// ErrInvalidThreadID rejects a ThreadID that is empty, contains path
	// separators or traversal, or contains characters outside [a-zA-Z0-9_-].
	ErrInvalidThreadID = errors.New("worktree: invalid thread ID")
	// ErrNotGitRepository rejects a repoRoot that is not the root of a git
	// working tree.
	ErrNotGitRepository = errors.New("worktree: not a git repository root")
	// ErrMainWorktree rejects attempts to remove the main repository working tree.
	ErrMainWorktree = errors.New("worktree: refusing to remove the main repository working tree")
	// ErrNotManagedWorktree rejects removal of a path that is not a linked
	// worktree of the given repository.
	ErrNotManagedWorktree = errors.New("worktree: path is not a linked worktree of the repository")
	// ErrAlreadyExists is returned when the target worktree directory or
	// branch is already in use.
	ErrAlreadyExists = errors.New("worktree: worktree or branch already exists")
)

var threadIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// CreateRequest describes a new isolated thread worktree.
type CreateRequest struct {
	// RepoRoot is the main repository checkout (must be inside the allowlist
	// and be a git repository root).
	RepoRoot string
	// ThreadID identifies the thread; must match [a-zA-Z0-9_-]+. The branch
	// defaults to "agenthub/thread-<ThreadID>" unless BranchPrefix overrides it,
	// and the default directory is "<RepoRoot>/.agenthub-worktrees/<ThreadID>".
	ThreadID string
	// BranchPrefix optionally overrides the branch prefix (for example
	// "agenthub/" or "feat/"). Empty defaults to "agenthub/thread-".
	BranchPrefix string
	// BaseRef is the commit-ish the new branch starts from. Empty defaults to
	// "HEAD".
	BaseRef string
	// BaseDir optionally overrides the parent directory of the worktree.
	// It must be inside the allowlist; the worktree path is BaseDir/ThreadID.
	BaseDir string
	// GitConfig optionally specifies extra `-c key=value` overrides passed to
	// `git worktree add` (for example `core.autocrlf=false`).
	GitConfig []string
}

// WorktreeInfo describes a single git worktree entry.
type WorktreeInfo struct {
	// Path is the absolute worktree path as reported by git.
	Path string
	// Head is the checked-out commit hash (empty for a bare entry).
	Head string
	// Branch is the full ref name, e.g. "refs/heads/agenthub/thread-1"
	// (empty when detached or bare).
	Branch string
	// Bare is true for the main bare repository entry.
	Bare bool
	// Detached is true when HEAD is not on a branch.
	Detached bool
	// Prunable is true when the worktree directory is missing on disk.
	Prunable bool
	// Locked is true when the worktree is locked.
	Locked bool
	// Main is true for the repository's main worktree entry (the first entry
	// git reports).
	Main bool
}

// BranchShort returns the branch name without the "refs/heads/" prefix.
func (w WorktreeInfo) BranchShort() string {
	return strings.TrimPrefix(w.Branch, "refs/heads/")
}

// BranchName returns the branch name created for a thread worktree:
// "agenthub/thread-<ThreadID>". Callers that need to recognize a thread's
// managed worktree (for example to reuse it across runs) compare this name
// against WorktreeInfo.BranchShort.
func BranchName(threadID string) string {
	return branchPrefix + threadID
}

// Manager creates, lists, removes, and prunes isolated git worktrees inside
// a fixed allowlist of workspace roots. Use NewManager to construct one.
type Manager struct {
	roots []string
}

// NewManager returns a Manager bound to the given workspace allowlist.
// Roots are normalized lazily at call time so a root that does not exist yet
// fails closed for operations that target it. An empty allowlist rejects
// every operation.
func NewManager(allowlist []string) *Manager {
	roots := make([]string, 0, len(allowlist))
	for _, root := range allowlist {
		root = strings.TrimSpace(root)
		if root != "" {
			roots = append(roots, root)
		}
	}
	return &Manager{roots: roots}
}

// Create creates an isolated worktree and branch for req.ThreadID.
//
// Validation is fail-closed: an empty allowlist, a RepoRoot or BaseDir outside
// the allowlist, an invalid ThreadID, or a repoRoot that is not a git
// repository root (or is a subdirectory inside one) all return errors before
// any git mutation happens.
func (m *Manager) Create(ctx context.Context, req CreateRequest) (WorktreeInfo, error) {
	if len(m.roots) == 0 {
		return WorktreeInfo{}, ErrAllowlistEmpty
	}
	if !validThreadID(req.ThreadID) {
		return WorktreeInfo{}, fmt.Errorf("%w: %q", ErrInvalidThreadID, req.ThreadID)
	}
	repoRoot, err := m.validateWithinAllowlist(req.RepoRoot)
	if err != nil {
		return WorktreeInfo{}, fmt.Errorf("repo root: %w", err)
	}
	if err := ensureGitRoot(ctx, repoRoot); err != nil {
		return WorktreeInfo{}, err
	}

	baseDir := filepath.Join(repoRoot, WorktreesDirName)
	if strings.TrimSpace(req.BaseDir) != "" {
		resolved, err := m.validateWithinAllowlist(req.BaseDir)
		if err != nil {
			return WorktreeInfo{}, fmt.Errorf("base dir: %w", err)
		}
		baseDir = resolved
	}
	target := filepath.Join(baseDir, req.ThreadID)

	branch := BranchName(req.ThreadID)
	if prefix := strings.TrimSpace(req.BranchPrefix); prefix != "" {
		if strings.HasPrefix(prefix, "-") || strings.Contains(prefix, "..") || strings.ContainsAny(prefix, " \t\r\n\\:~^?*[]") {
			return WorktreeInfo{}, fmt.Errorf("worktree: invalid branch prefix %q", prefix)
		}
		branch = prefix + req.ThreadID
	}
	baseRef := strings.TrimSpace(req.BaseRef)
	if baseRef == "" {
		baseRef = "HEAD"
	}
	if strings.HasPrefix(baseRef, "-") {
		return WorktreeInfo{}, fmt.Errorf("worktree: invalid base ref %q", baseRef)
	}

	if _, err := os.Stat(target); err == nil {
		return WorktreeInfo{}, fmt.Errorf("%w: %s", ErrAlreadyExists, target)
	} else if !os.IsNotExist(err) {
		return WorktreeInfo{}, fmt.Errorf("worktree: stat %s: %w", target, err)
	}
	if branchExists(ctx, repoRoot, branch) {
		return WorktreeInfo{}, fmt.Errorf("%w: branch %s", ErrAlreadyExists, branch)
	}
	if err := os.MkdirAll(baseDir, 0o750); err != nil {
		return WorktreeInfo{}, fmt.Errorf("worktree: create base dir %s: %w", baseDir, err)
	}

	// `git worktree add -b <branch> -- <path> <baseRef>` creates the branch
	// and the isolated working tree atomically with respect to git metadata.
	addArgs := make([]string, 0, len(req.GitConfig)*2+7)
	for _, kv := range req.GitConfig {
		kv = strings.TrimSpace(kv)
		if kv == "" || !strings.Contains(kv, "=") || strings.HasPrefix(kv, "-") {
			return WorktreeInfo{}, fmt.Errorf("worktree: invalid git config %q", kv)
		}
		addArgs = append(addArgs, "-c", kv)
	}
	addArgs = append(addArgs, "worktree", "add", "-b", branch, "--", target, baseRef)
	if _, err := runGit(ctx, repoRoot, addArgs...); err != nil {
		return WorktreeInfo{}, err
	}

	head, err := runGit(ctx, target, "rev-parse", "HEAD")
	if err != nil {
		return WorktreeInfo{}, err
	}
	return WorktreeInfo{
		Path:   target,
		Head:   strings.TrimSpace(head),
		Branch: "refs/heads/" + branch,
	}, nil
}

// List returns every worktree of repoRoot, including the main worktree, with
// Main set on the first entry reported by git. repoRoot must be inside the
// allowlist.
func (m *Manager) List(ctx context.Context, repoRoot string) ([]WorktreeInfo, error) {
	if len(m.roots) == 0 {
		return nil, ErrAllowlistEmpty
	}
	root, err := m.validateWithinAllowlist(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("repo root: %w", err)
	}
	if err := ensureGitRoot(ctx, root); err != nil {
		return nil, err
	}
	// Git reports all registered worktrees (main first), including ones whose
	// directories no longer exist (marked prunable).
	out, err := runGit(ctx, root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	entries := parsePorcelain(out)
	for i := range entries {
		entries[i].Main = i == 0
		entries[i].Path = filepath.Clean(entries[i].Path)
	}
	return entries, nil
}

// Remove removes the linked worktree at worktreePath from repoRoot and, on
// success, deletes the branch git checked out there.
//
// Fail-closed guarantees:
//   - repoRoot and worktreePath must be inside the allowlist (both real paths).
//   - worktreePath must be a registered linked worktree of repoRoot and must
//     not be repoRoot itself (the main working tree).
//   - Without force, a worktree with modified or untracked files is refused by
//     git and nothing is deleted.
func (m *Manager) Remove(ctx context.Context, repoRoot, worktreePath string, force bool) error {
	if len(m.roots) == 0 {
		return ErrAllowlistEmpty
	}
	root, err := m.validateWithinAllowlist(repoRoot)
	if err != nil {
		return fmt.Errorf("repo root: %w", err)
	}
	if err := ensureGitRoot(ctx, root); err != nil {
		return err
	}
	target, err := m.validateWithinAllowlist(worktreePath)
	if err != nil {
		return fmt.Errorf("worktree path: %w", err)
	}
	// Never allow removing the main repository working tree, even if a caller
	// passes its path explicitly.
	if samePath(root, target) {
		return ErrMainWorktree
	}

	entries, err := m.List(ctx, root)
	if err != nil {
		return err
	}
	var match *WorktreeInfo
	for i := range entries {
		entry := entries[i]
		if entry.Main || entry.Bare {
			continue
		}
		if samePath(entry.Path, target) {
			match = &entry
			break
		}
	}
	if match == nil {
		return fmt.Errorf("%w: %s", ErrNotManagedWorktree, target)
	}

	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, "--", match.Path)
	if _, err := runGit(ctx, root, args...); err != nil {
		return err
	}

	if branch := match.BranchShort(); branch != "" && (strings.HasPrefix(branch, branchPrefix) || strings.HasPrefix(branch, "agenthub/")) {
		// Best-effort branch cleanup: the worktree is already gone and the
		// branch may carry commits the caller still wants. A non-force delete
		// (-d) refuses unmerged branches, which we surface as a warning-free
		// no-op rather than failing the removal.
		if _, err := runGit(ctx, root, "branch", "-d", branch); err != nil && force {
			// Force removal also discards an unmerged thread branch.
			_, _ = runGit(ctx, root, "branch", "-D", branch)
		}
	}
	return nil
}

// Prune clears stale worktree administrative records under repoRoot
// (`git worktree prune`). repoRoot must be inside the allowlist.
func (m *Manager) Prune(ctx context.Context, repoRoot string) error {
	if len(m.roots) == 0 {
		return ErrAllowlistEmpty
	}
	root, err := m.validateWithinAllowlist(repoRoot)
	if err != nil {
		return fmt.Errorf("repo root: %w", err)
	}
	if err := ensureGitRoot(ctx, root); err != nil {
		return err
	}
	_, err = runGit(ctx, root, "worktree", "prune")
	return err
}

// validateWithinAllowlist resolves path to its real absolute form and checks
// it is contained by at least one normalized allowlist root.
func (m *Manager) validateWithinAllowlist(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("%w: empty path", ErrOutsideAllowlist)
	}
	candidate, err := pathguard.NormalizedRealPath(path)
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", path, err)
	}
	for _, root := range m.roots {
		realRoot, err := pathguard.NormalizedRealPath(root)
		if err != nil {
			continue
		}
		if pathguard.IsPathWithin(realRoot, candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrOutsideAllowlist, path)
}

func validThreadID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	// "." and ".." contain no invalid characters but are path traversal.
	if id == "." || id == ".." {
		return false
	}
	return threadIDPattern.MatchString(id)
}

// ensureGitRoot verifies dir is the top-level directory of a non-bare git
// working tree. A subdirectory of a repository is rejected so worktrees are
// never created relative to a nested path by accident.
func ensureGitRoot(ctx context.Context, dir string) error {
	top, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("%w: %s", ErrNotGitRepository, dir)
	}
	realTop, err := pathguard.NormalizedRealPath(strings.TrimSpace(top))
	if err != nil || !samePath(realTop, dir) {
		return fmt.Errorf("%w: %s", ErrNotGitRepository, dir)
	}
	return nil
}

func branchExists(ctx context.Context, repoRoot, branch string) bool {
	cmd := gitCommand(ctx, repoRoot, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return cmd.Run() == nil
}

// parsePorcelain parses `git worktree list --porcelain` output into entries.
func parsePorcelain(out string) []WorktreeInfo {
	var (
		entries []WorktreeInfo
		cur     *WorktreeInfo
	)
	flush := func() {
		if cur != nil {
			entries = append(entries, *cur)
			cur = nil
		}
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		key, value, _ := strings.Cut(line, " ")
		if key == "worktree" {
			flush()
			cur = &WorktreeInfo{Path: value}
			continue
		}
		if cur == nil {
			continue
		}
		switch key {
		case "HEAD":
			cur.Head = value
		case "branch":
			cur.Branch = value
		case "bare":
			cur.Bare = true
		case "detached":
			cur.Detached = true
		case "prunable":
			cur.Prunable = true
		case "locked":
			cur.Locked = true
		}
	}
	flush()
	return entries
}

func samePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if a == b {
		return true
	}
	// Windows paths are case-insensitive; git may echo a differently cased
	// drive letter than the caller supplied.
	return runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	full := append([]string{"-C", dir}, args...)
	// #nosec G204 -- args are constructed from validated paths and fixed
	// git subcommands, never from arbitrary shell interpolation.
	cmd := exec.CommandContext(ctx, "git", full...)
	hideWindow(cmd)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// runGit runs git in dir and returns trimmed stdout, wrapping stderr on error.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := gitCommand(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, msg)
	}
	return stdout.String(), nil
}
