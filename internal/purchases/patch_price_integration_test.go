package purchases

import (
	"errors"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
)

// A purchase without articles can be repriced and given order-level fees by
// PATCH; its single item (and its id) is kept.
func TestPatchPriceAndFeesOnImplicitItem(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)

	id, err := repo.Create(user, PurchaseInput{
		Label: "Single", Currency: "EUR", Status: StatusPaid, CashbackStatus: CashbackPaid, PriceCents: 10000,
		PurchasedAt: utils.NewDate(2026, 10, 2),
	})
	if err != nil {
		t.Fatal(err)
	}
	var itemBefore string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id=$1`, id).Scan(&itemBefore); err != nil {
		t.Fatal(err)
	}

	ship := int64(500)
	patch := PurchasePatch{
		PriceCents:       utils.Optional[int64]{Present: true, Value: 12000},
		RetailPriceCents: utils.Optional[int64]{Present: true, Value: 15000},
		Adjustments: utils.Optional[[]PurchaseAdjustmentInput]{Present: true, Value: []PurchaseAdjustmentInput{
			{Type: "shipping", AmountCents: &ship},
		}},
	}
	if ok, err := patch.IsValid(); !ok {
		t.Fatal(err)
	}
	if err := repo.Patch(user, id, patch); err != nil {
		t.Fatal(err)
	}
	var price, retail int64
	var itemAfter string
	if err := db.QueryRow(`SELECT price_cents, retail_price_cents FROM purchases WHERE id=$1`, id).Scan(&price, &retail); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id=$1`, id).Scan(&itemAfter); err != nil {
		t.Fatal(err)
	}
	if price != 12500 || retail != 15000 {
		t.Fatalf("price/retail = %d/%d, want 12500/15000", price, retail)
	}
	if itemAfter != itemBefore {
		t.Fatalf("implicit item replaced: %s -> %s", itemBefore, itemAfter)
	}

	// With several articles, the shorthand is refused.
	multi, err := repo.Create(user, PurchaseInput{
		Label: "Multi", Currency: "EUR", Status: StatusPaid, CashbackStatus: CashbackPaid, PurchasedAt: utils.NewDate(2026, 10, 2),
		Items: []PurchaseItemInput{{Label: "A", Quantity: 1, UnitPriceCents: 100}, {Label: "B", Quantity: 1, UnitPriceCents: 200}},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = repo.Patch(user, multi, PurchasePatch{PriceCents: utils.Optional[int64]{Present: true, Value: 1}})
	if !errors.Is(err, ErrPriceWithItems) {
		t.Fatalf("err = %v, want ErrPriceWithItems", err)
	}
}
