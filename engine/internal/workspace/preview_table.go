package workspace

import (
	"context"
	"encoding/csv"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const (
	maxTableRows = 250
	maxTableCols = 40
)

type delimitedTablePreviewer struct{}

func (delimitedTablePreviewer) Match(ext string) bool {
	return ext == ".csv" || ext == ".tsv"
}

func (delimitedTablePreviewer) Preview(_ context.Context, absPath string, base domain.WorkspaceFilePreview) (domain.WorkspaceFilePreview, bool, error) {
	sep := ','
	if strings.EqualFold(filepath.Ext(absPath), ".tsv") {
		sep = '\t'
	}
	sheet, truncated, err := parseDelimitedTable(absPath, filepath.Base(base.Path), sep)
	if err != nil {
		return domain.WorkspaceFilePreview{}, false, nil
	}
	base.Kind = domain.FilePreviewTable
	base.Sheets = []domain.SpreadsheetSheet{sheet}
	base.Truncated = truncated
	return base, true, nil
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
