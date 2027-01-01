package domain

import "context"

// Universal workspace filesystem, extensible preview, and managed attachment ports.

type WorkspaceFilesResult struct {
	Files     []string `json:"files"`
	Truncated bool     `json:"truncated,omitempty"`
}

type FilePreviewKind string

const (
	FilePreviewMarkdown FilePreviewKind = "markdown"
	FilePreviewHTML     FilePreviewKind = "html"
	FilePreviewCode     FilePreviewKind = "code"
	FilePreviewText     FilePreviewKind = "text"
	FilePreviewTable    FilePreviewKind = "table"
	FilePreviewDocument FilePreviewKind = "document"
	FilePreviewSlides   FilePreviewKind = "slides"
	FilePreviewPDF      FilePreviewKind = "pdf"
	FilePreviewImage    FilePreviewKind = "image"
	FilePreviewBinary   FilePreviewKind = "binary"
)

type SpreadsheetSheet struct {
	Name      string     `json:"name"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated,omitempty"`
}

type SlidePreview struct {
	Number int      `json:"number"`
	Title  string   `json:"title,omitempty"`
	Lines  []string `json:"lines"`
}

type WorkspaceFilePreview struct {
	Path      string             `json:"path"`
	Kind      FilePreviewKind    `json:"kind"`
	MimeType  string             `json:"mime_type"`
	Size      int64              `json:"size"`
	Truncated bool               `json:"truncated,omitempty"`
	Text      string             `json:"text,omitempty"`
	Language  string             `json:"language,omitempty"`
	Sheets    []SpreadsheetSheet `json:"sheets,omitempty"`
	Slides    []SlidePreview     `json:"slides,omitempty"`
}

type WorkspaceAttachment struct {
	Path        string `json:"path"`
	StorageName string `json:"storage_name"`
	Name        string `json:"name"`
	MimeType    string `json:"mime_type"`
	Size        int64  `json:"size"`
}

type WorkspaceStore interface {
	ListFiles(ctx context.Context, workspacePath, query string, limit int) (WorkspaceFilesResult, error)
	ReadFilePreview(ctx context.Context, workspacePath, relPath string) (WorkspaceFilePreview, error)
	OpenWorkspaceFile(ctx context.Context, workspacePath, relPath string) (absPath, mimeType string, size int64, err error)
	SaveAttachment(ctx context.Context, scopeID, filename string, data []byte) (WorkspaceAttachment, error)
	OpenAttachment(ctx context.Context, scopeID, storageName string) (absPath, mimeType string, size int64, err error)
	AttachmentDir(scopeID string) string
}
