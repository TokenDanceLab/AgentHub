// Package pathguard provides fail-closed real-path containment helpers shared
// across AgentHub modules without pulling application or daemon dependencies.
package pathguard

import (
	"errors"
	"path/filepath"
	"strings"
)

var (
	// ErrEmptyRoot is returned when containment is evaluated against an empty root.
	ErrEmptyRoot = errors.New("pathguard: root path is empty")
	// ErrPathOutsideRoot is returned when a resolved path escapes its allowed root.
	ErrPathOutsideRoot = errors.New("pathguard: path is outside root")
)

// NormalizedRealPath returns the absolute, symlink-resolved, cleaned form of path.
// Callers must use this before containment checks so symlink/junction escapes
// cannot bypass lexical Abs+Rel checks.
func NormalizedRealPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return filepath.Clean(realPath), nil
}

// IsPathWithin reports whether path is root itself or a descendant of root.
// Both arguments should already be cleaned absolute paths (preferably results
// of NormalizedRealPath). Empty root or path always returns false.
func IsPathWithin(root, path string) bool {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(path) == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

// ResolveWithin verifies that target (which may not yet exist on disk) resolves
// within root after resolving symlinks on root and the nearest existing ancestor
// of target. Returns the cleaned absolute candidate path on success.
func ResolveWithin(root, target string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", ErrEmptyRoot
	}
	realRoot, err := NormalizedRealPath(root)
	if err != nil {
		return "", err
	}
	absTarget := target
	if !filepath.IsAbs(absTarget) {
		absTarget = filepath.Join(realRoot, target)
	}
	absTarget, err = filepath.Abs(absTarget)
	if err != nil {
		return "", err
	}
	// Walk upward until an existing ancestor is found, resolve its symlinks,
	// then rejoin the non-existent tail and verify containment.
	cur := absTarget
	var tail []string
	for {
		realCur, err := filepath.EvalSymlinks(cur)
		if err == nil {
			resolved := filepath.Clean(realCur)
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			resolved = filepath.Clean(resolved)
			if !IsPathWithin(realRoot, resolved) {
				return "", ErrPathOutsideRoot
			}
			return resolved, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
