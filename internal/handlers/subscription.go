package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// CreateSubscription godoc
//
//	@ID				CreateSubscription
//	@Summary		Create a subscription
//	@Description	Creates a recurring purchase template for the authenticated user. A background job (and the manual generate endpoint) turns each due occurrence into a purchase.
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body	purchases.SubscriptionInput	true	"subscription payload"
//	@Success		200	{object}	purchases.Subscription	"created subscription"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/subscriptions [post]
func CreateSubscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	var input purchases.SubscriptionInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("CreateSubscription json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	id, err := purchases.R().CreateSubscription(userID, input)
	if err != nil {
		if errors.Is(err, purchases.ErrReferenceNotOwned) {
			render.BadRequest(w, r, err)
			return
		}
		render.Error(w, r, err, "Create subscription")
		return
	}
	writeSubscription(w, r, userID, id)
}

// GetSubscriptionCommitment godoc
//
//	@ID				GetSubscriptionCommitment
//	@Summary		Recurring commitment summary
//	@Description	Projects the authenticated user's active subscriptions into a monthly (and yearly) recurring commitment, split by currency.
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{object}	purchases.SubscriptionCommitment	"recurring commitment"
//	@Failure		401	{string}	string							"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse			"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/commitment [get]
func GetSubscriptionCommitment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	commitment, err := purchases.R().SubscriptionCommitment(userID)
	if err != nil {
		render.Error(w, r, err, "Subscription commitment")
		return
	}
	render.JSON(w, r, commitment)
}

// ListSubscriptions godoc
//
//	@ID				ListSubscriptions
//	@Summary		List subscriptions
//	@Description	Lists the authenticated user's subscriptions.
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		purchases.Subscription	"subscriptions"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/subscriptions [get]
func ListSubscriptions(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	subs, err := purchases.R().ListSubscriptions(userID)
	if err != nil {
		render.Error(w, r, err, "List subscriptions")
		return
	}
	render.JSON(w, r, subs)
}

// GetSubscription godoc
//
//	@ID				GetSubscription
//	@Summary		Get a subscription
//	@Description	Gets one of the authenticated user's subscriptions.
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path	string	true	"subscription id"	format(uuid)
//	@Success		200	{object}	purchases.Subscription	"subscription"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id} [get]
func GetSubscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	sub, found, err := purchases.R().GetSubscription(userID, id)
	if err != nil {
		render.Error(w, r, err, "Get subscription")
		return
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	render.JSON(w, r, sub)
}

// UpdateSubscription godoc
//
//	@ID				UpdateSubscription
//	@Summary		Update a subscription
//	@Description	Replaces a subscription's fields (including active, to pause/resume). Does not retroactively change already-generated purchases.
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string						true	"subscription id"	format(uuid)
//	@Param			body	body	purchases.SubscriptionInput	true	"subscription payload"
//	@Success		200	{object}	purchases.Subscription	"updated subscription"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id} [put]
func UpdateSubscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	var input purchases.SubscriptionInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("UpdateSubscription json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	if err := purchases.R().UpdateSubscription(userID, id, input); err != nil {
		switch {
		case errors.Is(err, purchases.ErrSubscriptionNotFound):
			w.WriteHeader(http.StatusNotFound)
		case errors.Is(err, purchases.ErrReferenceNotOwned):
			render.BadRequest(w, r, err)
		default:
			render.Error(w, r, err, "Update subscription")
		}
		return
	}
	writeSubscription(w, r, userID, id)
}

// DeleteSubscription godoc
//
//	@ID				DeleteSubscription
//	@Summary		Delete a subscription
//	@Description	Deletes a subscription. Already-generated purchases are kept (their link is cleared).
//	@Tags			Subscriptions
//	@Security		Bearer
//	@Param			id	path	string	true	"subscription id"	format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id} [delete]
func DeleteSubscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	if err := purchases.R().DeleteSubscription(userID, id); err != nil {
		if errors.Is(err, purchases.ErrSubscriptionNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Delete subscription")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// generateSubscriptionResponse is the body returned by the manual generate endpoint.
type generateSubscriptionResponse struct {
	Generated int `json:"generated"`
}

// GenerateSubscriptionNow godoc
//
//	@ID				GenerateSubscription
//	@Summary		Generate due occurrences of a subscription now
//	@Description	Immediately generates a purchase for each occurrence of the subscription that is due (on or before today), advancing its schedule.
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path	string	true	"subscription id"	format(uuid)
//	@Success		200	{object}	generateSubscriptionResponse	"number of purchases generated"
//	@Failure		401	{string}	string							"Unauthorized"
//	@Failure		404	{string}	string							"Not Found"
//	@Failure		500	{object}	render.ErrorResponse			"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id}/generate [post]
func GenerateSubscriptionNow(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	n, err := purchases.R().GenerateSubscription(userID, id)
	if err != nil {
		if errors.Is(err, purchases.ErrSubscriptionNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Generate subscription")
		return
	}
	render.JSON(w, r, generateSubscriptionResponse{Generated: n})
}

// writeSubscription reloads a subscription and renders it (used after create/update).
func writeSubscription(w http.ResponseWriter, r *http.Request, userID, id uuid.UUID) {
	sub, found, err := purchases.R().GetSubscription(userID, id)
	if err != nil || !found {
		render.Error(w, r, err, "Load subscription")
		return
	}
	render.JSON(w, r, sub)
}
