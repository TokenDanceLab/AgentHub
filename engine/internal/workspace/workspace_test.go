package workspace

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func writeZipFixture(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

type customNotePreviewer struct{}

func (customNotePreviewer) Match(ext string) bool { return ext == ".note" }
func (customNotePreviewer) Preview(_ context.Context, _ string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, bool, error) {
	base.Kind = domain.FilePreviewDocument
	base.Text = "CUSTOM_RENDERED"
	return base, true, nil
}

func TestWorkspacePreviewRegistryAndFormats(t *testing.T) {
	root := t.TempDir()
	svc := New(Config{AttachmentRoot: filepath.Join(t.TempDir(), "attachments")})
	ctx := t.Context()

	// Traversal must be rejected.
	if _, err := svc.ReadFilePreview(ctx, root, "../outside.txt"); !domain.HasCode(err, domain.ErrCodePathDenied) {
		t.Fatalf("expected PATH_DENIED for traversal, got %v", err)
	}

	// Markdown, HTML, PDF.
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("# Plan\n\nShip ADE"), 0600); err != nil {
		t.Fatal(err)
	}
	md, err := svc.ReadFilePreview(ctx, root, "notes.md")
	if err != nil || md.Kind != domain.FilePreviewMarkdown || !strings.Contains(md.Text, "Ship ADE") {
		t.Fatalf("unexpected markdown preview: %+v err=%v", md, err)
	}

	if err := os.WriteFile(filepath.Join(root, "chart.html"), []byte("<!doctype html><html><body><canvas></canvas></body></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	htmlPrev, err := svc.ReadFilePreview(ctx, root, "chart.html")
	if err != nil || htmlPrev.Kind != domain.FilePreviewHTML || htmlPrev.Language != "html" {
		t.Fatalf("unexpected html preview: %+v err=%v", htmlPrev, err)
	}

	if err := os.WriteFile(filepath.Join(root, "spec.pdf"), []byte("%PDF-1.4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pdf, err := svc.ReadFilePreview(ctx, root, "spec.pdf")
	if err != nil || pdf.Kind != domain.FilePreviewPDF || pdf.MimeType != "application/pdf" {
		t.Fatalf("unexpected pdf preview: %+v err=%v", pdf, err)
	}

	// OOXML: .docx, .xlsx, .pptx.
	writeZipFixture(t, filepath.Join(root, "report.docx"), map[string]string{
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Quarterly Report</w:t></w:r></w:p>
    <w:p><w:r><w:t>Revenue grew 42%.</w:t></w:r></w:p>
  </w:body>
</w:document>`,
	})
	docx, err := svc.ReadFilePreview(ctx, root, "report.docx")
	if err != nil || docx.Kind != domain.FilePreviewDocument || !strings.Contains(docx.Text, "# Quarterly Report") {
		t.Fatalf("unexpected docx preview: %+v err=%v", docx, err)
	}

	writeZipFixture(t, filepath.Join(root, "budget.xlsx"), map[string]string{
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="Q1" sheetId="1" r:id="rId1"/></sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
</Relationships>`,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>Item</t></si><si><t>Cost</t></si><si><t>GPU</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>
    <row r="2"><c r="A2" t="s"><v>2</v></c><c r="B2"><v>1200</v></c></row>
  </sheetData>
</worksheet>`,
	})
	xlsx, err := svc.ReadFilePreview(ctx, root, "budget.xlsx")
	if err != nil || xlsx.Kind != domain.FilePreviewTable || len(xlsx.Sheets) != 1 ||
		!slices.Equal(xlsx.Sheets[0].Rows[1], []string{"GPU", "1200"}) {
		t.Fatalf("unexpected xlsx preview: %+v err=%v", xlsx, err)
	}

	writeZipFixture(t, filepath.Join(root, "deck.pptx"), map[string]string{
		"ppt/slides/slide1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>AgentHub Vision</a:t></a:r></a:p><a:p><a:r><a:t>Agents and Bots in one Hub</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld>
</p:sld>`,
	})
	pptx, err := svc.ReadFilePreview(ctx, root, "deck.pptx")
	if err != nil || pptx.Kind != domain.FilePreviewSlides || len(pptx.Slides) != 1 ||
		pptx.Slides[0].Title != "AgentHub Vision" {
		t.Fatalf("unexpected pptx preview: %+v err=%v", pptx, err)
	}

	// Extensibility: custom previewer plug-in overrides without editing core.
	if err := os.WriteFile(filepath.Join(root, "idea.note"), []byte("raw"), 0600); err != nil {
		t.Fatal(err)
	}
	svc.PreviewRegistry().Register(customNotePreviewer{})
	custom, err := svc.ReadFilePreview(ctx, root, "idea.note")
	if err != nil || custom.Kind != domain.FilePreviewDocument || custom.Text != "CUSTOM_RENDERED" {
		t.Fatalf("custom previewer failed: %+v err=%v", custom, err)
	}
}

func TestAttachmentsStayIsolatedOutsideWorkspace(t *testing.T) {
	ctx := t.Context()
	userWorkspace := t.TempDir()
	attachRoot := filepath.Join(t.TempDir(), "attachments")
	svc := New(Config{AttachmentRoot: attachRoot})

	if _, err := svc.SaveAttachment(ctx, "thread-1", "empty.png", nil); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("expected INVALID_REQUEST for empty upload, got %v", err)
	}

	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-image")
	att, err := svc.SaveAttachment(ctx, "thread-1", "../../Screenshot (1).png", pngBytes)
	if err != nil {
		t.Fatalf("save attachment: %v", err)
	}
	// Stored strictly under engine's attachment root, never inside userWorkspace.
	// Canonicalize temp roots so Windows 8.3 short paths (RUNNER~1) and macOS /var symlinks match EvalSymlinks output.
	canonWorkspace := userWorkspace
	if eval, evalErr := filepath.EvalSymlinks(userWorkspace); evalErr == nil {
		canonWorkspace = eval
	}
	canonAttachRoot := attachRoot
	if eval, evalErr := filepath.EvalSymlinks(attachRoot); evalErr == nil {
		canonAttachRoot = eval
	}
	if strings.HasPrefix(att.Path, canonWorkspace) || !strings.HasPrefix(att.Path, canonAttachRoot) {
		t.Fatalf("attachment path must stay outside user workspace: path=%s attachRoot=%s", att.Path, canonAttachRoot)
	}
	entries, err := os.ReadDir(userWorkspace)
	if err != nil || len(entries) != 0 {
		t.Fatalf("user workspace must stay completely untouched, got %d entries", len(entries))
	}
	abs, mime, size, err := svc.OpenAttachment(ctx, "thread-1", att.StorageName)
	if err != nil || abs != att.Path || mime != "image/png" || size != int64(len(pngBytes)) {
		t.Fatalf("OpenAttachment mismatch: abs=%s mime=%s size=%d err=%v", abs, mime, size, err)
	}
	// Traversal on OpenAttachment rejected.
	if _, _, _, err := svc.OpenAttachment(ctx, "thread-1", "../escape.png"); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("expected INVALID_REQUEST on traversal storage name, got %v", err)
	}
}

func TestListFilesPlainFolder(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"README.md", "docs/plan.md", "node_modules/pkg/index.js"} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("ok"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	svc := New(Config{})
	res, err := svc.ListFiles(t.Context(), root, "plan", 20)
	if err != nil || !slices.Equal(res.Files, []string{"docs/plan.md"}) {
		t.Fatalf("unexpected ListFiles result: %+v err=%v", res, err)
	}
	all, err := svc.ListFiles(t.Context(), root, "", 20)
	if err != nil || slices.Contains(all.Files, "node_modules/pkg/index.js") {
		t.Fatalf("node_modules should be ignored, got %+v err=%v", all, err)
	}
}
