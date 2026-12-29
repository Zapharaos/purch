package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/twofactor"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
)

type twoFactorCodeRequest struct {
	Code string `json:"code"`
}

type twoFactorSetupRequest struct {
	CurrentPassword users.Password `json:"currentPassword"` // not used by SSO accounts
}

type recoveryCodesResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

// decodeTwoFactorCode reads the user and the code of a request, false when it answered.
func decodeTwoFactorCode(w http.ResponseWriter, r *http.Request) (users.UserWithRoles, string, bool) {
	user, ok := GetUserFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return user, "", false
	}
	var req twoFactorCodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Code == "" {
		render.BadRequest(w, r, twofactor.ErrCodeRequired)
		return user, "", false
	}
	return user, req.Code, true
}

// renderRecoveryCodes answers codes shown once, which no cache may keep.
func renderRecoveryCodes(w http.ResponseWriter, r *http.Request, codes []string) {
	w.Header().Set("Cache-Control", "no-store")
	render.JSON(w, r, recoveryCodesResponse{RecoveryCodes: codes})
}

// GetTwoFactorStatus godoc
//
//	@ID			GetTwoFactorStatus
//	@Summary	Two-factor authentication status
//	@Tags		TwoFactor
//	@Produce	json
//	@Security	Bearer
//	@Success	200	{object}	twofactor.Status
//	@Failure	401	{string}	string					"Unauthorized"
//	@Failure	500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router		/api/v1/user/me/2fa [get]
func GetTwoFactorStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	status, err := twofactor.GetStatus(userID)
	if err != nil {
		twofactor.RenderError(w, r, err)
		return
	}
	render.JSON(w, r, status)
}

// BeginTwoFactorSetup godoc
//
//	@ID				BeginTwoFactorSetup
//	@Summary		Start setting up two-factor authentication
//	@Description	Generates a secret for an authenticator app, with its QR code. Requires the current password, except for SSO accounts, which have none. It replaces an unconfirmed one and stays unused until confirmed.
//	@Tags			TwoFactor
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body		twoFactorSetupRequest	true	"current password"
//	@Success		200		{object}	twofactor.Setup
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request / current-password-invalid"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		409		{object}	render.ErrorResponse	"two-factor-already-enabled"
//	@Failure		429		{object}	render.ErrorResponse	"too-many-attempts / account-locked"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Failure		503		{object}	render.ErrorResponse	"encryption-key-missing"
//	@Router			/api/v1/user/me/2fa/setup [post]
func BeginTwoFactorSetup(w http.ResponseWriter, r *http.Request) {
	user, ok := GetUserFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var req twoFactorSetupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	enabled, err := twofactor.Enabled(user.ID)
	if err == nil && enabled {
		err = twofactor.ErrAlreadyEnabled
	}
	if err != nil {
		twofactor.RenderError(w, r, err)
		return
	}
	isSSO, err := users.R().IsSSO(user.ID)
	if err != nil {
		render.Error(w, r, err, "BeginTwoFactorSetup")
		return
	}
	// A stolen session must not lock the owner out. The confirmation needs no password: it
	// needs the secret returned here.
	if !isSSO && !reauthenticate(w, r, user.User, req.CurrentPassword, "", users.ErrSSOPasswordNotAllowed) {
		return
	}
	setup, err := twofactor.BeginSetup(user.ID, user.Email)
	if err != nil {
		twofactor.RenderError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	render.JSON(w, r, setup)
}

// ConfirmTwoFactorSetup godoc
//
//	@ID				ConfirmTwoFactorSetup
//	@Summary		Enable two-factor authentication
//	@Description	Confirms the pending setup with a first code of the authenticator app. The recovery codes are returned once.
//	@Tags			TwoFactor
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body		twoFactorCodeRequest	true	"code of the authenticator app"
//	@Success		200		{object}	recoveryCodesResponse
//	@Failure		400		{object}	render.ErrorResponse	"two-factor-code-invalid"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		409		{object}	render.ErrorResponse	"two-factor-already-enabled / two-factor-not-enabled"
//	@Failure		429		{object}	render.ErrorResponse	"two-factor-too-many-attempts"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/2fa/setup/confirm [post]
func ConfirmTwoFactorSetup(w http.ResponseWriter, r *http.Request) {
	user, code, ok := decodeTwoFactorCode(w, r)
	if !ok {
		return
	}
	codes, err := twofactor.ConfirmSetup(r.Context(), user.ID, code)
	if err != nil {
		twofactor.RenderError(w, r, err)
		return
	}
	events.LogTwoFactor(r, user.Email, user.ID, true)
	renderRecoveryCodes(w, r, codes)
}

// DisableTwoFactor godoc
//
//	@ID				DisableTwoFactor
//	@Summary		Disable two-factor authentication
//	@Description	Requires a code of the authenticator app or a recovery code.
//	@Tags			TwoFactor
//	@Accept			json
//	@Security		Bearer
//	@Param			body	body	twoFactorCodeRequest	true	"code"
//	@Success		204
//	@Failure		400	{object}	render.ErrorResponse	"two-factor-code-invalid"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		409	{object}	render.ErrorResponse	"two-factor-not-enabled"
//	@Failure		429	{object}	render.ErrorResponse	"two-factor-too-many-attempts"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/2fa/disable [post]
func DisableTwoFactor(w http.ResponseWriter, r *http.Request) {
	user, code, ok := decodeTwoFactorCode(w, r)
	if !ok {
		return
	}
	err := twofactor.Verify(r.Context(), user.ID, code, true)
	if err == nil {
		err = twofactor.R().Delete(user.ID)
	}
	if err != nil {
		twofactor.RenderError(w, r, err)
		return
	}
	events.LogTwoFactor(r, user.Email, user.ID, false)
	w.WriteHeader(http.StatusNoContent)
}

// RegenerateRecoveryCodes godoc
//
//	@ID				RegenerateRecoveryCodes
//	@Summary		Regenerate the recovery codes
//	@Description	Replaces every recovery code. Requires a code of the authenticator app; the new codes are returned once.
//	@Tags			TwoFactor
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body		twoFactorCodeRequest	true	"code of the authenticator app"
//	@Success		200		{object}	recoveryCodesResponse
//	@Failure		400		{object}	render.ErrorResponse	"two-factor-code-invalid"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		409		{object}	render.ErrorResponse	"two-factor-not-enabled"
//	@Failure		429		{object}	render.ErrorResponse	"two-factor-too-many-attempts"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/2fa/recovery-codes [post]
func RegenerateRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	user, code, ok := decodeTwoFactorCode(w, r)
	if !ok {
		return
	}
	var codes []string
	err := twofactor.Verify(r.Context(), user.ID, code, false)
	if err == nil {
		codes, err = twofactor.RegenerateRecoveryCodes(user.ID)
	}
	if err != nil {
		twofactor.RenderError(w, r, err)
		return
	}
	renderRecoveryCodes(w, r, codes)
}

// ErrOwnAccount is returned when an administrator uses an admin action on their own
// account to skip the checks of the profile (current password, second factor).
var ErrOwnAccount = errors.New("own-account-use-profile")

// GetAdminUserTwoFactor godoc
//
//	@ID				GetAdminUserTwoFactor
//	@Summary		Two-factor authentication status of a user (admin)
//	@Description	(Permission: <b>admin.users.read</b>)
//	@Tags			Users
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"user ID"	format(uuid)
//	@Success		200	{object}	twofactor.Status
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		403	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users/{id}/2fa [get]
func GetAdminUserTwoFactor(w http.ResponseWriter, r *http.Request) {
	userID, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.read") {
		return
	}
	status, err := twofactor.GetStatus(userID)
	if err != nil {
		twofactor.RenderError(w, r, err)
		return
	}
	render.JSON(w, r, status)
}

// DisableAdminUserTwoFactor godoc
//
//	@ID				DisableAdminUserTwoFactor
//	@Summary		Disable the two-factor authentication of a user (admin)
//	@Description	For a user who lost both their device and their recovery codes. Refused on one's own account. (Permission: <b>admin.users.password</b>)
//	@Tags			Users
//	@Security		Bearer
//	@Param			id	path	string	true	"user ID"	format(uuid)
//	@Success		204
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request / own-account-use-profile"
//	@Failure		403	{string}	string					"Permission denied"
//	@Failure		409	{object}	render.ErrorResponse	"two-factor-not-enabled"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users/{id}/2fa [delete]
func DisableAdminUserTwoFactor(w http.ResponseWriter, r *http.Request) {
	userID, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.password") {
		return
	}
	if selfID, _ := GetUserIDFromContext(r); selfID == userID {
		render.BadRequest(w, r, ErrOwnAccount)
		return
	}
	if !canManageUser(w, r, userID) {
		return
	}
	enabled, err := twofactor.Enabled(userID)
	if err == nil && !enabled {
		err = twofactor.ErrNotEnabled
	}
	if err == nil {
		err = twofactor.R().Delete(userID)
	}
	if err != nil {
		twofactor.RenderError(w, r, err)
		return
	}
	if user, found, _ := users.R().Get(userID); found {
		events.LogTwoFactor(r, user.Email, userID, false)
	}
	w.WriteHeader(http.StatusNoContent)
}
