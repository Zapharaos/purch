package handlers

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Zapharaos/purch-backend/internal/documents"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/notifications"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

// Default dashboard windows; each can be overridden by a query param (see
// parseDashboardOptions).
const (
	dashboardListSize     = 5  // ?limit: items per list
	dashboardUpcomingDays = 30 // ?upcomingDays: horizon of upcoming subscriptions
	dashboardReturnDays   = 14 // ?returnDays: horizon of return deadlines
	dashboardWarrantyDays = 60 // ?warrantyDays: horizon of expiring warranties
	dashboardTrendMonths  = 12 // months of the spend trend, current one included
	dashboardCategoryTopN = 5  // categories shown in this month's split
)

// dashboardOptions are the effective windows of one dashboard request.
type dashboardOptions struct {
	limit, upcomingDays, returnDays, warrantyDays int
}

// parseDashboardOptions reads the optional window overrides. An out-of-range or
// non-numeric value is an error: limit in [1, 20], day horizons in [1, 365].
func parseDashboardOptions(r *http.Request) (dashboardOptions, error) {
	o := dashboardOptions{dashboardListSize, dashboardUpcomingDays, dashboardReturnDays, dashboardWarrantyDays}
	for _, p := range []struct {
		name     string
		dst      *int
		min, max int
	}{
		{"limit", &o.limit, 1, 20},
		{"upcomingDays", &o.upcomingDays, 1, 365},
		{"returnDays", &o.returnDays, 1, 365},
		{"warrantyDays", &o.warrantyDays, 1, 365},
	} {
		s := r.URL.Query().Get(p.name)
		if s == "" {
			continue
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < p.min || n > p.max {
			return o, fmt.Errorf("%s must be an integer between %d and %d", p.name, p.min, p.max)
		}
		*p.dst = n
	}
	return o, nil
}

// DashboardList is a short list of purchases plus the total number matching, so the
// client can render "5 of 12 — see all".
type DashboardList struct {
	Items []purchases.PurchaseWithRelations `json:"items"`
	Total int64                             `json:"total"`
}

// DashboardResponse aggregates the home screen in one call.
type DashboardResponse struct {
	// BaseCurrency is the user's analytics currency (the *Stats.base totals use it).
	BaseCurrency string `json:"baseCurrency"`
	// ThisMonth / LastMonth: purchases dated in the current / previous calendar month.
	ThisMonth purchases.Stats `json:"thisMonth"`
	LastMonth purchases.Stats `json:"lastMonth"`
	// PendingCashback: totals of cashbacks still expected or waiting for a payout.
	PendingCashback purchases.Stats `json:"pendingCashback"`
	// SpendTrend: spend per month over the last 12 months (current one included).
	// Months without purchases inside the range may be missing at its edges.
	SpendTrend purchases.Breakdown `json:"spendTrend"`
	// ThisMonthByCategory: this month's top categories by spend plus a remainder.
	ThisMonthByCategory purchases.Concentration `json:"thisMonthByCategory"`

	// Action lists. OverdueRefunds: expected refund date passed, not settled.
	OverdueRefunds DashboardList `json:"overdueRefunds"`
	// AwaitingDelivery: ordered or paid, not received yet (oldest first).
	AwaitingDelivery DashboardList `json:"awaitingDelivery"`
	// PendingCashbackItems: oldest pending cashbacks first.
	PendingCashbackItems DashboardList `json:"pendingCashbackItems"`
	// ReturnsClosingSoon: open purchases whose return deadline is within 14 days.
	ReturnsClosingSoon DashboardList `json:"returnsClosingSoon"`
	// WarrantiesExpiring: warranties ending within 60 days, soonest first.
	WarrantiesExpiring DashboardList `json:"warrantiesExpiring"`

	RecentPurchases       []purchases.PurchaseWithRelations `json:"recentPurchases"`
	UpcomingSubscriptions []purchases.Subscription          `json:"upcomingSubscriptions"`
	UnreadNotifications   int64                             `json:"unreadNotifications"`
	// OpenDrafts counts documents of the inbox still to review.
	OpenDrafts int64 `json:"openDrafts"`
}

// GetDashboard godoc
//
//	@ID				GetDashboard
//	@Summary		Get the home dashboard
//	@Description	Aggregates the authenticated user's home screen in one call: spend this month vs last month, pending cashback totals, purchases needing attention (overdue refunds, awaiting delivery, oldest pending cashbacks, return deadlines within 14 days, warranties ending within 60 days), recent purchases, subscriptions due in the next 30 days and the unread-notification count.
//	@Tags			Dashboard
//	@Produce		json
//	@Security		Bearer
//	@Param			limit			query		integer	false	"items per list (1-20, default 5)"
//	@Param			upcomingDays	query		integer	false	"horizon of upcoming subscriptions in days (1-365, default 30)"
//	@Param			returnDays		query		integer	false	"horizon of return deadlines in days (1-365, default 14)"
//	@Param			warrantyDays	query		integer	false	"horizon of expiring warranties in days (1-365, default 60)"
//	@Success		200	{object}	handlers.DashboardResponse	"dashboard"
//	@Failure		400	{object}	render.ErrorResponse		"Bad Request"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/dashboard [get]
func GetDashboard(w http.ResponseWriter, r *http.Request) {
	user, ok := GetUserFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	userID := user.ID
	repo := purchases.R()
	opts, err := parseDashboardOptions(r)
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}

	now := utils.GetNowTZ()
	today := utils.NewDate(now.Year(), now.Month(), now.Day())
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	thisFrom := utils.Date{Time: monthStart}
	lastFrom := utils.Date{Time: monthStart.AddDate(0, -1, 0)}
	lastTo := utils.Date{Time: monthStart.AddDate(0, 0, -1)}

	resp := DashboardResponse{BaseCurrency: user.BaseCurrency}
	returnTo := utils.Date{Time: today.AddDate(0, 0, opts.returnDays)}
	warrantyTo := utils.Date{Time: today.AddDate(0, 0, opts.warrantyDays)}
	upcomingTo := utils.Date{Time: today.AddDate(0, 0, opts.upcomingDays)}
	trendFrom := utils.Date{Time: monthStart.AddDate(0, -(dashboardTrendMonths - 1), 0)}

	// Every block is independent: run them concurrently, first error wins.
	var g errgroup.Group
	stats := []struct {
		dst    *purchases.Stats
		filter purchases.ListFilter
	}{
		{&resp.ThisMonth, purchases.ListFilter{DateFrom: &thisFrom, DateTo: &today}},
		{&resp.LastMonth, purchases.ListFilter{DateFrom: &lastFrom, DateTo: &lastTo}},
		{&resp.PendingCashback, purchases.ListFilter{CashbackStatuses: purchases.PendingCashbackStatuses}},
	}
	for _, st := range stats {
		g.Go(func() error {
			res, err := repo.Stats(userID, st.filter)
			*st.dst = res
			return err
		})
	}

	lists := []struct {
		dst    *DashboardList
		filter purchases.ListFilter
	}{
		{&resp.OverdueRefunds, purchases.ListFilter{RefundOverdueAsOf: &today, SortBy: "purchasedAt", SortDir: "asc"}},
		{&resp.AwaitingDelivery, purchases.ListFilter{Statuses: purchases.AwaitingDeliveryStatuses, ExcludeSubscriptions: true, SortBy: "purchasedAt", SortDir: "asc"}},
		{&resp.PendingCashbackItems, purchases.ListFilter{CashbackStatuses: purchases.PendingCashbackStatuses, SortBy: "purchasedAt", SortDir: "asc"}},
		{&resp.ReturnsClosingSoon, purchases.ListFilter{Statuses: purchases.OpenStatuses, ReturnDeadlineFrom: &today, ReturnDeadlineTo: &returnTo, SortBy: "returnDeadline", SortDir: "asc"}},
		{&resp.WarrantiesExpiring, purchases.ListFilter{Statuses: purchases.WarrantyRelevantStatuses, WarrantyUntilFrom: &today, WarrantyUntilTo: &warrantyTo, SortBy: "warrantyUntil", SortDir: "asc"}},
	}
	for _, l := range lists {
		g.Go(func() error {
			l.filter.Limit = uint64(opts.limit)
			items, total, err := repo.List(userID, l.filter)
			*l.dst = DashboardList{Items: nonNilPurchases(items), Total: total}
			return err
		})
	}

	g.Go(func() error {
		recent, _, err := repo.List(userID, purchases.ListFilter{Limit: uint64(opts.limit), SortBy: "purchasedAt", SortDir: "desc"})
		resp.RecentPurchases = nonNilPurchases(recent)
		return err
	})
	g.Go(func() error {
		subs, err := repo.UpcomingSubscriptions(userID, today, upcomingTo, opts.limit)
		if subs == nil {
			subs = []purchases.Subscription{}
		}
		resp.UpcomingSubscriptions = subs
		return err
	})

	g.Go(func() (err error) {
		resp.SpendTrend, err = repo.Breakdown(userID, purchases.ListFilter{DateFrom: &trendFrom, DateTo: &today}, purchases.BreakdownByMonth)
		return
	})
	g.Go(func() error {
		b, err := repo.Breakdown(userID, purchases.ListFilter{DateFrom: &thisFrom, DateTo: &today}, purchases.BreakdownByCategory)
		resp.ThisMonthByCategory = purchases.ConcentrationFromBreakdown(b, dashboardCategoryTopN)
		return err
	})

	if err := g.Wait(); err != nil {
		render.Error(w, r, err, "Dashboard")
		return
	}

	// The badge is a nicety: never fail the whole dashboard over it.
	if nr := notifications.R(); nr != nil {
		if n, err := nr.CountUnread(userID); err == nil {
			resp.UnreadNotifications = n
		} else {
			zap.L().Warn("dashboard: unread notifications count", zap.Error(err))
		}
	}

	if dr := documents.R(); dr != nil {
		if n, err := dr.CountOpenDrafts(userID); err == nil {
			resp.OpenDrafts = n
		} else {
			zap.L().Warn("dashboard: open drafts count", zap.Error(err))
		}
	}

	render.JSON(w, r, resp)
}

// nonNilPurchases makes empty lists serialize as [] rather than null.
func nonNilPurchases(items []purchases.PurchaseWithRelations) []purchases.PurchaseWithRelations {
	if items == nil {
		return []purchases.PurchaseWithRelations{}
	}
	return items
}
