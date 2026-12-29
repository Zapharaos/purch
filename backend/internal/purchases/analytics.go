package purchases

import (
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

// Analytics bundles everything the analytics page shows for one filter set, so
// the client makes a single request instead of one per chart.
type Analytics struct {
	Stats Stats `json:"stats"`
	// Previous holds the totals of the period of the same length right before
	// [dateFrom, dateTo], with the same other filters. Set only when both dates are.
	Previous         *Stats    `json:"previous,omitempty"`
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
	if prev, ok := PreviousPeriod(filter); ok {
		g.Go(func() error {
			st, err := repo.Stats(userID, prev)
			a.Previous = &st
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return Analytics{}, err
	}
	a.ConcentrationByBroker = ConcentrationFromBreakdown(byBroker, topN)
	a.ConcentrationByBrand = ConcentrationFromBreakdown(a.ByBrand, topN)
	a.ConcentrationByCategory = ConcentrationFromBreakdown(a.ByCategory, topN)
	return a, nil
}

// PreviousPeriod returns filter shifted to the period of the same length that ends
// the day before filter.DateFrom (both bounds inclusive). ok is false unless both
// dates are set and in order.
func PreviousPeriod(filter ListFilter) (ListFilter, bool) {
	if filter.DateFrom == nil || filter.DateTo == nil || filter.DateFrom.IsZero() || filter.DateTo.IsZero() {
		return ListFilter{}, false
	}
	from, to := filter.DateFrom.Time, filter.DateTo.Time
	if to.Before(from) {
		return ListFilter{}, false
	}
	days := int(to.Sub(from).Hours()/24 + 0.5) // inclusive length - 1
	prevTo := utils.Date{Time: from.AddDate(0, 0, -1)}
	prevFrom := utils.Date{Time: prevTo.AddDate(0, 0, -days)}
	prev := filter
	prev.DateFrom, prev.DateTo = &prevFrom, &prevTo
	return prev, true
}
