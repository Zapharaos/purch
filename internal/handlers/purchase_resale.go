package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// AddResale godoc
//
//	@ID				AddResale
//	@Summary		Record a resale on a purchase
//	@Description	Records a resale (optionally scoped to an item) on one of the authenticated user's purchases. Net proceeds = amount − commission − fees; the purchase's resaleProceedsCents is their sum.
//	@Tags			Purchases, Resales
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string							true	"purchase id"	format(uuid)
//	@Param			body	body	purchases.PurchaseResaleInput	true	"resale payload"
//	@Success		200	{object}	purchases.PurchaseResale	"created resale"
//	@Failure		400	{object}	render.ErrorResponse		"Bad Request / purchase-resale-item-invalid"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		404	{string}	string						"Not Found"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/resales [post]
func AddResale(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	var input purchases.PurchaseResaleInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("AddResale json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	resale := purchases.PurchaseResale{
		ID:              uuid.New(),
		PurchaseID:      purchaseID,
		UserID:          userID,
		ItemIDs:         input.ItemIDs,
		Quantity:        input.Quantity,
		AmountCents:     input.AmountCents,
		CommissionCents: input.CommissionCents,
		FeesCents:       input.FeesCents,
		SoldAt:          input.SoldAt,
		Buyer:           strings.TrimSpace(input.Buyer),
		Note:            input.Note,
	}
	if resale.SoldAt.IsZero() {
		now := utils.GetNowTZ()
		resale.SoldAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}

	if err := purchases.R().CreateResale(resale); err != nil {
		switch {
		case errors.Is(err, purchases.ErrNotFound):
			w.WriteHeader(http.StatusNotFound)
		case errors.Is(err, purchases.ErrResaleItemInvalid), errors.Is(err, purchases.ErrQuantityExceeded):
			render.BadRequest(w, r, err)
		default:
			render.Error(w, r, err, "Add resale")
		}
		return
	}

	resale.NetProceedsCents = resale.AmountCents - resale.CommissionCents - resale.FeesCents
	render.JSON(w, r, resale)
}

// ListResales godoc
//
//	@ID				ListResales
//	@Summary		List a purchase's resales
//	@Description	Lists the resales of one of the authenticated user's purchases.
//	@Tags			Purchases, Resales
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"purchase id"	format(uuid)
//	@Success		200	{array}		purchases.PurchaseResale	"resales"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/resales [get]
func ListResales(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	resales, err := purchases.R().ListResales(userID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "List resales")
		return
	}
	render.JSON(w, r, resales)
}

// DeleteResale godoc
//
//	@ID				DeleteResale
//	@Summary		Delete a resale
//	@Description	Deletes one of the authenticated user's resales; the purchase's resaleProceedsCents is recomputed.
//	@Tags			Purchases, Resales
//	@Security		Bearer
//	@Param			id			path	string	true	"purchase id"	format(uuid)
//	@Param			resaleId	path	string	true	"resale id"		format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/resales/{resaleId} [delete]
func DeleteResale(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if _, ok := ParseParamUUID(w, r, "id"); !ok {
		return
	}
	resaleID, ok := ParseParamUUID(w, r, "resaleId")
	if !ok {
		return
	}

	if _, err := purchases.R().DeleteResale(userID, resaleID); err != nil {
		if errors.Is(err, purchases.ErrResaleNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Delete resale")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UpdateResale godoc
//
//	@ID				UpdateResale
//	@Summary		Edit a resale
//	@Description	Replaces the amounts, date, buyer, note, quantity and covered items of one of the authenticated user's resales; the purchase's resaleProceedsCents is recomputed.
//	@Tags			Purchases, Resales
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id			path	string							true	"purchase id"	format(uuid)
//	@Param			resaleId	path	string							true	"resale id"		format(uuid)
//	@Param			body		body	purchases.PurchaseResaleInput	true	"resale payload"
//	@Success		200	{object}	purchases.PurchaseResale	"updated resale"
//	@Failure		400	{object}	render.ErrorResponse		"Bad Request / purchase-resale-item-invalid"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		404	{string}	string						"Not Found"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/resales/{resaleId} [put]
func UpdateResale(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	resaleID, ok := ParseParamUUID(w, r, "resaleId")
	if !ok {
		return
	}

	var input purchases.PurchaseResaleInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("UpdateResale json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	resale := purchases.PurchaseResale{
		ID:              resaleID,
		PurchaseID:      purchaseID,
		UserID:          userID,
		ItemIDs:         input.ItemIDs,
		Quantity:        input.Quantity,
		AmountCents:     input.AmountCents,
		CommissionCents: input.CommissionCents,
		FeesCents:       input.FeesCents,
		SoldAt:          input.SoldAt,
		Buyer:           strings.TrimSpace(input.Buyer),
		Note:            input.Note,
	}
	if resale.SoldAt.IsZero() {
		now := utils.GetNowTZ()
		resale.SoldAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}
	if resale.ItemIDs == nil {
		resale.ItemIDs = []uuid.UUID{}
	}

	if err := purchases.R().UpdateResale(resale); err != nil {
		switch {
		case errors.Is(err, purchases.ErrResaleNotFound):
			w.WriteHeader(http.StatusNotFound)
		case errors.Is(err, purchases.ErrResaleItemInvalid), errors.Is(err, purchases.ErrQuantityExceeded):
			render.BadRequest(w, r, err)
		default:
			render.Error(w, r, err, "Update resale")
		}
		return
	}

	resale.NetProceedsCents = resale.AmountCents - resale.CommissionCents - resale.FeesCents
	render.JSON(w, r, resale)
}
