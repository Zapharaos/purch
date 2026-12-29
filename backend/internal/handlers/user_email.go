package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
)

// changeEmailRequest is the body for PUT /user/me/email. Code is required when the
// account has two-factor authentication.
type changeEmailRequest struct {
	Email           string         `json:"email"`
	CurrentPassword users.Password `json:"currentPassword"`
	Code            string         `json:"code"`
}

// ChangeEmail godoc
//
//	@ID				ChangeEmail
//	@Summary		Change the authenticated user's email
//	@Description	Requires the current password, and a code (authenticator app or recovery code) when two-factor authentication is enabled. SSO users cannot use this endpoint: their identity provider owns their email.
//	@Tags			Auth
//	@Accept			json
//	@Security		Bearer
//	@Param			body	body	changeEmailRequest	true	"new email + current password + code"
//	@Success		204
//	@Failure		400	{object}	render.ErrorResponse	"email-invalid / email-already-exists / current-password-invalid / two-factor-code-required / two-factor-code-invalid / sso-email-read-only"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		429	{object}	render.ErrorResponse	"too-many-attempts / account-locked / two-factor-too-many-attempts"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/email [put]
func ChangeEmail(w http.ResponseWriter, r *http.Request) {
	user, ok := GetUserFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var req changeEmailRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	if err := users.ValidateEmail(req.Email); err != nil {
		render.BadRequest(w, r, err)
		return
	}
	if !reauthenticate(w, r, user.User, req.CurrentPassword, req.Code, users.ErrSSOEmailReadOnly) {
		return
	}
	if err := users.R().UpdateEmail(user.ID, req.Email); err != nil {
		if errors.Is(err, users.ErrEmailAlreadyExists) {
			render.BadRequest(w, r, err)
			return
		}
		render.Error(w, r, err, "ChangeEmail")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
