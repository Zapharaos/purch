package purchases

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
)

// Per-item cashbacks add up to the purchase cashback, on create and when the
// purchase-level amount is patched afterwards.
func TestItemCashbackSumsIntoPurchase(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)
	c1, c2 := int64(300), int64(450)

	id, err := repo.Create(user, PurchaseInput{
		Label: "Two items", Currency: "EUR", Status: StatusPaid, CashbackStatus: CashbackPaid,
		CashbackCents: 999, PurchasedAt: utils.NewDate(2026, 10, 2),
		Items: []PurchaseItemInput{
			{Label: "A", Quantity: 1, UnitPriceCents: 1000, CashbackCents: &c1},
			{Label: "B", Quantity: 1, UnitPriceCents: 2000, CashbackCents: &c2},
			{Label: "C", Quantity: 1, UnitPriceCents: 500},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cashback := func() int64 {
		t.Helper()
		var v int64
		if err := db.QueryRow(`SELECT cashback_cents FROM purchases WHERE id=$1`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := cashback(); got != 750 {
		t.Fatalf("cashback after create = %d, want 750", got)
	}
	if err := repo.Patch(user, id, PurchasePatch{CashbackCents: utils.Optional[int64]{Present: true, Value: 5}}); err != nil {
		t.Fatal(err)
	}
	if got := cashback(); got != 750 {
		t.Fatalf("cashback after patch = %d, want the item sum 750", got)
	}

	// Without any per-item cashback, the purchase-level amount stays as entered.
	id2, err := repo.Create(user, PurchaseInput{
		Label: "Plain", Currency: "EUR", Status: StatusPaid, CashbackStatus: CashbackPaid,
		CashbackCents: 999, PurchasedAt: utils.NewDate(2026, 10, 2),
		Items: []PurchaseItemInput{{Label: "A", Quantity: 1, UnitPriceCents: 1000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var v int64
	if err := db.QueryRow(`SELECT cashback_cents FROM purchases WHERE id=$1`, id2).Scan(&v); err != nil || v != 999 {
		t.Fatalf("plain cashback = %d (%v), want 999", v, err)
	}
}
