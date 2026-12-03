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
