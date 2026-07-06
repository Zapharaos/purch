package handlers

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/purchases/mocks"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
)

// exportRequest builds a GET /export request for the given user with the provided
// raw query string and optional Accept-Language header.
func exportRequest(userID uuid.UUID, rawQuery, acceptLanguage string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/purchases/export?"+rawQuery, nil)
	if acceptLanguage != "" {
		req.Header.Set("Accept-Language", acceptLanguage)
	}
	ctx := context.WithValue(req.Context(), app.ContextKeyUser,
		users.UserWithRoles{User: users.User{ID: userID}})
	return req.WithContext(ctx)
}

// sampleExportData returns one fully-populated purchase (with a brand name, one
// item and one tag) for the export handler tests.
func sampleExportData() ([]purchases.PurchaseWithRelations, map[uuid.UUID]string) {
	brandID := uuid.New()
	p := purchases.PurchaseWithRelations{
		Purchase: purchases.Purchase{
			ID:          uuid.New(),
			Label:       "Sneakers",
			BrandID:     &brandID,
			Currency:    "EUR",
			PriceCents:  1234,
			Status:      purchases.StatusClosed,
			PurchasedAt: utils.NewDate(2026, 1, 15),
		},
		Items: []purchases.PurchaseItem{
			{Label: "Air Max", Quantity: 2, UnitPriceCents: 617},
		},
		Tags: []purchases.Reference{{Name: "running"}},
	}
	return []purchases.PurchaseWithRelations{p}, map[uuid.UUID]string{brandID: "Nike"}
}

// readCSV parses the recorder body as CSV using the given separator.
func readCSV(t *testing.T, rec *httptest.ResponseRecorder, sep rune) [][]string {
	t.Helper()
	r := csv.NewReader(rec.Body)
	r.Comma = sep
	records, err := r.ReadAll()
	if err != nil {
		t.Fatalf("cannot parse CSV body: %v", err)
	}
	return records
}

func TestExportPurchases(t *testing.T) {
	userID := uuid.New()

	t.Run("csv default separator and decimal", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rows, names := sampleExportData()
		mock.EXPECT().ListForExport(userID, gomock.Any()).Return(rows, names, nil)

		rec := httptest.NewRecorder()
		ExportPurchases(rec, exportRequest(userID, "format=csv", ""))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
			t.Fatalf("content-type = %q", ct)
		}
		records := readCSV(t, rec, ',')
		if len(records) != 2 {
			t.Fatalf("expected header + 1 row, got %d rows", len(records))
		}
		if records[0][0] != "Date d'achat" || records[0][1] != "Libellé" {
			t.Fatalf("unexpected header: %v", records[0])
		}
		// price column (index 10) uses a dot decimal.
		if got := records[1][10]; got != "12.34" {
			t.Fatalf("price = %q, want 12.34", got)
		}
		if got := records[1][3]; got != "Nike" { // brand resolved by name
			t.Fatalf("brand = %q, want Nike", got)
		}
	})

	t.Run("csv french locale switches to semicolon and comma decimal", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rows, names := sampleExportData()
		mock.EXPECT().ListForExport(userID, gomock.Any()).Return(rows, names, nil)

		rec := httptest.NewRecorder()
		ExportPurchases(rec, exportRequest(userID, "format=csv", "fr-FR,fr;q=0.9"))

		records := readCSV(t, rec, ';')
		if len(records) != 2 {
			t.Fatalf("expected header + 1 row, got %d rows", len(records))
		}
		if got := records[1][10]; got != "12,34" {
			t.Fatalf("price = %q, want 12,34", got)
		}
	})

	t.Run("explicit sep override wins over locale", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rows, names := sampleExportData()
		mock.EXPECT().ListForExport(userID, gomock.Any()).Return(rows, names, nil)

		rec := httptest.NewRecorder()
		// French locale would default to ';', but the explicit override forces ','.
		ExportPurchases(rec, exportRequest(userID, "format=csv&sep=,", "fr-FR"))

		records := readCSV(t, rec, ',')
		if got := records[1][10]; got != "12.34" {
			t.Fatalf("price = %q, want 12.34 (dot decimal with comma sep)", got)
		}
	})

	t.Run("items mode expands one row per item", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rows, names := sampleExportData()
		mock.EXPECT().ListForExport(userID, gomock.Any()).Return(rows, names, nil)

		rec := httptest.NewRecorder()
		ExportPurchases(rec, exportRequest(userID, "format=csv&mode=items", ""))

		records := readCSV(t, rec, ',')
		if len(records) != 2 { // header + 1 item
			t.Fatalf("expected header + 1 item row, got %d rows", len(records))
		}
		if records[0][9] != "Article" {
			t.Fatalf("unexpected items header: %v", records[0])
		}
		// item label, quantity, line total (2 * 6.17 = 12.34).
		if records[1][9] != "Air Max" || records[1][10] != "2" || records[1][13] != "12.34" {
			t.Fatalf("unexpected item row: %v", records[1])
		}
	})

	t.Run("invalid mode is rejected", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rec := httptest.NewRecorder()
		ExportPurchases(rec, exportRequest(userID, "mode=bogus", ""))

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})
}
