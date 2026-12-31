package gitadapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
)

const emptyTreeOID = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// LiveDiff computes real-time working-tree changes (staged, unstaged, and untracked)
// for any Git-backed workspace without requiring a manual revision capture first.
func (a *Adapter) LiveDiff(ctx context.Context, req domain.LiveDiffRequest) (domain.LiveDiffResult, error) {
	result := domain.LiveDiffResult{
		ThreadID:    req.ThreadID,
		RepoRelPath: req.RepoRelPath,
		Files:       []domain.DiffFile{},
	}
	workspace, err := a.allowedOrManaged(req.WorkspacePath)
	if err != nil {
		return result, err
	}
	dir := workspace
	if rel := strings.TrimSpace(req.RepoRelPath); rel != "" {
		cleanRel := filepath.FromSlash(strings.Trim(rel, "/"))
		if !filepath.IsLocal(cleanRel) {
			return result, denied()
		}
		candidate := filepath.Join(workspace, cleanRel)
		resolved, err := pathguard.NormalizedRealPath(candidate)
		if err != nil || !pathguard.IsPathWithin(workspace, resolved) {
			return result, denied()
		}
		dir = resolved
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return result, domain.NewError(domain.ErrCodeGitRequired, "directory is not a Git repository")
	}

	baseRef := strings.TrimSpace(req.BaseCommit)
	if baseRef != "" && !oidPattern.MatchString(baseRef) {
		baseRef = ""
	}
	if baseRef == "" {
		if head, err := git(ctx, dir, "rev-parse", "--verify", "HEAD"); err == nil && oidPattern.MatchString(head) {
			baseRef = head
		} else {
			baseRef = emptyTreeOID
		}
	}
	result.BaseRef = baseRef

	type item struct {
		path      string
		change    string
		untracked bool
		binary    bool
		additions int
		deletions int
	}
	byPath := make(map[string]*item)

	// 1. Tracked changes relative to baseRef (includes staged + unstaged + commits ahead of base).
	statusOut, err := git(ctx, dir, "diff", "--name-status", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", baseRef)
	if err != nil {
		return result, err
	}
	tokens := strings.Split(statusOut, "\x00")
	for i := 0; i+1 < len(tokens); i += 2 {
		st, p := tokens[i], tokens[i+1]
		if st == "" || p == "" {
			continue
		}
		change := "modified"
		switch st[0] {
		case 'A':
			change = "added"
		case 'D':
			change = "deleted"
		}
		byPath[p] = &item{path: p, change: change}
	}

	numOut, err := git(ctx, dir, "diff", "--numstat", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", baseRef)
	if err == nil {
		for rec := range strings.SplitSeq(numOut, "\x00") {
			if rec == "" {
				continue
			}
			parts := strings.SplitN(rec, "\t", 3)
			if len(parts) != 3 {
				continue
			}
			it, ok := byPath[parts[2]]
			if !ok {
				it = &item{path: parts[2], change: "modified"}
				byPath[parts[2]] = it
			}
			if parts[0] == "-" || parts[1] == "-" {
				it.binary = true
			} else {
				it.additions, _ = strconv.Atoi(parts[0])
				it.deletions, _ = strconv.Atoi(parts[1])
			}
		}
	}

	// 2. Untracked non-ignored files.
	if others, err := untracked(ctx, dir); err == nil && others != "" {
		root, openErr := os.OpenRoot(dir)
		if openErr == nil {
			defer func() { _ = root.Close() }()
			for p := range strings.SplitSeq(others, "\x00") {
				if p == "" || !validPath(p) {
					continue
				}
				if _, exists := byPath[p]; exists {
					continue
				}
				it := &item{path: p, change: "added", untracked: true}
				if lines, bin := countFileLines(root, p); bin {
					it.binary = true
				} else {
					it.additions = lines
				}
				byPath[p] = it
			}
		}
	}

	keys := make([]string, 0, len(byPath))
	for k, it := range byPath {
		keys = append(keys, k)
		result.Summary.FilesChanged++
		result.Summary.Additions += it.additions
		result.Summary.Deletions += it.deletions
		switch it.change {
		case "added":
			result.Summary.Added++
		case "deleted":
			result.Summary.Deleted++
		default:
			result.Summary.Modified++
		}
	}
	slices.Sort(keys)

	start := 0
	if req.Cursor != "" {
		start, err = strconv.Atoi(req.Cursor)
		if err != nil || start < 0 || start > len(keys) {
			return result, domain.NewError(domain.ErrCodeInvalidRequest, "invalid diff cursor")
		}
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return result, denied()
	}
	defer func() { _ = root.Close() }()

	for j, p := range keys[start:] {
		if len(result.Files) == pageSize {
			result.NextCursor = strconv.Itoa(start + j)
			break
		}
		it := byPath[p]
		df := domain.DiffFile{
			Path:      p,
			Change:    it.change,
			Binary:    it.binary,
			Additions: it.additions,
			Deletions: it.deletions,
		}
		if !df.Binary {
			if it.untracked {
				df.Patch, df.Truncated, df.Binary = buildUntrackedPatch(root, p)
			} else {
				df.Patch, df.Truncated = buildTrackedLivePatch(ctx, dir, baseRef, p)
			}
		}
		result.Files = append(result.Files, df)
	}
	return result, nil
}

func countFileLines(root *os.Root, rel string) (lines int, binary bool) {
	f, err := root.Open(rel)
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()
	buf, err := io.ReadAll(io.LimitReader(f, patchLimit+1))
	if err != nil {
		return 0, false
	}
	if bytes.IndexByte(buf, 0) >= 0 {
		return 0, true
	}
	if len(buf) == 0 {
		return 0, false
	}
	lines = bytes.Count(buf, []byte{'\n'})
	if buf[len(buf)-1] != '\n' {
		lines++
	}
	return lines, false
}

func buildUntrackedPatch(root *os.Root, rel string) (patch string, truncated bool, binary bool) {
	f, err := root.Open(rel)
	if err != nil {
		return "", false, false
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, patchLimit+1))
	if err != nil {
		return "", false, false
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return "", false, true
	}
	if len(raw) > patchLimit {
		raw = raw[:patchLimit]
		truncated = true
	}
	text := strings.ToValidUTF8(string(raw), "")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(raw) == 0 {
		lines = nil
	}
	var b strings.Builder
	right := diffName("b/", rel)
	fmt.Fprintf(&b, "diff --git %s %s\nnew file mode 100644\n--- /dev/null\n+++ %s\n", diffName("a/", rel), right, right)
	if len(lines) > 0 {
		fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(lines))
		for _, line := range lines {
			b.WriteByte('+')
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String(), truncated, false
}

func buildTrackedLivePatch(ctx context.Context, dir, baseRef, rel string) (string, bool) {
	f := domain.DiffFile{Path: rel}
	w := patchWriter{file: &f}
	cmd := command(ctx, dir, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--unified=3", baseRef, "--", rel)
	cmd.Stdout = &w
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return "", false
	}
	return strings.ToValidUTF8(w.buf.String(), ""), f.Truncated
}
