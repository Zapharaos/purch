package purchases

import "testing"

func TestPaymentSplitsAmounts(t *testing.T) {
	s := PaymentSplits{{Channel: "wallet", AmountCents: 400}, {Channel: "direct_debit"}}
	if got := s.SplitAmounts(1000); got[0] != 400 || got[1] != 600 {
		t.Fatalf("%v", got)
	}
	if got := s.SplitAmounts(300); got[0] != 300 || got[1] != 0 {
		t.Fatalf("capped: %v", got)
	}
	if err := (PaymentSplits{{}, {}}).Validate(); err == nil {
		t.Fatal("two remaining lines must be refused")
	}
	if err := (PaymentSplits{{Channel: "x"}}).Validate(); err == nil {
		t.Fatal("unknown channel")
	}
}
