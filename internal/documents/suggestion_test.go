package documents

import (
	"strings"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/invoiceai"
)

func ptr[T any](v T) *T { return &v }

func TestToSuggestionKeepsConsistentItems(t *testing.T) {
	s := ToSuggestion(invoiceai.Extraction{
		DocumentType: "order_confirmation",
		Merchant:     ptr(" Amazon "),
		Label:        "",
		PurchaseDate: ptr("2026-10-20"),
		Currency:     ptr("eur"),
		Total:        ptr(49.98),
		Items: []invoiceai.Item{
			{Label: "Câble USB-C", Quantity: 2, UnitPrice: ptr(9.99)},
			{Label: "Chargeur", Quantity: 1, UnitPrice: ptr(30.0)},
		},
	})
	if s.Platform != "Amazon" || s.Currency != "EUR" || s.PurchasedAt != "2026-10-20" || s.Status != "ordered" {
		t.Errorf("unexpected header fields %+v", s)
	}
	if s.PriceCents == nil || *s.PriceCents != 4998 || len(s.Items) != 2 {
		t.Fatalf("price/items = %v / %v", s.PriceCents, s.Items)
	}
	if s.Label != "Câble USB-C" {
		t.Errorf("label falls back to the first item, got %q", s.Label)
	}
}

func TestToSuggestionDropsInconsistentItemsAndBadValues(t *testing.T) {
	s := ToSuggestion(invoiceai.Extraction{
		DocumentType:   "invoice",
		Label:          "Commande Fnac",
		PurchaseDate:   ptr("20/10/2026"),     // not ISO: dropped
		ReturnDeadline: ptr("2026-02-30"),     // impossible date: dropped
		Currency:       ptr("euros"),          // not an ISO code: dropped
		ProductURL:     ptr("javascript:x()"), // not http(s): dropped
		Total:          ptr(329.0),
		Shipping:       ptr(10.0),
		Items: []invoiceai.Item{
			{Label: "Console", Quantity: 1, UnitPrice: ptr(299.0)},
			{Label: "Manette", Quantity: 1, UnitPrice: ptr(20.0)},
		},
		ExpectedDeliveryDate: ptr("2026-10-25"),
	})
	if s.PurchasedAt != "" || s.ReturnDeadline != "" || s.Currency != "" || s.Link != "" {
		t.Errorf("invalid values should be dropped: %+v", s)
	}
	if len(s.Items) != 0 || s.PriceCents == nil || *s.PriceCents != 32900 {
		t.Errorf("with shipping the lines cannot be kept (the form has no shipping field): items=%v price=%v", s.Items, s.PriceCents)
	}
	if !strings.Contains(s.Note, "Console, Manette") || !strings.Contains(s.Note, "Livraison : 2026-10-25") {
		t.Errorf("note = %q", s.Note)
	}
}
