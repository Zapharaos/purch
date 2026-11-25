package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/attachmentsvc"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/household"
	"github.com/Zapharaos/purch-backend/internal/notifications"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const householdInvitationTTL = 14 * 24 * time.Hour

// HouseholdNameRequest is the body of CreateHousehold / RenameHousehold.
type HouseholdNameRequest struct {
	Name string `json:"name"`
}

// HouseholdInviteRequest is the body of InviteToHousehold.
type HouseholdInviteRequest struct {
	Email string `json:"email"`
}

// HouseholdRoleRequest is the body of SetHouseholdMemberRole.
type HouseholdRoleRequest struct {
	Role string `json:"role" enums:"admin,member"`
}

// HouseholdPreferencesRequest is the body of SetHouseholdPreferences.
type HouseholdPreferencesRequest struct {
	ShareNewPurchases bool `json:"shareNewPurchases"`
}

// PurchaseHouseholdsRequest is the body of SetPurchaseHouseholds.
type PurchaseHouseholdsRequest struct {
	HouseholdIDs []uuid.UUID `json:"householdIds"`
}

// HouseholdPurchaseDetail is a purchase seen through a household (read-only).
type HouseholdPurchaseDetail struct {
	Summary     household.SharedPurchase        `json:"summary"`
	Purchase    purchases.PurchaseWithRelations `json:"purchase"`
	Attachments []purchases.Attachment          `json:"attachments"`
}

// householdError maps domain errors to HTTP responses.
func householdError(w http.ResponseWriter, r *http.Request, err error, op string) {
	switch {
	case errors.Is(err, household.ErrNotFound), errors.Is(err, household.ErrNotMember),
		errors.Is(err, household.ErrInvitationNotFound):
		render.NotFound(w, r, err)
	case errors.Is(err, household.ErrForbidden):
		render.Forbidden(w, r, err)
	case errors.Is(err, household.ErrAlreadyMember), errors.Is(err, household.ErrInvitationAlreadyPending),
		errors.Is(err, household.ErrLastAdmin), errors.Is(err, household.ErrInvitationUsed),
		errors.Is(err, household.ErrInvitationExpired):
		render.Conflict(w, r, err)
	case errors.Is(err, household.ErrCannotRemoveSelf):
		render.BadRequest(w, r, err)
	default:
		render.Error(w, r, err, op)
	}
}

// emitHouseholdNotification is best-effort: failures are logged, never returned.
func emitHouseholdNotification(recipientID uuid.UUID, ntype, dedupeKey string, data map[string]any) {
	if notifications.R() == nil {
		return
	}
	if err := notifications.R().Create(recipientID, ntype, data, dedupeKey); err != nil {
		zap.L().Warn("household: cannot emit notification", zap.String("type", ntype), zap.Error(err))
	}
}

// householdMember parses {householdId} and checks the caller belongs to it (404 otherwise).
func householdMember(w http.ResponseWriter, r *http.Request) (userID, householdID uuid.UUID, role string, ok bool) {
	userID, ok = GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if householdID, ok = ParseParamUUID(w, r, "householdId"); !ok {
		return
	}
	role, found, err := household.R().Role(userID, householdID)
	if err != nil {
		render.Error(w, r, err, "household role")
		return userID, householdID, "", false
	}
	if !found {
		render.NotFound(w, r, nil)
		return userID, householdID, "", false
	}
	return userID, householdID, role, true
}

func decodeHouseholdName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body HouseholdNameRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return "", false
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len([]rune(name)) > 80 {
		render.BadRequest(w, r, errors.New("name is required (80 characters max)"))
		return "", false
	}
	return name, true
}

// ListHouseholds godoc
//
//	@ID				ListHouseholds
//	@Summary		List your households
//	@Description	Every household the user belongs to, with members, pending invitations and the caller's role.
//	@Tags			Households
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		household.Detail
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/households [get]
func ListHouseholds(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	out, err := household.R().ListMine(userID)
	if err != nil {
		render.Error(w, r, err, "ListHouseholds")
		return
	}
	render.JSON(w, r, out)
}

// CreateHousehold godoc
//
//	@ID				CreateHousehold
//	@Summary		Create a household
//	@Description	Creates a household with the caller as owner. A user may belong to several households.
//	@Tags			Households
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body		HouseholdNameRequest	true	"household name"
//	@Success		200		{object}	household.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/households [post]
func CreateHousehold(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	name, ok := decodeHouseholdName(w, r)
	if !ok {
		return
	}
	id, err := household.R().Create(userID, name)
	if err != nil {
		render.Error(w, r, err, "CreateHousehold")
		return
	}
	detail, _, err := household.R().Get(userID, id)
	if err != nil {
		render.Error(w, r, err, "CreateHousehold.Get")
		return
	}
	render.JSON(w, r, detail)
}

// GetHousehold godoc
//
//	@ID				GetHousehold
//	@Summary		Get one of your households
//	@Tags			Households
//	@Produce		json
//	@Security		Bearer
//	@Param			householdId	path		string	true	"household id"	format(uuid)
//	@Success		200			{object}	household.Detail
//	@Failure		401			{string}	string	"Unauthorized"
//	@Failure		404			{string}	string	"Not Found"
//	@Router			/api/v1/user/households/{householdId} [get]
func GetHousehold(w http.ResponseWriter, r *http.Request) {
	userID, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	detail, found, err := household.R().Get(userID, householdID)
	if err != nil {
		render.Error(w, r, err, "GetHousehold")
		return
	}
	if !found {
		render.NotFound(w, r, nil)
		return
	}
	render.JSON(w, r, detail)
}

// RenameHousehold godoc
//
//	@ID				RenameHousehold
//	@Summary		Rename a household
//	@Description	Requires the owner or admin role.
//	@Tags			Households
//	@Accept			json
//	@Security		Bearer
//	@Param			householdId	path	string					true	"household id"	format(uuid)
//	@Param			body		body	HouseholdNameRequest	true	"new name"
//	@Success		204
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		403	{object}	render.ErrorResponse	"Forbidden"
//	@Failure		404	{string}	string					"Not Found"
//	@Router			/api/v1/user/households/{householdId} [put]
func RenameHousehold(w http.ResponseWriter, r *http.Request) {
	userID, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	name, ok := decodeHouseholdName(w, r)
	if !ok {
		return
	}
	if err := household.R().Rename(householdID, userID, name); err != nil {
		householdError(w, r, err, "RenameHousehold")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteHousehold godoc
//
//	@ID				DeleteHousehold
//	@Summary		Delete a household
//	@Description	Owner only. Members, invitations and purchase shares are removed; the purchases themselves are untouched.
//	@Tags			Households
//	@Security		Bearer
//	@Param			householdId	path	string	true	"household id"	format(uuid)
//	@Success		204
//	@Failure		403	{object}	render.ErrorResponse	"Forbidden"
//	@Failure		404	{string}	string					"Not Found"
//	@Router			/api/v1/user/households/{householdId} [delete]
func DeleteHousehold(w http.ResponseWriter, r *http.Request) {
	userID, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	if err := household.R().Delete(householdID, userID); err != nil {
		householdError(w, r, err, "DeleteHousehold")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// LeaveHousehold godoc
//
//	@ID				LeaveHousehold
//	@Summary		Leave a household
//	@Description	Removes the caller and stops sharing their purchases with it. 409 when the caller is the last owner/admin while other members remain.
//	@Tags			Households
//	@Security		Bearer
//	@Param			householdId	path	string	true	"household id"	format(uuid)
//	@Success		204
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	render.ErrorResponse	"Conflict"
//	@Router			/api/v1/user/households/{householdId}/leave [post]
func LeaveHousehold(w http.ResponseWriter, r *http.Request) {
	userID, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	if err := household.R().Leave(householdID, userID); err != nil {
		householdError(w, r, err, "LeaveHousehold")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetHouseholdPreferences godoc
//
//	@ID				SetHouseholdPreferences
//	@Summary		Set your household preferences
//	@Description	shareNewPurchases: automatically share every purchase you create from now on with this household.
//	@Tags			Households
//	@Accept			json
//	@Security		Bearer
//	@Param			householdId	path	string						true	"household id"	format(uuid)
//	@Param			body		body	HouseholdPreferencesRequest	true	"preferences"
//	@Success		204
//	@Failure		404	{string}	string	"Not Found"
//	@Router			/api/v1/user/households/{householdId}/preferences [put]
func SetHouseholdPreferences(w http.ResponseWriter, r *http.Request) {
	userID, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	var body HouseholdPreferencesRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if err := household.R().SetShareNewPurchases(householdID, userID, body.ShareNewPurchases); err != nil {
		householdError(w, r, err, "SetHouseholdPreferences")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RemoveHouseholdMember godoc
//
//	@ID				RemoveHouseholdMember
//	@Summary		Remove a member
//	@Description	Owner or admin only; the owner cannot be removed. The member's purchases stop being shared with the household.
//	@Tags			Households
//	@Security		Bearer
//	@Param			householdId	path	string	true	"household id"	format(uuid)
//	@Param			userId		path	string	true	"member user id"	format(uuid)
//	@Success		204
//	@Failure		403	{object}	render.ErrorResponse	"Forbidden"
//	@Failure		404	{string}	string					"Not Found"
//	@Router			/api/v1/user/households/{householdId}/members/{userId} [delete]
func RemoveHouseholdMember(w http.ResponseWriter, r *http.Request) {
	userID, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	targetID, ok := ParseParamUUID(w, r, "userId")
	if !ok {
		return
	}
	if err := household.R().RemoveMember(householdID, userID, targetID); err != nil {
		householdError(w, r, err, "RemoveHouseholdMember")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetHouseholdMemberRole godoc
//
//	@ID				SetHouseholdMemberRole
//	@Summary		Change a member's role
//	@Description	Owner or admin only; role is admin or member. The owner's role cannot change.
//	@Tags			Households
//	@Accept			json
//	@Security		Bearer
//	@Param			householdId	path	string					true	"household id"	format(uuid)
//	@Param			userId		path	string					true	"member user id"	format(uuid)
//	@Param			body		body	HouseholdRoleRequest	true	"new role"
//	@Success		204
//	@Failure		403	{object}	render.ErrorResponse	"Forbidden"
//	@Failure		404	{string}	string					"Not Found"
//	@Router			/api/v1/user/households/{householdId}/members/{userId}/role [put]
func SetHouseholdMemberRole(w http.ResponseWriter, r *http.Request) {
	userID, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	targetID, ok := ParseParamUUID(w, r, "userId")
	if !ok {
		return
	}
	var body HouseholdRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if err := household.R().SetRole(householdID, userID, targetID, body.Role); err != nil {
		householdError(w, r, err, "SetHouseholdMemberRole")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// InviteToHousehold godoc
//
//	@ID				InviteToHousehold
//	@Summary		Invite a user by e-mail
//	@Description	Owner or admin only. The e-mail must belong to a registered user, who gets an in-app notification and accepts or declines from the Household page. Unknown e-mails answer 404.
//	@Tags			Households
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			householdId	path		string					true	"household id"	format(uuid)
//	@Param			body		body		HouseholdInviteRequest	true	"invitee e-mail"
//	@Success		200			{object}	household.Invitation
//	@Failure		400			{object}	render.ErrorResponse	"Bad Request"
//	@Failure		403			{object}	render.ErrorResponse	"Forbidden"
//	@Failure		404			{object}	render.ErrorResponse	"Not Found"
//	@Failure		409			{object}	render.ErrorResponse	"Conflict"
//	@Router			/api/v1/user/households/{householdId}/invitations [post]
func InviteToHousehold(w http.ResponseWriter, r *http.Request) {
	userID, householdID, role, ok := householdMember(w, r)
	if !ok {
		return
	}
	if !household.IsPrivileged(role) {
		render.Forbidden(w, r, household.ErrForbidden)
		return
	}
	var body HouseholdInviteRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	email := strings.TrimSpace(body.Email)
	if email == "" {
		render.BadRequest(w, r, errors.New("email is required"))
		return
	}
	target, found, err := users.R().GetByEmail(email)
	if err != nil {
		render.Error(w, r, err, "InviteToHousehold.GetByEmail")
		return
	}
	if !found {
		render.NotFound(w, r, errors.New("household-invitee-not-found"))
		return
	}
	if target.ID == userID {
		render.BadRequest(w, r, errors.New("household-cannot-invite-self"))
		return
	}
	id, err := household.R().CreateInvitation(householdID, userID, target.ID, time.Now().UTC().Add(householdInvitationTTL))
	if err != nil {
		householdError(w, r, err, "InviteToHousehold")
		return
	}
	inv, _, err := household.R().GetInvitation(id)
	if err != nil {
		render.Error(w, r, err, "InviteToHousehold.Get")
		return
	}
	emitHouseholdNotification(target.ID, notifications.TypeHouseholdInvited, "household_invited:"+id.String(), map[string]any{
		"invitationId": id, "householdId": householdID, "householdName": inv.HouseholdName, "invitedBy": inv.InvitedByName,
	})
	render.JSON(w, r, inv)
}

// CancelHouseholdInvitation godoc
//
//	@ID				CancelHouseholdInvitation
//	@Summary		Cancel a pending invitation
//	@Tags			Households
//	@Security		Bearer
//	@Param			householdId	path	string	true	"household id"	format(uuid)
//	@Param			id			path	string	true	"invitation id"	format(uuid)
//	@Success		204
//	@Failure		403	{object}	render.ErrorResponse	"Forbidden"
//	@Failure		404	{string}	string					"Not Found"
//	@Router			/api/v1/user/households/{householdId}/invitations/{id} [delete]
func CancelHouseholdInvitation(w http.ResponseWriter, r *http.Request) {
	userID, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	if err := household.R().CancelInvitation(householdID, userID, id); err != nil {
		householdError(w, r, err, "CancelHouseholdInvitation")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListMyHouseholdInvitations godoc
//
//	@ID				ListMyHouseholdInvitations
//	@Summary		List the household invitations addressed to you
//	@Tags			Households
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		household.Invitation
//	@Failure		401	{string}	string	"Unauthorized"
//	@Router			/api/v1/user/household-invitations [get]
func ListMyHouseholdInvitations(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	out, err := household.R().ListMyInvitations(userID)
	if err != nil {
		render.Error(w, r, err, "ListMyHouseholdInvitations")
		return
	}
	render.JSON(w, r, out)
}

// AcceptHouseholdInvitation godoc
//
//	@ID				AcceptHouseholdInvitation
//	@Summary		Accept a household invitation
//	@Description	Joins the household; the other members are notified. 409 when expired or already answered.
//	@Tags			Households
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"invitation id"	format(uuid)
//	@Success		200	{object}	household.Detail
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	render.ErrorResponse	"Conflict"
//	@Router			/api/v1/user/household-invitations/{id}/accept [post]
func AcceptHouseholdInvitation(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	householdID, err := household.R().AcceptInvitation(id, userID)
	if err != nil {
		householdError(w, r, err, "AcceptHouseholdInvitation")
		return
	}
	detail, _, err := household.R().Get(userID, householdID)
	if err != nil {
		render.Error(w, r, err, "AcceptHouseholdInvitation.Get")
		return
	}
	var name string
	for _, m := range detail.Members {
		if m.UserID == userID {
			name = m.UserName
		}
	}
	for _, m := range detail.Members {
		if m.UserID != userID {
			emitHouseholdNotification(m.UserID, notifications.TypeHouseholdJoined, "household_joined:"+id.String(), map[string]any{
				"householdId": householdID, "householdName": detail.Name, "memberName": name,
			})
		}
	}
	render.JSON(w, r, detail)
}

// DeclineHouseholdInvitation godoc
//
//	@ID				DeclineHouseholdInvitation
//	@Summary		Decline a household invitation
//	@Tags			Households
//	@Security		Bearer
//	@Param			id	path	string	true	"invitation id"	format(uuid)
//	@Success		204
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	render.ErrorResponse	"Conflict"
//	@Router			/api/v1/user/household-invitations/{id}/decline [post]
func DeclineHouseholdInvitation(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	if err := household.R().DeclineInvitation(id, userID); err != nil {
		householdError(w, r, err, "DeclineHouseholdInvitation")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListHouseholdPurchases godoc
//
//	@ID				ListHouseholdPurchases
//	@Summary		List the purchases shared with a household
//	@Description	Read-only feed of the members' shared purchases, newest first.
//	@Tags			Households
//	@Produce		json
//	@Security		Bearer
//	@Param			householdId	path		string	true	"household id"	format(uuid)
//	@Param			q			query		string	false	"search (label, order number, brand, platform)"
//	@Param			ownerId		query		string	false	"only this member's purchases"	format(uuid)
//	@Param			from		query		string	false	"purchased on or after (YYYY-MM-DD)"
//	@Param			to			query		string	false	"purchased on or before (YYYY-MM-DD)"
//	@Param			limit		query		integer	false	"page size (default 50, max 200)"
//	@Param			offset		query		integer	false	"page offset"
//	@Success		200			{object}	household.PurchasePage
//	@Failure		400			{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404			{string}	string					"Not Found"
//	@Router			/api/v1/user/households/{householdId}/purchases [get]
func ListHouseholdPurchases(w http.ResponseWriter, r *http.Request) {
	_, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := household.PurchaseFilter{Query: q.Get("q")}
	var err error
	if f.OwnerID, err = parseOptionalUUID(q.Get("ownerId")); err != nil {
		render.BadRequest(w, r, errors.New("invalid ownerId"))
		return
	}
	if f.From, f.To, ok = parseHouseholdPeriod(w, r); !ok {
		return
	}
	if f.Limit, err = parseUintParam(q.Get("limit")); err != nil {
		render.BadRequest(w, r, errors.New("invalid limit"))
		return
	}
	if f.Offset, err = parseUintParam(q.Get("offset")); err != nil {
		render.BadRequest(w, r, errors.New("invalid offset"))
		return
	}
	page, err := household.R().ListPurchases(householdID, f)
	if err != nil {
		render.Error(w, r, err, "ListHouseholdPurchases")
		return
	}
	render.JSON(w, r, page)
}

// GetHouseholdSummary godoc
//
//	@ID				GetHouseholdSummary
//	@Summary		Household spending per member
//	@Description	Totals of the shared, non-cancelled purchases per member and currency over an optional period.
//	@Tags			Households
//	@Produce		json
//	@Security		Bearer
//	@Param			householdId	path		string	true	"household id"	format(uuid)
//	@Param			from		query		string	false	"purchased on or after (YYYY-MM-DD)"
//	@Param			to			query		string	false	"purchased on or before (YYYY-MM-DD)"
//	@Success		200			{object}	household.Summary
//	@Failure		404			{string}	string	"Not Found"
//	@Router			/api/v1/user/households/{householdId}/summary [get]
func GetHouseholdSummary(w http.ResponseWriter, r *http.Request) {
	_, householdID, _, ok := householdMember(w, r)
	if !ok {
		return
	}
	from, to, ok := parseHouseholdPeriod(w, r)
	if !ok {
		return
	}
	out, err := household.R().Summary(householdID, from, to)
	if err != nil {
		render.Error(w, r, err, "GetHouseholdSummary")
		return
	}
	render.JSON(w, r, out)
}

func parseHouseholdPeriod(w http.ResponseWriter, r *http.Request) (from, to *time.Time, ok bool) {
	for _, p := range []struct {
		key string
		dst **time.Time
	}{{"from", &from}, {"to", &to}} {
		d, err := parseOptionalDate(r.URL.Query().Get(p.key))
		if err != nil {
			render.BadRequest(w, r, errors.New("invalid "+p.key))
			return nil, nil, false
		}
		if d != nil {
			t := d.Time
			*p.dst = &t
		}
	}
	return from, to, true
}

// sharedPurchaseOwner checks the caller can see {purchaseId} through {householdId}.
func sharedPurchaseOwner(w http.ResponseWriter, r *http.Request) (householdID, purchaseID, ownerID uuid.UUID, ok bool) {
	var userID uuid.UUID
	if userID, householdID, _, ok = householdMember(w, r); !ok {
		return
	}
	if purchaseID, ok = ParseParamUUID(w, r, "purchaseId"); !ok {
		return
	}
	ownerID, found, err := household.R().SharedPurchaseOwner(userID, householdID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "SharedPurchaseOwner")
		return householdID, purchaseID, uuid.Nil, false
	}
	if !found {
		render.NotFound(w, r, nil)
		return householdID, purchaseID, uuid.Nil, false
	}
	return householdID, purchaseID, ownerID, true
}

// GetHouseholdPurchase godoc
//
//	@ID				GetHouseholdPurchase
//	@Summary		Get a purchase shared with a household
//	@Description	Read-only detail (items, refunds, resales, documents) of a purchase shared with the household.
//	@Tags			Households
//	@Produce		json
//	@Security		Bearer
//	@Param			householdId	path		string	true	"household id"	format(uuid)
//	@Param			purchaseId	path		string	true	"purchase id"	format(uuid)
//	@Success		200			{object}	HouseholdPurchaseDetail
//	@Failure		404			{string}	string	"Not Found"
//	@Router			/api/v1/user/households/{householdId}/purchases/{purchaseId} [get]
func GetHouseholdPurchase(w http.ResponseWriter, r *http.Request) {
	householdID, purchaseID, ownerID, ok := sharedPurchaseOwner(w, r)
	if !ok {
		return
	}
	summary, found, err := household.R().SharedPurchase(householdID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "GetHouseholdPurchase.Summary")
		return
	}
	p, found2, err := purchases.R().Get(ownerID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "GetHouseholdPurchase.Get")
		return
	}
	if !found || !found2 {
		render.NotFound(w, r, nil)
		return
	}
	// The owner's notebooks are private: never expose them to other members.
	p.Notebooks = []purchases.NotebookRef{}
	atts, err := purchases.R().ListAttachments(ownerID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "GetHouseholdPurchase.Attachments")
		return
	}
	if atts == nil {
		atts = []purchases.Attachment{}
	}
	render.JSON(w, r, HouseholdPurchaseDetail{Summary: summary, Purchase: p, Attachments: atts})
}

// DownloadHouseholdAttachment godoc
//
//	@ID				DownloadHouseholdAttachment
//	@Summary		Download a document of a shared purchase
//	@Tags			Households
//	@Produce		octet-stream
//	@Security		Bearer
//	@Param			householdId		path	string	true	"household id"		format(uuid)
//	@Param			purchaseId		path	string	true	"purchase id"		format(uuid)
//	@Param			attachmentId	path	string	true	"attachment id"		format(uuid)
//	@Success		200				{file}	binary	"file"
//	@Failure		404				{string}	string	"Not Found"
//	@Router			/api/v1/user/households/{householdId}/purchases/{purchaseId}/attachments/{attachmentId} [get]
func DownloadHouseholdAttachment(w http.ResponseWriter, r *http.Request) {
	_, purchaseID, ownerID, ok := sharedPurchaseOwner(w, r)
	if !ok {
		return
	}
	attID, ok := ParseParamUUID(w, r, "attachmentId")
	if !ok {
		return
	}
	att, rc, err := attachmentsvc.Open(ownerID, attID)
	if err != nil {
		if errors.Is(err, purchases.ErrAttachmentNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "DownloadHouseholdAttachment")
		return
	}
	defer rc.Close()
	if att.PurchaseID != purchaseID {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	render.StreamReader(w, r, rc, att.FileName, att.MimeType, att.SizeBytes)
}

// GetPurchaseHouseholds godoc
//
//	@ID				GetPurchaseHouseholds
//	@Summary		List the households one of your purchases is shared with
//	@Tags			Households, Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"purchase id"	format(uuid)
//	@Success		200	{array}		household.Ref
//	@Failure		401	{string}	string	"Unauthorized"
//	@Router			/api/v1/user/purchases/{id}/households [get]
func GetPurchaseHouseholds(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	out, err := household.R().PurchaseHouseholds(userID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "GetPurchaseHouseholds")
		return
	}
	render.JSON(w, r, out)
}

// SetPurchaseHouseholds godoc
//
//	@ID				SetPurchaseHouseholds
//	@Summary		Choose the households one of your purchases is shared with
//	@Description	Replaces the set; an empty list stops sharing. Only households you belong to are accepted.
//	@Tags			Households, Purchases
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string						true	"purchase id"	format(uuid)
//	@Param			body	body		PurchaseHouseholdsRequest	true	"household ids"
//	@Success		200		{array}		household.Ref
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{string}	string					"Not Found"
//	@Router			/api/v1/user/purchases/{id}/households [put]
func SetPurchaseHouseholds(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var body PurchaseHouseholdsRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if err := household.R().SetPurchaseHouseholds(userID, purchaseID, body.HouseholdIDs); err != nil {
		householdError(w, r, err, "SetPurchaseHouseholds")
		return
	}
	out, err := household.R().PurchaseHouseholds(userID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "SetPurchaseHouseholds.List")
		return
	}
	render.JSON(w, r, out)
}
