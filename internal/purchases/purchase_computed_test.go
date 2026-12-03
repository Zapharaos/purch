package purchases

import "testing"

// A purchase fully refunded (returned) whose cashback was still paid: the
// cashback is a gain, there is no potential resale and no ROI on a cost <= 0.
func TestFillComputedFullyRefundedKeepsCashback(t *testing.T) {
	p := Purchase{PriceCents: 99678, CashbackCents: 4785, RefundedCents: 99678, RetailPriceCents: 124598}
	p.fillComputed()
	if p.FinalCostCents != -4785 {
		t.Fatalf("final cost = %d, want -4785", p.FinalCostCents)
	}
	if !p.FullyRefunded {
		t.Fatal("expected FullyRefunded")
	}
	if p.MarginCents != 4785 {
		t.Fatalf("margin = %d, want the kept cashback 4785", p.MarginCents)
	}
	if p.ROI != 0 || p.RealizedROI != 0 {
		t.Fatalf("roi = %v / %v, want 0 on a non-positive cost", p.ROI, p.RealizedROI)
	}
}

func TestFillComputedPartialRefundKeepsRetailMargin(t *testing.T) {
	p := Purchase{PriceCents: 10000, RefundedCents: 2000, RetailPriceCents: 12000}
	p.fillComputed()
	if p.FullyRefunded || p.MarginCents != 4000 || p.ROI != 50 {
		t.Fatalf("got refunded=%v margin=%d roi=%v", p.FullyRefunded, p.MarginCents, p.ROI)
	}
}
