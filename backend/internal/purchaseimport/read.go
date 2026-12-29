// Package purchaseimport turns a spreadsheet (CSV or XLSX) into purchases: it
// reads the file, maps its columns to purchase fields (by field key or by the
// localized labels the export writes, so an export can be re-imported as is),
// parses and validates every row, flags duplicates of existing purchases and,
// unless it is a dry run, creates the valid rows — resolving brand / platform /
// broker / payment-method names in the shared catalog and category / tag names
// in the user's own references (find-or-create).
package purchaseimport

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Limits protecting the server from oversized uploads.
const (
	MaxFileBytes = 5 << 20 // 5 MB
	MaxRows      = 2000
	// maxUnzippedBytes is far above MaxRows full rows: a small XLSX can unzip to gigabytes.
	maxUnzippedBytes = 32 << 20
)

// xlsxSlots bounds the spreadsheets read at the same time: each one takes several times its
// unzipped size in memory.
var xlsxSlots = make(chan struct{}, 2)

var (
	// ErrUnsupportedFormat is returned for anything that is neither CSV nor XLSX.
	ErrUnsupportedFormat = errors.New("import-unsupported-format")
	// ErrEmptyFile is returned when the file has no header row.
	ErrEmptyFile = errors.New("import-empty-file")
	// ErrTooManyRows is returned when the file exceeds MaxRows data rows.
	ErrTooManyRows = errors.New("import-too-many-rows")
	// ErrNotUTF8 is returned for a CSV that is not valid UTF-8 (e.g. Windows-1252).
	ErrNotUTF8 = errors.New("import-not-utf8")
)

// Sheet is the raw content of an uploaded file: the header row and the data rows,
// every cell as text.
type Sheet struct {
	Headers []string
	Rows    [][]string
}

// Read parses an uploaded file. The format is taken from the file name extension
// (.csv / .xlsx); for CSV the separator (',', ';' or tab) is sniffed from the
// header line and a UTF-8 BOM is tolerated. An XLSX waits for its turn until ctx ends.
func Read(ctx context.Context, data []byte, fileName string) (Sheet, error) {
	name := strings.ToLower(fileName)
	switch {
	case strings.HasSuffix(name, ".xlsx"):
		select {
		case xlsxSlots <- struct{}{}:
			defer func() { <-xlsxSlots }()
			return readXLSX(data)
		case <-ctx.Done():
			return Sheet{}, ctx.Err()
		}
	case strings.HasSuffix(name, ".csv"), strings.HasSuffix(name, ".txt"):
		return readCSV(data)
	default:
		return Sheet{}, ErrUnsupportedFormat
	}
}

func readCSV(data []byte) (Sheet, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		return Sheet{}, ErrNotUTF8
	}
	firstLine := data
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		firstLine = data[:i]
	}

	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = sniffSeparator(string(firstLine))
	r.FieldsPerRecord = -1 // tolerate ragged rows; missing cells read as empty
	r.LazyQuotes = true

	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Sheet{}, err
		}
		rows = append(rows, rec)
	}
	return toSheet(rows)
}

// sniffSeparator picks the most frequent candidate separator of the header line.
func sniffSeparator(header string) rune {
	best, bestCount := ',', -1
	for _, c := range []rune{';', ',', '\t'} {
		if n := strings.Count(header, string(c)); n > bestCount {
			best, bestCount = c, n
		}
	}
	return best
}

func readXLSX(data []byte) (Sheet, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: maxUnzippedBytes})
	if err != nil {
		return Sheet{}, ErrUnsupportedFormat
	}
	defer f.Close() //nolint:errcheck

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return Sheet{}, ErrEmptyFile
	}
	// Raw values: dates come back as Excel serial numbers and amounts unformatted,
	// which the field parsers understand, instead of locale-formatted strings.
	rows, err := f.GetRows(sheets[0], excelize.Options{RawCellValue: true})
	if err != nil {
		return Sheet{}, err
	}
	return toSheet(rows)
}

// toSheet splits the header off, drops fully blank rows and enforces MaxRows.
func toSheet(rows [][]string) (Sheet, error) {
	if len(rows) == 0 {
		return Sheet{}, ErrEmptyFile
	}
	s := Sheet{Headers: rows[0]}
	for _, row := range rows[1:] {
		if isBlank(row) {
			continue
		}
		s.Rows = append(s.Rows, row)
	}
	if len(s.Rows) > MaxRows {
		return Sheet{}, ErrTooManyRows
	}
	return s, nil
}

func isBlank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}
