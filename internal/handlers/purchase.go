package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// CreatePurchase godoc
//
//	@ID				CreatePurchase
//	@Summary		Create a purchase
//	@Description	Creates a purchase for the currently authenticated user.
//	@Tags			Purchases
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			request	body		purchases.PurchaseInput	true	"purchase payload"
//	@Success		200		{object}	purchases.PurchaseWithRelations	"created purchase"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases [post]
func CreatePurchase(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	var input purchases.PurchaseInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("PurchaseInput json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	id, err := purchases.R().Create(userID, input)
	if err != nil {
		if errors.Is(err, purchases.ErrReferenceNotOwned) {
			render.BadRequest(w, r, err)
			return
		}
		render.Error(w, r, err, "Create purchase")
		return
	}

	created, found, err := purchases.R().Get(userID, id)
	if err != nil || !found {
		zap.L().Error("Cannot load purchase after creation", zap.String("uuid", id.String()), zap.Error(err))
		render.Error(w, r, nil, "")
		return
	}

	render.JSON(w, r, created)
}

// GetPurchase godoc
//
//	@ID				GetPurchase
//	@Summary		Get a purchase
//	@Description	Gets one of the authenticated user's purchases by id.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"purchase id"	format(uuid)
//	@Success		200	{object}	purchases.PurchaseWithRelations	"purchase"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id} [get]
func GetPurchase(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	purchase, found, err := purchases.R().Get(userID, id)
	if err != nil {
		render.Error(w, r, err, "Get purchase")
		return
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	render.JSON(w, r, purchase)
}

// ListPurchases godoc
//
//	@ID				ListPurchases
//	@Summary		List purchases
//	@Description	Lists the authenticated user's purchases with filtering, sorting and pagination.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			refundOverdue	query		boolean	false	"only purchases whose expected refund date has passed and that are not settled yet"
//	@Param			returnDeadlineFrom	query	string	false	"return deadline from (YYYY-MM-DD); excludes purchases without one"
//	@Param			returnDeadlineTo	query	string	false	"return deadline to (YYYY-MM-DD)"
//	@Param			warrantyUntilFrom	query	string	false	"warranty end from (YYYY-MM-DD) — e.g. today for \"still under warranty\""
//	@Param			warrantyUntilTo	query	string	false	"warranty end to (YYYY-MM-DD)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Param			sortBy		query		string	false	"sort field: purchasedAt, createdAt, priceCents, cashbackCents, status, returnDeadline, warrantyUntil"
//	@Param			sortDir		query		string	false	"asc or desc"
//	@Param			limit		query		integer	false	"page size (default 25, max 200)"
//	@Param			offset		query		integer	false	"page offset"
//	@Success		200	{object}	purchases.ListResult	"page of purchases"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases [get]
func ListPurchases(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	filter, err := parseListFilter(r)
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}

	items, total, err := purchases.R().List(userID, filter)
	if err != nil {
		render.Error(w, r, err, "List purchases")
		return
	}

	filter.Normalize()
	render.JSON(w, r, purchases.ListResult{
		Items:  items,
		Total:  total,
		Limit:  filter.Limit,
		Offset: filter.Offset,
	})
}

// PatchPurchase godoc
//
//	@ID				PatchPurchase
//	@Summary		Partially update a purchase
//	@Description	Updates only the provided fields of a purchase (including status and category/tag links).
//	@Tags			Purchases
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string					true	"purchase id"	format(uuid)
//	@Param			request	body		purchases.PurchasePatch	true	"partial purchase payload"
//	@Success		200		{object}	purchases.PurchaseWithRelations	"updated purchase"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		404		{string}	string					"Not Found"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id} [patch]
func PatchPurchase(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	var patch purchases.PurchasePatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		zap.L().Warn("PurchasePatch json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	if ok, err := patch.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	if err := purchases.R().Patch(userID, id, patch); err != nil {
		switch {
		case errors.Is(err, purchases.ErrNotFound):
			w.WriteHeader(http.StatusNotFound)
		case errors.Is(err, purchases.ErrReferenceNotOwned), errors.Is(err, purchases.ErrPriceWithItems):
			render.BadRequest(w, r, err)
		default:
			render.Error(w, r, err, "Patch purchase")
		}
		return
	}

	updated, found, err := purchases.R().Get(userID, id)
	if err != nil || !found {
		render.Error(w, r, nil, "")
		return
	}
	render.JSON(w, r, updated)
}

// DeletePurchase godoc
//
//	@ID				DeletePurchase
//	@Summary		Delete a purchase
//	@Description	Soft-deletes one of the authenticated user's purchases.
//	@Tags			Purchases
//	@Security		Bearer
//	@Param			id	path	string	true	"purchase id"	format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id} [delete]
func DeletePurchase(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	if err := purchases.R().Delete(userID, id); err != nil {
		if errors.Is(err, purchases.ErrNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Delete purchase")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// GetPurchaseStats godoc
//
//	@ID				GetPurchaseStats
//	@Summary		Aggregated purchase statistics
//	@Description	Returns financial totals (spent, cashback, refunded, margin…) over the filtered set. Accepts the same filters as the list endpoint (pagination/sort ignored).
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Stats			"aggregated stats"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats [get]
func GetPurchaseStats(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	filter, err := parseListFilter(r)
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}

	stats, err := purchases.R().Stats(userID, filter)
	if err != nil {
		render.Error(w, r, err, "Purchase stats")
		return
	}
	render.JSON(w, r, stats)
}

// getPurchaseBreakdown is the shared body of the per-dimension breakdown
// endpoints: it authenticates, parses the same filters as the list/stats
// endpoints, then groups along dim.
func getPurchaseBreakdown(w http.ResponseWriter, r *http.Request, dim purchases.BreakdownDimension) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	filter, err := parseListFilter(r)
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}

	breakdown, err := purchases.R().Breakdown(userID, filter, dim)
	if err != nil {
		render.Error(w, r, err, "Purchase breakdown")
		return
	}
	render.JSON(w, r, breakdown)
}

// GetPurchaseStatsByMonth godoc
//
//	@ID				GetPurchaseStatsByMonth
//	@Summary		Purchase stats grouped by month
//	@Description	Per-currency financial totals grouped by purchase month (YYYY-MM). Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Breakdown		"monthly breakdown"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/by-month [get]
func GetPurchaseStatsByMonth(w http.ResponseWriter, r *http.Request) {
	getPurchaseBreakdown(w, r, purchases.BreakdownByMonth)
}

// GetPurchaseStatsByBroker godoc
//
//	@ID				GetPurchaseStatsByBroker
//	@Summary		Purchase stats grouped by broker
//	@Description	Per-currency financial totals grouped by broker. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Breakdown		"broker breakdown"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/by-broker [get]
func GetPurchaseStatsByBroker(w http.ResponseWriter, r *http.Request) {
	getPurchaseBreakdown(w, r, purchases.BreakdownByBroker)
}

// GetPurchaseStatsByBrand godoc
//
//	@ID				GetPurchaseStatsByBrand
//	@Summary		Purchase stats grouped by brand
//	@Description	Per-currency financial totals grouped by brand. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Breakdown		"brand breakdown"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/by-brand [get]
func GetPurchaseStatsByBrand(w http.ResponseWriter, r *http.Request) {
	getPurchaseBreakdown(w, r, purchases.BreakdownByBrand)
}

// GetPurchaseStatsByPlatform godoc
//
//	@ID				GetPurchaseStatsByPlatform
//	@Summary		Purchase stats grouped by platform
//	@Description	Per-currency financial totals grouped by platform. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Breakdown		"platform breakdown"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/by-platform [get]
func GetPurchaseStatsByPlatform(w http.ResponseWriter, r *http.Request) {
	getPurchaseBreakdown(w, r, purchases.BreakdownByPlatform)
}

// GetPurchaseStatsByCategory godoc
//
//	@ID				GetPurchaseStatsByCategory
//	@Summary		Purchase stats grouped by category (collection)
//	@Description	Per-currency financial totals grouped by category. Each purchase belongs to at most one category, so totals do not double-count. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Breakdown		"category breakdown"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/by-category [get]
func GetPurchaseStatsByCategory(w http.ResponseWriter, r *http.Request) {
	getPurchaseBreakdown(w, r, purchases.BreakdownByCategory)
}

// GetPurchaseStatsByCashbackStatus godoc
//
//	@ID				GetPurchaseStatsByCashbackStatus
//	@Summary		Purchase stats grouped by cashback status
//	@Description	Per-currency financial totals grouped by cashback status. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Breakdown		"cashback status breakdown"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/by-cashback-status [get]
func GetPurchaseStatsByCashbackStatus(w http.ResponseWriter, r *http.Request) {
	getPurchaseBreakdown(w, r, purchases.BreakdownByCashbackStatus)
}

// GetPurchaseStatsHistogram godoc
//
//	@ID				GetPurchaseStatsHistogram
//	@Summary		Purchase amount distribution
//	@Description	Per-currency counts and totals bucketed into fixed price tiers. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Breakdown		"amount histogram"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/histogram [get]
func GetPurchaseStatsHistogram(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	filter, err := parseListFilter(r)
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	histogram, err := purchases.R().AmountHistogram(userID, filter)
	if err != nil {
		render.Error(w, r, err, "Purchase histogram")
		return
	}
	render.JSON(w, r, histogram)
}

// GetPurchaseAnalytics godoc
//
//	@ID				GetPurchaseAnalytics
//	@Summary		All analytics charts in one call
//	@Description	Totals, the monthly/brand/platform/category/cashback-status breakdowns, the amount histogram and the broker/brand/category Pareto views for one filter set. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			topN	query		integer	false	"number of top entries (default 5)"
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Analytics		"analytics"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/analytics [get]
func GetPurchaseAnalytics(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	filter, err := parseListFilter(r)
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	topN, ok := parseTopN(w, r)
	if !ok {
		return
	}
	analytics, err := purchases.BuildAnalytics(purchases.R(), userID, filter, topN)
	if err != nil {
		render.Error(w, r, err, "Purchase analytics")
		return
	}
	render.JSON(w, r, analytics)
}

// parseTopN reads the optional topN query param (default 5). On an invalid value
// it writes a 400 and returns false.
func parseTopN(w http.ResponseWriter, r *http.Request) (int, bool) {
	s := r.URL.Query().Get("topN")
	if s == "" {
		return 5, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		render.BadRequest(w, r, nil)
		return 0, false
	}
	return n, true
}

// getConcentration is the shared body of the Pareto/concentration endpoints. It
// reads the optional topN query param (default 5) and groups along dim.
func getConcentration(w http.ResponseWriter, r *http.Request, dim purchases.BreakdownDimension) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	filter, err := parseListFilter(r)
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	topN, ok := parseTopN(w, r)
	if !ok {
		return
	}
	concentration, err := purchases.R().Concentration(userID, filter, dim, topN)
	if err != nil {
		render.Error(w, r, err, "Purchase concentration")
		return
	}
	render.JSON(w, r, concentration)
}

// GetPurchaseConcentrationByBroker godoc
//
//	@ID				GetPurchaseConcentrationByBroker
//	@Summary		Spending concentration by broker (Pareto)
//	@Description	Per-currency top-N brokers by spend plus an aggregated remainder. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			topN	query		integer	false	"number of top entries (default 5)"
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Concentration	"broker concentration"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/concentration/by-broker [get]
func GetPurchaseConcentrationByBroker(w http.ResponseWriter, r *http.Request) {
	getConcentration(w, r, purchases.BreakdownByBroker)
}

// GetPurchaseConcentrationByBrand godoc
//
//	@ID				GetPurchaseConcentrationByBrand
//	@Summary		Spending concentration by brand (Pareto)
//	@Description	Per-currency top-N brands by spend plus an aggregated remainder. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			topN	query		integer	false	"number of top entries (default 5)"
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Concentration	"brand concentration"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/concentration/by-brand [get]
func GetPurchaseConcentrationByBrand(w http.ResponseWriter, r *http.Request) {
	getConcentration(w, r, purchases.BreakdownByBrand)
}

// GetPurchaseConcentrationByCategory godoc
//
//	@ID				GetPurchaseConcentrationByCategory
//	@Summary		Spending concentration by category (Pareto)
//	@Description	Per-currency top-N categories (collections) by spend plus an aggregated remainder. Accepts the same filters as the list endpoint.
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			topN	query		integer	false	"number of top entries (default 5)"
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels and attached document text"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Success		200	{object}	purchases.Concentration	"category concentration"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/stats/concentration/by-category [get]
func GetPurchaseConcentrationByCategory(w http.ResponseWriter, r *http.Request) {
	getConcentration(w, r, purchases.BreakdownByCategory)
}

// parseListFilter builds a ListFilter from the request query string. Invalid
// UUIDs, dates or numbers produce a 400 via the returned error.
func parseListFilter(r *http.Request) (purchases.ListFilter, error) {
	q := r.URL.Query()
	var f purchases.ListFilter

	if v := q.Get("status"); v != "" {
		for _, s := range strings.Split(v, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if !purchases.IsValidStatus(s) {
				return f, errors.New("invalid status: " + s)
			}
			f.Statuses = append(f.Statuses, s)
		}
	}

	if v := q.Get("cashbackStatus"); v != "" {
		for _, s := range strings.Split(v, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if !purchases.IsValidCashbackStatus(s) {
				return f, errors.New("invalid cashback status: " + s)
			}
			f.CashbackStatuses = append(f.CashbackStatuses, s)
		}
	}

	var err error
	if f.CategoryIDs, err = parseUUIDList(q.Get("categoryIds")); err != nil {
		return f, err
	}
	if f.TagIDs, err = parseUUIDList(q.Get("tagIds")); err != nil {
		return f, err
	}
	if f.NotebookIDs, err = parseUUIDList(q.Get("notebookIds")); err != nil {
		return f, err
	}
	if f.BrandID, err = parseOptionalUUID(q.Get("brandId")); err != nil {
		return f, err
	}
	if f.PlatformID, err = parseOptionalUUID(q.Get("platformId")); err != nil {
		return f, err
	}
	if f.BrokerID, err = parseOptionalUUID(q.Get("brokerId")); err != nil {
		return f, err
	}
	if f.DateFrom, err = parseOptionalDate(q.Get("dateFrom")); err != nil {
		return f, err
	}
	if f.DateTo, err = parseOptionalDate(q.Get("dateTo")); err != nil {
		return f, err
	}
	if f.ReturnDeadlineFrom, err = parseOptionalDate(q.Get("returnDeadlineFrom")); err != nil {
		return f, err
	}
	if f.ReturnDeadlineTo, err = parseOptionalDate(q.Get("returnDeadlineTo")); err != nil {
		return f, err
	}
	if f.WarrantyUntilFrom, err = parseOptionalDate(q.Get("warrantyUntilFrom")); err != nil {
		return f, err
	}
	if f.WarrantyUntilTo, err = parseOptionalDate(q.Get("warrantyUntilTo")); err != nil {
		return f, err
	}
	if f.MinPrice, err = parseOptionalInt64(q.Get("minPrice")); err != nil {
		return f, err
	}
	if f.MaxPrice, err = parseOptionalInt64(q.Get("maxPrice")); err != nil {
		return f, err
	}
	if v := q.Get("refunded"); v != "" {
		b, perr := strconv.ParseBool(v)
		if perr != nil {
			return f, errors.New("invalid refunded")
		}
		f.Refunded = &b
	}
	if v := q.Get("refundOverdue"); v != "" {
		b, perr := strconv.ParseBool(v)
		if perr != nil {
			return f, errors.New("invalid refundOverdue")
		}
		if b {
			now := utils.GetNowTZ()
			today := utils.NewDate(now.Year(), now.Month(), now.Day())
			f.RefundOverdueAsOf = &today
		}
	}

	if v := q.Get("kind"); v != "" {
		if v != purchases.KindStandard && v != purchases.KindSubscription {
			return f, errors.New("invalid kind: " + v)
		}
		f.Kind = v
	}
	if f.PaymentMethodIDs, err = parseUUIDList(q.Get("paymentMethodIds")); err != nil {
		return f, err
	}
	if f.PaymentAccountIDs, err = parseUUIDList(q.Get("paymentAccountIds")); err != nil {
		return f, err
	}
	for _, c := range splitList(q.Get("paymentChannels")) {
		if _, ok := purchases.PaymentChannels[c]; !ok {
			return f, errors.New("invalid payment channel: " + c)
		}
		f.PaymentChannels = append(f.PaymentChannels, c)
	}
	for _, c := range splitList(q.Get("currencies")) {
		c = strings.ToUpper(c)
		if len(c) != 3 {
			return f, errors.New("invalid currency: " + c)
		}
		f.Currencies = append(f.Currencies, c)
	}
	for name, dst := range map[string]**bool{"hasDocument": &f.HasDocument, "hasResale": &f.HasResale, "hasDebt": &f.HasDebt} {
		if v := q.Get(name); v != "" {
			b, perr := strconv.ParseBool(v)
			if perr != nil {
				return f, errors.New("invalid " + name)
			}
			*dst = &b
		}
	}

	f.Search = q.Get("q")
	f.SortBy = q.Get("sortBy")
	f.SortDir = q.Get("sortDir")

	if v := q.Get("limit"); v != "" {
		n, perr := strconv.ParseUint(v, 10, 64)
		if perr != nil {
			return f, errors.New("invalid limit")
		}
		f.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, perr := strconv.ParseUint(v, 10, 64)
		if perr != nil {
			return f, errors.New("invalid offset")
		}
		f.Offset = n
	}

	return f, nil
}

// splitList splits a comma-separated query value, dropping blank entries.
func splitList(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseUUIDList(raw string) ([]uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	ids := make([]uuid.UUID, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		id, err := uuid.Parse(p)
		if err != nil {
			return nil, errors.New("invalid uuid: " + p)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func parseOptionalUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, errors.New("invalid uuid: " + raw)
	}
	return &id, nil
}

func parseOptionalDate(raw string) (*utils.Date, error) {
	if raw == "" {
		return nil, nil
	}
	var d utils.Date
	if err := d.UnmarshalJSON([]byte(`"` + raw + `"`)); err != nil {
		return nil, err
	}
	return &d, nil
}

func parseOptionalInt64(raw string) (*int64, error) {
	if raw == "" {
		return nil, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, errors.New("invalid number: " + raw)
	}
	return &n, nil
}
