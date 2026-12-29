package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/twofactor"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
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
	Code            string         `json:"code"` // required with two-factor authentication
}

const (
	maxPasswordAttempts   = 10
	passwordAttemptWindow = 15 * time.Minute
)

// ErrTooManyAttempts is returned when the current password was refused too many times.
var ErrTooManyAttempts = errors.New("too-many-attempts")

// reauthenticate proves that the caller owns the account before a sensitive change: a stolen
// session is not enough. It checks the current password, then the second factor when
// enabled, and answers the request itself when it returns false. ssoErr is the answer to an
// SSO user, whose identity provider owns these settings.
func reauthenticate(w http.ResponseWriter, r *http.Request, user users.User, password users.Password, code string, ssoErr error) bool {
	if isSSO, err := users.R().IsSSO(user.ID); err != nil {
		render.Error(w, r, err, "reauthenticate")
		return false
	} else if isSSO {
		render.BadRequest(w, r, ssoErr)
		return false
	}

	attemptsKey := "password-attempts:" + user.ID.String()
	allowed, err := kvstore.AllowAttempt(r.Context(), attemptsKey, maxPasswordAttempts, passwordAttemptWindow)
	if err != nil {
		render.Error(w, r, err, "reauthenticate")
		return false
	}
	if !allowed {
		render.TooManyRequests(w, r, ErrTooManyAttempts, passwordAttemptWindow)
		return false
	}
	// Authenticate bundles "wrong password" and "not found" into a non-nil error.
	if _, authenticated, err := users.R().Authenticate(user.Email, password); errors.Is(err, users.ErrAccountLocked) {
		render.TooManyRequests(w, r, err, passwordAttemptWindow)
		return false
	} else if !authenticated {
		render.BadRequest(w, r, ErrCurrentPasswordInvalid)
		return false
	}
	_ = kvstore.R().Del(r.Context(), attemptsKey)

	if err := twofactor.Verify(r.Context(), user.ID, code, true); err != nil && !errors.Is(err, twofactor.ErrNotEnabled) {
		twofactor.RenderError(w, r, err)
		return false
	}
	return true
}

// ChangePassword godoc
//
//	@ID			ChangePassword
//	@Summary	Change the authenticated user's password
//	@Description	Updates the password of the currently authenticated user. The current password must be supplied along with the new password and its confirmation, plus a code (authenticator app or recovery code) when two-factor authentication is enabled. All existing sessions and MCP tokens are revoked on success. SSO users cannot use this endpoint.
//	@Tags		Auth
//	@Accept		json
//	@Produce	json
//	@Security	Bearer
//	@Param		body	body	changePasswordRequest	true	"current password + new password + confirmation"
//	@Success	204
//	@Failure	400	{object}	render.ErrorResponse	"Bad Request / current-password-invalid / two-factor-code-required / two-factor-code-invalid / sso-password-not-allowed"
//	@Failure	401	{string}	string					"Unauthorized"
//	@Failure	429	{object}	render.ErrorResponse	"too-many-attempts / account-locked / two-factor-too-many-attempts"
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

	if !reauthenticate(w, r, user.User, req.CurrentPassword, req.Code, users.ErrSSOPasswordNotAllowed) {
		return
	}

	if err := users.R().UpdateWithPassword(form); err != nil {
		zap.L().Error("ChangePassword.UpdateWithPassword", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	events.LogPasswordChange(r, user.Email, user.ID)

	// Whoever knew the old password must lose every access.
	if err := auth.SignOutEverywhere(r.Context(), user.ID); err != nil {
		zap.L().Error("ChangePassword: failed to sign out everywhere", zap.Error(err))
	}

	w.WriteHeader(http.StatusNoContent)
}
