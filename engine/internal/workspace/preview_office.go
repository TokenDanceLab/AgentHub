package workspace

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const (
	maxOfficeXMLEntry    = 8 << 20
	maxSpreadsheetSheets = 12
	maxSlidesPreview     = 60
)

type docxPreviewer struct{}

func (docxPreviewer) Match(ext string) bool { return ext == ".docx" }

func (docxPreviewer) Preview(_ context.Context, absPath string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, bool, error) {
	md, truncated, err := parseDocxPreview(absPath)
	if err != nil {
		base.Kind = domain.FilePreviewBinary
		return base, true, nil
	}
	base.Kind = domain.FilePreviewDocument
	base.Text = md
	base.Truncated = truncated
	return base, true, nil
}

type xlsxPreviewer struct{}

func (xlsxPreviewer) Match(ext string) bool { return ext == ".xlsx" }

func (xlsxPreviewer) Preview(_ context.Context, absPath string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, bool, error) {
	sheets, truncated, err := parseXlsxPreview(absPath)
	if err != nil || len(sheets) == 0 {
		base.Kind = domain.FilePreviewBinary
		return base, true, nil
	}
	base.Kind = domain.FilePreviewTable
	base.Sheets = sheets
	base.Truncated = truncated
	return base, true, nil
}

type pptxPreviewer struct{}

func (pptxPreviewer) Match(ext string) bool { return ext == ".pptx" }

func (pptxPreviewer) Preview(_ context.Context, absPath string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, bool, error) {
	slides, truncated, err := parsePptxPreview(absPath)
	if err != nil || len(slides) == 0 {
		base.Kind = domain.FilePreviewBinary
		return base, true, nil
	}
	base.Kind = domain.FilePreviewSlides
	base.Slides = slides
	base.Truncated = truncated
	return base, true, nil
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
