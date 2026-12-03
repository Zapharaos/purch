package notebooks

import "testing"

func TestKeptGain(t *testing.T) {
	a := Amounts{Currency: "EUR", PriceCents: 99678, CashbackCents: 4785, RefundedCents: 99678}
	a.finalize()
	g := keptGain(&a)
	if g == nil || g.FinalCostCents != -4785 || g.PriceCents != 0 || g.RefundedCents != 0 {
		t.Fatalf("kept gain = %+v", g)
	}
	b := Amounts{Currency: "EUR", PriceCents: 1000, RefundedCents: 1000}
	b.finalize()
	if keptGain(&b) != nil || keptGain(nil) != nil {
		t.Fatal("nothing kept expected")
	}

	var tb totalsBuilder
	tb.byCurrency = map[string]*Amounts{}
	tb.addGain(*g, nil)
	tot := tb.build()
	if tot.EntryCount != 0 || len(tot.ByCurrency) != 1 || tot.ByCurrency[0].FinalCostCents != -4785 {
		t.Fatalf("totals = %+v", tot)
	}
}

// Items with their own cashback keep it instead of a share of the order's.
func TestEntryAmountsOwnItemCashback(t *testing.T) {
	p, cpu, ram := pcOrder()
	p.Items[0].CashbackCents = i64(35)
	p.CashbackCents = 35 // sum of the items' own (RAM has none)
	c, _ := EntryAmounts(p, &cpu)
	r, _ := EntryAmounts(p, &ram)
	if c.CashbackCents != 35 || r.CashbackCents != 0 {
		t.Fatalf("cashback cpu=%d ram=%d", c.CashbackCents, r.CashbackCents)
	}
}

// An entry refunded in full is left out of the totals even when no status says
// so, its kept cashback still counts.
func TestExcludedWhenFullyRefunded(t *testing.T) {
	ed := EntryDetail{Amounts: Amounts{PriceCents: 1000, RefundedCents: 1000, CashbackCents: 50}}
	if !excludedFromTotals(Entry{}, ed) {
		t.Fatal("fully refunded entry should be excluded")
	}
}
