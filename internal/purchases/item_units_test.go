package purchases

import (
	"testing"

	"github.com/google/uuid"
)

func TestFillItemUnits(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	two, one := 2, 1
	p := PurchaseWithRelations{
		Items: []PurchaseItem{{ID: a, Quantity: 5}, {ID: b, Quantity: 3}},
		Refunds: []PurchaseRefund{
			{ID: uuid.New(), ItemID: &a, Quantity: &two},
			{AmountCents: 100}, // whole order: no unit consumed
		},
		Resales: []PurchaseResale{
			{ID: uuid.New(), ItemIDs: []uuid.UUID{a}, Quantity: &one},
			{ItemIDs: []uuid.UUID{b}}, // no quantity: every unit still held
		},
	}
	FillItemUnits(&p)
	if it := p.Items[0]; it.RefundedQuantity != 2 || it.ResoldQuantity != 1 || it.RemainingQuantity != 2 {
		t.Errorf("item a = %+v", it)
	}
	if it := p.Items[1]; it.ResoldQuantity != 3 || it.RemainingQuantity != 0 {
		t.Errorf("item b = %+v", it)
	}
	if n := ExplicitUnits(p.Refunds, p.Resales, a, uuid.Nil); n != 3 {
		t.Errorf("explicit units = %d, want 3", n)
	}
}
