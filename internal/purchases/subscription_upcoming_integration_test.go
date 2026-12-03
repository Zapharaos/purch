package purchases

import (
	"database/sql"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
)

// UpcomingSubscriptions keeps active subscriptions due within [from, to] and not
// ended before their next occurrence, soonest first and capped to limit.
func TestUpcomingSubscriptions(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)
	today := Today()
	day := func(offset int) utils.Date { return utils.Date{Time: today.AddDate(0, 0, offset)} }

	mk := func(label string, next int, active bool, end *int) {
		id, err := repo.CreateSubscription(user, SubscriptionInput{
			Label: label, Currency: "EUR", AmountCents: 1000,
			IntervalUnit: IntervalMonth, IntervalCount: 1, StartAt: today, NextOccurrenceAt: today, SharePercent: 100,
		})
		if err != nil {
			t.Fatal(err)
		}
		var endAt sql.NullTime
		if end != nil {
			endAt = sql.NullTime{Time: day(*end).Time, Valid: true}
		}
		if _, err := db.Exec(`UPDATE purchase_subscriptions SET next_occurrence_at = $2, active = $3, end_at = $4 WHERE id = $1`,
			id, day(next).Time, active, endAt); err != nil {
			t.Fatal(err)
		}
	}
	endsBefore := 4
	mk("later", 20, true, nil)
	mk("inactive", 2, false, nil)
	mk("past", -1, true, nil)
	mk("beyond horizon", 31, true, nil)
	mk("ended", 5, true, &endsBefore)
	mk("today", 0, true, nil)
	mk("soon", 3, true, nil)
	mk("a", 10, true, nil)
	mk("b", 11, true, nil)
	mk("c", 12, true, nil)

	got, err := repo.UpcomingSubscriptions(user, today, day(30), 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"today", "soon", "a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("got %d subscriptions, want %d", len(got), len(want))
	}
	for i, s := range got {
		if s.Label != want[i] {
			t.Errorf("position %d: got %q, want %q", i, s.Label, want[i])
		}
	}
}
