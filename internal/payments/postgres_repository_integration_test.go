package payments

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

// TestPatchInstallmentsIndividually edits the amount and date of one instalment
// of a 4x plan: the others stay untouched, the plan total becomes the sum of the
// rows (fees) and the paid flag keeps working per instalment.
func TestPatchInstallmentsIndividually(t *testing.T) {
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
	purchaseID, err := purchases.NewPostgresRepository(db).Create(userID, purchases.PurchaseInput{
		Label: "Phone", Currency: "EUR", Status: purchases.StatusPaid, CashbackStatus: purchases.CashbackNone,
		PurchasedAt: utils.NewDate(2026, 3, 1),
		Items:       []purchases.PurchaseItemInput{{Label: "Phone", Quantity: 1, UnitPriceCents: 10000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresRepository(db)
	rows, err := PaymentInput{AmountCents: 10000, Installments: 4, DueDate: utils.NewDate(2030, 1, 10)}.
		BuildPayments(userID, purchaseID, utils.NewDate(2026, 3, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreatePayments(userID, purchaseID, rows); err != nil {
		t.Fatal(err)
	}

	amount, due, paid := int64(2600), utils.NewDate(2030, time.February, 20), true
	if err := repo.PatchPayment(userID, rows[1].ID, PaymentPatch{AmountCents: &amount, DueDate: &due}); err != nil {
		t.Fatal(err)
	}
	if err := repo.PatchPayment(userID, rows[2].ID, PaymentPatch{Paid: &paid}); err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	if err := repo.PatchPayment(userID, rows[3].ID, PaymentPatch{AmountCents: &zero}); !errors.Is(err, ErrAmountInvalid) {
		t.Fatalf("zero amount: got %v", err)
	}
	if err := repo.PatchPayment(uuid.New(), rows[3].ID, PaymentPatch{AmountCents: &amount}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other user: got %v", err)
	}

	list, err := repo.ListPayments(userID, purchaseID)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	byID := map[uuid.UUID]Payment{}
	for _, p := range list {
		total += p.AmountCents
		byID[p.ID] = p
	}
	if total != 10100 {
		t.Fatalf("plan total = %d, want 10100", total)
	}
	p1 := byID[rows[1].ID]
	if p1.AmountCents != 2600 || !p1.DueDate.Equal(due.Time) || p1.Paid {
		t.Fatalf("edited instalment = %+v", p1)
	}
	if p2 := byID[rows[2].ID]; !p2.Paid || p2.AmountCents != 2500 {
		t.Fatalf("paid instalment = %+v", p2)
	}
	if p0 := byID[rows[0].ID]; p0.AmountCents != 2500 || !p0.DueDate.Equal(rows[0].DueDate.Time) {
		t.Fatalf("untouched instalment = %+v", p0)
	}
}

// TestDeleteAccountInUse: an account referenced by a payment cannot be deleted
// (archive it instead); an unused one can.
func TestDeleteAccountInUse(t *testing.T) {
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
	repo := NewPostgresRepository(db)
	bank, err := repo.CreateAccount(userID, AccountInput{Kind: KindBank, Name: "Bank"})
	if err != nil {
		t.Fatal(err)
	}
	card, err := repo.CreateAccount(userID, AccountInput{Kind: KindCard, Name: "Visa", ParentID: &bank.ID})
	if err != nil {
		t.Fatal(err)
	}
	purchaseID, err := purchases.NewPostgresRepository(db).Create(userID, purchases.PurchaseInput{
		Label: "Phone", Currency: "EUR", Status: purchases.StatusPaid, CashbackStatus: purchases.CashbackNone,
		PurchasedAt: utils.NewDate(2026, 3, 1),
		Items:       []purchases.PurchaseItemInput{{Label: "Phone", Quantity: 1, UnitPriceCents: 1000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := PaymentInput{AmountCents: 1000, Installments: 1, AccountID: &card.ID, DueDate: utils.NewDate(2026, 3, 1)}.
		BuildPayments(userID, purchaseID, utils.NewDate(2026, 3, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreatePayments(userID, purchaseID, rows); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteAccount(userID, card.ID); !errors.Is(err, ErrAccountInUse) {
		t.Fatalf("delete used card: got %v", err)
	}
	// Archiving keeps the link.
	if _, err := repo.UpdateAccount(userID, card.ID, AccountInput{Kind: KindCard, Name: "Visa", ParentID: &bank.ID, Archived: true}); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteAccount(userID, bank.ID); err != nil {
		t.Fatalf("delete unused bank: %v", err)
	}
}
