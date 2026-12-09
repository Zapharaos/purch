package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// AddRefund godoc
//
//	@ID				AddRefund
//	@Summary		Record a refund on a purchase
//	@Description	Records a refund (possibly partial, optionally scoped to an item) on one of the authenticated user's purchases. The purchase's refundedCents is the sum of its refunds.
//	@Tags			Purchases, Refunds
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string							true	"purchase id"	format(uuid)
//	@Param			body	body	purchases.PurchaseRefundInput	true	"refund payload"
//	@Success		200	{object}	purchases.PurchaseRefund	"created refund"
//	@Failure		400	{object}	render.ErrorResponse		"Bad Request / purchase-refund-item-invalid"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		404	{string}	string						"Not Found"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/refunds [post]
func AddRefund(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	var input purchases.PurchaseRefundInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("AddRefund json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	refund := purchases.PurchaseRefund{
		ID:          uuid.New(),
		PurchaseID:  purchaseID,
		UserID:      userID,
		ItemID:      input.ItemID,
		Quantity:    input.Quantity,
		AmountCents: input.AmountCents,
		RefundedAt:  input.RefundedAt,
		Note:        input.Note,
	}
	if refund.RefundedAt.IsZero() {
		now := utils.GetNowTZ()
		refund.RefundedAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}

	if err := purchases.R().CreateRefund(refund); err != nil {
		switch {
		case errors.Is(err, purchases.ErrNotFound):
			w.WriteHeader(http.StatusNotFound)
		case errors.Is(err, purchases.ErrRefundItemInvalid), errors.Is(err, purchases.ErrQuantityExceeded):
			render.BadRequest(w, r, err)
		default:
			render.Error(w, r, err, "Add refund")
		}
		return
	}

	render.JSON(w, r, refund)
}

// ListRefunds godoc
//
//	@ID				ListRefunds
//	@Summary		List a purchase's refunds
//	@Description	Lists the refunds of one of the authenticated user's purchases.
//	@Tags			Purchases, Refunds
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"purchase id"	format(uuid)
//	@Success		200	{array}		purchases.PurchaseRefund	"refunds"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/refunds [get]
func ListRefunds(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	refunds, err := purchases.R().ListRefunds(userID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "List refunds")
		return
	}
	render.JSON(w, r, refunds)
}

// DeleteRefund godoc
//
//	@ID				DeleteRefund
//	@Summary		Delete a refund
//	@Description	Deletes one of the authenticated user's refunds; the purchase's refundedCents is recomputed.
//	@Tags			Purchases, Refunds
//	@Security		Bearer
//	@Param			id			path	string	true	"purchase id"	format(uuid)
//	@Param			refundId	path	string	true	"refund id"		format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/refunds/{refundId} [delete]
func DeleteRefund(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if _, ok := ParseParamUUID(w, r, "id"); !ok {
		return
	}
	refundID, ok := ParseParamUUID(w, r, "refundId")
	if !ok {
		return
	}

	if _, err := purchases.R().DeleteRefund(userID, refundID); err != nil {
		if errors.Is(err, purchases.ErrRefundNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Delete refund")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UpdateRefund godoc
//
//	@ID				UpdateRefund
//	@Summary		Edit a refund
//	@Description	Replaces the amount, date, item, quantity and note of one of the authenticated user's refunds; the purchase's refundedCents is recomputed.
//	@Tags			Purchases, Refunds
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id			path	string							true	"purchase id"	format(uuid)
//	@Param			refundId	path	string							true	"refund id"		format(uuid)
//	@Param			body		body	purchases.PurchaseRefundInput	true	"refund payload"
//	@Success		200	{object}	purchases.PurchaseRefund	"updated refund"
//	@Failure		400	{object}	render.ErrorResponse		"Bad Request / purchase-refund-item-invalid"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		404	{string}	string						"Not Found"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/refunds/{refundId} [put]
func UpdateRefund(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	refundID, ok := ParseParamUUID(w, r, "refundId")
	if !ok {
		return
	}

	var input purchases.PurchaseRefundInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("UpdateRefund json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	refund := purchases.PurchaseRefund{
		ID:          refundID,
		PurchaseID:  purchaseID,
		UserID:      userID,
		ItemID:      input.ItemID,
		Quantity:    input.Quantity,
		AmountCents: input.AmountCents,
		RefundedAt:  input.RefundedAt,
		Note:        input.Note,
	}
	if refund.RefundedAt.IsZero() {
		now := utils.GetNowTZ()
		refund.RefundedAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}

	if err := purchases.R().UpdateRefund(refund); err != nil {
		switch {
		case errors.Is(err, purchases.ErrRefundNotFound):
			w.WriteHeader(http.StatusNotFound)
		case errors.Is(err, purchases.ErrRefundItemInvalid), errors.Is(err, purchases.ErrQuantityExceeded):
			render.BadRequest(w, r, err)
		default:
			render.Error(w, r, err, "Update refund")
		}
		return
	}

	render.JSON(w, r, refund)
}
