package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTempWorkspace(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return root
}

func newWorkspaceWithRoot(t *testing.T, root string) *WorkspaceService {
	t.Helper()
	ws := NewWorkspaceService(nil, nil)
	canonical, err := ws.AuthorizeWorkspaceDir(root)
	if err != nil {
		t.Fatalf("authorize root: %v", err)
	}
	if canonical == "" {
		t.Fatalf("empty canonical root")
	}
	return ws
}

func TestWorkspaceFailsClosedWithEmptyAllowlist(t *testing.T) {
	root := newTempWorkspace(t, map[string]string{"notes.txt": "secret"})
	ws := NewWorkspaceService(nil, nil)

	if _, err := ws.ReadFile(filepath.Join(root, "notes.txt")); err == nil || !strings.Contains(err.Error(), "No allowed workspace directories") {
		t.Fatalf("ReadFile err = %v", err)
	}
	if _, err := ws.ReadDirTree(root); err == nil || !strings.Contains(err.Error(), "No allowed workspace directories") {
		t.Fatalf("ReadDirTree err = %v", err)
	}
}

func TestWorkspaceReadsFileInsideAllowedRoot(t *testing.T) {
	root := newTempWorkspace(t, map[string]string{"notes.txt": "hello", "nested/deep.txt": "deep"})
	ws := newWorkspaceWithRoot(t, root)

	got, err := ws.ReadFile(filepath.Join(root, "notes.txt"))
	if err != nil || got != "hello" {
		t.Fatalf("ReadFile = %q err=%v", got, err)
	}
	got, err = ws.ReadFile(filepath.Join(root, "nested", "deep.txt"))
	if err != nil || got != "deep" {
		t.Fatalf("nested ReadFile = %q err=%v", got, err)
	}
}

func TestWorkspaceRejectsOutsideAndTraversalPaths(t *testing.T) {
	allowed := newTempWorkspace(t, map[string]string{"notes.txt": "in"})
	outside := newTempWorkspace(t, map[string]string{"secret.txt": "outside"})
	ws := newWorkspaceWithRoot(t, allowed)

	// Direct outside path.
	if _, err := ws.ReadFile(filepath.Join(outside, "secret.txt")); err == nil || !strings.Contains(err.Error(), "outside allowed directories") {
		t.Fatalf("outside path err = %v", err)
	}
	// Traversal through .. from inside the allowed root.
	traversal := filepath.Join(allowed, "..", filepath.Base(outside), "secret.txt")
	if _, err := ws.ReadFile(traversal); err == nil || !strings.Contains(err.Error(), "outside allowed directories") {
		t.Fatalf("traversal err = %v", err)
	}
	// ReadDirTree on outside directory rejected.
	if _, err := ws.ReadDirTree(outside); err == nil || !strings.Contains(err.Error(), "outside allowed directories") {
		t.Fatalf("ReadDirTree outside err = %v", err)
	}
	// Directory read as file rejected.
	if _, err := ws.ReadFile(allowed); err == nil || !strings.Contains(err.Error(), "not a file") {
		t.Fatalf("directory read err = %v", err)
	}
}

func TestWorkspaceRejectsSymlinkEscape(t *testing.T) {
	allowed := newTempWorkspace(t, map[string]string{"notes.txt": "in"})
	outside := newTempWorkspace(t, map[string]string{"secret.txt": "outside"})
	ws := newWorkspaceWithRoot(t, allowed)

	link := filepath.Join(allowed, "escape.txt")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), link); err != nil {
		t.Skipf("symlink creation unavailable on this host: %v", err)
	}
	if _, err := ws.ReadFile(link); err == nil || !strings.Contains(err.Error(), "outside allowed directories") {
		t.Fatalf("symlink escape err = %v", err)
	}
	// The directory tree must omit the escaping symlink.
	entries, err := ws.ReadDirTree(allowed)
	if err != nil {
		t.Fatalf("ReadDirTree: %v", err)
	}
	for _, e := range entries {
		if e.Name == "escape.txt" {
			t.Fatalf("directory tree must omit symlink escaping allowlist")
		}
	}
}

func TestWorkspaceAuthorizeRejectsRelativeAndNonDirectory(t *testing.T) {
	ws := NewWorkspaceService(nil, nil)
	if _, err := ws.AuthorizeWorkspaceDir("relative/workspace"); err == nil || !strings.Contains(err.Error(), "must be an absolute path") {
		t.Fatalf("relative err = %v", err)
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := ws.AuthorizeWorkspaceDir(file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("file err = %v", err)
	}
	if len(ws.AllowedRoots()) != 0 {
		t.Fatalf("failed authorization must not add roots: %v", ws.AllowedRoots())
	}
}

func TestWorkspaceReplaceRootsKeepsOnlyExistingAbsDirs(t *testing.T) {
	existing := t.TempDir()
	missing := filepath.Join(existing, "missing")
	ws := NewWorkspaceService(nil, nil)
	ws.ReplaceRoots([]string{
		existing,
		"relative/path",
		missing,
		"",
		existing, // duplicate
	})
	roots := ws.AllowedRoots()
	if len(roots) != 1 {
		t.Fatalf("roots = %v", roots)
	}
	canonical, _ := filepath.EvalSymlinks(existing)
	if roots[0] != canonical {
		t.Fatalf("root = %q want %q", roots[0], canonical)
	}
}

func TestWorkspaceReadDirTreeSortsAndIgnores(t *testing.T) {
	root := newTempWorkspace(t, map[string]string{
		".gitignore":          "ignored.txt\n*.log\nbuild/\n",
		"README.md":           "readme",
		"app.ts":              "ts",
		"ignored.txt":         "ignored",
		"debug.log":           "log",
		"build/out.js":        "built",
		".git/HEAD":           "ref",
		"node_modules/x/a.js": "dep",
		"src/main.ts":         "main",
		"src/sub/util.ts":     "util",
		"Zeta.ts":             "z",
	})
	ws := newWorkspaceWithRoot(t, root)

	entries, err := ws.ReadDirTree(root)
	if err != nil {
		t.Fatalf("ReadDirTree: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name)
	}
	joined := strings.Join(names, ",")
	for _, excluded := range []string{"ignored.txt", "debug.log", "build", ".git", "node_modules"} {
		for _, n := range names {
			if n == excluded {
				t.Fatalf("ignored entry %q present in tree: %v", excluded, names)
			}
		}
	}
	// Directories first: src must come before files.
	if names[0] != "src" {
		t.Fatalf("expected directory first, got %v", names)
	}
	if !strings.Contains(joined, "README.md") || !strings.Contains(joined, "app.ts") {
		t.Fatalf("regular files missing: %v", names)
	}
	// Children of src are sorted too.
	var src *FileEntry
	for i := range entries {
		if entries[i].Name == "src" {
			src = &entries[i]
		}
	}
	if src == nil || !src.IsDir || len(src.Children) != 2 {
		t.Fatalf("src children = %+v", src)
	}
	if src.Children[0].Name != "sub" || src.Children[1].Name != "main.ts" {
		t.Fatalf("src children order = %+v", src.Children)
	}
	// Files have nil children in JSON (omitempty).
	if len(src.Children[1].Children) != 0 {
		t.Fatalf("file children should be empty")
	}
	if len(src.Children[0].Children) != 1 || src.Children[0].Children[0].Name != "util.ts" {
		t.Fatalf("sub children = %+v", src.Children[0].Children)
	}
}

func TestWorkspacePickFilesAuthorizesSelectedParents(t *testing.T) {
	selected := newTempWorkspace(t, map[string]string{"a.txt": "a", "b.png": "b"})
	ws := NewWorkspaceService(func(title string) ([]string, error) {
		if title != "Pick" {
			t.Errorf("title = %q", title)
		}
		return []string{filepath.Join(selected, "a.txt"), filepath.Join(selected, "b.png")}, nil
	}, nil)
	paths, err := ws.PickFiles("Pick")
	if err != nil {
		t.Fatalf("PickFiles: %v", err)
	}
	if len(paths) != 2 {
		t.Fatalf("paths = %v", paths)
	}
	// The file picker authorized the parent directory, so read works.
	content, err := ws.ReadFile(paths[0])
	if err != nil || content != "a" {
		t.Fatalf("read after pick = %q err=%v", content, err)
	}
}

func TestWorkspacePickFilesCancelReturnsEmpty(t *testing.T) {
	ws := NewWorkspaceService(func(string) ([]string, error) { return nil, nil }, nil)
	paths, err := ws.PickFiles("Pick")
	if err != nil || len(paths) != 0 {
		t.Fatalf("paths = %v err=%v", paths, err)
	}
}

func TestWorkspaceAuthorizePickedWorkspaceDir(t *testing.T) {
	dir := t.TempDir()
	ws := NewWorkspaceService(nil, func(string) (string, error) { return dir, nil })
	authorized, err := ws.AuthorizePickedWorkspaceDir("Choose")
	if err != nil || authorized == "" {
		t.Fatalf("authorized = %q err=%v", authorized, err)
	}
	if len(ws.AllowedRoots()) != 1 {
		t.Fatalf("roots = %v", ws.AllowedRoots())
	}
	// Cancel returns empty string and no error.
	wsCancel := NewWorkspaceService(nil, func(string) (string, error) { return "", nil })
	got, err := wsCancel.AuthorizePickedWorkspaceDir("Choose")
	if err != nil || got != "" {
		t.Fatalf("cancel = %q err=%v", got, err)
	}
}

func TestGlobMatchSemantics(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		want    bool
	}{
		{"debug.log", "*.log", true},
		{"a/b/debug.log", "*.log", false}, // basename handled in gitignoreMatch
		{"notes.txt", "*.log", false},
		{"a/b/c.ts", "a/**/c.ts", true},
		{"a/c.ts", "a/**/c.ts", true},
		{"a/b/d.ts", "a/**/c.ts", false},
		{"file1.txt", "file?.txt", true},
		{"file10.txt", "file?.txt", false},
	}
	for _, tc := range cases {
		got, _ := globMatch(tc.name, tc.pattern)
		if got != tc.want {
			t.Errorf("globMatch(%q, %q) = %v want %v", tc.name, tc.pattern, got, tc.want)
		}
	}
}

func TestIsPathWithin(t *testing.T) {
	cases := []struct {
		target, root string
		want         bool
	}{
		{"/a/b/c", "/a/b", true},
		{"/a/b", "/a/b", true},
		{"/a/bc", "/a/b", false},
		{"/a/b/../c", "/a/b", false},
		{"/x/y", "/a/b", false},
	}
	for _, tc := range cases {
		if got := isPathWithin(tc.target, tc.root); got != tc.want {
			t.Errorf("isPathWithin(%q, %q) = %v want %v", tc.target, tc.root, got, tc.want)
		}
	}
}
