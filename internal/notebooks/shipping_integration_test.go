package notebooks

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// TestItemEntryShipping files a single item of an order with per-item and
// order-level shipping: the purchase price includes all shipping, and the item
// entry counts its own shipping plus its share of the order-level one.
func TestItemEntryShipping(t *testing.T) {
	db, repo, prepo := setup(t)
	alice := newUser(t, db)

	zero, one := 0, 1
	ship := func(v int64) *int64 { return &v }
	id, err := prepo.Create(alice, purchases.PurchaseInput{
		Label: "Shipped parts", Currency: "EUR", Status: purchases.StatusPaid, CashbackStatus: purchases.CashbackNone,
		PurchasedAt: utils.NewDate(2026, 3, 1),
		Items: []purchases.PurchaseItemInput{
			{Label: "CPU", Quantity: 1, UnitPriceCents: 30000, RetailUnitPriceCents: 35000},
			{Label: "RAM", Quantity: 2, UnitPriceCents: 5000},
		},
		Adjustments: []purchases.PurchaseAdjustmentInput{
			{Type: purchases.AdjustmentShipping, AmountCents: ship(800), ItemIndex: &zero}, // CPU's own shipping
			{Type: purchases.AdjustmentShipping, AmountCents: ship(400)},                   // order-level
			{Type: purchases.AdjustmentDiscount, AmountCents: ship(1000), ItemIndex: &one}, // RAM discount
		},
	})
	must(t, err)
	p, _, err := prepo.Get(alice, id)
	must(t, err)
	// 300 + 2×50 + 8 + 4 − 10 = 402 ; retail = 350 (RAM has no retail price).
	if p.PriceCents != 40200 || p.RetailPriceCents != 35000 {
		t.Fatalf("price=%d retail=%d", p.PriceCents, p.RetailPriceCents)
	}
	if len(p.Adjustments) != 3 || p.Adjustments[0].ItemID == nil || *p.Adjustments[0].ItemID != p.Items[0].ID {
		t.Fatalf("item shipping not linked: %+v", p.Adjustments)
	}

	nb, err := repo.Create(alice, Input{Name: "PC", Currency: "EUR"})
	must(t, err)
	_, err = repo.AddEntries(alice, nb, EntryInput{PurchaseID: id, ItemIDs: []uuid.UUID{p.Items[0].ID}})
	must(t, err)
	detail, found, err := LoadDetail(alice, nb)
	must(t, err)
	if !found || len(detail.Entries) != 1 || detail.Entries[0].ItemID == nil {
		t.Fatalf("item entry missing: %+v", detail.Entries)
	}
	// CPU: 300 + 8 own shipping + 4 × 300/400 order shipping = 311.
	if got := detail.Entries[0].Amounts.PriceCents; got != 31100 {
		t.Fatalf("item entry price = %d, want 31100", got)
	}
	if got := detail.Entries[0].Amounts.RetailCents; got != 35000 {
		t.Fatalf("item entry retail = %d", got)
	}
}
