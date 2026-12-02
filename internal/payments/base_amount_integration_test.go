package payments

import (
	"os"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

// TestPaymentBaseAmount stores, edits and clears the real base-currency amount
// of a payment of a foreign-currency purchase.
func TestPaymentBaseAmount(t *testing.T) {
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PURCH_TEST_DB_DSN not set; skipping payments DB integration tests")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	userID := uuid.New()
	if _, err := db.Exec(`INSERT INTO users (id, email, password, first_name, last_name, updated_at)
		VALUES ($1, $2, 'x', 'Fx', 'Test', now())`, userID, "payfx-"+userID.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM users WHERE id = $1`, userID) })
	purchaseID, err := purchases.NewPostgresRepository(db).Create(userID, purchases.PurchaseInput{
		Label: "Copilot", Currency: "USD", Status: purchases.StatusPaid, CashbackStatus: purchases.CashbackNone,
		PurchasedAt: utils.NewDate(2026, 3, 1),
		Items:       []purchases.PurchaseItemInput{{Label: "Copilot", Quantity: 1, UnitPriceCents: 1000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresRepository(db)
	base := int64(924)
	rows, err := PaymentInput{AmountCents: 1000, BaseAmountCents: &base, DueDate: utils.NewDate(2026, 3, 1)}.
		BuildPayments(userID, purchaseID, utils.NewDate(2026, 3, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreatePayments(userID, purchaseID, rows); err != nil {
		t.Fatal(err)
	}
	get := func() Payment {
		list, err := repo.ListPayments(userID, purchaseID)
		if err != nil || len(list) != 1 {
			t.Fatalf("list = %v, %v", list, err)
		}
		return list[0]
	}
	if p := get(); p.BaseAmountCents == nil || *p.BaseAmountCents != 924 {
		t.Fatalf("created base = %v", p.BaseAmountCents)
	}
	edited := int64(931)
	if err := repo.PatchPayment(userID, rows[0].ID, PaymentPatch{BaseAmountCents: &edited}); err != nil {
		t.Fatal(err)
	}
	if p := get(); p.BaseAmountCents == nil || *p.BaseAmountCents != 931 {
		t.Fatalf("edited base = %v", p.BaseAmountCents)
	}
	if err := repo.PatchPayment(userID, rows[0].ID, PaymentPatch{ClearBaseAmount: true}); err != nil {
		t.Fatal(err)
	}
	if p := get(); p.BaseAmountCents != nil {
		t.Fatalf("cleared base = %v", *p.BaseAmountCents)
	}
}
