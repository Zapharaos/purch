package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"go.uber.org/zap"
)

// ErrCurrentPasswordInvalid is returned when the supplied current password does
// not match the account's password.
var ErrCurrentPasswordInvalid = errors.New("current-password-invalid")

// changePasswordRequest is the body for PUT /user/me/password. The caller must
// prove knowledge of the current password before setting a new one.
type changePasswordRequest struct {
	CurrentPassword users.Password `json:"currentPassword"`
	Password        users.Password `json:"password"`
	Confirmation    users.Password `json:"confirmation"`
}

// ChangePassword godoc
//
//	@ID			ChangePassword
//	@Summary	Change the authenticated user's password
//	@Description	Updates the password of the currently authenticated user. The current password must be supplied along with the new password and its confirmation. All existing sessions are invalidated on success. SSO users cannot use this endpoint.
//	@Tags		Auth
//	@Accept		json
//	@Produce	json
//	@Security	Bearer
//	@Param		body	body	changePasswordRequest	true	"current password + new password + confirmation"
//	@Success	204
//	@Failure	400	{object}	render.ErrorResponse	"Bad Request / current-password-invalid / sso-password-not-allowed"
//	@Failure	401	{string}	string					"Unauthorized"
//	@Failure	500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router		/api/v1/user/me/password [put]
func ChangePassword(w http.ResponseWriter, r *http.Request) {
	user, ok := GetUserFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	var req changePasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		zap.L().Warn("ChangePassword json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	// A current password is required to authorize the change.
	if req.CurrentPassword == "" {
		render.BadRequest(w, r, users.ErrPasswordRequired)
		return
	}

	// Validate the new password + confirmation.
	form := users.UserFormPasswords{
		UserID:    user.ID,
		Passwords: users.Passwords{Password: req.Password, Confirmation: req.Confirmation},
	}
	if ok, err := form.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	// SSO users have no local password — direct them to their identity provider.
	// Checked before Authenticate, which would otherwise report the (non-existent)
	// current password as invalid.
	if isSSO, err := users.R().IsSSO(user.ID); err != nil {
		render.Error(w, r, err, "")
		return
	} else if isSSO {
		render.BadRequest(w, r, users.ErrSSOPasswordNotAllowed)
		return
	}

	// Verify the current password matches before applying the change.
	// Authenticate bundles "wrong password" and "not found" into a non-nil
	// error, so — like the login flow — any non-authenticated result is treated
	// as an invalid current password rather than a server error.
	if _, authenticated, _ := users.R().Authenticate(user.Email, req.CurrentPassword); !authenticated {
		render.BadRequest(w, r, ErrCurrentPasswordInvalid)
		return
	}

	if err := users.R().UpdateWithPassword(form); err != nil {
		zap.L().Error("ChangePassword.UpdateWithPassword", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	// Invalidate all existing sessions after a password change.
	if err := auth.InvalidateUserTokens(r.Context(), user.ID.String()); err != nil {
		zap.L().Warn("ChangePassword: failed to invalidate tokens", zap.Error(err))
	}

	w.WriteHeader(http.StatusNoContent)
}
