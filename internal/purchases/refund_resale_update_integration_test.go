package purchases

import (
	"errors"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// A refund scoped to one article of a bundle keeps its article (and quantity)
// when read back, so it is no longer spread over every article; refunds and
// resales can be edited and the cached totals follow.
func TestRefundAndResaleItemScopeAndUpdate(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)

	id, err := repo.Create(user, PurchaseInput{
		Label: "Bundle", Currency: "EUR", Status: StatusPaid, CashbackStatus: CashbackNone,
		PurchasedAt: utils.NewDate(2026, 10, 2),
		Items: []PurchaseItemInput{
			{Label: "Card", Quantity: 5, UnitPriceCents: 1000},
			{Label: "Sleeve", Quantity: 1, UnitPriceCents: 500},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := repo.Get(user, id)
	if err != nil {
		t.Fatal(err)
	}
	card := p.Items[0].ID
	if p.Items[0].Label != "Card" {
		card = p.Items[1].ID
	}
	two := 2
	refund := PurchaseRefund{ID: uuid.New(), PurchaseID: id, UserID: user, ItemID: &card, Quantity: &two, AmountCents: 2000, RefundedAt: utils.NewDate(2026, 10, 5)}
	if err := repo.CreateRefund(refund); err != nil {
		t.Fatal(err)
	}
	list, err := repo.ListRefunds(user, id)
	if err != nil || len(list) != 1 {
		t.Fatalf("refunds = %v, %v", list, err)
	}
	if list[0].ItemID == nil || *list[0].ItemID != card || list[0].Quantity == nil || *list[0].Quantity != 2 {
		t.Fatalf("refund lost its item/quantity: %+v", list[0])
	}

	three := 3
	refund.Quantity = &three
	refund.AmountCents = 3000
	if err := repo.UpdateRefund(refund); err != nil {
		t.Fatal(err)
	}
	p, _, _ = repo.Get(user, id)
	if p.RefundedCents != 3000 {
		t.Errorf("refunded = %d, want 3000", p.RefundedCents)
	}
	// 3 refunded + 3 resold > 5 units of the card.
	if err := repo.CreateResale(PurchaseResale{ID: uuid.New(), PurchaseID: id, UserID: user, ItemIDs: []uuid.UUID{card}, Quantity: &three, AmountCents: 10}); !errors.Is(err, ErrQuantityExceeded) {
		t.Errorf("exceeding resale err = %v", err)
	}
	p, _, _ = repo.Get(user, id)
	for _, it := range p.Items {
		if it.ID == card && (it.RefundedQuantity != 3 || it.RemainingQuantity != 2) {
			t.Errorf("card units = %+v", it)
		}
	}
	other := refund
	other.UserID = uuid.New()
	if err := repo.UpdateRefund(other); !errors.Is(err, ErrRefundNotFound) {
		t.Errorf("foreign update err = %v", err)
	}

	resale := PurchaseResale{ID: uuid.New(), PurchaseID: id, UserID: user, AmountCents: 800, SoldAt: utils.NewDate(2026, 11, 1)}
	if err := repo.CreateResale(resale); err != nil {
		t.Fatal(err)
	}
	resale.ItemIDs = []uuid.UUID{card}
	resale.Quantity = &two
	resale.AmountCents = 1500
	resale.FeesCents = 100
	if err := repo.UpdateResale(resale); err != nil {
		t.Fatal(err)
	}
	rs, err := repo.ListResales(user, id)
	if err != nil || len(rs) != 1 {
		t.Fatalf("resales = %v, %v", rs, err)
	}
	if len(rs[0].ItemIDs) != 1 || rs[0].ItemIDs[0] != card || rs[0].Quantity == nil || *rs[0].Quantity != 2 || rs[0].NetProceedsCents != 1400 {
		t.Errorf("resale not updated: %+v", rs[0])
	}
	p, _, _ = repo.Get(user, id)
	if p.ResaleProceedsCents != 1400 {
		t.Errorf("resale proceeds = %d, want 1400", p.ResaleProceedsCents)
	}
}
