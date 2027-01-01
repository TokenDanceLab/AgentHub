package workspace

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

const MaxAttachmentBytes = 16 << 20 // 16 MiB

// AttachmentDir returns the isolated, engine-managed directory that stores
// uploaded attachments for a given thread or project scope. Attachments never
// touch the user's project workspace tree.
func (s *Service) AttachmentDir(scopeID string) string {
	if s.attachmentRoot == "" {
		return ""
	}
	safeScope := sanitizeScopeID(scopeID)
	if safeScope == "" {
		return ""
	}
	return filepath.Join(s.attachmentRoot, safeScope)
}

func (s *Service) SaveAttachment(_ context.Context, scopeID, filename string, data []byte) (domain.WorkspaceAttachment, error) {
	if len(data) == 0 {
		return domain.WorkspaceAttachment{}, domain.NewError(domain.ErrCodeInvalidRequest, "attachment file is empty")
	}
	if len(data) > MaxAttachmentBytes {
		return domain.WorkspaceAttachment{}, domain.NewError(domain.ErrCodeRequestTooLarge, "attachment exceeds 16 MiB limit")
	}
	if s.attachmentRoot == "" {
		return domain.WorkspaceAttachment{}, domain.NewError(domain.ErrCodeStoreConfigInvalid, "attachment storage is not configured")
	}
	safeScope := sanitizeScopeID(scopeID)
	if safeScope == "" {
		return domain.WorkspaceAttachment{}, domain.NewError(domain.ErrCodeInvalidRequest, "scope id is required")
	}
	if err := os.MkdirAll(s.attachmentRoot, 0750); err != nil {
		return domain.WorkspaceAttachment{}, err
	}
	scopeDir, err := pathguard.ResolveWithin(s.attachmentRoot, safeScope)
	if err != nil {
		return domain.WorkspaceAttachment{}, domain.WrapError(domain.ErrCodePathDenied, "invalid attachment scope", err)
	}
	if err := os.MkdirAll(scopeDir, 0750); err != nil {
		return domain.WorkspaceAttachment{}, err
	}

	safeName := sanitizeAttachmentName(filename)
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	storageName := fmt.Sprintf("%d-%s-%s", domain.NowMillis(), hex.EncodeToString(suffix[:]), safeName)
	absFile, err := pathguard.ResolveWithin(scopeDir, storageName)
	if err != nil {
		return domain.WorkspaceAttachment{}, domain.WrapError(domain.ErrCodePathDenied, "invalid attachment path", err)
	}
	if err := os.WriteFile(absFile, data, 0600); err != nil {
		return domain.WorkspaceAttachment{}, err
	}

	mimeType := detectFileMime(absFile)
	if mimeType == "text/plain; charset=utf-8" && filepath.Ext(absFile) == "" {
		mimeType = http.DetectContentType(data)
	}
	return domain.WorkspaceAttachment{
		Path:        absFile,
		StorageName: storageName,
		Name:        safeName,
		MimeType:    mimeType,
		Size:        int64(len(data)),
	}, nil
}

func (s *Service) OpenAttachment(_ context.Context, scopeID, storageName string) (string, string, int64, error) {
	if s.attachmentRoot == "" {
		return "", "", 0, domain.NewError(domain.ErrCodeNotFound, "attachment storage unavailable")
	}
	safeScope := sanitizeScopeID(scopeID)
	name := strings.TrimSpace(storageName)
	if safeScope == "" || name == "" || strings.ContainsAny(name, `/\`) {
		return "", "", 0, domain.NewError(domain.ErrCodeInvalidRequest, "invalid attachment name")
	}
	scopeDir, err := pathguard.ResolveWithin(s.attachmentRoot, safeScope)
	if err != nil {
		return "", "", 0, domain.WrapError(domain.ErrCodePathDenied, "invalid attachment scope", err)
	}
	absFile, err := pathguard.ResolveWithin(scopeDir, name)
	if err != nil {
		return "", "", 0, domain.WrapError(domain.ErrCodePathDenied, "attachment outside scope", err)
	}
	info, err := os.Stat(absFile)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", 0, domain.NewError(domain.ErrCodeNotFound, "attachment not found")
		}
		return "", "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", "", 0, domain.NewError(domain.ErrCodeInvalidRequest, "expected a regular file")
	}
	return absFile, detectFileMime(absFile), info.Size(), nil
}

func sanitizeScopeID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sanitizeAttachmentName(raw string) string {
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
