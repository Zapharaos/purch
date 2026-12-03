package mcp

import (
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// These tests are pure (no DB): they pin the field-by-field mapping of the
// agent-facing DTOs, including nil-pointer handling and date formatting.

func TestToPurchaseDTO(t *testing.T) {
	brandID := uuid.New()
	brokerID := uuid.New()
	categoryID := uuid.New()
	itemID := uuid.New()
	subID := uuid.New()
	refundedAt := time.Date(2026, 7, 10, 8, 30, 0, 0, time.UTC)
	created := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)

	// names resolves brand/broker; platform is nil (nil-pointer path) and the
	// category id is intentionally absent from names (unknown-id path).
	names := map[uuid.UUID]string{
		brandID:  "Apple",
		brokerID: "iGraal",
	}

	p := purchases.PurchaseWithRelations{
		Purchase: purchases.Purchase{
			ID:                  uuid.New(),
			Label:               "AirPods Pro",
			BrandID:             &brandID,
			PlatformID:          nil,
			BrokerID:            &brokerID,
			CategoryID:          &categoryID,
			Currency:            "EUR",
			PriceCents:          24900,
			RetailPriceCents:    27900,
			CashbackCents:       1200,
			RefundedCents:       0,
			ResaleProceedsCents: 20000,
			Status:              purchases.StatusPaid,
			CashbackStatus:      purchases.CashbackExpected,
			PurchasedAt:         utils.NewDate(2026, time.July, 3),
			ExpectedRefundAt:    utils.Date{}, // zero → ""
			RefundedAt:          &refundedAt,
			OrderNumber:         "AMZ-1",
			Link:                "https://example.test/x",
			Note:                "note",
			SubscriptionID:      &subID,
			FinalCostCents:      23700,
			MarginCents:         4200,
			RealizedMarginCents: -3700,
			CashbackRate:        4.82,
			ROI:                 17.72,
			RealizedROI:         -15.61,
			ModelTimes:          dbutils.ModelTimes{CreatedAt: created, UpdatedAt: created},
		},
		Items: []purchases.PurchaseItem{
			{ID: itemID, Label: "AirPods", Quantity: 1, UnitPriceCents: 24900, RetailUnitPriceCents: 27900},
		},
		Adjustments: []purchases.PurchaseAdjustment{
			{ID: uuid.New(), Type: purchases.AdjustmentShipping, Label: "ship", ItemID: &itemID},
		},
		Refunds: []purchases.PurchaseRefund{
			{ID: uuid.New(), AmountCents: 500, RefundedAt: utils.NewDate(2026, time.July, 9), ItemID: &itemID},
		},
		Resales: []purchases.PurchaseResale{
			{ID: uuid.New(), AmountCents: 22000, CommissionCents: 1500, FeesCents: 500, NetProceedsCents: 20000, SoldAt: utils.NewDate(2026, time.July, 8), ItemIDs: []uuid.UUID{itemID}},
		},
		Tags:           []purchases.Reference{{ID: uuid.New(), Name: "tech"}, {ID: uuid.New(), Name: "gift"}},
		PaymentMethods: []purchases.SharedReference{{ID: uuid.New(), Name: "Visa"}},
	}

	dto := toPurchaseDTO(p, names)

	// Reference names (nil / known / unknown).
	if dto.Brand != "Apple" {
		t.Errorf("Brand = %q, want Apple", dto.Brand)
	}
	if dto.Platform != "" {
		t.Errorf("Platform = %q, want empty (nil id)", dto.Platform)
	}
	if dto.Broker != "iGraal" {
		t.Errorf("Broker = %q, want iGraal", dto.Broker)
	}
	if dto.Category != "" {
		t.Errorf("Category = %q, want empty (id absent from names)", dto.Category)
	}

	// Scalars & computed fields carried through verbatim.
	if dto.PriceCents != 24900 || dto.FinalCostCents != 23700 || dto.MarginCents != 4200 {
		t.Errorf("cents mapping wrong: %+v", dto)
	}
	if dto.ResaleProceedsCents != 20000 || dto.RealizedMarginCents != -3700 || dto.RealizedROI != -15.61 {
		t.Errorf("realized mapping wrong: %+v", dto)
	}

	// Dates: set → YYYY-MM-DD, zero → "", pointer time → RFC3339.
	if dto.PurchasedAt != "2026-07-03" {
		t.Errorf("PurchasedAt = %q", dto.PurchasedAt)
	}
	if dto.ExpectedRefundAt != "" {
		t.Errorf("ExpectedRefundAt = %q, want empty for zero date", dto.ExpectedRefundAt)
	}
	if dto.RefundedAt != refundedAt.Format(time.RFC3339) {
		t.Errorf("RefundedAt = %q", dto.RefundedAt)
	}
	if dto.SubscriptionID != subID.String() {
		t.Errorf("SubscriptionID = %q", dto.SubscriptionID)
	}

	// Relations mapped (Resales regression: it must not be dropped).
	if len(dto.Items) != 1 || len(dto.Adjustments) != 1 || len(dto.Refunds) != 1 {
		t.Fatalf("relation counts: items=%d adj=%d refunds=%d", len(dto.Items), len(dto.Adjustments), len(dto.Refunds))
	}
	if len(dto.Resales) != 1 {
		t.Fatalf("Resales not mapped: got %d, want 1", len(dto.Resales))
	}
	if dto.Resales[0].NetProceedsCents != 20000 || len(dto.Resales[0].ItemIDs) != 1 || dto.Resales[0].ItemIDs[0] != itemID.String() {
		t.Errorf("resale mapping wrong: %+v", dto.Resales[0])
	}
	if got := []string{dto.Tags[0], dto.Tags[1]}; got[0] != "tech" || got[1] != "gift" {
		t.Errorf("tags = %v", dto.Tags)
	}
	if len(dto.PaymentMethods) != 1 || dto.PaymentMethods[0] != "Visa" {
		t.Errorf("paymentMethods = %v", dto.PaymentMethods)
	}
	// Adjustment scoped to an item carries the item id through.
	if dto.Adjustments[0].ItemID != itemID.String() {
		t.Errorf("adjustment itemId = %q", dto.Adjustments[0].ItemID)
	}
}

func TestToAttachmentDTO(t *testing.T) {
	created := time.Date(2026, 7, 3, 9, 0, 0, 0, time.UTC)
	a := purchases.Attachment{
		ID:         uuid.New(),
		PurchaseID: uuid.New(),
		Type:       purchases.AttachmentInvoice,
		FileName:   "invoice.pdf",
		MimeType:   "application/pdf",
		SizeBytes:  1234,
		CreatedAt:  created,
	}
	dto := toAttachmentDTO(a)
	if dto.ID != a.ID.String() || dto.PurchaseID != a.PurchaseID.String() {
		t.Errorf("id mapping wrong: %+v", dto)
	}
	if dto.Type != purchases.AttachmentInvoice || dto.FileName != "invoice.pdf" || dto.SizeBytes != 1234 {
		t.Errorf("field mapping wrong: %+v", dto)
	}
	if dto.CreatedAt != created.Format(time.RFC3339) {
		t.Errorf("CreatedAt = %q", dto.CreatedAt)
	}
}

func TestToReferenceDTOs(t *testing.T) {
	ref := purchases.Reference{ID: uuid.New(), Kind: purchases.KindTag, Name: "tech", Color: "#4F46E5"}
	d := toReferenceDTO(ref)
	if d.ID != ref.ID.String() || d.Kind != purchases.KindTag || d.Name != "tech" || d.Color != "#4F46E5" {
		t.Errorf("toReferenceDTO wrong: %+v", d)
	}

	// Shared references carry no color.
	sref := purchases.SharedReference{ID: uuid.New(), Kind: purchases.KindBrand, Name: "Apple"}
	sd := toSharedReferenceDTO(sref)
	if sd.Kind != purchases.KindBrand || sd.Name != "Apple" || sd.Color != "" {
		t.Errorf("toSharedReferenceDTO wrong: %+v", sd)
	}
}

func TestRefNameAndFormatters(t *testing.T) {
	id := uuid.New()
	names := map[uuid.UUID]string{id: "Apple"}
	if got := refName(names, nil); got != "" {
		t.Errorf("refName(nil) = %q, want empty", got)
	}
	if got := refName(names, &id); got != "Apple" {
		t.Errorf("refName(known) = %q, want Apple", got)
	}
	other := uuid.New()
	if got := refName(names, &other); got != "" {
		t.Errorf("refName(unknown) = %q, want empty", got)
	}

	if got := fmtDate(utils.Date{}); got != "" {
		t.Errorf("fmtDate(zero) = %q, want empty", got)
	}
	if got := fmtDate(utils.NewDate(2026, time.January, 2)); got != "2026-01-02" {
		t.Errorf("fmtDate = %q", got)
	}
	if got := fmtTimePtr(nil); got != "" {
		t.Errorf("fmtTimePtr(nil) = %q, want empty", got)
	}
	if got := subscriptionIDString(nil); got != "" {
		t.Errorf("subscriptionIDString(nil) = %q, want empty", got)
	}
}

func TestParseDate(t *testing.T) {
	// Empty string → zero date, no error.
	d, err := parseDate("")
	if err != nil || !d.IsZero() {
		t.Errorf("parseDate(\"\") = (%v, %v), want (zero, nil)", d, err)
	}
	// Valid date round-trips.
	d, err = parseDate("2026-07-03")
	if err != nil {
		t.Fatalf("parseDate valid: %v", err)
	}
	if got := fmtDate(d); got != "2026-07-03" {
		t.Errorf("round-trip = %q", got)
	}
	// Garbage → error.
	if _, err := parseDate("not-a-date"); err == nil {
		t.Error("parseDate(garbage) expected error, got nil")
	}
}
