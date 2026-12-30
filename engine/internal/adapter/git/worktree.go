// Package gitadapter implements isolated Git work and recoverable local delivery.
package gitadapter

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
	"github.com/TokenDanceLab/AgentHub/pkg/worktree"
)

var (
	_             domain.DomainAdapter = (*Adapter)(nil)
	_             domain.DeliveryProbe = (*Adapter)(nil)
	idPattern                          = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
	oidPattern                         = regexp.MustCompile("^[a-f0-9]{40}$")
	digestPattern                      = regexp.MustCompile("^[a-f0-9]{64}$")
)

type AdapterConfig struct {
	Allowlist    []string
	SnapshotRoot string
}

type Adapter struct {
	mu        sync.RWMutex
	roots     []string
	snapshots string
	manager   *worktree.Manager
}

func New(cfg AdapterConfig) *Adapter {
	a := &Adapter{}
	if strings.TrimSpace(cfg.SnapshotRoot) != "" {
		if path, err := filepath.Abs(cfg.SnapshotRoot); err == nil {
			a.snapshots = path
		}
	}
	for _, root := range cfg.Allowlist {
		if strings.TrimSpace(root) == "" {
			continue
		}
		if real, err := pathguard.NormalizedRealPath(root); err == nil {
			a.roots = append(a.roots, real)
		}
	}
	a.manager = worktree.NewManager(a.roots)
	return a
}

func denied() error {
	return domain.NewError(domain.ErrCodePathDenied, "path outside managed workspace")
}
func invalid() error {
	return domain.NewError(domain.ErrCodeInvalidTarget, "invalid Git delivery target")
}
func moved() error {
	return domain.NewError(domain.ErrCodeTargetMoved, "target changed; sync base and review again")
}
func busy() error {
	return domain.NewError(domain.ErrCodeWorkBusy, "worktree changed or has pending edits")
}

func same(a, b string) bool { return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b) }

func (a *Adapter) hasRoots() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return len(a.roots) > 0
}

func (a *Adapter) currentManager() *worktree.Manager {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.manager
}

// AddAllowRoot authorizes a host-selected directory at runtime (e.g. from a
// native desktop folder picker). Must only be called by trusted in-process host code.
func (a *Adapter) AddAllowRoot(ctx context.Context, root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", denied()
	}
	real, err := pathguard.NormalizedRealPath(root)
	if err != nil {
		return "", denied()
	}
	if err := validateCheckout(ctx, real); err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, existing := range a.roots {
		if same(existing, real) {
			return existing, nil
		}
	}
	next := make([]string, len(a.roots)+1)
	copy(next, a.roots)
	next[len(a.roots)] = real
	a.roots = next
	a.manager = worktree.NewManager(next)
	return real, nil
}

func (a *Adapter) allowed(path string) (string, error) {
	a.mu.RLock()
	roots := a.roots
	a.mu.RUnlock()
	if len(roots) == 0 || strings.TrimSpace(path) == "" {
		return "", denied()
	}
	real, err := pathguard.NormalizedRealPath(path)
	if err == nil {
		for _, root := range roots {
			if pathguard.IsPathWithin(root, real) {
				return real, nil
			}
		}
	}
	return "", denied()
}

// Require the main checkout's own Git directory, not an arbitrary .git
// redirect or a parent repository discovered above the requested root.
func (a *Adapter) Repository(ctx context.Context, path string) (string, error) {
	root, err := a.allowed(path)
	if err != nil {
		return "", err
	}
	if err := validateCheckout(ctx, root); err != nil {
		return "", err
	}
	return root, nil
}

// DefaultBranch resolves a local branch in a checkout authorized by Repository.
func (a *Adapter) DefaultBranch(ctx context.Context, root, requested string) (string, error) {
	if requested == "" {
		head, err := git(ctx, root, "symbolic-ref", "--quiet", "HEAD")
		if exitOne(err) {
			return "", domain.NewError(domain.ErrCodeInvalidRequest, "HEAD is detached; switch to a local branch or specify default_branch")
		}
		if err != nil {
			return "", err
		}
		if !strings.HasPrefix(head, "refs/heads/") {
			return "", domain.NewError(domain.ErrCodeInvalidRequest, "switch HEAD to a local branch or specify default_branch")
		}
		requested = head
	}
	branch, _, err := localBranch(ctx, root, requested)
	return branch, err
}

func localBranch(ctx context.Context, root, requested string) (string, string, error) {
	ref, err := branchRef(ctx, root, requested)
	if err != nil {
		return "", "", domain.NewError(domain.ErrCodeInvalidRequest, "specify a valid local branch name")
	}
	// rev-parse can fall back to a tag named refs/heads/<branch>.
	oid, err := git(ctx, root, "show-ref", "--verify", "--hash", ref)
	if err != nil || !oidPattern.MatchString(oid) {
		return "", "", domain.NewError(domain.ErrCodeInvalidRequest, "create the first commit or choose an existing local branch")
	}
	if kind, err := git(ctx, root, "cat-file", "-t", oid); err != nil || kind != "commit" {
		return "", "", domain.NewError(domain.ErrCodeInvalidRequest, "choose a local branch pointing to a valid commit")
	}
	return strings.TrimPrefix(ref, "refs/heads/"), oid, nil
}

func validateCheckout(ctx context.Context, root string) error {
	dot := filepath.Join(root, ".git")
	if info, err := os.Lstat(dot); err != nil || !info.IsDir() {
		return denied()
	}
	dirs, err := git(ctx, root, "rev-parse", "--absolute-git-dir", "--show-toplevel")
	dir, top, ok := strings.Cut(dirs, "\n")
	if err != nil || !ok || !same(filepath.Clean(dir), dot) || !same(filepath.Clean(top), root) {
		return denied()
	}
	return nil
}

func command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	flags := []string{"--no-replace-objects", "--no-optional-locks",
		"-c", "core.hooksPath=/dev/null", "-c", "core.ignoreCase=false", "-c", "core.autocrlf=false",
		"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-c", "core.splitIndex=false",
		"-c", "commit.gpgSign=false", "-c", "gc.auto=0", "-c", "maintenance.auto=false",
		"-c", "user.name=AgentHub", "-c", "user.email=agenthub@localhost"}
	// #nosec G204 -- fixed executable and subcommands, validated refs and path arguments; no shell.
	cmd := exec.CommandContext(ctx, "git", append(flags, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "LC_ALL=C"}
	for _, key := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "TMPDIR"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	return cmd
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := command(ctx, dir, args...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r"), nil
}

func branchRef(ctx context.Context, dir, name string) (string, error) {
	name = strings.TrimPrefix(name, "refs/heads/")
	if name == "" || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "refs/") || name == "HEAD" {
		return "", invalid()
	}
	ref := "refs/heads/" + name
	if _, err := git(ctx, dir, "check-ref-format", ref); err != nil {
		return "", invalid()
	}
	return ref, nil
}

// Checkout and rebase can invoke repository-defined external commands even
// with global/system configuration disabled. Refuse those transformations.
func checkoutSafe(ctx context.Context, dir string) bool {
	_, err := git(ctx, dir, "config", "--name-only", "--get-regexp", "^(filter\\..*\\.(clean|smudge|process)|merge\\..*\\.driver)$")
	return exitOne(err)
}

// Manager owns worktree lifecycle and inherits the process Git environment.
// Reject overrides that would redirect its commands to another repository.
func managerSafe() bool {
	for _, key := range []string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS"} {
		if os.Getenv(key) != "" {
			return false
		}
	}
	return true
}

// CreateWork uses UUIDv7 directory names. Anchor both rules here so ordinary
// files, other directories and the contents of each checkout stay visible.
func worktreeIgnore() string {
	hex := func(n int) string { return strings.Repeat("[0-9a-f]", n) }
	return "/.gitignore\n/" + hex(8) + "-" + hex(4) + "-7" + hex(3) + "-[89ab]" + hex(3) + "-" + hex(12) + "/\n"
}

// Older releases created the worktrees without an ignore file. Only adopt
// a nonempty directory where every entry is a verified linked checkout.
func (a *Adapter) legacyWorktrees(ctx context.Context, root string, parent *os.Root) bool {
	entries, err := fs.ReadDir(parent.FS(), ".")
	if err != nil || len(entries) == 0 {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() || !domain.IsValidUUIDv7(entry.Name()) {
			return false
		}
		if dot, err := parent.Lstat(filepath.Join(entry.Name(), ".git")); err != nil || !dot.Mode().IsRegular() {
			return false
		}
	}
	// Check both the index and HEAD, including staged deletions of user rules.
	tracked, err := git(ctx, root, "ls-files", "-z", "--with-tree=HEAD", "--", worktree.WorktreesDirName)
	if err != nil || tracked != "" {
		return false
	}
	trees, err := a.currentManager().List(ctx, root)
	if err != nil {
		return false
	}
	registered := make(map[string]worktree.WorktreeInfo)
	for _, tree := range trees {
		if !tree.Main && !tree.Prunable && same(filepath.Dir(tree.Path), parent.Name()) {
			registered[filepath.Base(tree.Path)] = tree
		}
	}
	for _, entry := range entries {
		tree, ok := registered[entry.Name()]
		if !ok || tree.BranchShort() != worktree.BranchName(entry.Name()) || !oidPattern.MatchString(tree.Head) || tree.Head == zeros {
			return false
		}
		ref := domain.WorktreeRef{RepoRoot: root, WorktreePath: tree.Path, BranchName: tree.BranchShort()}
		if _, err := a.managed(ctx, ref); err != nil {
			return false
		}
	}
	// Someone may have added unrelated files while Git was checking the links.
	now, err := fs.ReadDir(parent.FS(), ".")
	return err == nil && slices.EqualFunc(entries, now, func(before, after fs.DirEntry) bool {
		return before.Name() == after.Name() && after.IsDir()
	})
}

func (a *Adapter) prepareWorktreeDir(ctx context.Context, root string, missing bool) error {
	const dir = worktree.WorktreesDirName
	repo, err := os.OpenRoot(root)
	if err != nil {
		return denied()
	}
	defer repo.Close()

	// Don't recreate a tracked directory omitted by a sparse checkout or deleted by the user.
	created := false
	if missing {
		tracked, err := git(ctx, root, "ls-files", "-z", "--with-tree=HEAD", "--", dir)
		if err != nil {
			return err
		}
		if tracked != "" {
			return denied()
		}
		err = repo.Mkdir(dir, 0750)
		if err != nil && !os.IsExist(err) {
			return err
		}
		created = err == nil
	}
	// Pin the directory and verify it is still the named, non-link entry
	// before opening the ignore file relative to that handle.
	parent, err := repo.OpenRoot(dir)
	if err != nil {
		return denied()
	}
	defer parent.Close()
	entry, err := repo.Lstat(dir)
	if err != nil || !entry.IsDir() {
		return denied()
	}
	if opened, err := parent.Stat("."); err != nil || !os.SameFile(entry, opened) {
		return denied()
	}
	if !created {
		if info, err := parent.Lstat(".gitignore"); !os.IsNotExist(err) {
			if err != nil || !info.Mode().IsRegular() {
				return denied()
			}
			return nil
		}
		if !a.legacyWorktrees(ctx, root, parent) {
			return nil
		}
	}
	if err := publishIgnore(parent); err != nil {
		// A fresh, empty directory would look user-owned on retry. Remove
		// only our directory, and only if it is still empty and unchanged.
		if created {
			if current, statErr := repo.Lstat(dir); statErr == nil && os.SameFile(entry, current) {
				return errors.Join(err, repo.Remove(dir))
			}
		}
		return err
	}
	return nil
}

// Publish a complete ignore file without replacing a concurrent user's file.
// A hard link installs the finished inode or fails if the name exists.
func publishIgnore(parent *os.Root) (err error) {
	tmp := ".gitignore-" + domain.NewUUIDv7()
	f, err := parent.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Remove(tmp)) }()
	_, writeErr := f.WriteString(worktreeIgnore())
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	err = parent.Link(tmp, ".gitignore")
	if os.IsExist(err) {
		if info, err := parent.Lstat(".gitignore"); err != nil || !info.Mode().IsRegular() {
			return denied()
		}
		return nil
	}
	return err
}

// Git enumerates other linked worktrees while adding one, and can see an
// incomplete commondir. Adapters in this process share a gate per real root.
var creatingWorktree sync.Map // normalized repository root -> chan struct{}

func lockCreation(ctx context.Context, root string) (func(), error) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		root = strings.ToLower(root)
	}
	done := make(chan struct{})
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		active, busy := creatingWorktree.LoadOrStore(root, done)
		if !busy {
			return func() {
				creatingWorktree.Delete(root)
				close(done)
			}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-active.(chan struct{}):
		}
	}
}

func (a *Adapter) PrepareWorktree(ctx context.Context, spec domain.WorktreeSpec) (domain.WorktreeRef, error) {
	var zero domain.WorktreeRef
	root, err := a.Repository(ctx, spec.RepoRoot)
	if err != nil {
		return zero, err
	}
	if spec.AllowlistRoot != "" {
		limit, err := a.allowed(spec.AllowlistRoot)
		if err != nil || !pathguard.IsPathWithin(limit, root) {
			return zero, denied()
		}
	}
	if !managerSafe() || !idPattern.MatchString(spec.WorkID) || !validPath(spec.WorkID) {
		return zero, denied()
	}
	unlock, err := lockCreation(ctx, root)
	if err != nil {
		return zero, err
	}
	defer unlock()
	parent := filepath.Join(root, worktree.WorktreesDirName)
	parentInfo, err := os.Lstat(parent)
	if !os.IsNotExist(err) && (err != nil || !parentInfo.IsDir()) {
		return zero, denied()
	}
	dest := filepath.Join(parent, spec.WorkID)
	if real, err := pathguard.ResolveWithin(root, dest); err != nil || !same(real, dest) {
		return zero, denied()
	}
	if info, err := os.Lstat(dest); !os.IsNotExist(err) && (err != nil || !info.IsDir()) {
		return zero, denied()
	}
	base := spec.BaseRef
	if base == "" {
		base, err = git(ctx, root, "symbolic-ref", "--quiet", "HEAD")
		if err != nil {
			return zero, invalid()
		}
	}
	_, oid, err := localBranch(ctx, root, base)
	if err != nil {
		return zero, err
	}
	if !checkoutSafe(ctx, root) {
		return zero, unsupported()
	}
	if err := a.prepareWorktreeDir(ctx, root, parentInfo == nil); err != nil {
		return zero, err
	}
	info, err := a.currentManager().Create(ctx, worktree.CreateRequest{
		RepoRoot:  root,
		ThreadID:  spec.WorkID,
		BaseRef:   oid,
		GitConfig: []string{"core.autocrlf=false", "core.hooksPath=" + os.DevNull, "core.ignoreCase=false"},
	})
	if err != nil {
		return zero, err
	}
	return domain.WorktreeRef{RepoRoot: root, WorktreePath: info.Path, BranchName: info.BranchShort(), BaseCommit: info.Head}, nil
}

func (a *Adapter) managed(ctx context.Context, ref domain.WorktreeRef) (string, error) {
	root, err := a.Repository(ctx, ref.RepoRoot)
	if err != nil {
		return "", err
	}
	path, err := a.allowed(ref.WorktreePath)
	if err != nil {
		return "", err
	}
	if same(path, root) {
		return "", domain.NewError(domain.ErrCodeMainWorktreeProtected, "cannot operate on main worktree")
	}
	id := filepath.Base(path)
	if !same(filepath.Dir(path), filepath.Join(root, worktree.WorktreesDirName)) || !idPattern.MatchString(id) ||
		ref.BranchName != worktree.BranchName(id) {
		return "", denied()
	}
	dirs, err := git(ctx, path, "rev-parse", "--absolute-git-dir", "--show-toplevel", "--path-format=absolute", "--git-common-dir")
	parts := strings.Split(dirs, "\n")
	if err != nil || len(parts) != 3 || !same(filepath.Clean(parts[1]), path) || !same(filepath.Clean(parts[2]), filepath.Join(root, ".git")) {
		return "", denied()
	}
	admin, err := pathguard.NormalizedRealPath(parts[0])
	if err != nil || !same(filepath.Dir(admin), filepath.Join(root, ".git", "worktrees")) {
		return "", denied()
	}
	back, err := os.ReadFile(filepath.Join(admin, "gitdir")) // #nosec G304 -- resolved linked worktree admin directory.
	if err != nil {
		return "", denied()
	}
	link := strings.TrimSpace(string(back))
	if !filepath.IsAbs(link) {
		link = filepath.Join(admin, link)
	}
	if !same(filepath.Clean(link), filepath.Join(path, ".git")) {
		return "", denied()
	}
	branch, err := git(ctx, path, "symbolic-ref", "-q", "HEAD")
	if err != nil || branch != "refs/heads/"+ref.BranchName {
		return "", denied()
	}
	return path, nil
}

func (a *Adapter) CleanupWorktree(ctx context.Context, ref domain.WorktreeRef) error {
	path, err := a.managed(ctx, ref)
	if err != nil {
		return err
	}
	if !managerSafe() {
		return denied()
	}
	if !checkoutSafe(ctx, path) {
		return unsupported()
	}
	err = a.currentManager().Remove(ctx, ref.RepoRoot, path, false)
	if errors.Is(err, worktree.ErrNotManagedWorktree) || errors.Is(err, worktree.ErrOutsideAllowlist) {
		return denied()
	}
	if errors.Is(err, worktree.ErrMainWorktree) {
		return domain.WrapError(domain.ErrCodeMainWorktreeProtected, "protected worktree", err)
	}
	return err
}

func (a *Adapter) SyncBase(ctx context.Context, ref domain.WorktreeRef, targetBranch string) (string, error) {
	path, err := a.managed(ctx, ref)
	if err != nil {
		return "", err
	}
	target, err := branchRef(ctx, path, targetBranch)
	if err != nil {
		return "", err
	}
	if !checkoutSafe(ctx, path) {
		return "", unsupported()
	}
	head, err := git(ctx, path, "rev-parse", "HEAD")
	if err != nil || !idle(ctx, path) || !clean(ctx, path, head) {
		return "", busy()
	}
	base, err := git(ctx, path, "rev-parse", "--verify", target)
	if err != nil || !oidPattern.MatchString(base) {
		return "", moved()
	}
	if hasIgnoredConflict(ctx, path, base) {
		return "", busy()
	}
	if _, err := git(ctx, path, "rebase", "--no-autostash", "--no-update-refs", base); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if !idle(cleanup, path) {
			if _, abortErr := git(cleanup, path, "rebase", "--abort"); abortErr != nil {
				return "", domain.WrapError(domain.ErrCodeWorkBusy, "rebase failed; inspect worktree before retrying", abortErr)
			}
		}
		return "", domain.WrapError(domain.ErrCodeTargetMoved, "rebase failed; resolve conflicting edits before syncing again", err)
	}
	if current, err := git(ctx, path, "rev-parse", target); err != nil || current != base {
		return "", moved()
	}
	return base, nil
}
