package host

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// hideConsoleWindow suppresses the console popup on Windows when spawning
// helper processes (edge sidecar, CLI --version probes).
func hideConsoleWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// validatePathWithinAllowlist resolves path (canonicalizing existing
// ancestors for not-yet-created paths) and checks it is inside one of the
// canonicalized allowed roots. Empty allowlists fail closed.
func validatePathWithinAllowlist(path string, allowlist []string) (string, error) {
	if len(allowlist) == 0 {
		return "", errNoAllowedWorkspaces
	}
	canonical, err := resolveForBoundary(path)
	if err != nil {
		return "", fmt.Errorf("Cannot resolve path '%s': %v", path, err)
	}
	for _, dir := range allowlist {
		dirCanonical, err := filepath.EvalSymlinks(dir)
		if err != nil {
			dirCanonical = filepath.Clean(dir)
		}
		if isPathWithin(canonical, dirCanonical) {
			return canonical, nil
		}
	}
	return "", fmt.Errorf("Path '%s' is outside allowed directories", path)
}

var errNoAllowedWorkspaces = fmt.Errorf("No allowed workspace directories configured")

// resolveForBoundary canonicalizes an existing path, or the deepest existing
// ancestor joined with the remaining path components.
func resolveForBoundary(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	var missing []string
	ancestor := abs
	for {
		if _, err := os.Lstat(ancestor); err == nil {
			break
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", fmt.Errorf("path has no existing ancestor")
		}
		missing = append(missing, filepath.Base(ancestor))
		ancestor = parent
	}
	resolvedAncestor, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return "", err
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolvedAncestor = filepath.Join(resolvedAncestor, missing[i])
	}
	return resolvedAncestor, nil
}

// isPathWithin reports whether target is root itself or nested under root.
// Comparison is case-insensitive on Windows.
func isPathWithin(target, root string) bool {
	t := filepath.Clean(target)
	r := filepath.Clean(root)
	rel, err := filepath.Rel(r, t)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// WorkspaceService implements allowlist-validated workspace file access for
// the desktop renderer. The allowlist starts empty (fail-closed) and is only
// populated by host-authorized workspace picks or a trusted workspace store.
type WorkspaceService struct {
	workspaceRoots []string // canonicalized absolute directories from the trusted store
	// pickFiles and pickDirectory are injected so tests can exercise the
	// allowlist/policy logic without native dialogs.
	pickFiles     func(title string) ([]string, error)
	pickDirectory func(title string) (string, error)
}

// NewWorkspaceService creates a fail-closed WorkspaceService. The picker
// functions default to native MyGo dialogs (wired in cmd/agenthub-desktop).
func NewWorkspaceService(pickFiles func(string) ([]string, error), pickDirectory func(string) (string, error)) *WorkspaceService {
	return &WorkspaceService{
		workspaceRoots: []string{},
		pickFiles:      pickFiles,
		pickDirectory:  pickDirectory,
	}
}

// AllowedRoots returns a copy of the host-authorized workspace roots.
func (w *WorkspaceService) AllowedRoots() []string {
	roots := make([]string, len(w.workspaceRoots))
	copy(roots, w.workspaceRoots)
	return roots
}

// ReplaceRoots replaces the allowlist with canonicalized existing absolute
// directories (used when seeding from the trusted workspace store).
func (w *WorkspaceService) ReplaceRoots(roots []string) {
	w.workspaceRoots = canonicalExistingDirs(roots)
}

// AuthorizeWorkspaceDir validates an absolute directory path chosen by the
// host (native folder picker) and adds it to the allowlist. Relative paths
// and non-directories are rejected.
func (w *WorkspaceService) AuthorizeWorkspaceDir(path string) (string, error) {
	if path == "" || !filepath.IsAbs(path) {
		return "", fmt.Errorf("Workspace root '%s' must be an absolute path", path)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("Cannot resolve workspace root '%s': %v", path, err)
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("Workspace root '%s' is not a directory", canonical)
	}
	w.addRoot(canonical)
	return canonical, nil
}

func (w *WorkspaceService) addRoot(root string) {
	for _, existing := range w.workspaceRoots {
		if existing == root {
			return
		}
	}
	w.workspaceRoots = append(w.workspaceRoots, root)
}

// AuthorizePickedWorkspaceDir opens the native folder picker and authorizes
// the selected directory. Returns "" when the user cancels.
func (w *WorkspaceService) AuthorizePickedWorkspaceDir(title string) (string, error) {
	if w.pickDirectory == nil {
		return "", fmt.Errorf("native directory picker is unavailable")
	}
	dir, err := w.pickDirectory(title)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(dir) == "" {
		return "", nil
	}
	return w.AuthorizeWorkspaceDir(dir)
}

// PickFiles opens the native file picker and returns the chosen absolute
// paths, authorizing each file's parent directory so subsequent ReadFile
// calls succeed. Returns an empty slice when the user cancels.
func (w *WorkspaceService) PickFiles(title string) ([]string, error) {
	if w.pickFiles == nil {
		return []string{}, fmt.Errorf("native file picker is unavailable")
	}
	paths, err := w.pickFiles(title)
	if err != nil {
		return []string{}, err
	}
	if len(paths) == 0 {
		return []string{}, nil
	}
	result := make([]string, 0, len(paths))
	for _, p := range paths {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" || !filepath.IsAbs(trimmed) {
			continue
		}
		canonical, err := filepath.EvalSymlinks(trimmed)
		if err != nil {
			continue
		}
		if dir := filepath.Dir(canonical); !w.isAllowed(dir) {
			w.addRoot(dir)
		}
		result = append(result, canonical)
	}
	return result, nil
}

func (w *WorkspaceService) isAllowed(path string) bool {
	if len(w.workspaceRoots) == 0 {
		return false
	}
	_, err := validatePathWithinAllowlist(path, w.workspaceRoots)
	return err == nil
}

func canonicalExistingDirs(roots []string) []string {
	out := []string{}
	for _, raw := range roots {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || !filepath.IsAbs(trimmed) {
			continue
		}
		info, err := os.Stat(trimmed)
		if err != nil || !info.IsDir() {
			continue
		}
		canonical, err := filepath.EvalSymlinks(trimmed)
		if err != nil {
			canonical = filepath.Clean(trimmed)
		}
		duplicate := false
		for _, existing := range out {
			if existing == canonical {
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, canonical)
		}
	}
	return out
}

// ReadFile reads a UTF-8 text file inside the allowlist. Paths outside the
// allowlist (including symlink escapes and path traversal) are rejected.
func (w *WorkspaceService) ReadFile(path string) (string, error) {
	resolved, err := validatePathWithinAllowlist(path, w.workspaceRoots)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("File does not exist: %s", path)
	}
	if info.IsDir() {
		return "", fmt.Errorf("Path is a directory, not a file: %s", path)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", fmt.Errorf("Failed to read file: %v", err)
	}
	return string(data), nil
}

// ReadDirTree walks a directory inside the allowlist and returns the tree.
// It honors root .gitignore patterns, always skips .git/node_modules/.svn/.hg
// directories, and skips entries escaping the allowlist via symlinks.
func (w *WorkspaceService) ReadDirTree(dir string) ([]FileEntry, error) {
	root, err := validatePathWithinAllowlist(dir, w.workspaceRoots)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("Not a directory: %s", dir)
	}
	patterns := loadGitignore(root)
	return walkDirTree(root, root, patterns, w.workspaceRoots)
}

func loadGitignore(root string) []string {
	content, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		return nil
	}
	patterns := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		patterns = append(patterns, trimmed)
	}
	return patterns
}

func walkDirTree(current, root string, patterns []string, allowlist []string) ([]FileEntry, error) {
	entries, err := os.ReadDir(current)
	if err != nil {
		return nil, fmt.Errorf("Failed to read directory %s: %v", current, err)
	}
	result := make([]FileEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(current, name)
		info, err := entry.Info()
		if err != nil {
			continue
		}
		isDir := info.IsDir()
		isSymlink := entry.Type()&os.ModeSymlink != 0
		if isIgnored(path, root, patterns, isDir) {
			continue
		}
		// Validate every entry against the allowlist. This also rejects
		// symlinks that point outside an allowed root.
		resolved, err := validatePathWithinAllowlist(path, allowlist)
		if err != nil {
			continue
		}
		// Symlinks are skipped entirely for directories to avoid loops and
		// for files to avoid exposing targets outside the workspace.
		if isSymlink {
			continue
		}
		var children []FileEntry
		if isDir {
			children, _ = walkDirTree(resolved, root, patterns, allowlist)
		}
		result = append(result, FileEntry{
			Name:     name,
			Path:     path,
			IsDir:    isDir,
			Children: children,
		})
	}
	sortFileEntries(result)
	return result, nil
}

func sortFileEntries(entries []FileEntry) {
	// Directories first, then case-insensitive name ascending.
	for i := 1; i < len(entries); i++ {
		cur := entries[i]
		j := i - 1
		for j >= 0 && compareFileEntries(cur, entries[j]) < 0 {
			entries[j+1] = entries[j]
			j--
		}
		entries[j+1] = cur
	}
}

func compareFileEntries(a, b FileEntry) int {
	if a.IsDir != b.IsDir {
		if a.IsDir {
			return -1
		}
		return 1
	}
	al := strings.ToLower(a.Name)
	bl := strings.ToLower(b.Name)
	switch {
	case al < bl:
		return -1
	case al > bl:
		return 1
	default:
		return 0
	}
}

func isIgnored(entryPath, root string, patterns []string, isDir bool) bool {
	rel, err := filepath.Rel(root, entryPath)
	if err != nil {
		return false
	}
	relSlash := strings.ReplaceAll(rel, "\\", "/")
	for _, pattern := range patterns {
		pat := pattern
		negate := false
		if strings.HasPrefix(pat, "!") {
			negate = true
			pat = pat[1:]
		}
		dirOnly := strings.HasSuffix(pat, "/")
		if dirOnly {
			pat = strings.TrimSuffix(pat, "/")
		}
		matched := gitignoreMatch(relSlash, pat, isDir)
		if matched && !negate && (!dirOnly || isDir) {
			return true
		}
	}
	if isDir {
		switch filepath.Base(entryPath) {
		case ".git", "node_modules", ".svn", ".hg":
			return true
		}
	}
	return false
}

// gitignoreMatch matches a root-relative path against a simple gitignore
// pattern: `*`, `**`, `?`, leading `/` anchors, trailing `/` handled by the
// caller, and basename matching for patterns without a slash.
func gitignoreMatch(relPath, pattern string, _ bool) bool {
	if pattern == "" {
		return false
	}
	anchored := strings.HasPrefix(pattern, "/")
	pattern = strings.TrimPrefix(pattern, "/")
	if !strings.Contains(pattern, "/") {
		base := filepath.Base(relPath)
		if ok, _ := globMatch(base, pattern); ok {
			return true
		}
		// A basename pattern also matches directories at any depth via their
		// own entry name check above; for files check ancestors' directory
		// names only when the caller passes a directory path.
		return false
	}
	if anchored || strings.Contains(relPath, "/") {
		if ok, _ := globMatch(relPath, pattern); ok {
			return true
		}
	}
	return false
}

// globMatch implements `*`, `**` and `?` glob matching over a `/` path.
func globMatch(name, pattern string) (bool, error) {
	return globMatchImpl(name, pattern, 0, 0), nil
}

func globMatchImpl(name, pattern string, ni, pi int) bool {
	for pi < len(pattern) {
		switch pattern[pi] {
		case '*':
			if pi+1 < len(pattern) && pattern[pi+1] == '*' {
				rest := pattern[pi+2:]
				if strings.HasPrefix(rest, "/") {
					rest = rest[1:]
				}
				for k := ni; k <= len(name); k++ {
					if k == ni || name[k-1] == '/' {
						if globMatchImpl(name, rest, k, 0) {
							return true
						}
					}
				}
				return false
			}
			for k := ni; k <= len(name); k++ {
				if globMatchImpl(name, pattern[pi+1:], k, 0) {
					return true
				}
				if k < len(name) && name[k] == '/' {
					break
				}
			}
			return false
		case '?':
			if ni >= len(name) || name[ni] == '/' {
				return false
			}
			ni++
			pi++
		default:
			if ni >= len(name) || name[ni] != pattern[pi] {
				return false
			}
			ni++
			pi++
		}
	}
	return ni == len(name)
}
