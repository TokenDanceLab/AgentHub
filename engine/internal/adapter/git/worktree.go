// Package gitadapter implements universal directory authorization, dynamic Git
// discovery, customizable worktree isolation, live diffing, and recoverable delivery.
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
	Allowlist           []string
	SnapshotRoot        string
	DefaultWorktreeRoot string
}

type Adapter struct {
	mu                  sync.RWMutex
	roots               []string
	worktreeRoots       []string
	snapshots           string
	defaultWorktreeRoot string
	manager             *worktree.Manager
}

func New(cfg AdapterConfig) *Adapter {
	a := &Adapter{}
	if strings.TrimSpace(cfg.SnapshotRoot) != "" {
		if path, err := filepath.Abs(cfg.SnapshotRoot); err == nil {
			a.snapshots = path
		}
	}
	if strings.TrimSpace(cfg.DefaultWorktreeRoot) != "" {
		if path, err := filepath.Abs(cfg.DefaultWorktreeRoot); err == nil {
			_ = os.MkdirAll(path, 0700)
			if real, err := pathguard.NormalizedRealPath(path); err == nil {
				a.defaultWorktreeRoot = real
				a.worktreeRoots = append(a.worktreeRoots, real)
			} else {
				a.defaultWorktreeRoot = path
				a.worktreeRoots = append(a.worktreeRoots, path)
			}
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
	a.rebuildManagerLocked()
	return a
}

func (a *Adapter) rebuildManagerLocked() {
	combined := make([]string, 0, len(a.roots)+len(a.worktreeRoots))
	combined = append(combined, a.roots...)
	combined = append(combined, a.worktreeRoots...)
	a.manager = worktree.NewManager(combined)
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
	return domain.NewError(domain.ErrCodeThreadBusy, "workspace changed or has pending edits")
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

// AddAllowRoot authorizes any existing host-selected directory at runtime (plain
// folder, multi-repo parent, or Git repository). Must only be called by trusted host code.
func (a *Adapter) AddAllowRoot(_ context.Context, root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", denied()
	}
	real, err := pathguard.NormalizedRealPath(root)
	if err != nil {
		return "", denied()
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", domain.NewError(domain.ErrCodeInvalidRequest, "selected path is not a directory")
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
	a.rebuildManagerLocked()
	return real, nil
}

// AddManagedWorktreeRoot registers a configured external worktree directory so
// worktree creation, live diffing, and cleanup remain strictly contained.
func (a *Adapter) AddManagedWorktreeRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", denied()
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", denied()
	}
	if err := os.MkdirAll(abs, 0700); err != nil {
		return "", err
	}
	real, err := pathguard.NormalizedRealPath(abs)
	if err != nil {
		return "", denied()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, existing := range a.worktreeRoots {
		if same(existing, real) {
			return existing, nil
		}
	}
	a.worktreeRoots = append(a.worktreeRoots, real)
	a.rebuildManagerLocked()
	return real, nil
}

// IsAuthorizedPath reports whether path lies inside an authorized project or
// managed worktree directory (used by desktop host escape hatches).
func (a *Adapter) IsAuthorizedPath(path string) bool {
	_, err := a.allowedOrManaged(path)
	return err == nil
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

func (a *Adapter) allowedOrManaged(path string) (string, error) {
	a.mu.RLock()
	roots := a.roots
	wtRoots := a.worktreeRoots
	a.mu.RUnlock()
	if strings.TrimSpace(path) == "" {
		return "", denied()
	}
	real, err := pathguard.NormalizedRealPath(path)
	if err != nil {
		return "", denied()
	}
	for _, root := range roots {
		if pathguard.IsPathWithin(root, real) {
			return real, nil
		}
	}
	for _, root := range wtRoots {
		if pathguard.IsPathWithin(root, real) {
			return real, nil
		}
	}
	return "", denied()
}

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

func (a *Adapter) DefaultBranch(ctx context.Context, root, requested string) (string, error) {
	if requested == "" {
		head, err := git(ctx, root, "symbolic-ref", "--quiet", "HEAD")
		if exitOne(err) {
			return "", domain.NewError(domain.ErrCodeInvalidRequest, "HEAD is detached; switch to a local branch or specify target_branch")
		}
		if err != nil {
			return "", err
		}
		if !strings.HasPrefix(head, "refs/heads/") {
			return "", domain.NewError(domain.ErrCodeInvalidRequest, "switch HEAD to a local branch or specify target_branch")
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
		return domain.NewError(domain.ErrCodeGitRequired, "directory is not a Git repository root")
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
	hideWindow(cmd)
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

func checkoutSafe(ctx context.Context, dir string) bool {
	_, err := git(ctx, dir, "config", "--name-only", "--get-regexp", "^(filter\\..*\\.(clean|smudge|process)|merge\\..*\\.driver)$")
	return exitOne(err)
}

func managerSafe() bool {
	for _, key := range []string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS"} {
		if os.Getenv(key) != "" {
			return false
		}
	}
	return true
}

func worktreeIgnore() string {
	hex := func(n int) string { return strings.Repeat("[0-9a-f]", n) }
	return "/.gitignore\n/" + hex(8) + "-" + hex(4) + "-7" + hex(3) + "-[89ab]" + hex(3) + "-" + hex(12) + "/\n"
}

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
		if !ok || !oidPattern.MatchString(tree.Head) || tree.Head == zeros {
			return false
		}
		short := tree.BranchShort()
		if short != worktree.BranchName(entry.Name()) && short != "agenthub/thread-"+entry.Name() {
			return false
		}
		ref := domain.WorktreeRef{RepoRoot: root, WorktreePath: tree.Path, BranchName: short}
		if _, err := a.managed(ctx, ref); err != nil {
			return false
		}
	}
	now, err := fs.ReadDir(parent.FS(), ".")
	return err == nil && slices.EqualFunc(entries, now, func(before, after fs.DirEntry) bool {
		return before.Name() == after.Name() && after.IsDir()
	})
}

func (a *Adapter) prepareInRepoWorktreeDir(ctx context.Context, root, relDir string, missing bool) error {
	repo, err := os.OpenRoot(root)
	if err != nil {
		return denied()
	}
	defer repo.Close()

	created := false
	if missing {
		tracked, err := git(ctx, root, "ls-files", "-z", "--with-tree=HEAD", "--", relDir)
		if err != nil {
			return err
		}
		if tracked != "" {
			return denied()
		}
		err = repo.Mkdir(relDir, 0750)
		if err != nil && !os.IsExist(err) {
			return err
		}
		created = err == nil
	}
	parent, err := repo.OpenRoot(relDir)
	if err != nil {
		return denied()
	}
	defer parent.Close()
	entry, err := repo.Lstat(relDir)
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
		if relDir != worktree.WorktreesDirName || !a.legacyWorktrees(ctx, root, parent) {
			return nil
		}
	}
	if err := publishIgnore(parent); err != nil {
		if created {
			if current, statErr := repo.Lstat(relDir); statErr == nil && os.SameFile(entry, current) {
				return errors.Join(err, repo.Remove(relDir))
			}
		}
		return err
	}
	return nil
}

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
	if !managerSafe() || !idPattern.MatchString(spec.ThreadID) || !validPath(spec.ThreadID) {
		return zero, denied()
	}
	unlock, err := lockCreation(ctx, root)
	if err != nil {
		return zero, err
	}
	defer unlock()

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

	// Resolve worktree parent directory: explicit absolute path, in-repo relative
	// directory (e.g. ".worktrees"), external default (<data_dir>/worktrees/<project_id>),
	// or in-repo fallback (.agenthub-worktrees).
	var baseDir string
	reqRoot := strings.TrimSpace(spec.WorktreeRoot)
	switch {
	case reqRoot != "" && filepath.IsAbs(reqRoot):
		managedRoot, err := a.AddManagedWorktreeRoot(reqRoot)
		if err != nil {
			return zero, err
		}
		sub := spec.ProjectID
		if !idPattern.MatchString(sub) {
			sub = filepath.Base(root)
		}
		baseDir = filepath.Join(managedRoot, sub)
		if err := os.MkdirAll(baseDir, 0750); err != nil {
			return zero, err
		}
	case reqRoot != "":
		cleanRel := filepath.Clean(reqRoot)
		if !filepath.IsLocal(cleanRel) || cleanRel == "." || strings.ContainsAny(cleanRel, `/\`) {
			return zero, domain.NewError(domain.ErrCodeInvalidRequest, "relative worktree_root must be a single directory name such as .worktrees")
		}
		parent := filepath.Join(root, cleanRel)
		parentInfo, err := os.Lstat(parent)
		if !os.IsNotExist(err) && (err != nil || !parentInfo.IsDir()) {
			return zero, denied()
		}
		if err := a.prepareInRepoWorktreeDir(ctx, root, cleanRel, parentInfo == nil); err != nil {
			return zero, err
		}
		baseDir = parent
	case a.defaultWorktreeRoot != "":
		sub := spec.ProjectID
		if !idPattern.MatchString(sub) {
			sub = filepath.Base(root)
		}
		baseDir = filepath.Join(a.defaultWorktreeRoot, sub)
		if err := os.MkdirAll(baseDir, 0750); err != nil {
			return zero, err
		}
	default:
		parent := filepath.Join(root, worktree.WorktreesDirName)
		parentInfo, err := os.Lstat(parent)
		if !os.IsNotExist(err) && (err != nil || !parentInfo.IsDir()) {
			return zero, denied()
		}
		if err := a.prepareInRepoWorktreeDir(ctx, root, worktree.WorktreesDirName, parentInfo == nil); err != nil {
			return zero, err
		}
		baseDir = parent
	}

	dest := filepath.Join(baseDir, spec.ThreadID)
	if info, err := os.Lstat(dest); !os.IsNotExist(err) && (err != nil || !info.IsDir()) {
		return zero, denied()
	}

	prefix := strings.TrimSpace(spec.BranchPrefix)
	if prefix == "" {
		prefix = "agenthub/"
	}
	if !strings.HasSuffix(prefix, "/") && !strings.HasSuffix(prefix, "-") {
		prefix += "/"
	}
	wtPrefix := prefix + "thread-"
	info, err := a.currentManager().Create(ctx, worktree.CreateRequest{
		RepoRoot:     root,
		ThreadID:     spec.ThreadID,
		BranchPrefix: wtPrefix,
		BaseRef:      oid,
		BaseDir:      baseDir,
		GitConfig:    []string{"core.autocrlf=false", "core.hooksPath=" + os.DevNull, "core.ignoreCase=false"},
	})
	if err != nil {
		return zero, err
	}
	return domain.WorktreeRef{
		RepoRoot:     root,
		WorktreePath: info.Path,
		BranchName:   info.BranchShort(),
		BaseCommit:   info.Head,
	}, nil
}

func (a *Adapter) managed(ctx context.Context, ref domain.WorktreeRef) (string, error) {
	root, err := a.Repository(ctx, ref.RepoRoot)
	if err != nil {
		return "", err
	}
	path, err := a.allowedOrManaged(ref.WorktreePath)
	if err != nil {
		return "", err
	}
	if same(path, root) {
		return "", domain.NewError(domain.ErrCodeMainWorktreeProtected, "cannot operate on main worktree")
	}
	id := filepath.Base(path)
	if !idPattern.MatchString(id) || strings.TrimSpace(ref.BranchName) == "" {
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

func (a *Adapter) CleanupWorktree(ctx context.Context, ref domain.WorktreeRef, force bool) error {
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
	if !force {
		head, err := git(ctx, path, "rev-parse", "HEAD")
		if err != nil || !idle(ctx, path) || !clean(ctx, path, head) {
			return domain.NewError(domain.ErrCodeWorkspaceDirty, "worktree has uncommitted or untracked changes; commit, deliver, or confirm force delete")
		}
	}
	err = a.currentManager().Remove(ctx, ref.RepoRoot, path, force)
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
				return "", domain.WrapError(domain.ErrCodeThreadBusy, "rebase failed; inspect worktree before retrying", abortErr)
			}
		}
		return "", domain.WrapError(domain.ErrCodeTargetMoved, "rebase failed; resolve conflicting edits before syncing again", err)
	}
	if current, err := git(ctx, path, "rev-parse", target); err != nil || current != base {
		return "", moved()
	}
	return base, nil
}
