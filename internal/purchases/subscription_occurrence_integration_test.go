package purchases

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

func listSubPurchases(t *testing.T, repo Repository, user, subID uuid.UUID) []PurchaseWithRelations {
	t.Helper()
	all, _, err := repo.List(user, ListFilter{SortBy: "purchasedAt", SortDir: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	var out []PurchaseWithRelations
	for _, p := range all {
		if p.SubscriptionID != nil && *p.SubscriptionID == subID {
			out = append(out, p)
		}
	}
	return out
}

// Past occurrences are generated as paid (no delivery workflow) and never show
// up in the "awaiting delivery" list; a manually edited occurrence (date and
// amount) survives a version change applied to the generated purchases.
func TestSubscriptionOccurrencesPaidAndEditable(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)
	today := Today()
	start := utils.Date{Time: today.Time.AddDate(0, -3, 0)}

	subID, err := repo.CreateSubscription(user, SubscriptionInput{
		Label: "Streaming", Currency: "EUR", AmountCents: 1000,
		IntervalUnit: IntervalMonth, IntervalCount: 1, StartAt: start, GeneratePast: true, SharePercent: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	ps := listSubPurchases(t, repo, user, subID)
	if len(ps) < 3 {
		t.Fatalf("expected past occurrences, got %d", len(ps))
	}
	for _, p := range ps {
		if dateNotAfter(p.PurchasedAt, today) && p.Status != StatusPaid {
			t.Errorf("occurrence %s status=%s, want paid", ymd(p.PurchasedAt), p.Status)
		}
	}

	awaiting, _, err := repo.List(user, ListFilter{Statuses: AwaitingDeliveryStatuses, ExcludeSubscriptions: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(awaiting) != 0 {
		t.Fatalf("subscription occurrences listed as awaiting delivery: %d", len(awaiting))
	}

	// Edit one occurrence: out-of-plan charge, moved by two days.
	edited := ps[1]
	newDate := utils.Date{Time: edited.PurchasedAt.Time.AddDate(0, 0, 2)}
	if err := repo.Patch(user, edited.ID, PurchasePatch{
		PurchasedAt: utils.Optional[utils.Date]{Present: true, Value: newDate},
		Items: utils.Optional[[]PurchaseItemInput]{Present: true, Value: []PurchaseItemInput{
			{Label: "Streaming", Quantity: 1, UnitPriceCents: 2345},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	// Price rise applied from the start: every other occurrence is recomputed.
	vs, err := repo.ListSubscriptionVersions(user, subID)
	if err != nil || len(vs) != 1 {
		t.Fatalf("versions: %v %d", err, len(vs))
	}
	if _, err := repo.UpdateSubscriptionVersion(user, subID, vs[0].ID, SubscriptionVersionInput{
		EffectiveFrom: start, AmountCents: 1500, IntervalUnit: IntervalMonth, IntervalCount: 1, Apply: true,
	}); err != nil {
		t.Fatal(err)
	}

	after := listSubPurchases(t, repo, user, subID)
	if len(after) != len(ps) {
		t.Fatalf("occurrence count changed: %d -> %d", len(ps), len(after))
	}
	for _, p := range after {
		if p.ID == edited.ID {
			if !p.SubscriptionLocked || p.PriceCents != 2345 || ymd(p.PurchasedAt) != ymd(newDate) {
				t.Errorf("edited occurrence overwritten: locked=%v price=%d date=%s", p.SubscriptionLocked, p.PriceCents, ymd(p.PurchasedAt))
			}
			continue
		}
		if p.PriceCents != 1500 {
			t.Errorf("occurrence %s price=%d, want 1500", ymd(p.PurchasedAt), p.PriceCents)
		}
	}
}
