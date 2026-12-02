package payments

import (
	"os"
	"sort"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

// TestSubscriptionPaymentSplits: generated occurrences get the default split
// (4 EUR PayPal balance + remaining by direct debit on a current account); a
// version change recomputes untouched splits but never an edited occurrence.
func TestSubscriptionPaymentSplits(t *testing.T) {
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PURCH_TEST_DB_DSN not set")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	if _, err := db.Exec(`INSERT INTO users (id, email, password, first_name, last_name, updated_at)
		VALUES ($1, $2, 'x', 'Pay', 'Test', now())`, userID, "split-"+userID.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM users WHERE id = $1`, userID) })

	repo := NewPostgresRepository(db)
	bank, err := repo.CreateAccount(userID, AccountInput{Kind: KindBank, Name: "Banque Test"})
	if err != nil {
		t.Fatal(err)
	}
	in := AccountInput{Kind: KindCurrent, Name: "Compte courant", ParentID: &bank.ID, Last4: "12 3a"}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	current, err := repo.CreateAccount(userID, in)
	if err != nil || current.Last4 != "123A" {
		t.Fatalf("current account: %v %q", err, current.Last4)
	}
	wallet, err := repo.CreateAccount(userID, AccountInput{Kind: KindWallet, Name: "PayPal"})
	if err != nil {
		t.Fatal(err)
	}

	pr := purchases.NewPostgresRepository(db)
	start := utils.Date{Time: purchases.Today().Time.AddDate(0, -2, 0)}
	subID, err := pr.CreateSubscription(userID, purchases.SubscriptionInput{
		Label: "Music", Currency: "EUR", AmountCents: 1000, IntervalUnit: purchases.IntervalMonth, IntervalCount: 1,
		StartAt: start, GeneratePast: true, SharePercent: 100,
		PaymentSplits: purchases.PaymentSplits{
			{AccountID: &wallet.ID, Channel: ChannelWallet, AmountCents: 400},
			{AccountID: &current.ID, Channel: ChannelDirectDebit},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []uuid.UUID
	if err := db.Select(&ids, `SELECT id FROM purchases WHERE subscription_id=$1 AND deleted_at IS NULL ORDER BY purchased_at`, subID); err != nil {
		t.Fatal(err)
	}
	if len(ids) < 2 {
		t.Fatalf("expected occurrences, got %d", len(ids))
	}
	amounts := func(id uuid.UUID) []int64 {
		ps, err := repo.ListPayments(userID, id)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, p := range ps {
			out = append(out, p.AmountCents)
		}
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
		return out
	}
	for _, id := range ids {
		if got := amounts(id); len(got) != 2 || got[0] != 400 || got[1] != 600 {
			t.Fatalf("split = %v, want [400 600]", got)
		}
	}

	// The user edits the split of the first occurrence (5 + 5).
	ps, _ := repo.ListPayments(userID, ids[0])
	five := int64(500)
	for _, p := range ps {
		if err := repo.PatchPayment(userID, p.ID, PaymentPatch{AmountCents: &five}); err != nil {
			t.Fatal(err)
		}
	}

	// Price rise from the start: untouched occurrences are re-split, not the edited one.
	vs, err := pr.ListSubscriptionVersions(userID, subID)
	if err != nil || len(vs) != 1 {
		t.Fatalf("versions: %v", err)
	}
	if _, err := pr.UpdateSubscriptionVersion(userID, subID, vs[0].ID, purchases.SubscriptionVersionInput{
		EffectiveFrom: start, AmountCents: 1500, IntervalUnit: purchases.IntervalMonth, IntervalCount: 1, Apply: true,
	}); err != nil {
		t.Fatal(err)
	}
	if got := amounts(ids[0]); len(got) != 2 || got[0] != 500 || got[1] != 500 {
		t.Fatalf("edited split overwritten: %v", got)
	}
	if got := amounts(ids[1]); len(got) != 2 || got[0] != 400 || got[1] != 1100 {
		t.Fatalf("auto split not recomputed: %v", got)
	}
}
