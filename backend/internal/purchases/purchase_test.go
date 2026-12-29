package purchases

import (
	"testing"

	"github.com/google/uuid"
)

func TestComputeTotals(t *testing.T) {
	itemA := uuid.New()
	itemB := uuid.New()
	items := []PurchaseItem{
		{ID: itemA, Quantity: 2, UnitPriceCents: 1000, RetailUnitPriceCents: 1200}, // 2000 / retail 2400
		{ID: itemB, Quantity: 1, UnitPriceCents: 500, RetailUnitPriceCents: 600},   // 500 / retail 600
	}
	amt := func(v int64) *int64 { return &v }
	pct := func(v float64) *float64 { return &v }
	adjustments := []PurchaseAdjustment{
		{Type: AdjustmentShipping, AmountCents: amt(300)},            // +300
		{Type: AdjustmentDiscount, Percent: pct(10)},                 // -10% of 2500 = 250
		{Type: AdjustmentDiscount, Percent: pct(10), ItemID: &itemA}, // -10% of item A 2000 = 200
		{Type: AdjustmentGiftCard, AmountCents: amt(500)},            // -500
		{Type: AdjustmentTax, Percent: pct(20), TaxIncluded: true},   // informational, 0
		{Type: AdjustmentTax, AmountCents: amt(100)},                 // +100
	}

	// 2500 + 300 + 100 - (250+200) - 500 = 1950 ; retail = 2400 + 600 = 3000
	price, retail := computeTotals(items, adjustments)
	if price != 1950 {
		t.Fatalf("price = %d, want 1950", price)
	}
	if retail != 3000 {
		t.Fatalf("retail = %d, want 3000", retail)
	}
}

func TestValidateBreakdown(t *testing.T) {
	amt := func(v int64) *int64 { return &v }
	pct := func(v float64) *float64 { return &v }
	idx := func(v int) *int { return &v }

	cases := []struct {
		name    string
		items   []PurchaseItemInput
		adj     []PurchaseAdjustmentInput
		wantErr error
	}{
		{"valid", []PurchaseItemInput{{Quantity: 1, UnitPriceCents: 100}}, nil, nil},
		{"zero quantity", []PurchaseItemInput{{Quantity: 0, UnitPriceCents: 100}}, nil, ErrItemQuantityInvalid},
		{"bad adjustment type", []PurchaseItemInput{{Quantity: 1}},
			[]PurchaseAdjustmentInput{{Type: "bogus", AmountCents: amt(10)}}, ErrAdjustmentTypeInvalid},
		{"both amount and percent", []PurchaseItemInput{{Quantity: 1}},
			[]PurchaseAdjustmentInput{{Type: AdjustmentDiscount, AmountCents: amt(10), Percent: pct(5)}}, ErrAdjustmentAmount},
		{"neither amount nor percent", []PurchaseItemInput{{Quantity: 1}},
			[]PurchaseAdjustmentInput{{Type: AdjustmentDiscount}}, ErrAdjustmentAmount},
		{"percent out of range", []PurchaseItemInput{{Quantity: 1}},
			[]PurchaseAdjustmentInput{{Type: AdjustmentDiscount, Percent: pct(150)}}, ErrAdjustmentPercent},
		{"item index out of range", []PurchaseItemInput{{Quantity: 1}},
			[]PurchaseAdjustmentInput{{Type: AdjustmentDiscount, AmountCents: amt(10), ItemIndex: idx(3)}}, ErrAdjustmentItemIndex},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ok, err := validateBreakdown(c.items, c.adj)
			if c.wantErr == nil {
				if !ok || err != nil {
					t.Fatalf("expected valid, got ok=%v err=%v", ok, err)
				}
				return
			}
			if ok || err != c.wantErr {
				t.Fatalf("expected err=%v, got ok=%v err=%v", c.wantErr, ok, err)
			}
		})
	}
}

func TestResaleInputValidation(t *testing.T) {
	cases := []struct {
		in   PurchaseResaleInput
		want error
	}{
		{PurchaseResaleInput{AmountCents: 0}, nil}, // given away
		{PurchaseResaleInput{AmountCents: -1}, ErrResaleAmountInvalid},
		{PurchaseResaleInput{AmountCents: 100, FeesCents: -1}, ErrResaleFeesInvalid},
		{PurchaseResaleInput{AmountCents: 100, Buyer: string(make([]rune, 121))}, ErrResaleBuyerTooLong},
		{PurchaseResaleInput{AmountCents: 3249, Buyer: "Cécile"}, nil},
	}
	for _, c := range cases {
		if _, err := c.in.IsValid(); err != c.want {
			t.Errorf("%+v: got %v, want %v", c.in, err, c.want)
		}
	}
}

func TestQuantityValidation(t *testing.T) {
	zero, two := 0, 2
	if _, err := (PurchaseRefundInput{AmountCents: 100, Quantity: &zero}).IsValid(); err != ErrQuantityInvalid {
		t.Errorf("refund qty 0: %v", err)
	}
	if _, err := (PurchaseRefundInput{AmountCents: 100, Quantity: &two}).IsValid(); err != nil {
		t.Errorf("refund qty 2: %v", err)
	}
	if _, err := (PurchaseResaleInput{AmountCents: 100, Quantity: &zero}).IsValid(); err != ErrQuantityInvalid {
		t.Errorf("resale qty 0: %v", err)
	}
	if _, err := (PurchaseResaleInput{AmountCents: 100}).IsValid(); err != nil {
		t.Errorf("resale qty nil: %v", err)
	}
}
