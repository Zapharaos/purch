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

// A 4x plan is edited as a whole (here into a 3x plan) and a debt is edited
// with its article and quantity.
func TestReplacePlanAndUpdateReimbursement(t *testing.T) {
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
		VALUES ($1, $2, 'x', 'Pay', 'Test', now())`, userID, "pay-"+userID.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM users WHERE id = $1`, userID) })
	prepo := purchases.NewPostgresRepository(db)
	purchaseID, err := prepo.Create(userID, purchases.PurchaseInput{
		Label: "Lot", Currency: "EUR", Status: purchases.StatusPaid, CashbackStatus: purchases.CashbackNone,
		PurchasedAt: utils.NewDate(2026, 3, 1),
		Items:       []purchases.PurchaseItemInput{{Label: "Mug", Quantity: 4, UnitPriceCents: 2500}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, _, _ := prepo.Get(userID, purchaseID)
	item := p.Items[0].ID

	repo := NewPostgresRepository(db)
	today := utils.NewDate(2026, 3, 1)
	rows, _ := PaymentInput{AmountCents: 10000, Installments: 4, DueDate: utils.NewDate(2030, 1, 10)}.BuildPayments(userID, purchaseID, today)
	if err := repo.CreatePayments(userID, purchaseID, rows); err != nil {
		t.Fatal(err)
	}
	repl, _ := PaymentInput{AmountCents: 10500, Installments: 3, DueDate: utils.NewDate(2030, 2, 1)}.BuildPayments(userID, purchaseID, today)
	if err := repo.ReplacePayment(userID, purchaseID, rows[2].ID, repl); err != nil {
		t.Fatal(err)
	}
	list, _ := repo.ListPayments(userID, purchaseID)
	var total int64
	for _, x := range list {
		total += x.AmountCents
	}
	if len(list) != 3 || total != 10500 {
		t.Fatalf("after replace: %d rows, total %d", len(list), total)
	}

	rb, err := repo.CreateReimbursement(userID, purchaseID, ReimbursementInput{Debtor: "Alex", AmountCents: 2500})
	if err != nil {
		t.Fatal(err)
	}
	two := 2
	in := ReimbursementInput{Debtor: "Alex", AmountCents: 5000, ItemID: &item, Quantity: &two, ReceivedAt: utils.NewDate(2026, 3, 5)}
	got, err := repo.UpdateReimbursement(userID, purchaseID, rb.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.AmountCents != 5000 || got.ItemID == nil || *got.ItemID != item || got.Quantity == nil || *got.Quantity != 2 || got.ReceivedAt.IsZero() {
		t.Errorf("reimbursement not updated: %+v", got)
	}
	bad := uuid.New()
	in.ItemID = &bad
	if _, err := repo.UpdateReimbursement(userID, purchaseID, rb.ID, in); err != ErrItemInvalid {
		t.Errorf("foreign item err = %v", err)
	}
}
