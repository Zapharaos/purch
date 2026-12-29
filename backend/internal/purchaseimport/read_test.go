package purchaseimport

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func workbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close() //nolint:errcheck
	for cell, value := range map[string]string{"A1": "label", "A2": "Lamp"} {
		if err := f.SetCellValue("Sheet1", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadXLSX(t *testing.T) {
	s, err := Read(t.Context(), workbook(t), "purchases.xlsx")
	if err != nil || len(s.Rows) != 1 || s.Rows[0][0] != "Lamp" {
		t.Fatalf("%+v %v", s, err)
	}
}

// A few kilobytes must not unzip to gigabytes.
func TestReadXLSXRefusesABomb(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(make([]byte, maxUnzippedBytes+1)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(t.Context(), buf.Bytes(), "bomb.xlsx"); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("%d bytes: %v", buf.Len(), err)
	}
}

func TestReadXLSXWaitsForItsTurn(t *testing.T) {
	for range cap(xlsxSlots) {
		xlsxSlots <- struct{}{}
		defer func() { <-xlsxSlots }()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := Read(ctx, workbook(t), "purchases.xlsx"); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}
