package purchases

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
)

// A purchase returned (refunded in full) whose cashback was paid anyway: its
// retail value and discount leave the potential margin / savings, its kept
// cashback stays a gain.
func TestStatsFullyRefundedKeepsCashback(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)

	mk := func(label string, price, retail, cashback int64) PurchaseInput {
		return PurchaseInput{
			Label: label, Currency: "EUR", Status: StatusPaid, CashbackStatus: CashbackPaid,
			CashbackCents: cashback, PurchasedAt: utils.NewDate(2026, 10, 2),
			Items: []PurchaseItemInput{{Label: label, Quantity: 1, UnitPriceCents: price, RetailUnitPriceCents: retail}},
		}
	}
	returned, err := repo.Create(user, mk("Returned", 99678, 124598, 4785))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Create(user, mk("Kept", 10000, 12000, 0)); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateRefund(PurchaseRefund{PurchaseID: returned, UserID: user, AmountCents: 99678, RefundedAt: utils.NewDate(2026, 10, 20)}); err != nil {
		t.Fatal(err)
	}

	s, err := repo.Stats(user, ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.ByCurrency) != 1 {
		t.Fatalf("currencies = %d", len(s.ByCurrency))
	}
	c := s.ByCurrency[0]
	if c.TotalRetailCents != 12000 {
		t.Errorf("retail = %d, want 12000 (returned purchase left out)", c.TotalRetailCents)
	}
	if c.SavingsCents != 2000 {
		t.Errorf("savings = %d, want 2000", c.SavingsCents)
	}
	// Net cost: 10000 (kept) − 4785 (cashback kept on the return) = 5215.
	// Potential margin: 12000 − 5215 = 6785 = 2000 (kept) + 4785 (cashback).
	if c.MarginCents != 6785 {
		t.Errorf("margin = %d, want 6785", c.MarginCents)
	}
}
