package gitadapter

import (
	"archive/zip"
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

func TestReadFilePreviewDocumentsPDFAndSecurity(t *testing.T) {
	root := t.TempDir()
	adapter := New(AdapterConfig{Allowlist: []string{root}})
	ctx := t.Context()

	// 1. Path traversal must be rejected.
	if _, err := adapter.ReadFilePreview(ctx, root, "../outside.txt"); !domain.HasCode(err, domain.ErrCodePathDenied) {
		t.Fatalf("expected PATH_DENIED for traversal, got %v", err)
	}

	// 2. Markdown & PDF metadata.
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("# Plan\n\nShip ADE"), 0600); err != nil {
		t.Fatal(err)
	}
	md, err := adapter.ReadFilePreview(ctx, root, "notes.md")
	if err != nil || md.Kind != domain.FilePreviewMarkdown || !strings.Contains(md.Text, "Ship ADE") {
		t.Fatalf("unexpected markdown preview: %+v err=%v", md, err)
	}

	if err := os.WriteFile(filepath.Join(root, "spec.pdf"), []byte("%PDF-1.4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pdf, err := adapter.ReadFilePreview(ctx, root, "spec.pdf")
	if err != nil || pdf.Kind != domain.FilePreviewPDF || pdf.MimeType != "application/pdf" {
		t.Fatalf("unexpected pdf preview: %+v err=%v", pdf, err)
	}

	// 3. Word .docx preview.
	writeZipFixture(t, filepath.Join(root, "report.docx"), map[string]string{
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Quarterly Report</w:t></w:r></w:p>
    <w:p><w:r><w:t>Revenue grew 42%.</w:t></w:r></w:p>
  </w:body>
</w:document>`,
	})
	docx, err := adapter.ReadFilePreview(ctx, root, "report.docx")
	if err != nil || docx.Kind != domain.FilePreviewDocument || !strings.Contains(docx.Text, "# Quarterly Report") || !strings.Contains(docx.Text, "Revenue grew 42%.") {
		t.Fatalf("unexpected docx preview: %+v err=%v", docx, err)
	}

	// 4. Excel .xlsx preview.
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
	xlsx, err := adapter.ReadFilePreview(ctx, root, "budget.xlsx")
	if err != nil || xlsx.Kind != domain.FilePreviewTable || len(xlsx.Sheets) != 1 || xlsx.Sheets[0].Name != "Q1" ||
		len(xlsx.Sheets[0].Rows) != 2 || !slices.Equal(xlsx.Sheets[0].Rows[1], []string{"GPU", "1200"}) {
		t.Fatalf("unexpected xlsx preview: %+v err=%v", xlsx, err)
	}

	// 5. PowerPoint .pptx preview.
	writeZipFixture(t, filepath.Join(root, "deck.pptx"), map[string]string{
		"ppt/slides/slide1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>AgentHub Vision</a:t></a:r></a:p><a:p><a:r><a:t>Code and knowledge work in one ADE</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld>
</p:sld>`,
	})
	pptx, err := adapter.ReadFilePreview(ctx, root, "deck.pptx")
	if err != nil || pptx.Kind != domain.FilePreviewSlides || len(pptx.Slides) != 1 ||
		pptx.Slides[0].Title != "AgentHub Vision" || !slices.Equal(pptx.Slides[0].Lines, []string{"Code and knowledge work in one ADE"}) {
		t.Fatalf("unexpected pptx preview: %+v err=%v", pptx, err)
	}

	// 6. Interactive HTML preview.
	htmlDoc := "<!doctype html><html><body><canvas id=\"c\"></canvas></body></html>"
	if err := os.WriteFile(filepath.Join(root, "chart.html"), []byte(htmlDoc), 0600); err != nil {
		t.Fatal(err)
	}
	htmlPrev, err := adapter.ReadFilePreview(ctx, root, "chart.html")
	if err != nil || htmlPrev.Kind != domain.FilePreviewHTML || htmlPrev.Language != "html" ||
		htmlPrev.MimeType != "text/html; charset=utf-8" || !strings.Contains(htmlPrev.Text, "<canvas") {
		t.Fatalf("unexpected html preview: %+v err=%v", htmlPrev, err)
	}
}

func TestSaveAttachmentSanitizesAndExcludesInGit(t *testing.T) {
	ctx := t.Context()
	repo := t.TempDir()
	adapter := New(AdapterConfig{Allowlist: []string{repo}})
	if _, err := adapter.InitGit(ctx, repo); err != nil {
		t.Fatalf("init git: %v", err)
	}

	// Empty upload rejected.
	if _, err := adapter.SaveAttachment(ctx, repo, "empty.png", nil); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("expected INVALID_REQUEST for empty upload, got %v", err)
	}

	// Traversal filename must be flattened safely inside .agenthub/attachments/.
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-image-payload")
	att, err := adapter.SaveAttachment(ctx, repo, "../../My Screenshot (1).png", pngBytes)
	if err != nil {
		t.Fatalf("save attachment: %v", err)
	}
	if !strings.HasPrefix(att.Path, ".agenthub/attachments/") || strings.Contains(att.Path, "..") {
		t.Fatalf("unsafe attachment path: %+v", att)
	}
	if att.MimeType != "image/png" || att.Size != int64(len(pngBytes)) {
		t.Fatalf("unexpected attachment metadata: %+v", att)
	}
	saved, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(att.Path)))
	if err != nil || string(saved) != string(pngBytes) {
		t.Fatalf("saved bytes mismatch: err=%v len=%d", err, len(saved))
	}

	// Must not pollute git status or create/modify tracked .gitignore.
	if _, err := os.Stat(filepath.Join(repo, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("SaveAttachment must not create .gitignore")
	}
	statusOut, err := command(ctx, repo, "status", "--porcelain").Output()
	if err != nil {
		t.Fatalf("git status: %v", err)
	}
	if strings.TrimSpace(string(statusOut)) != "" {
		t.Fatalf("expected clean git status after attachment upload, got %q", string(statusOut))
	}
}
