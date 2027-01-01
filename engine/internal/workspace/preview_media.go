package workspace

import (
	"context"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type pdfPreviewer struct{}

func (pdfPreviewer) Match(ext string) bool { return ext == ".pdf" }

func (pdfPreviewer) Preview(_ context.Context, _ string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, bool, error) {
	base.Kind = domain.FilePreviewPDF
	return base, true, nil
}

type imagePreviewer struct{}

func (imagePreviewer) Match(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".svg":
		return true
	default:
		return false
	}
}

func (imagePreviewer) Preview(_ context.Context, _ string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, bool, error) {
	base.Kind = domain.FilePreviewImage
	return base, true, nil
}
