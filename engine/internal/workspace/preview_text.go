package workspace

import (
	"bytes"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func previewTextOrBinary(absPath, ext string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, error) {
	f, err := os.Open(absPath) // #nosec G304 -- resolved strictly inside authorized workspace via pathguard.
	if err != nil {
		return domain.WorkspaceFilePreview{}, err
	}
	defer func() { _ = f.Close() }()

	buf, err := io.ReadAll(io.LimitReader(f, maxTextPreviewBytes+1))
	if err != nil {
		return domain.WorkspaceFilePreview{}, err
	}
	truncated := len(buf) > maxTextPreviewBytes
	if truncated {
		buf = buf[:maxTextPreviewBytes]
	}
	if bytes.IndexByte(buf, 0) >= 0 || (!utf8.Valid(buf) && len(buf) > 0 && isLikelyBinary(buf)) {
		base.Kind = domain.FilePreviewBinary
		return base, nil
	}
	base.Text = strings.ToValidUTF8(string(buf), "\uFFFD")
	base.Truncated = truncated
	switch ext {
	case ".md", ".mdx", ".markdown":
		base.Kind = domain.FilePreviewMarkdown
		return base, nil
	case ".html", ".htm":
		base.Kind = domain.FilePreviewHTML
		base.Language = "html"
		return base, nil
	}
	if lang := codeLanguageForExt(ext); lang != "" {
		base.Kind = domain.FilePreviewCode
		base.Language = lang
		return base, nil
	}
	base.Kind = domain.FilePreviewText
	return base, nil
}

func isLikelyBinary(buf []byte) bool {
	sample := buf
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	nonText := 0
	for _, b := range sample {
		if b < 0x09 || (b > 0x0d && b < 0x20) {
			nonText++
		}
	}
	return nonText*10 > len(sample)
}

func codeLanguageForExt(ext string) string {
	switch ext {
	case ".go":
		return "go"
	case ".ts", ".tsx":
		return "typescript"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	case ".json", ".jsonc":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".sql":
		return "sql"
	case ".sh", ".bash", ".zsh", ".ps1":
		return "shell"
	case ".css", ".scss":
		return "css"
	case ".xml", ".xhtml":
		return "html"
	case ".c", ".h", ".cpp", ".hpp", ".java", ".kt", ".swift", ".rb", ".php":
		return strings.TrimPrefix(ext, ".")
	default:
		return ""
	}
}
