package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/secrets"
	"github.com/spf13/viper"
)

// authConfigResponse is what the login and register pages need before authentication.
type authConfigResponse struct {
	SignupEnabled bool               `json:"signupEnabled"`
	Providers     []sso.ProviderInfo `json:"providers"`
}

// GetAuthConfig godoc
//
//	@ID				GetAuthConfig
//	@Summary		Login and registration options
//	@Description	Public: whether anyone can create an account, and the SSO providers to offer on the login page.
//	@Tags			Auth
//	@Produce		json
//	@Success		200	{object}	authConfigResponse
//	@Router			/api/v1/auth/config [get]
func GetAuthConfig(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, authConfigResponse{
		SignupEnabled: viper.GetBool("auth.registration.enabled"),
		Providers:     sso.Providers(),
	})
}

// GetSSOSettings godoc
//
//	@ID				GetSSOSettings
//	@Summary		Single sign-on settings (admin)
//	@Description	The provider configured in the administration (its client secret is never returned) and the providers of the server configuration. (Permission: <b>admin.settings.read</b>)
//	@Tags			Settings
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{object}	sso.SettingsView
//	@Failure		403	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/settings/sso [get]
func GetSSOSettings(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.settings.read") {
		return
	}
	renderSSOSettings(w, r)
}

func renderSSOSettings(w http.ResponseWriter, r *http.Request) {
	view, err := sso.GetSettings()
	if err != nil {
		render.Error(w, r, err, "renderSSOSettings")
		return
	}
	render.JSON(w, r, view)
}

type updateSSORequest struct {
	sso.Settings
	// ClientSecret replaces the stored one, which is kept when empty.
	ClientSecret string `json:"clientSecret"`
}

// UpdateSSOSettings godoc
//
//	@ID				UpdateSSOSettings
//	@Summary		Update the single sign-on settings (admin)
//	@Description	Applies to the next login, without a restart. An empty clientSecret keeps the stored one, unless the issuer changes. (Permission: <b>*</b>, since the provider decides who logs in and with which roles)
//	@Tags			Settings
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body		updateSSORequest	true	"settings"
//	@Success		200		{object}	sso.SettingsView
//	@Failure		400		{object}	render.ErrorResponse	"sso-settings-incomplete / sso-url-invalid / sso-icon-url-invalid / sso-role-mapping-invalid / sso-role-unknown / sso-client-secret-required"
//	@Failure		403		{string}	string					"Permission denied"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Failure		503		{object}	render.ErrorResponse	"encryption-key-missing"
//	@Router			/api/v1/admin/settings/sso [put]
func UpdateSSOSettings(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.settings.update") {
		return
	}
	// The provider says who logs in and with which roles: whoever sets it can become anyone.
	if !holdsPermissions(w, r, []permissions.Permission{{Value: "*"}}) {
		return
	}
	var req updateSSORequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	managed, _ := req.Map(nil)
	for _, name := range managed {
		if _, found, err := roles.R().GetByName(name); err != nil {
			render.Error(w, r, err, "UpdateSSOSettings")
			return
		} else if !found && name != "" { // SaveSettings refuses a malformed line
			render.BadRequest(w, r, errRoleUnknown)
			return
		}
	}

	err := sso.SaveSettings(req.Settings, req.ClientSecret)
	switch {
	case err == nil:
		renderSSOSettings(w, r)
	case errors.Is(err, secrets.ErrUnavailable):
		render.ServiceUnavailable(w, r, err)
	case errors.Is(err, sso.ErrSettingsIncomplete), errors.Is(err, sso.ErrURLInvalid), errors.Is(err, sso.ErrIconURLInvalid),
		errors.Is(err, sso.ErrRoleMappingInvalid), errors.Is(err, sso.ErrSecretRequired):
		render.BadRequest(w, r, err)
	default:
		render.Error(w, r, err, "UpdateSSOSettings")
	}
}

var errRoleUnknown = errors.New("sso-role-unknown")
