package sso

import (
	"errors"
	"net/url"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/secrets"
	"github.com/Zapharaos/purch-backend/internal/settings"
)

// PanelKey is the {provider} of the one configured in the administration, stored in the
// database. The providers of the server configuration keep their own keys: both kinds are
// offered at login, and a configured provider that already uses this key wins.
const PanelKey = "panel"

const (
	settingsKey = "sso"
	// secretAAD binds the encrypted client secret to its setting.
	secretAAD = "app_settings:sso:client_secret"
)

var (
	ErrSettingsIncomplete = errors.New("sso-settings-incomplete")
	ErrURLInvalid         = errors.New("sso-url-invalid")
	ErrIconURLInvalid     = errors.New("sso-icon-url-invalid")
	ErrRoleMappingInvalid = errors.New("sso-role-mapping-invalid")
	ErrSecretRequired     = errors.New("sso-client-secret-required")
)

// Settings are the provider settings of the administration, without the client secret.
type Settings struct {
	Enabled          bool     `json:"enabled"`
	ProviderName     string   `json:"providerName"`
	IconURL          string   `json:"iconUrl"`
	IssuerURL        string   `json:"issuerUrl"`
	ClientID         string   `json:"clientId"`
	RedirectURL      string   `json:"redirectUrl"`
	AdditionalScopes []string `json:"additionalScopes"`
	// CreateAccounts gives an account to an unknown email at its first login. It does not depend
	// on auth.registration.enabled, which is about the public registration form.
	CreateAccounts bool `json:"createAccounts"`
	RoleRules
}

// RoleRules use the roles (or groups) the provider sends.
type RoleRules struct {
	// RoleClaim is the path of the roles in the claims ("groups" by default).
	RoleClaim string `json:"roleClaim"`
	// AllowedRoles restricts the login to these provider roles, when not empty.
	AllowedRoles []string `json:"allowedRoles"`
	// AdminRoles give (and otherwise remove) the super_admin role, when not empty.
	AdminRoles []string `json:"adminRoles"`
	// RoleMapping has one "provider role:Purch role" per entry, synchronized at each login.
	RoleMapping []string `json:"roleMapping"`
}

type storedSettings struct {
	Settings
	Secret []byte `json:"secret,omitempty"` // encrypted
}

// SettingsView is what the administration sees: the client secret is never returned.
type SettingsView struct {
	Settings
	ClientSecretSet bool `json:"clientSecretSet"`
	// ConfigProviders are the providers of the server configuration, not editable here.
	ConfigProviders []ProviderInfo `json:"configProviders"`
}

func loadSettings() (storedSettings, error) {
	var stored storedSettings
	if settings.R() == nil {
		return stored, nil
	}
	_, err := settings.R().Get(settingsKey, &stored)
	return stored, err
}

// active reports whether logins can use the settings.
func (s Settings) active() bool {
	return s.Enabled && s.IssuerURL != "" && s.ClientID != "" && s.RedirectURL != ""
}

// GetSettings returns the settings for the administration.
func GetSettings() (SettingsView, error) {
	stored, err := loadSettings()
	return SettingsView{
		Settings:        stored.Settings,
		ClientSecretSet: len(stored.Secret) > 0,
		ConfigProviders: configProviders(),
	}, err
}

// SaveSettings validates and stores the settings, effective at the next login. An empty
// clientSecret keeps the stored one.
func SaveSettings(in Settings, clientSecret string) error {
	// A trailing slash is part of the issuer: discovery compares it exactly.
	in.IssuerURL = strings.TrimSpace(in.IssuerURL)
	in.ClientID = strings.TrimSpace(in.ClientID)
	in.RedirectURL = strings.TrimSpace(in.RedirectURL)
	in.IconURL = strings.TrimSpace(in.IconURL)
	in.ProviderName = strings.TrimSpace(in.ProviderName)
	in.RoleClaim = strings.TrimSpace(in.RoleClaim)
	for _, list := range []*[]string{&in.AdditionalScopes, &in.AllowedRoles, &in.AdminRoles, &in.RoleMapping} {
		*list = cleanList(*list)
	}
	if in.Enabled && !in.active() {
		return ErrSettingsIncomplete
	}
	for _, raw := range []string{in.IssuerURL, in.RedirectURL} {
		if raw != "" && !isSecureURL(raw) {
			return ErrURLInvalid
		}
	}
	if in.IconURL != "" && !isSecureURL(in.IconURL) && !strings.HasPrefix(in.IconURL, "data:image/") {
		return ErrIconURLInvalid
	}
	for _, line := range in.RoleMapping {
		if from, to := splitMapping(line); from == "" || to == "" {
			return ErrRoleMappingInvalid
		}
	}

	current, err := loadSettings()
	if err != nil {
		return err
	}
	next := storedSettings{Settings: in, Secret: current.Secret}
	if clientSecret != "" {
		if next.Secret, err = secrets.Encrypt(clientSecret, secretAAD); err != nil {
			return err
		}
	} else if len(current.Secret) > 0 && current.IssuerURL != in.IssuerURL {
		// The stored secret is only for its own issuer: pointing it at another server
		// would hand it over.
		return ErrSecretRequired
	}
	if err := settings.R().Set(settingsKey, next); err != nil {
		return err
	}
	forgetIssuer(in.IssuerURL)
	return nil
}

// isSecureURL accepts https, and http on the local machine only.
func isSecureURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	host := u.Hostname()
	return u.Scheme == "https" || u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
}

// cleanList trims the entries and drops the empty ones.
func cleanList(values []string) []string {
	out := []string{}
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
