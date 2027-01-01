package gitadapter

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
)

const (
	maxRawFileBytes      = 32 << 20 // 32 MiB for PDF / Office / Image
	maxTextPreviewBytes  = 512 << 10
	maxOfficeXMLEntry    = 8 << 20
	maxTableRows         = 250
	maxTableCols         = 40
	maxSpreadsheetSheets = 12
	maxSlidesPreview     = 60
)

func (a *Adapter) OpenWorkspaceFile(_ context.Context, workspacePath, relPath string) (string, string, int64, error) {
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

func (a *Adapter) ReadFilePreview(ctx context.Context, workspacePath, relPath string) (domain.WorkspaceFilePreview, error) {
	abs, mimeType, size, err := a.OpenWorkspaceFile(ctx, workspacePath, relPath)
	if err != nil {
		return domain.WorkspaceFilePreview{}, err
	}
	normRel, _ := filepath.Rel(workspacePath, abs)
	cleanRel := filepath.ToSlash(normRel)
	ext := strings.ToLower(filepath.Ext(abs))

	base := domain.WorkspaceFilePreview{
		Path:     cleanRel,
		MimeType: mimeType,
		Size:     size,
	}

	switch ext {
	case ".pdf":
		base.Kind = domain.FilePreviewPDF
		return base, nil
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".svg":
		base.Kind = domain.FilePreviewImage
		return base, nil
	case ".docx":
		md, truncated, parseErr := parseDocxPreview(abs)
		if parseErr != nil {
			base.Kind = domain.FilePreviewBinary
			return base, nil
		}
		base.Kind = domain.FilePreviewDocument
		base.Text = md
		base.Truncated = truncated
		return base, nil
	case ".xlsx":
		sheets, truncated, parseErr := parseXlsxPreview(abs)
		if parseErr != nil || len(sheets) == 0 {
			base.Kind = domain.FilePreviewBinary
			return base, nil
		}
		base.Kind = domain.FilePreviewTable
		base.Sheets = sheets
		base.Truncated = truncated
		return base, nil
	case ".pptx":
		slides, truncated, parseErr := parsePptxPreview(abs)
		if parseErr != nil || len(slides) == 0 {
			base.Kind = domain.FilePreviewBinary
			return base, nil
		}
		base.Kind = domain.FilePreviewSlides
		base.Slides = slides
		base.Truncated = truncated
		return base, nil
	case ".csv", ".tsv":
		sep := ','
		if ext == ".tsv" {
			sep = '\t'
		}
		sheet, truncated, parseErr := parseDelimitedTable(abs, filepath.Base(cleanRel), sep)
		if parseErr == nil {
			base.Kind = domain.FilePreviewTable
			base.Sheets = []domain.SpreadsheetSheet{sheet}
			base.Truncated = truncated
			return base, nil
		}
	}

	// Text / Markdown / Code fallback with null-byte binary sniffing.
	f, err := os.Open(abs) // #nosec G304 -- resolved strictly inside authorized workspace via pathguard.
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
	text := strings.ToValidUTF8(string(buf), "\uFFFD")
	base.Text = text
	base.Truncated = truncated
	if ext == ".md" || ext == ".mdx" || ext == ".markdown" {
		base.Kind = domain.FilePreviewMarkdown
		return base, nil
	}
	if ext == ".html" || ext == ".htm" {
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
	case ".html", ".xml", ".xhtml":
		return "html"
	case ".c", ".h", ".cpp", ".hpp", ".java", ".kt", ".swift", ".rb", ".php":
		return strings.TrimPrefix(ext, ".")
	default:
		return ""
	}
}

func readZipEntry(zr *zip.ReadCloser, name string) ([]byte, bool) {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, false
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, maxOfficeXMLEntry+1))
		_ = rc.Close()
		if readErr != nil || len(data) > maxOfficeXMLEntry {
			return nil, false
		}
		return data, true
	}
	return nil, false
}

func parseDelimitedTable(absPath, name string, sep rune) (domain.SpreadsheetSheet, bool, error) {
	f, err := os.Open(absPath) // #nosec G304 -- resolved strictly inside authorized workspace.
	if err != nil {
		return domain.SpreadsheetSheet{}, false, err
	}
	defer func() { _ = f.Close() }()

	r := csv.NewReader(io.LimitReader(f, maxTextPreviewBytes))
	r.Comma = sep
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	var rows [][]string
	truncated := false
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(rows) > 0 {
				truncated = true
				break
			}
			return domain.SpreadsheetSheet{}, false, err
		}
		if len(rows) >= maxTableRows {
			truncated = true
			break
		}
		if len(rec) > maxTableCols {
			rec = rec[:maxTableCols]
			truncated = true
		}
		rows = append(rows, rec)
	}
	return domain.SpreadsheetSheet{Name: name, Rows: rows, Truncated: truncated}, truncated, nil
}

// --- OOXML Word (.docx) ---

func parseDocxPreview(absPath string) (string, bool, error) {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = zr.Close() }()

	raw, ok := readZipEntry(zr, "word/document.xml")
	if !ok {
		return "", false, io.ErrUnexpectedEOF
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out strings.Builder
	var para strings.Builder
	var tableRows [][]string
	var curRow []string
	inTable := false
	inCell := false
	headingLevel := 0
	isList := false
	truncated := false

	flushPara := func() {
		text := strings.TrimSpace(para.String())
		para.Reset()
		if text == "" {
			headingLevel = 0
			isList = false
			return
		}
		if inCell {
			if len(curRow) > 0 && curRow[len(curRow)-1] != "" {
				curRow[len(curRow)-1] += " " + text
			} else if len(curRow) > 0 {
				curRow[len(curRow)-1] = text
			}
			headingLevel = 0
			isList = false
			return
		}
		if out.Len() > maxTextPreviewBytes {
			truncated = true
			return
		}
		if headingLevel > 0 && headingLevel <= 6 {
			out.WriteString(strings.Repeat("#", headingLevel) + " " + text + "\n\n")
		} else if isList {
			out.WriteString("- " + text + "\n")
		} else {
			out.WriteString(text + "\n\n")
		}
		headingLevel = 0
		isList = false
	}

	flushTable := func() {
		if len(tableRows) == 0 || out.Len() > maxTextPreviewBytes {
			tableRows = nil
			return
		}
		cols := 0
		for _, r := range tableRows {
			if len(r) > cols {
				cols = len(r)
			}
		}
		if cols == 0 {
			tableRows = nil
			return
		}
		for idx, r := range tableRows {
			out.WriteString("|")
			for c := 0; c < cols; c++ {
				cell := ""
				if c < len(r) {
					cell = strings.ReplaceAll(strings.TrimSpace(r[c]), "|", "\\|")
				}
				out.WriteString(" " + cell + " |")
			}
			out.WriteString("\n")
			if idx == 0 {
				out.WriteString("|")
				for c := 0; c < cols; c++ {
					out.WriteString(" --- |")
				}
				out.WriteString("\n")
			}
		}
		out.WriteString("\n")
		tableRows = nil
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "tbl":
				inTable = true
				tableRows = nil
			case "tr":
				if inTable {
					curRow = nil
				}
			case "tc":
				if inTable {
					inCell = true
					curRow = append(curRow, "")
				}
			case "pStyle":
				for _, attr := range el.Attr {
					if attr.Name.Local == "val" {
						val := strings.ToLower(attr.Value)
						if strings.HasPrefix(val, "heading") {
							if n, err := strconv.Atoi(strings.TrimPrefix(val, "heading")); err == nil && n >= 1 && n <= 6 {
								headingLevel = n
							}
						} else if val == "title" {
							headingLevel = 1
						} else if val == "subtitle" {
							headingLevel = 2
						}
					}
				}
			case "numPr":
				isList = true
			case "tab":
				para.WriteString("\t")
			case "br":
				para.WriteString("\n")
			case "t":
				var txt string
				if dec.DecodeElement(&txt, &el) == nil {
					para.WriteString(txt)
				}
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "p":
				flushPara()
			case "tc":
				inCell = false
			case "tr":
				if inTable && len(curRow) > 0 {
					tableRows = append(tableRows, curRow)
					curRow = nil
				}
			case "tbl":
				flushTable()
				inTable = false
			}
		}
	}
	return strings.TrimSpace(out.String()), truncated, nil
}

// --- OOXML Excel (.xlsx) ---

var reCellCol = regexp.MustCompile(`^([A-Za-z]+)`)

func colLettersToIndex(letters string) int {
	n := 0
	for _, ch := range strings.ToUpper(letters) {
		if ch < 'A' || ch > 'Z' {
			return -1
		}
		n = n*26 + int(ch-'A'+1)
	}
	return n - 1
}

func parseXlsxSharedStrings(raw []byte) []string {
	var sst struct {
		Items []struct {
			T string `xml:"t"`
			R []struct {
				T string `xml:"t"`
			} `xml:"r"`
		} `xml:"si"`
	}
	if xml.Unmarshal(raw, &sst) != nil {
		return nil
	}
	out := make([]string, 0, len(sst.Items))
	for _, si := range sst.Items {
		if len(si.R) > 0 {
			var b strings.Builder
			for _, run := range si.R {
				b.WriteString(run.T)
			}
			out = append(out, b.String())
		} else {
			out = append(out, si.T)
		}
	}
	return out
}

func parseXlsxPreview(absPath string) ([]domain.SpreadsheetSheet, bool, error) {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = zr.Close() }()

	var shared []string
	if sstRaw, ok := readZipEntry(zr, "xl/sharedStrings.xml"); ok {
		shared = parseXlsxSharedStrings(sstRaw)
	}

	// Resolve sheet names and target paths from workbook.xml + workbook.xml.rels.
	type sheetEntry struct {
		name   string
		target string
	}
	var entries []sheetEntry
	rels := map[string]string{}
	if relRaw, ok := readZipEntry(zr, "xl/_rels/workbook.xml.rels"); ok {
		var parsed struct {
			Rels []struct {
				ID     string `xml:"Id,attr"`
				Target string `xml:"Target,attr"`
			} `xml:"Relationship"`
		}
		if xml.Unmarshal(relRaw, &parsed) == nil {
			for _, r := range parsed.Rels {
				t := strings.TrimPrefix(filepath.ToSlash(r.Target), "/")
				if !strings.HasPrefix(t, "xl/") {
					t = "xl/" + t
				}
				rels[r.ID] = t
			}
		}
	}
	if wbRaw, ok := readZipEntry(zr, "xl/workbook.xml"); ok {
		var wb struct {
			Sheets []struct {
				Name string `xml:"name,attr"`
				RID  string `xml:"id,attr"`
			} `xml:"sheets>sheet"`
		}
		if xml.Unmarshal(wbRaw, &wb) == nil {
			for i, s := range wb.Sheets {
				target := rels[s.RID]
				if target == "" {
					target = "xl/worksheets/sheet" + strconv.Itoa(i+1) + ".xml"
				}
				entries = append(entries, sheetEntry{name: s.Name, target: target})
			}
		}
	}
	if len(entries) == 0 {
		for _, f := range zr.File {
			if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
				entries = append(entries, sheetEntry{
					name:   strings.TrimSuffix(filepath.Base(f.Name), ".xml"),
					target: f.Name,
				})
			}
		}
		slices.SortFunc(entries, func(a, b sheetEntry) int { return strings.Compare(a.target, b.target) })
	}

	truncatedAny := false
	if len(entries) > maxSpreadsheetSheets {
		entries = entries[:maxSpreadsheetSheets]
		truncatedAny = true
	}

	sheets := make([]domain.SpreadsheetSheet, 0, len(entries))
	for _, entry := range entries {
		raw, ok := readZipEntry(zr, entry.target)
		if !ok {
			continue
		}
		sheet := parseXlsxSheet(entry.name, raw, shared)
		if sheet.Truncated {
			truncatedAny = true
		}
		sheets = append(sheets, sheet)
	}
	return sheets, truncatedAny, nil
}

func parseXlsxSheet(name string, raw []byte, shared []string) domain.SpreadsheetSheet {
	var parsed struct {
		Rows []struct {
			Cells []struct {
				Ref    string `xml:"r,attr"`
				Type   string `xml:"t,attr"`
				Value  string `xml:"v"`
				Inline struct {
					T string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if xml.Unmarshal(raw, &parsed) != nil {
		return domain.SpreadsheetSheet{Name: name}
	}
	truncated := false
	rows := make([][]string, 0, min(len(parsed.Rows), maxTableRows))
	maxCol := 0
	for _, r := range parsed.Rows {
		if len(rows) >= maxTableRows {
			truncated = true
			break
		}
		var row []string
		for idx, c := range r.Cells {
			col := idx
			if m := reCellCol.FindStringSubmatch(c.Ref); len(m) == 2 {
				if parsedCol := colLettersToIndex(m[1]); parsedCol >= 0 {
					col = parsedCol
				}
			}
			if col >= maxTableCols {
				truncated = true
				continue
			}
			for len(row) <= col {
				row = append(row, "")
			}
			val := c.Value
			switch c.Type {
			case "s":
				if si, err := strconv.Atoi(strings.TrimSpace(c.Value)); err == nil && si >= 0 && si < len(shared) {
					val = shared[si]
				}
			case "inlineStr":
				val = c.Inline.T
			case "b":
				if c.Value == "1" {
					val = "TRUE"
				} else {
					val = "FALSE"
				}
			}
			row[col] = val
		}
		if len(row) > maxCol {
			maxCol = len(row)
		}
		rows = append(rows, row)
	}
	for i := range rows {
		for len(rows[i]) < maxCol {
			rows[i] = append(rows[i], "")
		}
	}
	return domain.SpreadsheetSheet{Name: name, Rows: rows, Truncated: truncated}
}

// --- OOXML PowerPoint (.pptx) ---

var reSlideNum = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

func parsePptxPreview(absPath string) ([]domain.SlidePreview, bool, error) {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = zr.Close() }()

	type slideFile struct {
		num  int
		name string
	}
	var found []slideFile
	for _, f := range zr.File {
		if m := reSlideNum.FindStringSubmatch(f.Name); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil {
				found = append(found, slideFile{num: n, name: f.Name})
			}
		}
	}
	slices.SortFunc(found, func(a, b slideFile) int { return a.num - b.num })

	truncated := false
	if len(found) > maxSlidesPreview {
		found = found[:maxSlidesPreview]
		truncated = true
	}

	slides := make([]domain.SlidePreview, 0, len(found))
	for _, sf := range found {
		raw, ok := readZipEntry(zr, sf.name)
		if !ok {
			continue
		}
		dec := xml.NewDecoder(bytes.NewReader(raw))
		var lines []string
		var para strings.Builder
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				break
			}
			switch el := tok.(type) {
			case xml.StartElement:
				if el.Name.Local == "t" {
					var txt string
					if dec.DecodeElement(&txt, &el) == nil {
						para.WriteString(txt)
					}
				}
			case xml.EndElement:
				if el.Name.Local == "p" {
					if s := strings.TrimSpace(para.String()); s != "" {
						lines = append(lines, s)
					}
					para.Reset()
				}
			}
		}
		slide := domain.SlidePreview{Number: sf.num}
		if len(lines) > 0 {
			slide.Title = lines[0]
			if len(lines) > 1 {
				slide.Lines = lines[1:]
			}
		}
		slides = append(slides, slide)
	}
	return slides, truncated, nil
}
