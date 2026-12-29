package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/fx"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// GetUserSelf godoc
//
//	@ID				GetUserSelf
//
//	@Summary		Get the currently authenticated user
//	@Description	Retrieves the currently authenticated user.
//	@Tags			Users
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{object}	users.UserWithRoles		"user"
//	@Failure		400	{string}	string					"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me [get]
func GetUserSelf(w http.ResponseWriter, r *http.Request) {
	userCtx, found := GetUserFromContext(r)
	if !found {
		zap.L().Debug("No context user provided")
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	render.JSON(w, r, userCtx)
}

// SearchUsers godoc
//
//	@ID				SearchUsers
//
//	@Summary		Search users (max 10 results)
//	@Description	Search users by their first name, last name or email. (Permission: <b>users.search</b>)
//	@Tags			Users
//	@Produce		json
//	@Security		Bearer
//	@Param			q	query		string					true	"Search query"
//	@Success		200	{array}		users.User				"users"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users/search [get]
func SearchUsers(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "users.search") {
		return
	}

	query := r.URL.Query().Get("q")
	if len(query) < 2 || len(query) > 64 {
		render.BadRequest(w, r, errors.New("query must be between 2 and 64 characters"))
		return
	}

	foundUsers, err := users.R().Search(query, 10)
	if err != nil {
		zap.L().Error("Error while searching users", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	now := utils.GetNowTZ()
	for i := range foundUsers {
		foundUsers[i].CreatedAt = now
		foundUsers[i].UpdatedAt = now
	}

	render.JSON(w, r, foundUsers)
}

// UpdateUserSelf godoc
//
//	@ID				UpdateUserSelf
//
//	@Summary		Update the currently authenticated user personal information
//	@Description	Updates the personal information fields (firstName, lastName, email) for the currently authenticated user. SSO users cannot change their email address, which is owned by the identity provider.
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body	users.UserUpdateSelf	true	"personal information payload"
//	@Success		200		{object}	users.UserUpdateSelf	"updated personal information"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request / sso-email-read-only"
//	@Failure		401		{string}	string				"Permission denied"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me [put]
func UpdateUserSelf(w http.ResponseWriter, r *http.Request) {
	user, ok := GetUserFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	userID := user.ID

	var updateData users.UserUpdateSelf
	err := json.NewDecoder(r.Body).Decode(&updateData)
	if err != nil {
		zap.L().Warn("UserUpdateSelf json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	// The base currency is optional on this endpoint: a client that only edits the
	// profile fields (e.g. the account form) must not silently reset it to EUR.
	if strings.TrimSpace(updateData.BaseCurrency) == "" {
		updateData.BaseCurrency = user.BaseCurrency
	}
	updateData.Normalize()

	if ok, err := updateData.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	// SSO users cannot change their email — it is owned by the identity provider.
	if updateData.Email != user.Email {
		if isSSO, err := users.R().IsSSO(userID); err != nil {
			render.Error(w, r, err, "")
			return
		} else if isSSO {
			render.BadRequest(w, r, users.ErrSSOEmailReadOnly)
			return
		}
	}

	// Verify if the email is already taken by another user.
	resultUser, emailFound, err := users.R().GetByEmail(updateData.Email)
	if err != nil {
		zap.L().Error("users.GetByEmail", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}
	if emailFound && resultUser.ID != userID {
		render.BadRequest(w, r, users.ErrEmailAlreadyExists)
		return
	}

	err = users.R().UpdateSelf(userID, updateData)
	if err != nil {
		zap.L().Error("UpdateUserSelf.UpdateSelf", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	// When the analytics base currency changed, re-project this user's purchases
	// against the new base (each amount re-converted at the historical rate of its own
	// event date). Runs in the background: the profile update already succeeded and the
	// re-projection may perform per-event network lookups.
	if svc := fx.S(); svc != nil && svc.Enabled() && !strings.EqualFold(updateData.BaseCurrency, user.BaseCurrency) {
		go func() {
			if err := purchases.R().ReprojectUser(userID); err != nil {
				zap.L().Warn("fx: re-projecting purchases after base-currency change failed",
					zap.String("user_id", userID.String()), zap.Error(err))
			}
		}()
	}

	render.JSON(w, r, updateData)
}

// DeleteUserSelf godoc
//
//	@ID			DeleteUserSelf
//	@Summary	Delete the currently authenticated user account
//	@Description	Permanently deletes the authenticated user's account. The session is invalidated upon success.
//	@Tags		Users
//	@Security	Bearer
//	@Success	204
//	@Failure	401	{string}	string
//	@Failure	500	{object}	render.ErrorResponse
//	@Router		/api/v1/user/me [delete]
func DeleteUserSelf(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	_, found, err := users.R().Get(userID)
	if err != nil || !found {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	if err := users.R().Delete(userID); err != nil {
		zap.L().Error("DeleteUserSelf: delete", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	// Invalidate all JWT tokens for this user so any active sessions are rejected.
	if err := auth.InvalidateUserTokens(r.Context(), userID.String()); err != nil {
		zap.L().Warn("DeleteUserSelf: failed to invalidate tokens", zap.Error(err))
	}

	w.WriteHeader(http.StatusNoContent)
}

// LogoutUser godoc
//
//	@ID			LogoutUser
//	@Summary	Logout the current user
//	@Description	Terminates the current session only. Other active sessions (other devices) are not affected. The client must discard its local token after calling this endpoint.
//	@Tags		Auth
//	@Security	Bearer
//	@Success	200	{string}	string	"OK"
//	@Failure	401	{string}	string	"Unauthorized"
//	@Router		/api/v1/user/me/logout [post]
func LogoutUser(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	jti := GetJTIFromContext(r)
	if jti != uuid.Nil {
		expiresAt, err := users.R().RevokeUserSession(jti, userID)
		if err != nil {
			zap.L().Warn("LogoutUser: failed to revoke session in DB", zap.Error(err))
		} else {
			auth.RevokeSession(r.Context(), jti.String(), time.Until(expiresAt))
		}
	}

	// Log the logout event (best-effort, async).
	if user, found, _ := users.R().Get(userID); found {
		go events.LogLogout(r, user.Email, userID)
	}

	render.OK(w, r)
}
