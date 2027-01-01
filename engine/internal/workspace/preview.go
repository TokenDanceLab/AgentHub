package workspace

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// Previewer is an extensible handler for rendering structured metadata or
// content previews for specific file extensions without coupling core logic.
type Previewer interface {
	Match(ext string) bool
	Preview(ctx context.Context, absPath string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, bool, error)
}

type PreviewRegistry struct {
	mu         sync.RWMutex
	previewers []Previewer
}

func NewPreviewRegistry(previewers ...Previewer) *PreviewRegistry {
	return &PreviewRegistry{previewers: append([]Previewer(nil), previewers...)}
}

func NewDefaultPreviewRegistry() *PreviewRegistry {
	return NewPreviewRegistry(
		pdfPreviewer{},
		imagePreviewer{},
		docxPreviewer{},
		xlsxPreviewer{},
		pptxPreviewer{},
		delimitedTablePreviewer{},
	)
}

// Register prepends a custom previewer so callers can extend or override
// built-in formats without touching core workspace code.
func (r *PreviewRegistry) Register(p Previewer) {
	if p == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.previewers = append([]Previewer{p}, r.previewers...)
}

func (r *PreviewRegistry) Preview(ctx context.Context, absPath string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, error) {
	ext := strings.ToLower(filepath.Ext(absPath))
	r.mu.RLock()
	list := append([]Previewer(nil), r.previewers...)
	r.mu.RUnlock()

	for _, p := range list {
		if !p.Match(ext) {
			continue
		}
		res, handled, err := p.Preview(ctx, absPath, base)
		if err != nil {
			return domain.WorkspaceFilePreview{}, err
		}
		if handled {
			return res, nil
		}
	}
	return previewTextOrBinary(absPath, ext, base)
}
