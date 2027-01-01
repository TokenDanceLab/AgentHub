// Package workspace owns universal, VCS-independent workspace capabilities:
// safe file indexing, extensible multi-format previewers, and isolated attachment
// storage kept strictly outside the user's project tree.
package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
)

const (
	maxRawFileBytes     = 32 << 20 // 32 MiB for PDF / Office / Image
	maxTextPreviewBytes = 512 << 10
)

type Config struct {
	AttachmentRoot string
	Previewers     *PreviewRegistry
}

type Service struct {
	attachmentRoot string
	previewers     *PreviewRegistry
}

var _ domain.WorkspaceStore = (*Service)(nil)

func New(cfg Config) *Service {
	reg := cfg.Previewers
	if reg == nil {
		reg = NewDefaultPreviewRegistry()
	}
	return &Service{
		attachmentRoot: strings.TrimSpace(cfg.AttachmentRoot),
		previewers:     reg,
	}
}

func (s *Service) PreviewRegistry() *PreviewRegistry {
	return s.previewers
}

func (s *Service) OpenWorkspaceFile(_ context.Context, workspacePath, relPath string) (string, string, int64, error) {
	rel := strings.TrimSpace(relPath)
	if rel == "" {
		return "", "", 0, domain.NewError(domain.ErrCodeInvalidRequest, "path is required")
	}
	abs, err := pathguard.ResolveWithin(workspacePath, rel)
	if err != nil {
		return "", "", 0, domain.WrapError(domain.ErrCodePathDenied, "path outside workspace", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", 0, domain.NewError(domain.ErrCodeNotFound, "file not found")
		}
		return "", "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", "", 0, domain.NewError(domain.ErrCodeInvalidRequest, "expected a regular file")
	}
	if info.Size() > maxRawFileBytes {
		return "", "", 0, domain.NewError(domain.ErrCodeRequestTooLarge, "file exceeds 32 MiB preview limit")
	}
	return abs, detectFileMime(abs), info.Size(), nil
}

func (s *Service) ReadFilePreview(ctx context.Context, workspacePath, relPath string) (domain.WorkspaceFilePreview, error) {
	abs, mimeType, size, err := s.OpenWorkspaceFile(ctx, workspacePath, relPath)
	if err != nil {
		return domain.WorkspaceFilePreview{}, err
	}
	normRel, _ := filepath.Rel(workspacePath, abs)
	base := domain.WorkspaceFilePreview{
		Path:     filepath.ToSlash(normRel),
		MimeType: mimeType,
		Size:     size,
	}
	return s.previewers.Preview(ctx, abs, base)
}

func detectFileMime(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".ico":
		return "image/x-icon"
	case ".svg":
		return "image/svg+xml"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".csv":
		return "text/csv; charset=utf-8"
	case ".tsv":
		return "text/tab-separated-values; charset=utf-8"
	case ".md", ".mdx", ".markdown":
		return "text/markdown; charset=utf-8"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	default:
		return "text/plain; charset=utf-8"
	}
}
