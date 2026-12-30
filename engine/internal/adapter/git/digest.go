package gitadapter

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const (
	fileLimit = 256 << 20
	setLimit  = 1 << 30
)

type state struct {
	Mode   string
	Size   int64
	Hash   string
	Link   string
	Binary bool
}
type entry struct {
	Path       string
	B, H, I, W state
}
type manifest struct {
	Base, Head string
	Entries    []entry
}

func field(dst []byte, s string) []byte {
	n := int64(len(s))
	if n < 0 || n > math.MaxUint32 {
		return nil
	}
	dst = binary.BigEndian.AppendUint32(dst, uint32(n))
	return append(dst, s...)
}

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// TargetDigest encodes the exact ref and expected head from the approval.
func TargetDigest(mode domain.DeliveryMode, repoID, targetRef, expectedHead string) string {
	b := []byte("AHT1")
	for _, v := range []string{string(mode), repoID, targetRef, expectedHead} {
		b = field(b, v)
		if b == nil {
			return ""
		}
	}
	return sum(b)
}

func (m manifest) digest() string {
	buf := field(field([]byte("AHG1"), m.Base), m.Head)
	count := int64(len(m.Entries))
	if count < 0 || count > math.MaxUint32 {
		return ""
	}
	buf = binary.BigEndian.AppendUint32(buf, uint32(count))
	for _, e := range m.Entries {
		buf = field(buf, e.Path)
		for _, s := range [...]state{e.B, e.H, e.I, e.W} {
			if s.Mode == "" {
				buf = append(buf, 0)
				continue
			}
			buf = append(buf, 1)
			buf = append(buf, s.Mode...)
			size := s.Size
			if size < 0 || size > fileLimit {
				return ""
			}
			buf = binary.BigEndian.AppendUint64(buf, uint64(size))
			hash, err := hex.DecodeString(s.Hash)
			if err != nil || len(hash) != sha256.Size {
				return ""
			}
			buf = append(buf, hash...)
			if s.Mode == "120000" {
				buf = field(buf, s.Link)
			}
		}
	}
	return sum(buf)
}

func tooLarge() error {
	return domain.NewError(domain.ErrCodeSnapshotTooLarge, "snapshot exceeds 256 MiB per file or 1 GiB per changed set")
}

func (a *Adapter) load(digest string) (manifest, error) {
	var m manifest
	if len(a.roots) == 0 || !digestPattern.MatchString(digest) || a.snapshots == "" {
		return m, denied()
	}
	data, err := os.ReadFile(filepath.Join(a.snapshots, "revisions", digest+".json")) // #nosec G304 -- fixed directory and lowercase SHA-256.
	if err != nil {
		return m, domain.WrapError(domain.ErrCodeNotFound, "snapshot unavailable", err)
	}
	if json.Unmarshal(data, &m) != nil || m.digest() != digest || !oidPattern.MatchString(m.Base) || !oidPattern.MatchString(m.Head) {
		return m, unsupported()
	}
	for _, e := range m.Entries {
		for _, s := range [...]state{e.B, e.H, e.I, e.W} {
			if s.Mode == "" && s != (state{}) || s.Mode != "" && (!digestPattern.MatchString(s.Hash) || s.Size < 0 || s.Size > fileLimit) {
				return m, unsupported()
			}
		}
		if !validPath(e.Path) {
			return m, denied()
		}
	}
	return m, nil
}

func (a *Adapter) objectPath(s state) string { return filepath.Join(a.snapshots, "objects", s.Hash) }

// Publish only fully written private files. Concurrent captures may publish
// identical content under the same name.
func atomicFile(dir string, write func(*os.File) (string, error)) error {
	f, err := os.CreateTemp(dir, ".capture-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	name, err := write(f)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

// Track NUL bytes over the entire object, including unchanged lines that
// would not be printed in a unified diff.
type binaryCheck bool

func (b *binaryCheck) Write(p []byte) (int, error) {
	if bytes.IndexByte(p, 0) >= 0 {
		*b = true
	}
	return len(p), nil
}

func (a *Adapter) freeze(r io.Reader, obj object, size int64) (state, error) {
	s := state{Mode: obj.mode, Size: size}
	if size < 0 || size > fileLimit {
		return s, tooLarge()
	}
	err := atomicFile(filepath.Join(a.snapshots, "objects"), func(f *os.File) (string, error) {
		digest := sha256.New()
		var link strings.Builder
		var binary binaryCheck
		var dst io.Writer = io.MultiWriter(f, digest, &binary)
		if obj.mode == "120000" {
			dst = io.MultiWriter(dst, &link)
		}
		oid, err := blobHash(io.TeeReader(r, dst), size, nil)
		if err != nil {
			return "", err
		}
		if oid != obj.oid {
			return "", busy()
		}
		s.Hash = hex.EncodeToString(digest.Sum(nil))
		s.Link = link.String()
		s.Binary = bool(binary)
		if !utf8.ValidString(s.Link) {
			return "", unsupported()
		}
		return s.Hash, nil
	})
	return s, err
}

func (a *Adapter) freezeDisk(root *os.Root, name string, d diskFile) (state, error) {
	if d.mode == "" {
		return state{}, nil
	}
	if d.mode == "120000" {
		return a.freeze(strings.NewReader(d.link), d.object, int64(len(d.link)))
	}
	f, err := root.Open(name) // #nosec G304 -- validated relative path contained by os.Root.
	if err != nil {
		return state{}, busy()
	}
	defer f.Close()
	return a.freeze(f, d.object, d.info.Size())
}

// Send only changed, missing OIDs to one batch reader. Mode is per entry,
// so a shared blob may represent both an executable and a regular file.
func (a *Adapter) freezeGit(ctx context.Context, dir string, missing map[string]object, known map[string]state) error {
	if len(missing) == 0 {
		return nil
	}
	var input strings.Builder
	for oid := range missing {
		input.WriteString(oid + "\n")
	}
	cmd := command(ctx, dir, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(input.String())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	read := func() error {
		r := bufio.NewReader(stdout)
		for range missing {
			line, err := r.ReadString('\n')
			if err != nil {
				return err
			}
			var oid string
			var size int64
			if _, err := fmt.Sscanf(line, "%s blob %d", &oid, &size); err != nil {
				return unsupported()
			}
			obj, ok := missing[oid]
			if !ok {
				return unsupported()
			}
			s, err := a.freeze(io.LimitReader(r, size), obj, size)
			if err != nil {
				return err
			}
			if c, err := r.ReadByte(); err != nil || c != '\n' {
				return unsupported()
			}
			known[oid] = s
		}
		return nil
	}
	err = read()
	if err != nil {
		_ = stdout.Close()
	}
	waitErr := cmd.Wait()
	if err != nil {
		return err
	}
	return waitErr
}

func (a *Adapter) capture(ctx context.Context, root *os.Root, m *manifest, b, h, i tree, w map[string]diskFile) error {
	paths := map[string]bool{}
	for _, t := range []tree{b, h, i} {
		for p := range t {
			paths[p] = true
		}
	}
	for p := range w {
		paths[p] = true
	}
	for p := range paths {
		if b[p] == h[p] && h[p] == i[p] && i[p] == w[p].object {
			delete(paths, p)
		}
	}
	if a.snapshots == "" {
		return denied()
	}
	for _, sub := range []string{"objects", "revisions"} {
		dir := filepath.Join(a.snapshots, sub)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return denied()
		}
	}
	known := map[string]state{}
	missing := map[string]object{}
	var total int64
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		d := w[p]
		s, err := a.freezeDisk(root, p, d)
		if err != nil {
			return err
		}
		total += s.Size
		if total > setLimit {
			return tooLarge()
		}
		if d.mode != "" && known[d.oid].Link == "" {
			known[d.oid] = s
		}
		m.Entries = append(m.Entries, entry{Path: p, W: s})
	}
	for _, e := range m.Entries {
		p := e.Path
		for _, obj := range [...]object{b[p], h[p], i[p]} {
			if obj.mode == "" {
				continue
			}
			if old := known[obj.oid]; old.Mode != "" && (obj.mode != "120000" || old.Link != "") {
				continue
			}
			if missing[obj.oid].mode != "120000" {
				missing[obj.oid] = obj
			}
		}
	}
	if err := a.freezeGit(ctx, root.Name(), missing, known); err != nil {
		return err
	}
	lookup := func(obj object) state {
		s := known[obj.oid]
		s.Mode = obj.mode
		if s.Mode != "120000" {
			s.Link = ""
		}
		return s
	}
	var totals [3]int64
	for j := range m.Entries {
		e := &m.Entries[j]
		e.B, e.H, e.I = lookup(b[e.Path]), lookup(h[e.Path]), lookup(i[e.Path])
		for k, s := range [...]state{e.B, e.H, e.I} {
			totals[k] += s.Size
			if totals[k] > setLimit {
				return tooLarge()
			}
		}
	}
	return nil
}

func stable(ctx context.Context, root *os.Root, m manifest, index tree, others string, w map[string]diskFile) bool {
	head, err := git(ctx, root.Name(), "rev-parse", "HEAD")
	if err != nil || head != m.Head {
		return false
	}
	now, err := metadata(ctx, root.Name(), "")
	if err != nil || !maps.Equal(now, index) {
		return false
	}
	u, err := untracked(ctx, root.Name())
	if err != nil || u != others {
		return false
	}
	for _, e := range m.Entries {
		d, scanned := w[e.Path]
		if !scanned {
			continue
		}
		info, err := root.Lstat(e.Path)
		if os.IsNotExist(err) && d.info == nil {
			continue
		}
		if err != nil || d.info == nil || info.Size() != d.info.Size() || info.Mode() != d.info.Mode() ||
			!info.ModTime().Equal(d.info.ModTime()) || !os.SameFile(info, d.info) {
			return false
		}
	}
	return true
}

func (a *Adapter) ComputeRevision(ctx context.Context, ref domain.WorktreeRef) (domain.Snapshot, error) {
	var zero domain.Snapshot
	path, err := a.managed(ctx, ref)
	if err != nil {
		return zero, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return zero, err
	}
	defer root.Close()
	head, err := git(ctx, path, "rev-parse", "HEAD")
	if err != nil {
		return zero, err
	}
	if !oidPattern.MatchString(head) || !oidPattern.MatchString(ref.BaseCommit) {
		return zero, unsupported()
	}
	if _, err := git(ctx, path, "merge-base", "--is-ancestor", ref.BaseCommit, head); err != nil {
		return zero, moved()
	}
	b, err := metadata(ctx, path, ref.BaseCommit)
	if err != nil {
		return zero, err
	}
	h, err := metadata(ctx, path, head)
	if err != nil {
		return zero, err
	}
	i, err := metadata(ctx, path, "")
	if err != nil {
		return zero, err
	}
	u, err := untracked(ctx, path)
	if err != nil {
		return zero, err
	}
	w, err := scan(ctx, root, i, u)
	if err != nil {
		return zero, err
	}
	m := manifest{Base: ref.BaseCommit, Head: head}
	if err := a.capture(ctx, root, &m, b, h, i, w); err != nil {
		return zero, err
	}
	summary, err := a.summary(ctx, m)
	if err != nil {
		return zero, err
	}
	if !stable(ctx, root, m, i, u, w) {
		return zero, busy()
	}
	digest := m.digest()
	if digest == "" {
		return zero, unsupported()
	}
	err = atomicFile(filepath.Join(a.snapshots, "revisions"), func(f *os.File) (string, error) {
		return digest + ".json", json.NewEncoder(f).Encode(m)
	})
	if err != nil {
		return zero, err
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return zero, err
	}
	return domain.Snapshot{Format: "AHG1", BaseCommit: m.Base, HeadCommit: m.Head, ContentDigest: digest,
		DiffSummaryJSON: string(data), Summary: summary, SnapshotDir: a.snapshots}, nil
}
