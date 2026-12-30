package gitadapter

import (
	"context"
	"crypto/sha1" // #nosec G505 -- required by Git's blob object format; AHG1 uses SHA-256.
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
)

type object struct{ mode, oid string }
type tree map[string]object
type diskFile struct {
	object
	info os.FileInfo
	link string
}

func unsupported() error {
	return domain.NewError(domain.ErrCodeUnsupportedSnapshot, "unsupported Git entry or index state")
}

var reserved = regexp.MustCompile("(?i)^(con|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³]|conin\\$|conout\\$)$")

func validPath(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		stem, _, _ := strings.Cut(part, ".")
		if strings.EqualFold(part, ".git") || reserved.MatchString(strings.TrimRight(stem, " ")) ||
			strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

// Both ls-tree and ls-files use a tab before the literal, NUL-terminated name.
func metadata(ctx context.Context, dir, commit string) (tree, error) {
	args := []string{"ls-tree", "-r", "-z", "--full-tree", commit}
	if commit == "" {
		args = []string{"ls-files", "--stage", "-z", "--full-name"}
	}
	raw, err := git(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	result := tree{}
	for line := range strings.SplitSeq(raw, "\x00") {
		if line == "" {
			continue
		}
		meta, name, ok := strings.Cut(line, "\t")
		fields := strings.Fields(meta)
		if !ok || !validPath(name) {
			return nil, denied()
		}
		if len(fields) != 3 || !slices.Contains([]string{"100644", "100755", "120000"}, fields[0]) {
			return nil, unsupported()
		}
		oid := fields[2]
		if commit == "" {
			if fields[2] != "0" {
				return nil, unsupported()
			}
			oid = fields[1]
		}
		if !oidPattern.MatchString(oid) {
			return nil, unsupported()
		}
		result[name] = object{fields[0], oid}
	}
	return result, nil
}

func untracked(ctx context.Context, dir string) (string, error) {
	return git(ctx, dir, "ls-files", "--others", "--exclude-standard", "--exclude=/.agenthub-worktrees/", "-z", "--full-name")
}

func blobHash(r io.Reader, size int64, buf []byte) (string, error) {
	h := sha1.New() // #nosec G401 -- byte-for-byte Git blob comparison only.
	if _, err := fmt.Fprintf(h, "blob %d%c", size, 0); err != nil {
		return "", err
	}
	n, err := io.CopyBuffer(h, io.LimitReader(r, size+1), buf)
	if err != nil {
		return "", err
	}
	if n != size {
		return "", busy()
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func scanFile(root *os.Root, name string, index object, buf []byte) (diskFile, error) {
	var d diskFile
	info, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, denied()
	}
	d.info = info
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := root.Readlink(name)
		if err != nil || !utf8.ValidString(target) || filepath.IsAbs(target) || filepath.VolumeName(target) != "" || strings.HasPrefix(target, "\\") || strings.Contains(target, ":") {
			return d, denied()
		}
		real, err := pathguard.NormalizedRealPath(filepath.Join(root.Name(), name))
		if err != nil || !pathguard.IsPathWithin(root.Name(), real) {
			return d, denied()
		}
		d.mode, d.link = "120000", target
		d.oid, err = blobHash(strings.NewReader(target), int64(len(target)), buf)
		return d, err
	case info.IsDir():
		// A tracked file may have been replaced by a directory of new files.
		return d, nil
	case !info.Mode().IsRegular():
		return d, unsupported()
	}
	if index.mode == "" && info.Size() > fileLimit {
		return d, tooLarge()
	}
	d.mode = "100644"
	if info.Mode()&0100 != 0 || runtime.GOOS == "windows" && index.mode == "100755" {
		d.mode = "100755"
	}
	f, err := root.Open(name) // #nosec G304 -- validated relative Git path under os.Root.
	if err != nil {
		return d, err
	}
	defer f.Close()
	d.oid, err = blobHash(f, info.Size(), buf)
	return d, err
}

// Scan all tracked and non-ignored files even when Git's stat cache says clean.
// Each worker owns a disjoint slice element and reuses its streaming buffer.
func scan(ctx context.Context, root *os.Root, index tree, others string) (map[string]diskFile, error) {
	names := make([]string, 0, len(index))
	for p := range index {
		names = append(names, p)
	}
	for p := range strings.SplitSeq(others, "\x00") {
		if p == "" {
			continue
		}
		if !validPath(p) {
			return nil, denied()
		}
		names = append(names, p)
	}
	files := make([]diskFile, len(names))
	var wg sync.WaitGroup
	var once sync.Once
	var first error
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	workers := min(8, runtime.GOMAXPROCS(0), len(names))
	for worker := range workers {
		wg.Go(func() {
			buf := make([]byte, 64<<10)
			for i := worker; i < len(names) && ctx.Err() == nil; i += workers {
				name := names[i]
				d, err := scanFile(root, name, index[name], buf)
				if err != nil {
					once.Do(func() { first = err; cancel() })
					return
				}
				files[i] = d
			}
		})
	}
	wg.Wait()
	if first != nil {
		return nil, first
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := make(map[string]diskFile, len(names))
	for i, name := range names {
		result[name] = files[i]
	}
	return result, nil
}

func clean(ctx context.Context, dir, commit string) bool {
	expected, err := metadata(ctx, dir, commit)
	if err != nil {
		return false
	}
	index, err := metadata(ctx, dir, "")
	if err != nil || !maps.Equal(index, expected) {
		return false
	}
	others, err := untracked(ctx, dir)
	if err != nil || others != "" {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	files, err := scan(ctx, root, index, "")
	if err != nil {
		return false
	}
	for p, obj := range index {
		if obj != files[p].object {
			return false
		}
	}
	return true
}

// hasIgnoredConflict reports whether checking out targetCommit into dir would
// overwrite any existing gitignored file or directory (or fail to inspect).
// Unrelated ignored files do not conflict and remain untouched.
func hasIgnoredConflict(ctx context.Context, dir, targetCommit string) bool {
	out, err := command(ctx, dir, "ls-files", "--others", "--ignored", "--exclude-standard", "-z").Output()
	if err != nil {
		return true
	}
	var ignored []string
	for _, raw := range strings.Split(string(out), "\x00") {
		p := strings.TrimSuffix(raw, "/")
		if p != "" {
			ignored = append(ignored, p)
		}
	}
	if len(ignored) == 0 {
		return false
	}
	treeOut, err := command(ctx, dir, "ls-tree", "-r", "-z", "--name-only", targetCommit).Output()
	if err != nil {
		return true
	}
	norm := func(p string) string {
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			return strings.ToLower(p)
		}
		return p
	}
	ignoredNorm := make([]string, len(ignored))
	for i, p := range ignored {
		ignoredNorm[i] = norm(p)
	}
	for _, raw := range strings.Split(string(treeOut), "\x00") {
		if raw == "" {
			continue
		}
		tp := norm(raw)
		for _, ig := range ignoredNorm {
			if tp == ig || strings.HasPrefix(tp, ig+"/") || strings.HasPrefix(ig, tp+"/") {
				return true
			}
		}
	}
	return false
}
