package purchases

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// Deleting a subscription keeps its generated purchases by default (link
// cleared) and soft-deletes them with deletePurchases.
func TestDeleteSubscriptionPurchases(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)
	start := utils.Date{Time: Today().Time.AddDate(0, -2, 0)}
	mk := func() uuid.UUID {
		id, err := repo.CreateSubscription(user, SubscriptionInput{
			Label: "Sub", Currency: "EUR", AmountCents: 1000,
			IntervalUnit: IntervalMonth, IntervalCount: 1, StartAt: start, GeneratePast: true, SharePercent: 100,
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := len(listSubPurchases(t, repo, user, id)); n < 2 {
			t.Fatalf("expected generated purchases, got %d", n)
		}
		return id
	}
	count := func(where string, args ...any) int {
		var n int
		if err := db.Get(&n, `SELECT count(*) FROM purchases WHERE user_id = $1 AND `+where, append([]any{user}, args...)...); err != nil {
			t.Fatal(err)
		}
		return n
	}

	keep := mk()
	if err := repo.DeleteSubscription(user, keep, false); err != nil {
		t.Fatal(err)
	}
	kept := count("deleted_at IS NULL")
	if kept < 2 {
		t.Fatalf("purchases should be kept, got %d", kept)
	}

	drop := mk()
	if err := repo.DeleteSubscription(uuid.New(), drop, true); err != ErrSubscriptionNotFound {
		t.Fatalf("other user: want not found, got %v", err)
	}
	if err := repo.DeleteSubscription(user, drop, true); err != nil {
		t.Fatal(err)
	}
	if n := count("deleted_at IS NULL"); n != kept {
		t.Fatalf("live purchases = %d, want %d", n, kept)
	}
	if n := count("deleted_at IS NOT NULL"); n < 2 {
		t.Fatalf("expected soft-deleted purchases, got %d", n)
	}
	if err := repo.DeleteSubscription(user, drop, true); err != ErrSubscriptionNotFound {
		t.Fatalf("want not found, got %v", err)
	}
}
