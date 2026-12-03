package handlers

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	lingo "github.com/Zapharaos/lingo"
	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/purchases/mocks"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"golang.org/x/text/language"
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

	t.Run("csv default separator, decimal and fallback labels", func(t *testing.T) {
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
		if len(records[0]) != len(purchaseColumns) {
			t.Fatalf("header has %d columns, want %d", len(records[0]), len(purchaseColumns))
		}
		// No localizer registered in tests: English fallback labels are used.
		if records[0][0] != "Purchase date" {
			t.Fatalf("header[0] = %q, want English fallback", records[0][0])
		}
		if got := records[1][11]; got != "12.34" { // price, dot decimal
			t.Fatalf("price = %q, want 12.34", got)
		}
		if got := records[1][4]; got != "Nike" { // brand resolved by name
			t.Fatalf("brand = %q, want Nike", got)
		}
	})

	t.Run("french locale switches to semicolon and comma decimal", func(t *testing.T) {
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
		if got := records[1][11]; got != "12,34" {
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
		if got := records[1][11]; got != "12.34" {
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
		if len(records[0]) != len(itemColumns) {
			t.Fatalf("header has %d columns, want %d", len(records[0]), len(itemColumns))
		}
		if records[0][10] != "Item" { // English fallback label for the item column
			t.Fatalf("items header[10] = %q, want Item", records[0][10])
		}
		// item label, quantity, line total (2 * 6.17 = 12.34).
		if records[1][10] != "Air Max" || records[1][11] != "2" || records[1][14] != "12.34" {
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

	t.Run("localized labels from the translation catalogue", func(t *testing.T) {
		// Load the real translation files shipped in config/translations so this
		// test doubles as a smoke test of the catalogue itself.
		svc, err := lingo.NewI18n(language.English, "../../config/translations", "messages")
		if err != nil {
			t.Fatalf("cannot load translations: %v", err)
		}
		defer lingo.SetLocalizerService(svc)() // register + restore previous

		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rows, names := sampleExportData()
		mock.EXPECT().ListForExport(userID, gomock.Any()).Return(rows, names, nil).Times(2)

		// French labels.
		recFR := httptest.NewRecorder()
		ExportPurchases(recFR, exportRequest(userID, "format=csv&sep=,&lang=fr", ""))
		fr := readCSV(t, recFR, ',')
		if fr[0][0] != "Date d'achat" {
			t.Fatalf("fr header[0] = %q, want \"Date d'achat\"", fr[0][0])
		}

		// English labels.
		recEN := httptest.NewRecorder()
		ExportPurchases(recEN, exportRequest(userID, "format=csv&lang=en", ""))
		en := readCSV(t, recEN, ',')
		if en[0][0] != "Purchase date" {
			t.Fatalf("en header[0] = %q, want \"Purchase date\"", en[0][0])
		}
	})

	t.Run("selected columns, in the requested order", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rows, names := sampleExportData()
		mock.EXPECT().ListForExport(userID, gomock.Any()).Return(rows, names, nil)

		rec := httptest.NewRecorder()
		ExportPurchases(rec, exportRequest(userID, "format=csv&columns=price,label,kind", ""))
		records := readCSV(t, rec, ',')
		if len(records[0]) != 3 || records[0][0] != "Price" || records[0][1] != "Label" || records[0][2] != "Type" {
			t.Fatalf("header = %v", records[0])
		}
		if records[1][0] != "12.34" || records[1][1] != "Sneakers" || records[1][2] != "Purchase" {
			t.Fatalf("row = %v", records[1])
		}
	})

	t.Run("unknown column is rejected", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rec := httptest.NewRecorder()
		ExportPurchases(rec, exportRequest(userID, "columns=label,bogus", ""))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("html export", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := mocks.NewMockRepository(ctrl)
		defer purchases.ReplaceGlobals(mock)()

		rows, names := sampleExportData()
		mock.EXPECT().ListForExport(userID, gomock.Any()).Return(rows, names, nil)

		rec := httptest.NewRecorder()
		ExportPurchases(rec, exportRequest(userID, "format=html", ""))
		body := rec.Body.String()
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || !strings.Contains(body, "<table") || !strings.Contains(body, "Sneakers") {
			t.Fatalf("unexpected html export: %s %q", rec.Header().Get("Content-Type"), body[:min(len(body), 200)])
		}
	})
}

func TestListExportColumns(t *testing.T) {
	rec := httptest.NewRecorder()
	ListExportColumns(rec, exportRequest(uuid.New(), "", ""))
	var got ExportColumns
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Purchases) != len(purchaseColumns) || len(got.Items) != len(itemColumns) || got.Purchases[0].Key != "purchasedAt" {
		t.Fatalf("columns = %+v", got)
	}
}
