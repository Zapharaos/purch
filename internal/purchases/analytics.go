package purchases

import (
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

// Analytics bundles everything the analytics page shows for one filter set, so
// the client makes a single request instead of one per chart.
type Analytics struct {
	Stats            Stats     `json:"stats"`
	ByMonth          Breakdown `json:"byMonth"`
	ByBrand          Breakdown `json:"byBrand"`
	ByPlatform       Breakdown `json:"byPlatform"`
	ByCategory       Breakdown `json:"byCategory"`
	ByCashbackStatus Breakdown `json:"byCashbackStatus"`
	Histogram        Breakdown `json:"histogram"`
	// Pareto views; brand and category reuse the breakdowns above.
	ConcentrationByBroker   Concentration `json:"concentrationByBroker"`
	ConcentrationByBrand    Concentration `json:"concentrationByBrand"`
	ConcentrationByCategory Concentration `json:"concentrationByCategory"`
}

// BuildAnalytics runs the analytics queries concurrently on repo and derives the
// concentration views from the reference breakdowns (no extra query for them).
func BuildAnalytics(repo Repository, userID uuid.UUID, filter ListFilter, topN int) (Analytics, error) {
	var a Analytics
	var byBroker Breakdown
	var g errgroup.Group
	g.Go(func() (err error) { a.Stats, err = repo.Stats(userID, filter); return })
	g.Go(func() (err error) { a.Histogram, err = repo.AmountHistogram(userID, filter); return })
	for dim, dst := range map[BreakdownDimension]*Breakdown{
		BreakdownByMonth:          &a.ByMonth,
		BreakdownByBroker:         &byBroker,
		BreakdownByBrand:          &a.ByBrand,
		BreakdownByPlatform:       &a.ByPlatform,
		BreakdownByCategory:       &a.ByCategory,
		BreakdownByCashbackStatus: &a.ByCashbackStatus,
	} {
		g.Go(func() (err error) { *dst, err = repo.Breakdown(userID, filter, dim); return })
	}
	if err := g.Wait(); err != nil {
		return Analytics{}, err
	}
	a.ConcentrationByBroker = ConcentrationFromBreakdown(byBroker, topN)
	a.ConcentrationByBrand = ConcentrationFromBreakdown(a.ByBrand, topN)
	a.ConcentrationByCategory = ConcentrationFromBreakdown(a.ByCategory, topN)
	return a, nil
}
