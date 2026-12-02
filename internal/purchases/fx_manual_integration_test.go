package purchases

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/fx"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// fixedFX is a test fx.Service converting USD->EUR at a fixed rate.
type fixedFX struct{ rate float64 }

func (f fixedFX) Enabled() bool               { return true }
func (f fixedFX) DefaultBaseCurrency() string { return "EUR" }
func (f fixedFX) RateOn(_ utils.Date, from, to string) (float64, bool, error) {
	if from == to {
		return 1, true, nil
	}
	return f.rate, true, nil
}

func getPurchase(t *testing.T, repo Repository, user, id uuid.UUID) PurchaseWithRelations {
	t.Helper()
	p, found, err := repo.Get(user, id)
	if err != nil || !found {
		t.Fatalf("get purchase: found=%v err=%v", found, err)
	}
	return p
}

// A foreign-currency purchase gets an estimated base price; a manual base price
// survives re-projections (rate change, item edits), and null reverts to the estimate.
func TestPurchaseManualBasePrice(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)
	restore := fx.ReplaceGlobals(fixedFX{rate: 0.9})
	defer restore()

	in := PurchaseInput{Label: "SaaS", Currency: "USD", PriceCents: 2000, Status: StatusPaid, PurchasedAt: Today()}
	in.Normalize()
	id, err := repo.Create(user, in)
	if err != nil {
		t.Fatal(err)
	}
	p := getPurchase(t, repo, user, id)
	if p.PriceBaseCents == nil || *p.PriceBaseCents != 1800 || p.PriceBaseManual {
		t.Fatalf("estimate = %v manual=%v, want 1800 estimate", p.PriceBaseCents, p.PriceBaseManual)
	}
	if p.BaseCurrency == nil || *p.BaseCurrency != "EUR" {
		t.Fatalf("base currency = %v", p.BaseCurrency)
	}

	actual := int64(1850)
	if err := repo.Patch(user, id, PurchasePatch{PriceBaseCents: utils.Optional[*int64]{Present: true, Value: &actual}}); err != nil {
		t.Fatal(err)
	}
	p = getPurchase(t, repo, user, id)
	if p.PriceBaseCents == nil || *p.PriceBaseCents != 1850 || !p.PriceBaseManual {
		t.Fatalf("manual = %v manual=%v, want 1850 manual", p.PriceBaseCents, p.PriceBaseManual)
	}

	// A rate change + re-projection (e.g. the daily refresh) keeps the manual value.
	fx.ReplaceGlobals(fixedFX{rate: 0.5})
	if err := repo.ReprojectUser(user); err != nil {
		t.Fatal(err)
	}
	p = getPurchase(t, repo, user, id)
	if p.PriceBaseCents == nil || *p.PriceBaseCents != 1850 {
		t.Fatalf("manual overwritten: %v", p.PriceBaseCents)
	}
	if p.FxRate == nil || *p.FxRate < 0.92 || *p.FxRate > 0.93 {
		t.Fatalf("implied rate = %v, want 0.925", p.FxRate)
	}

	// Explicit null reverts to the (current) estimate.
	if err := repo.Patch(user, id, PurchasePatch{PriceBaseCents: utils.Optional[*int64]{Present: true}}); err != nil {
		t.Fatal(err)
	}
	p = getPurchase(t, repo, user, id)
	if p.PriceBaseCents == nil || *p.PriceBaseCents != 1000 || p.PriceBaseManual {
		t.Fatalf("revert = %v manual=%v, want 1000 estimate", p.PriceBaseCents, p.PriceBaseManual)
	}
}

// A USD subscription exposes its EUR estimate at today's rate.
func TestSubscriptionBaseEstimate(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)
	restore := fx.ReplaceGlobals(fixedFX{rate: 0.9})
	defer restore()

	subID, err := repo.CreateSubscription(user, SubscriptionInput{
		Label: "API", Currency: "USD", AmountCents: 1000,
		IntervalUnit: IntervalMonth, IntervalCount: 1, StartAt: utils.Date{Time: Today().Time.AddDate(0, -1, 0)}, GeneratePast: true, SharePercent: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, found, err := repo.GetSubscription(user, subID)
	if err != nil || !found {
		t.Fatal(err)
	}
	if sub.AmountBaseEstimateCents == nil || *sub.AmountBaseEstimateCents != 900 || sub.BaseCurrency != "EUR" {
		t.Fatalf("estimate = %v %s, want 900 EUR", sub.AmountBaseEstimateCents, sub.BaseCurrency)
	}
}

// Stats of a USD subscription are also given in EUR (occurrence base prices).
func TestSubscriptionStatsBase(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)
	restore := fx.ReplaceGlobals(fixedFX{rate: 0.5})
	defer restore()

	subID, err := repo.CreateSubscription(user, SubscriptionInput{
		Label: "API", Currency: "USD", AmountCents: 1000,
		IntervalUnit: IntervalMonth, IntervalCount: 1,
		StartAt: utils.Date{Time: Today().Time.AddDate(0, -2, 0)}, GeneratePast: true, SharePercent: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := repo.SubscriptionStats(user, subID)
	if err != nil {
		t.Fatal(err)
	}
	if st.BaseCurrency != "EUR" || st.OccurrenceCount == 0 ||
		st.TotalSpentBaseCents != st.TotalSpentCents/2 || st.MonthlyCostBaseCents != 500 {
		t.Fatalf("base stats = %+v", st)
	}
	if p := st.Purchases[0]; p.AmountBaseCents == nil || *p.AmountBaseCents != 500 {
		t.Fatalf("purchase base = %v", p.AmountBaseCents)
	}
	if n := len(st.Cumulative); st.Cumulative[n-1].BaseCents != st.TotalSpentBaseCents {
		t.Fatalf("cumulative base = %+v", st.Cumulative)
	}
}
