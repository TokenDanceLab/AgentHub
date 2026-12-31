package gitadapter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const (
	patchLimit = 128 << 10
	pageSize   = 32
)

// Count lines across arbitrary subprocess write boundaries, retaining only
// complete lines up to the review limit. Git's object paths never reach UI.
type patchWriter struct {
	file             *domain.DiffFile
	buf              bytes.Buffer
	hunks, continued bool
}

func (w *patchWriter) Write(data []byte) (int, error) {
	n := len(data)
	for len(data) > 0 {
		line, tail, more := bytes.Cut(data, []byte{'\n'})
		if !w.continued && len(line) > 0 {
			if line[0] == '@' {
				w.hunks = true
			}
			if w.hunks {
				switch line[0] {
				case '+':
					w.file.Additions++
				case '-':
					w.file.Deletions++
				}
			}
		}
		if w.hunks && !w.file.Truncated {
			if w.buf.Len()+len(line)+1 > patchLimit {
				w.file.Truncated = true
				w.buf.Truncate(bytes.LastIndexByte(w.buf.Bytes(), '\n') + 1)
			} else {
				w.buf.Write(line)
				if more {
					w.buf.WriteByte('\n')
				}
			}
		}
		w.continued = !more
		data = tail
	}
	return n, nil
}

func diffName(prefix, p string) string {
	name := prefix + p
	if strings.ContainsAny(name, "\n\r\t\"") {
		return strconv.Quote(name)
	}
	return name
}

func (a *Adapter) diffFile(ctx context.Context, e entry) (domain.DiffFile, error) {
	f := domain.DiffFile{Path: e.Path, Change: "modified"}
	left, right := diffName("a/", e.Path), diffName("b/", e.Path)
	from, to := e.B.Hash, e.W.Hash
	w := patchWriter{file: &f}
	fmt.Fprintf(&w.buf, "diff --git %s %s\n", left, right)
	switch {
	case e.B.Mode == "":
		f.Change = "added"
		left, from = "/dev/null", "/dev/null"
		fmt.Fprintf(&w.buf, "new file mode %s\n", e.W.Mode)
	case e.W.Mode == "":
		f.Change = "deleted"
		right, to = "/dev/null", "/dev/null"
		fmt.Fprintf(&w.buf, "deleted file mode %s\n", e.B.Mode)
	case e.B.Mode != e.W.Mode:
		fmt.Fprintf(&w.buf, "old mode %s\nnew mode %s\n", e.B.Mode, e.W.Mode)
	}
	if e.B.Binary || e.W.Binary {
		f.Binary = true
		return f, nil
	}
	if e.B.Hash != e.W.Hash {
		fmt.Fprintf(&w.buf, "--- %s\n+++ %s\n", left, right)
		cmd := command(ctx, filepath.Join(a.snapshots, "objects"), "diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "--text", "--unified=3", "--", from, to)
		cmd.Stdout = &w
		err := cmd.Run()
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return f, err
		}
	}
	f.Patch = strings.ToValidUTF8(w.buf.String(), "�")
	return f, nil
}

func (a *Adapter) summary(ctx context.Context, m manifest) (domain.DiffSummary, error) {
	var s domain.DiffSummary
	for _, e := range m.Entries {
		if e.B == e.W {
			continue
		}
		f, err := a.diffFile(ctx, e)
		if err != nil {
			return s, err
		}
		s.FilesChanged++
		s.Additions += f.Additions
		s.Deletions += f.Deletions
		switch f.Change {
		case "added":
			s.Added++
		case "deleted":
			s.Deleted++
		case "modified":
			s.Modified++
		}
	}
	return s, nil
}

func (a *Adapter) verifyObject(s state) error {
	if s.Mode == "" {
		return nil
	}
	f, err := os.Open(a.objectPath(s)) // #nosec G304 -- verified SHA-256 from the frozen manifest.
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	var binary binaryCheck
	n, err := io.Copy(io.MultiWriter(h, &binary), io.LimitReader(f, s.Size+1))
	if err != nil {
		return err
	}
	if n != s.Size || hex.EncodeToString(h.Sum(nil)) != s.Hash || bool(binary) != s.Binary {
		return unsupported()
	}
	return nil
}

func (a *Adapter) DiffRevision(ctx context.Context, req domain.DiffRequest) (domain.RevisionDiff, error) {
	result := domain.RevisionDiff{ThreadID: req.ThreadID, RevisionID: req.RevisionID, ContentDigest: req.ContentDigest, Files: []domain.DiffFile{}}
	m, err := a.load(req.ContentDigest)
	if err != nil {
		return result, err
	}
	start := 0
	if req.Cursor != "" {
		start, err = strconv.Atoi(req.Cursor)
		if err != nil || start < 0 || start > len(m.Entries) {
			return result, domain.NewError(domain.ErrCodeInvalidRequest, "invalid diff cursor")
		}
	}
	for j, e := range m.Entries[start:] {
		if e.B == e.W {
			continue
		}
		if len(result.Files) == pageSize {
			result.NextCursor = strconv.Itoa(start + j)
			break
		}
		for _, s := range [...]state{e.B, e.W} {
			if err := a.verifyObject(s); err != nil {
				return result, err
			}
		}
		f, err := a.diffFile(ctx, e)
		if err != nil {
			return result, err
		}
		result.Files = append(result.Files, f)
	}
	return result, nil
}
