package payments

import (
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

func TestBuildPaymentsInstallments(t *testing.T) {
	today := utils.NewDate(2026, time.February, 10)
	in := PaymentInput{AmountCents: 10001, Installments: 4, DueDate: utils.NewDate(2026, time.January, 31)}
	rows, err := in.BuildPayments(uuid.New(), uuid.New(), today)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0].AmountCents != 2501 || rows[1].AmountCents != 2500 {
		t.Fatalf("bad split: %+v", rows)
	}
	if got := rows[1].DueDate.Format("2006-01-02"); got != "2026-02-28" {
		t.Fatalf("clamp: %s", got)
	}
	if !rows[0].Paid || rows[1].Paid || rows[0].PlanID == nil || *rows[0].PlanID != *rows[3].PlanID {
		t.Fatalf("paid/plan: %+v", rows)
	}
}

func TestBuildPaymentsInvalid(t *testing.T) {
	today := utils.NewDate(2026, 1, 1)
	for _, in := range []PaymentInput{{AmountCents: 0}, {AmountCents: 100, Installments: 49}, {AmountCents: 2, Installments: 3}} {
		if _, err := in.BuildPayments(uuid.New(), uuid.New(), today); err == nil {
			t.Fatalf("expected error for %+v", in)
		}
	}
}

func TestPaymentPatchValidate(t *testing.T) {
	neg, ok := int64(-1), int64(1)
	if (PaymentPatch{AmountCents: &neg}).Validate() != ErrAmountInvalid {
		t.Fatal("negative amount accepted")
	}
	if (PaymentPatch{AmountCents: &ok}).Validate() != nil || (PaymentPatch{}).Validate() != nil {
		t.Fatal("valid patch rejected")
	}
}

func TestAccountKindsNormalize(t *testing.T) {
	w := AccountInput{Kind: KindWallet, Name: "PayPal", Last4: "1234"}
	if err := w.Normalize(); err != nil || w.Last4 != "" {
		t.Fatalf("wallet: %v %q", err, w.Last4)
	}
	c := AccountInput{Kind: KindCurrent, Name: "CC", Last4: "FR76 1"}
	if err := c.Normalize(); err == nil {
		t.Fatal("more than 4 IBAN chars must be refused")
	}
	card := AccountInput{Kind: KindCard, Name: "Visa", Last4: "12A4"}
	if err := card.Normalize(); err == nil {
		t.Fatal("letters refused on cards")
	}
	if _, err := (PaymentInput{AmountCents: 1, Channel: "bogus"}).BuildPayments(uuid.New(), uuid.New(), utils.NewDate(2026, 1, 1)); err != ErrChannelInvalid {
		t.Fatalf("channel: %v", err)
	}
}

func TestReimbursementInputQuantity(t *testing.T) {
	zero, one := 0, 1
	in := ReimbursementInput{Debtor: "Alex", AmountCents: 100, Quantity: &zero}
	if err := in.Normalize(); err != ErrQuantityInvalid {
		t.Errorf("qty 0: %v", err)
	}
	in.Quantity = &one
	if err := in.Normalize(); err != nil {
		t.Errorf("qty 1: %v", err)
	}
}
