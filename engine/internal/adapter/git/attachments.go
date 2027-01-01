package gitadapter

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
)

const (
	MaxAttachmentBytes = 16 << 20 // 16 MiB
	attachmentRelDir   = ".agenthub/attachments"
)

func (a *Adapter) SaveAttachment(ctx context.Context, workspacePath, filename string, data []byte) (domain.WorkspaceAttachment, error) {
	if len(data) == 0 {
		return domain.WorkspaceAttachment{}, domain.NewError(domain.ErrCodeInvalidRequest, "attachment file is empty")
	}
	if len(data) > MaxAttachmentBytes {
		return domain.WorkspaceAttachment{}, domain.NewError(domain.ErrCodeRequestTooLarge, "attachment exceeds 16 MiB limit")
	}
	info, err := os.Stat(workspacePath)
	if err != nil || !info.IsDir() {
		return domain.WorkspaceAttachment{}, domain.NewError(domain.ErrCodeNotFound, "workspace directory not found")
	}

	safeName := sanitizeAttachmentName(filename)
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	storedName := fmt.Sprintf("%d-%s-%s", domain.NowMillis(), hex.EncodeToString(suffix[:]), safeName)
	relPath := attachmentRelDir + "/" + storedName

	absDir, err := pathguard.ResolveWithin(workspacePath, attachmentRelDir)
	if err != nil {
		return domain.WorkspaceAttachment{}, domain.WrapError(domain.ErrCodePathDenied, "attachment directory outside workspace", err)
	}
	if err := os.MkdirAll(absDir, 0750); err != nil {
		return domain.WorkspaceAttachment{}, err
	}
	absFile, err := pathguard.ResolveWithin(workspacePath, relPath)
	if err != nil {
		return domain.WorkspaceAttachment{}, domain.WrapError(domain.ErrCodePathDenied, "attachment path outside workspace", err)
	}

	ensureGitLocalExclude(ctx, workspacePath, ".agenthub/attachments/")

	if err := os.WriteFile(absFile, data, 0600); err != nil {
		return domain.WorkspaceAttachment{}, err
	}

	mimeType := detectFileMime(absFile)
	if mimeType == "text/plain; charset=utf-8" && filepath.Ext(absFile) == "" {
		mimeType = http.DetectContentType(data)
	}
	return domain.WorkspaceAttachment{
		Path:     filepath.ToSlash(relPath),
		Name:     safeName,
		MimeType: mimeType,
		Size:     int64(len(data)),
	}, nil
}

func sanitizeAttachmentName(raw string) string {
	// Normalize both POSIX and Windows separators before taking Base.
	norm := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	base := filepath.Base(norm)
	if base == "" || base == "." || base == "/" || base == ".." {
		base = "attachment"
	}
	var b strings.Builder
	b.Grow(len(base))
	for _, r := range base {
		switch {
		case r < 0x20 || r == 0x7f:
			continue
		case strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteByte('_')
		case unicode.IsSpace(r):
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.Trim(b.String(), " .-_")
	if cleaned == "" {
		return "attachment"
	}
	if len(cleaned) > 96 {
		ext := filepath.Ext(cleaned)
		if len(ext) > 16 {
			ext = ""
		}
		stem := strings.TrimSuffix(cleaned, ext)
		maxStem := 96 - len(ext)
		if maxStem < 1 {
			maxStem = 1
		}
		if len(stem) > maxStem {
			stem = stem[:maxStem]
		}
		cleaned = stem + ext
	}
	return cleaned
}

// ensureGitLocalExclude keeps managed composer attachments out of `git status`
// and live diffs without touching the repository's tracked .gitignore.
func ensureGitLocalExclude(ctx context.Context, workspacePath, pattern string) {
	if _, err := os.Stat(filepath.Join(workspacePath, ".git")); err != nil {
		return
	}
	out, err := command(ctx, workspacePath, "rev-parse", "--git-path", "info/exclude").Output()
	if err != nil {
		return
	}
	excludePath := strings.TrimSpace(string(out))
	if excludePath == "" {
		return
	}
	if !filepath.IsAbs(excludePath) {
		excludePath = filepath.Join(workspacePath, excludePath)
	}
	existing, _ := os.ReadFile(excludePath) // #nosec G304 -- resolved via git rev-parse inside workspace.
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == pattern {
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(excludePath), 0750); err != nil {
		return
	}
	var next strings.Builder
	next.Write(existing)
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		next.WriteByte('\n')
	}
	next.WriteString(pattern)
	next.WriteByte('\n')
	_ = os.WriteFile(excludePath, []byte(next.String()), 0600)
}
