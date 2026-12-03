package purchases_test

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/purchases/mocks"
	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
)

// BuildAnalytics makes one query per chart and derives the Pareto views from the
// reference breakdowns instead of querying them again.
func TestBuildAnalytics(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	user := uuid.New()
	f := purchases.ListFilter{}

	brand := purchases.Breakdown{Dimension: "brand", Buckets: []purchases.BreakdownBucket{
		{Key: "x", ByCurrency: []purchases.CurrencyStats{{Currency: "EUR", Count: 1, TotalSpentCents: 10}}},
	}}
	repo.EXPECT().Stats(user, f).Return(purchases.Stats{Count: 1}, nil)
	repo.EXPECT().AmountHistogram(user, f).Return(purchases.Breakdown{Dimension: "amountRange"}, nil)
	for _, dim := range []purchases.BreakdownDimension{
		purchases.BreakdownByMonth, purchases.BreakdownByBroker, purchases.BreakdownByPlatform,
		purchases.BreakdownByCategory, purchases.BreakdownByCashbackStatus,
	} {
		repo.EXPECT().Breakdown(user, f, dim).Return(purchases.Breakdown{Dimension: string(dim)}, nil)
	}
	repo.EXPECT().Breakdown(user, f, purchases.BreakdownByBrand).Return(brand, nil)
	// No Concentration call is expected: gomock fails the test if one happens.

	a, err := purchases.BuildAnalytics(repo, user, f, 3)
	if err != nil {
		t.Fatal(err)
	}
	if a.Stats.Count != 1 || a.Histogram.Dimension != "amountRange" || a.ByBrand.Dimension != "brand" {
		t.Errorf("unexpected analytics: %+v", a)
	}
	cb := a.ConcentrationByBrand
	if cb.TopN != 3 || len(cb.ByCurrency) != 1 || cb.ByCurrency[0].Slices[0].Key != "x" {
		t.Errorf("brand concentration: %+v", cb)
	}
}
