package gitadapter

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const (
	defaultFileLimit = 40
	maxFileLimit     = 100
	maxWalkEntries   = 6000
)

var ignoredWalkDirs = map[string]struct{}{
	".git":         {},
	".hg":          {},
	".svn":         {},
	".worktrees":   {},
	".local":       {},
	".next":        {},
	".turbo":       {},
	".venv":        {},
	"__pycache__":  {},
	"node_modules": {},
	"dist":         {},
	"build":        {},
	"target":       {},
	"vendor":       {},
}

func (a *Adapter) ListFiles(ctx context.Context, workspacePath, query string, limit int) (domain.WorkspaceFilesResult, error) {
	if limit <= 0 {
		limit = defaultFileLimit
	}
	if limit > maxFileLimit {
		limit = maxFileLimit
	}
	info, err := os.Stat(workspacePath)
	if err != nil || !info.IsDir() {
		return domain.WorkspaceFilesResult{}, domain.NewError(domain.ErrCodeNotFound, "workspace directory not found")
	}

	candidates, truncated := listRawWorkspaceFiles(ctx, workspacePath)
	q := strings.ToLower(strings.TrimSpace(query))

	type scored struct {
		path  string
		score int
	}
	var matched []scored
	for _, rel := range candidates {
		if q == "" {
			matched = append(matched, scored{path: rel, score: 0})
			continue
		}
		if s, ok := scoreFileMatch(rel, q); ok {
			matched = append(matched, scored{path: rel, score: s})
		}
	}

	if q != "" {
		slices.SortFunc(matched, func(a, b scored) int {
			if a.score != b.score {
				return a.score - b.score
			}
			if len(a.path) != len(b.path) {
				return len(a.path) - len(b.path)
			}
			return strings.Compare(a.path, b.path)
		})
	} else {
		slices.SortFunc(matched, func(a, b scored) int {
			return strings.Compare(a.path, b.path)
		})
	}

	if len(matched) > limit {
		matched = matched[:limit]
		truncated = true
	}
	files := make([]string, 0, len(matched))
	for _, item := range matched {
		files = append(files, item.path)
	}
	return domain.WorkspaceFilesResult{Files: files, Truncated: truncated}, nil
}

func listRawWorkspaceFiles(ctx context.Context, workspacePath string) ([]string, bool) {
	if _, err := os.Stat(filepath.Join(workspacePath, ".git")); err == nil {
		if out, err := command(ctx, workspacePath, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output(); err == nil {
			parts := bytes.Split(out, []byte{0})
			files := make([]string, 0, len(parts))
			truncated := false
			for _, raw := range parts {
				if len(raw) == 0 {
					continue
				}
				rel := filepath.ToSlash(string(raw))
				if strings.HasPrefix(rel, ".worktrees/") {
					continue
				}
				files = append(files, rel)
				if len(files) >= maxWalkEntries {
					truncated = true
					break
				}
			}
			return files, truncated
		}
	}

	files := make([]string, 0, 128)
	truncated := false
	_ = filepath.WalkDir(workspacePath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if path == workspacePath {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if _, skip := ignoredWalkDirs[name]; skip {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, relErr := filepath.Rel(workspacePath, path)
		if relErr != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		if len(files) >= maxWalkEntries {
			truncated = true
			return fs.SkipAll
		}
		return nil
	})
	return files, truncated
}

// scoreFileMatch ranks path matches (lower is better):
// 0 = exact basename prefix, 1 = basename substring, 2 = full path substring, 3 = subsequence fuzzy match.
func scoreFileMatch(rel, q string) (int, bool) {
	lower := strings.ToLower(rel)
	base := lower
	if idx := strings.LastIndexByte(lower, '/'); idx >= 0 {
		base = lower[idx+1:]
	}
	if strings.HasPrefix(base, q) {
		return 0, true
	}
	if strings.Contains(base, q) {
		return 1, true
	}
	if strings.Contains(lower, q) {
		return 2, true
	}
	qi := 0
	for i := 0; i < len(lower) && qi < len(q); i++ {
		if lower[i] == q[qi] {
			qi++
		}
	}
	if qi == len(q) {
		return 3, true
	}
	return 0, false
}
