package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"go.uber.org/zap"
)

// inactiveResponse is the 409 body returned when a subscription is not active.
type inactiveResponse struct {
	Error string `json:"error" example:"inactive"`
}

// catchUpResponse is the body returned by the catch-up endpoint.
type catchUpResponse struct {
	Generated int `json:"generated"`
}

// subscriptionDateInput is the optional body of pause/resume.
type subscriptionDateInput struct {
	Date utils.Date `json:"date" swaggertype:"string" format:"date"`
}

// subscriptionCancelInput is the body of cancel.
type subscriptionCancelInput struct {
	Date   utils.Date `json:"date" swaggertype:"string" format:"date"`
	Reason string     `json:"reason"`
}

// subscriptionVersionDeleteInput is the optional body of the version delete.
type subscriptionVersionDeleteInput struct {
	Apply bool `json:"apply"`
}

// writeSubscriptionError maps the subscription domain errors to HTTP statuses.
func writeSubscriptionError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, purchases.ErrSubscriptionNotFound), errors.Is(err, purchases.ErrVersionNotFound):
		w.WriteHeader(http.StatusNotFound)
	case errors.Is(err, purchases.ErrSubscriptionInactive), errors.Is(err, purchases.ErrSubscriptionNotPaused):
		w.WriteHeader(http.StatusConflict)
		render.JSON(w, r, inactiveResponse{Error: "inactive"})
	case errors.Is(err, purchases.ErrVersionLast), errors.Is(err, purchases.ErrVersionDateTaken),
		errors.Is(err, purchases.ErrReferenceNotOwned), errors.Is(err, purchases.ErrSuggestionPurchases):
		render.BadRequest(w, r, err)
	default:
		render.Error(w, r, err, msg)
	}
}

// decodeOptional decodes a JSON body into dst, accepting an empty body.
func decodeOptional(r *http.Request, dst any) error {
	err := json.NewDecoder(r.Body).Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// PreviewSubscription godoc
//
//	@ID				PreviewSubscription
//	@Summary		Preview past occurrences of a subscription
//	@Description	Returns the occurrences generatePast would create (from startAt to today) for the given payload. No writes.
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body	purchases.SubscriptionInput	true	"subscription payload"
//	@Success		200	{object}	purchases.SubscriptionPreview	"occurrences"
//	@Failure		400	{object}	render.ErrorResponse			"Bad Request"
//	@Failure		401	{string}	string							"Unauthorized"
//	@Router			/api/v1/user/subscriptions/preview [post]
func PreviewSubscription(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserIDFromContext(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var input purchases.SubscriptionInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("PreviewSubscription json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}
	render.JSON(w, r, purchases.PreviewSubscription(input, purchases.Today()))
}

// CatchUpSubscription godoc
//
//	@ID				CatchUpSubscription
//	@Summary		Generate all due occurrences of a subscription
//	@Description	Generates a purchase for every due occurrence (on or before today) of an active subscription, advancing its schedule. Idempotent per occurrence.
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path	string	true	"subscription id"	format(uuid)
//	@Success		200	{object}	catchUpResponse			"number of purchases generated"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id}/catch-up [post]
func CatchUpSubscription(w http.ResponseWriter, r *http.Request) {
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
		writeSubscriptionError(w, r, err, "Catch up subscription")
		return
	}
	render.JSON(w, r, catchUpResponse{Generated: n})
}

// ListSubscriptionVersions godoc
//
//	@ID				ListSubscriptionVersions
//	@Summary		List the versions of a subscription
//	@Description	Lists the price/plan versions of a subscription, sorted by effectiveFrom ascending.
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path	string	true	"subscription id"	format(uuid)
//	@Success		200	{array}		purchases.SubscriptionVersion	"versions"
//	@Failure		401	{string}	string							"Unauthorized"
//	@Failure		404	{string}	string							"Not Found"
//	@Failure		500	{object}	render.ErrorResponse			"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id}/versions [get]
func ListSubscriptionVersions(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	vs, err := purchases.R().ListSubscriptionVersions(userID, id)
	if err != nil {
		writeSubscriptionError(w, r, err, "List subscription versions")
		return
	}
	render.JSON(w, r, vs)
}

func decodeVersionInput(w http.ResponseWriter, r *http.Request) (purchases.SubscriptionVersionInput, bool) {
	var input purchases.SubscriptionVersionInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		zap.L().Warn("subscription version json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return input, false
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return input, false
	}
	return input, true
}

// CreateSubscriptionVersion godoc
//
//	@ID				CreateSubscriptionVersion
//	@Summary		Add a version to a subscription
//	@Description	Adds a price/plan version effective from a date. Each version re-anchors the schedule: effectiveFrom is itself an occurrence and the walk restarts from it with the version's interval (older occurrences on/after it are dropped); nextOccurrenceAt is recomputed. With apply=true, the generated unlocked purchases from effectiveFrom are reconciled with the new schedule: re-dated / re-priced, extra ones deleted, missing past ones created (one transaction). With apply=false, existing purchases are kept and only future generation follows the new anchor.
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string								true	"subscription id"	format(uuid)
//	@Param			body	body	purchases.SubscriptionVersionInput	true	"version payload"
//	@Success		200	{object}	purchases.SubscriptionVersion	"created version"
//	@Failure		400	{object}	render.ErrorResponse			"Bad Request"
//	@Failure		401	{string}	string							"Unauthorized"
//	@Failure		404	{string}	string							"Not Found"
//	@Failure		500	{object}	render.ErrorResponse			"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id}/versions [post]
func CreateSubscriptionVersion(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	input, ok := decodeVersionInput(w, r)
	if !ok {
		return
	}
	v, err := purchases.R().CreateSubscriptionVersion(userID, id, input)
	if err != nil {
		writeSubscriptionError(w, r, err, "Create subscription version")
		return
	}
	render.JSON(w, r, v)
}

// UpdateSubscriptionVersion godoc
//
//	@ID				UpdateSubscriptionVersion
//	@Summary		Update a subscription version
//	@Description	Replaces a version. The schedule is re-anchored and nextOccurrenceAt recomputed. With apply=true, the generated unlocked purchases affected by the change are reconciled (re-dated, re-priced, deleted or created).
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string								true	"subscription id"	format(uuid)
//	@Param			vid		path	string								true	"version id"		format(uuid)
//	@Param			body	body	purchases.SubscriptionVersionInput	true	"version payload"
//	@Success		200	{object}	purchases.SubscriptionVersion	"updated version"
//	@Failure		400	{object}	render.ErrorResponse			"Bad Request"
//	@Failure		401	{string}	string							"Unauthorized"
//	@Failure		404	{string}	string							"Not Found"
//	@Failure		500	{object}	render.ErrorResponse			"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id}/versions/{vid} [put]
func UpdateSubscriptionVersion(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	vid, ok := ParseParamUUID(w, r, "vid")
	if !ok {
		return
	}
	input, ok := decodeVersionInput(w, r)
	if !ok {
		return
	}
	v, err := purchases.R().UpdateSubscriptionVersion(userID, id, vid, input)
	if err != nil {
		writeSubscriptionError(w, r, err, "Update subscription version")
		return
	}
	render.JSON(w, r, v)
}

// DeleteSubscriptionVersion godoc
//
//	@ID				DeleteSubscriptionVersion
//	@Summary		Delete a subscription version
//	@Description	Deletes a version (the last one cannot be deleted → 400). apply=true (query parameter or JSON body {"apply":true}) reconciles the affected unlocked generated purchases with the new schedule (re-dated, re-priced, deleted or created). nextOccurrenceAt is recomputed.
//	@Tags			Subscriptions
//	@Security		Bearer
//	@Param			id		path	string	true	"subscription id"	format(uuid)
//	@Param			vid		path	string	true	"version id"		format(uuid)
//	@Param			apply	query	bool	false	"recompute affected purchases"
//	@Success		204
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id}/versions/{vid} [delete]
func DeleteSubscriptionVersion(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	vid, ok := ParseParamUUID(w, r, "vid")
	if !ok {
		return
	}
	var body subscriptionVersionDeleteInput
	if err := decodeOptional(r, &body); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	apply := body.Apply || r.URL.Query().Get("apply") == "true"
	if err := purchases.R().DeleteSubscriptionVersion(userID, id, vid, apply); err != nil {
		writeSubscriptionError(w, r, err, "Delete subscription version")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PreviewSubscriptionVersion godoc
//
//	@ID				PreviewSubscriptionVersion
//	@Summary		Preview the impact of a version change
//	@Description	Lists the generated purchases whose amount or date a proposed version (new, edited via id, or deleted via deleteId) would change, with oldDate/newDate and an action (create, update, delete) per row as apply=true would perform it. Locked purchases are listed with locked=true and never modified. No writes.
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string										true	"subscription id"	format(uuid)
//	@Param			body	body	purchases.SubscriptionVersionPreviewInput	true	"proposed version"
//	@Success		200	{object}	purchases.SubscriptionVersionPreview	"affected purchases"
//	@Failure		400	{object}	render.ErrorResponse					"Bad Request"
//	@Failure		401	{string}	string									"Unauthorized"
//	@Failure		404	{string}	string									"Not Found"
//	@Failure		500	{object}	render.ErrorResponse					"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id}/versions/preview [post]
func PreviewSubscriptionVersion(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var input purchases.SubscriptionVersionPreviewInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	if input.DeleteID == nil {
		input.Normalize()
		if ok, err := input.IsValid(); !ok {
			render.BadRequest(w, r, err)
			return
		}
	}
	p, err := purchases.R().PreviewSubscriptionVersion(userID, id, input)
	if err != nil {
		writeSubscriptionError(w, r, err, "Preview subscription version")
		return
	}
	render.JSON(w, r, p)
}

// PauseSubscription godoc
//
//	@ID				PauseSubscription
//	@Summary		Pause a subscription
//	@Description	Pauses an active subscription: no purchase is generated while paused.
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string					true	"subscription id"	format(uuid)
//	@Param			body	body	subscriptionDateInput	false	"optional pause date"
//	@Success		200	{object}	purchases.Subscription	"updated subscription"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	inactiveResponse		"Subscription not active"
//	@Router			/api/v1/user/subscriptions/{id}/pause [post]
func PauseSubscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var body subscriptionDateInput
	if err := decodeOptional(r, &body); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	if err := purchases.R().PauseSubscription(userID, id, body.Date); err != nil {
		writeSubscriptionError(w, r, err, "Pause subscription")
		return
	}
	writeSubscription(w, r, userID, id)
}

// ResumeSubscription godoc
//
//	@ID				ResumeSubscription
//	@Summary		Resume a subscription
//	@Description	Resumes a paused subscription: the next occurrence becomes the first schedule date on or after the resume date (skipped occurrences are not generated).
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string					true	"subscription id"	format(uuid)
//	@Param			body	body	subscriptionDateInput	false	"optional resume date"
//	@Success		200	{object}	purchases.Subscription	"updated subscription"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	inactiveResponse		"Subscription not paused"
//	@Router			/api/v1/user/subscriptions/{id}/resume [post]
func ResumeSubscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var body subscriptionDateInput
	if err := decodeOptional(r, &body); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	if err := purchases.R().ResumeSubscription(userID, id, body.Date); err != nil {
		writeSubscriptionError(w, r, err, "Resume subscription")
		return
	}
	writeSubscription(w, r, userID, id)
}

// CancelSubscription godoc
//
//	@ID				CancelSubscription
//	@Summary		Cancel a subscription
//	@Description	Cancels a subscription (status cancelled, cancelledAt, reason): generation ends.
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string					true	"subscription id"	format(uuid)
//	@Param			body	body	subscriptionCancelInput	false	"date and reason"
//	@Success		200	{object}	purchases.Subscription	"updated subscription"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	inactiveResponse		"Already cancelled"
//	@Router			/api/v1/user/subscriptions/{id}/cancel [post]
func CancelSubscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var body subscriptionCancelInput
	if err := decodeOptional(r, &body); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	if err := purchases.R().CancelSubscription(userID, id, body.Date, body.Reason); err != nil {
		writeSubscriptionError(w, r, err, "Cancel subscription")
		return
	}
	writeSubscription(w, r, userID, id)
}

// GetSubscriptionStats godoc
//
//	@ID				GetSubscriptionStats
//	@Summary		Subscription statistics
//	@Description	Totals, cumulative spend, price history and generated purchases of a subscription.
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path	string	true	"subscription id"	format(uuid)
//	@Success		200	{object}	purchases.SubscriptionStats	"stats"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		404	{string}	string						"Not Found"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/{id}/stats [get]
func GetSubscriptionStats(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	st, err := purchases.R().SubscriptionStats(userID, id)
	if err != nil {
		writeSubscriptionError(w, r, err, "Subscription stats")
		return
	}
	render.JSON(w, r, st)
}

// GetSubscriptionOverview godoc
//
//	@ID				GetSubscriptionOverview
//	@Summary		Subscriptions overview
//	@Description	Upcoming occurrences (next 60 days), monthly cost per category (user's share) and monthly totals of generated subscription purchases (last 24 months).
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{object}	purchases.SubscriptionOverview	"overview"
//	@Failure		401	{string}	string							"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse			"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/overview [get]
func GetSubscriptionOverview(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	ov, err := purchases.R().SubscriptionOverview(userID)
	if err != nil {
		render.Error(w, r, err, "Subscription overview")
		return
	}
	render.JSON(w, r, ov)
}

// ListSubscriptionSuggestions godoc
//
//	@ID				ListSubscriptionSuggestions
//	@Summary		Detected recurring purchases
//	@Description	Detects recurring purchases not linked to a subscription: at least 3 purchases of the same brand (or label) and currency, amounts within ±15% and regular gaps (week/month/year ±20%).
//	@Tags			Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		purchases.SubscriptionSuggestion	"suggestions"
//	@Failure		401	{string}	string								"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse				"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/suggestions [get]
func ListSubscriptionSuggestions(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	list, err := purchases.R().SubscriptionSuggestions(userID)
	if err != nil {
		render.Error(w, r, err, "Subscription suggestions")
		return
	}
	render.JSON(w, r, list)
}

// ConvertSubscriptionSuggestion godoc
//
//	@ID				ConvertSubscriptionSuggestion
//	@Summary		Convert detected purchases into a subscription
//	@Description	Creates a subscription whose startAt is the first purchase date and links the given purchases to it (subscription id + occurrence).
//	@Tags			Subscriptions
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body	purchases.ConvertSuggestionInput	true	"purchase ids + subscription payload"
//	@Success		200	{object}	purchases.Subscription	"created subscription"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/subscriptions/suggestions/convert [post]
func ConvertSubscriptionSuggestion(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var input purchases.ConvertSuggestionInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}
	id, err := purchases.R().ConvertSuggestion(userID, input)
	if err != nil {
		writeSubscriptionError(w, r, err, "Convert subscription suggestion")
		return
	}
	writeSubscription(w, r, userID, id)
}
