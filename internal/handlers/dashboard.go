package handlers

import (
	"net/http"
	"sort"
	"time"

	"github.com/Zapharaos/purch-backend/internal/documents"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/notifications"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// dashboardListSize caps every list shown on the dashboard.
const dashboardListSize = 5

// dashboardUpcomingDays is the horizon of the "upcoming subscriptions" list.
const dashboardUpcomingDays = 30

// Horizons of the after-sales deadline lists.
const (
	dashboardReturnDays   = 14
	dashboardWarrantyDays = 60
)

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
//	@Success		200	{object}	handlers.DashboardResponse	"dashboard"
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

	now := utils.GetNowTZ()
	today := utils.NewDate(now.Year(), now.Month(), now.Day())
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	thisFrom := utils.Date{Time: monthStart}
	lastFrom := utils.Date{Time: monthStart.AddDate(0, -1, 0)}
	lastTo := utils.Date{Time: monthStart.AddDate(0, 0, -1)}

	resp := DashboardResponse{BaseCurrency: user.BaseCurrency}
	var err error

	if resp.ThisMonth, err = repo.Stats(userID, purchases.ListFilter{DateFrom: &thisFrom, DateTo: &today}); err != nil {
		render.Error(w, r, err, "Dashboard stats")
		return
	}
	if resp.LastMonth, err = repo.Stats(userID, purchases.ListFilter{DateFrom: &lastFrom, DateTo: &lastTo}); err != nil {
		render.Error(w, r, err, "Dashboard stats")
		return
	}
	pending := purchases.ListFilter{CashbackStatuses: purchases.PendingCashbackStatuses}
	if resp.PendingCashback, err = repo.Stats(userID, pending); err != nil {
		render.Error(w, r, err, "Dashboard stats")
		return
	}

	returnTo := utils.Date{Time: today.AddDate(0, 0, dashboardReturnDays)}
	warrantyTo := utils.Date{Time: today.AddDate(0, 0, dashboardWarrantyDays)}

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
		l.filter.Limit = dashboardListSize
		items, total, err := repo.List(userID, l.filter)
		if err != nil {
			render.Error(w, r, err, "Dashboard lists")
			return
		}
		*l.dst = DashboardList{Items: nonNilPurchases(items), Total: total}
	}

	recent, _, err := repo.List(userID, purchases.ListFilter{Limit: dashboardListSize, SortBy: "purchasedAt", SortDir: "desc"})
	if err != nil {
		render.Error(w, r, err, "Dashboard recent purchases")
		return
	}
	resp.RecentPurchases = nonNilPurchases(recent)

	if resp.UpcomingSubscriptions, err = upcomingSubscriptions(userID, today); err != nil {
		render.Error(w, r, err, "Dashboard subscriptions")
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

// upcomingSubscriptions returns the user's active subscriptions due within the
// dashboard horizon (and not ended by then), soonest first.
func upcomingSubscriptions(userID uuid.UUID, today utils.Date) ([]purchases.Subscription, error) {
	subs, err := purchases.R().ListSubscriptions(userID)
	if err != nil {
		return nil, err
	}
	horizon := today.AddDate(0, 0, dashboardUpcomingDays)
	out := make([]purchases.Subscription, 0, len(subs))
	for _, s := range subs {
		next := s.NextOccurrenceAt.Time
		if !s.Active || next.Before(today.Time) || next.After(horizon) {
			continue
		}
		if !s.EndAt.IsZero() && s.EndAt.Before(next) {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NextOccurrenceAt.Before(out[j].NextOccurrenceAt.Time) })
	if len(out) > dashboardListSize {
		out = out[:dashboardListSize]
	}
	return out, nil
}

// nonNilPurchases makes empty lists serialize as [] rather than null.
func nonNilPurchases(items []purchases.PurchaseWithRelations) []purchases.PurchaseWithRelations {
	if items == nil {
		return []purchases.PurchaseWithRelations{}
	}
	return items
}
