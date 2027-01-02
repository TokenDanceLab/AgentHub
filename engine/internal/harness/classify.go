package harness

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// NormalizeCommand collapses whitespace to the exact form used both for
// classification allowlists and project-level command approval hashes.
func NormalizeCommand(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

// CommandHash returns the canonical hash of the exact normalized command.
// Any argument change produces a different hash; prefix matching is never used.
func CommandHash(raw string) string {
	return domain.CommandHash(NormalizeCommand(raw))
}

// ClassifyAction only grants reusable scopes to known operations. Never infer
// safe shell commands by prefix or by a friendly display title over raw input.
func ClassifyAction(worktreeRoot, kind, title, targetPath string, rawInput map[string]any) (domain.PermissionTier, string, bool) {
	return ClassifyActionWithReadRoots(worktreeRoot, nil, kind, title, targetPath, rawInput)
}

// ClassifyActionWithReadRoots extends ClassifyAction with optional engine-managed
// read-only roots (such as isolated composer attachment storage). Write, edit,
// and execute operations remain strictly fenced inside worktreeRoot.
func ClassifyActionWithReadRoots(worktreeRoot string, readOnlyRoots []string, kind, title, targetPath string, rawInput map[string]any) (domain.PermissionTier, string, bool) {
	const high = domain.PermissionTierT2
	if worktreeRoot == "" {
		return high, "", false
	}
	absBase, err := filepath.Abs(worktreeRoot)
	if err != nil {
		return high, "", false
	}
	realBase, err := filepath.EvalSymlinks(absBase)
	if err != nil {
		return high, "", false
	}
	root, err := os.OpenRoot(realBase)
	if err != nil {
		return high, "", false
	}
	defer func() { _ = root.Close() }()
	paths, ok := ActionPaths(rawInput)
	if !ok {
		return high, "", false
	}
	if targetPath != "" {
		paths = append(paths, targetPath)
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	isReadKind := kind == "read" || kind == "read_file" || kind == "search" || kind == "list" || kind == "list_directory"
	for _, p := range paths {
		if within(root, absBase, realBase, p) {
			continue
		}
		if isReadKind && withinAnyReadRoot(readOnlyRoots, p) {
			continue
		}
		return high, "", false
	}
	command, hasCommand := rawInput["command"]
	if hasCommand && kind != "execute" && kind != "command" && kind != "shell" {
		return high, "", true
	}
	for _, key := range []string{"url", "uri", "script", "cmd", "argv", "args", "delete", "destination", "source"} {
		if _, ok := rawInput[key]; ok {
			return high, "", true
		}
	}
	switch kind {
	case "read", "read_file", "search", "list", "list_directory":
		if len(paths) > 0 {
			return domain.PermissionTierT0, "", true
		}
	case "edit", "write", "write_file", "edit_file", "create":
		if len(paths) > 0 {
			return domain.PermissionTierT1, "file:write", true
		}
	case "test", "build":
		return domain.PermissionTierT1, "command:" + kind, true
	case "execute", "exec", "command", "shell":
		cmd := title
		if hasCommand {
			cmd, _ = command.(string)
		} else if len(rawInput) > 0 {
			return high, "", true
		}
		if strings.ContainsAny(cmd, "\r\n") {
			return high, "", true
		}
		switch NormalizeCommand(cmd) {
		case "git status", "git diff", "git status --short", "git diff --stat":
			return domain.PermissionTierT0, "", true
		case "go test", "go test ./...", "pnpm test", "npm test", "pytest", "cargo test":
			return domain.PermissionTierT1, "command:test", true
		case "go build", "go build ./...", "pnpm build", "npm run build", "cargo build":
			return domain.PermissionTierT1, "command:build", true
		}
	}
	return high, "", true
}

// ActionPaths collects all supported path fields, never just the first one.
func ActionPaths(raw map[string]any) ([]string, bool) {
	var paths []string
	for _, key := range []string{"path", "file", "file_path", "filePath", "target", "target_path", "targetPath", "cwd", "workdir", "directory", "source", "destination", "old_path", "new_path"} {
		if value, present := raw[key]; present {
			p, ok := value.(string)
			if !ok || strings.TrimSpace(p) == "" {
				return nil, false
			}
			paths = append(paths, p)
		}
	}
	for _, key := range []string{"paths", "files"} {
		switch values := raw[key].(type) {
		case nil:
		case []string:
			paths = append(paths, values...)
		case []any:
			for _, v := range values {
				p, ok := v.(string)
				if !ok {
					return nil, false
				}
				paths = append(paths, p)
			}
		default:
			return nil, false
		}
	}
	return paths, true
}

// Root.Stat follows links under the root and rejects escaping symlinks.
// New files may not exist, but neither a dangling link nor traversal is safe.
func within(root *os.Root, absBase, realBase, p string) bool {
	if strings.TrimSpace(p) == "" || strings.ContainsAny(p, "\x00\r\n") {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".." {
			return false
		}
	}
	if filepath.IsAbs(p) {
		rel, ok := relativeToBase(absBase, realBase, p)
		if !ok {
			return false
		}
		p = rel
	}
	if !filepath.IsLocal(p) {
		return false
	}
	for {
		_, err := root.Stat(p)
		if err == nil {
			return true
		}
		if !errors.Is(err, os.ErrNotExist) || p == "." {
			return false
		}
		if _, err = root.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			return false
		}
		p = filepath.Dir(p)
	}
}

func relativeToBase(absBase, realBase, absPath string) (string, bool) {
	for _, base := range []string{realBase, absBase} {
		if rel, err := filepath.Rel(base, absPath); err == nil && filepath.IsLocal(rel) {
			return rel, true
		}
	}
	resolved, ok := resolveExistingPrefix(absPath)
	if !ok {
		return "", false
	}
	rel, err := filepath.Rel(realBase, resolved)
	return rel, err == nil && filepath.IsLocal(rel)
}

func withinAnyReadRoot(roots []string, p string) bool {
	if !filepath.IsAbs(p) {
		return false
	}
	for _, dir := range roots {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		absDir, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		realDir, err := filepath.EvalSymlinks(absDir)
		if err != nil {
			continue
		}
		r, err := os.OpenRoot(realDir)
		if err != nil {
			continue
		}
		ok := within(r, absDir, realDir, p)
		_ = r.Close()
		if ok {
			return true
		}
	}
	return false
}

func resolveExistingPrefix(absPath string) (string, bool) {
	cur := filepath.Clean(absPath)
	var tail []string
	for {
		realCur, err := filepath.EvalSymlinks(cur)
		if err == nil {
			resolved := filepath.Clean(realCur)
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved), true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
