// Package sso implements the backend-driven OpenID Connect (Authorization Code +
// PKCE) login flow. It is provider-agnostic: any OIDC issuer (Authelia, Authentik,
// Keycloak, Google…) is configured under auth.sso.providers.<key> in config, or in the
// administration (see PanelKey).
package sso

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/secrets"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/spf13/viper"
	"go.uber.org/zap"
	"golang.org/x/oauth2"
)

// Provider is a configured OIDC relying-party client for a single issuer.
type Provider struct {
	ProviderInfo
	oidc  *oidc.Provider
	oauth oauth2.Config
	// Roles only has rules for the provider of the administration.
	Roles RoleRules
	// Identity is the provider name stored with the linked accounts.
	Identity string
	// CreateAccounts gives an account to an unknown email.
	CreateAccounts bool
}

// ProviderInfo is what the login page shows of a provider.
type ProviderInfo struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	IconURL string `json:"iconUrl,omitempty"`
}

// Claims holds the identity attributes extracted from a verified ID token.
type Claims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	GivenName     string
	FamilyName    string
	Roles         []string
}

// ErrUnknownProvider is returned for a provider that does not exist or is disabled.
var ErrUnknownProvider = errors.New("unknown provider")

// httpClient bounds every request to an identity provider: discovery, keys, code exchange.
var httpClient = &http.Client{Timeout: 10 * time.Second}

var (
	mu       sync.RWMutex
	registry = map[string]configProvider{} // providers of the server configuration
	// discovered caches the discovery documents, by issuer.
	discovered = map[string]*oidc.Provider{}
)

// configProvider is a provider of the server configuration. Its discovery runs on use, not at
// startup: the identity provider may start after the app, or be down for a while.
type configProvider struct {
	ProviderInfo
	issuer, clientID, clientSecret, redirectURL string
	scopes                                      []string
	createAccounts                              bool
}

// Enabled reports whether at least one provider can be used.
func Enabled() bool { return len(Providers()) > 0 }

// Providers lists the usable providers: those of the server configuration, then the one
// of the administration.
func Providers() []ProviderInfo {
	providers := configProviders()
	stored, err := loadSettings()
	if err != nil {
		zap.L().Error("SSO: cannot load the settings", zap.Error(err))
	}
	taken := slices.ContainsFunc(providers, func(p ProviderInfo) bool { return p.Key == PanelKey })
	if stored.active() && !taken {
		providers = append(providers, stored.info())
	}
	return providers
}

func (s storedSettings) info() ProviderInfo {
	return ProviderInfo{Key: PanelKey, Name: s.ProviderName, IconURL: s.IconURL}
}

func configProviders() []ProviderInfo {
	mu.RLock()
	defer mu.RUnlock()
	providers := make([]ProviderInfo, 0, len(registry))
	for _, key := range slices.Sorted(maps.Keys(registry)) {
		providers = append(providers, registry[key].ProviderInfo)
	}
	return providers
}

// PostLoginRedirect returns the front-end URL the callback redirects to with the
// one-time handoff code: auth.sso.post_login_redirect, else the callback page of
// app.base_url.
func PostLoginRedirect() string {
	if target := viper.GetString("auth.sso.post_login_redirect"); target != "" {
		return target
	}
	return utils.BaseURL("/auth/callback")
}

// Get returns the provider registered under key. The settings of the administration are
// read at each call, so that a change applies at once, on every instance.
func Get(ctx context.Context, key string) (*Provider, error) {
	mu.RLock()
	configured, ok := registry[key]
	mu.RUnlock()
	if ok {
		discovery, err := discover(ctx, configured.issuer)
		if err != nil {
			return nil, err
		}
		p := newProvider(configured.ProviderInfo, discovery, configured.clientID, configured.clientSecret,
			configured.redirectURL, configured.scopes, RoleRules{})
		p.CreateAccounts = configured.createAccounts
		return p, nil
	}
	if key != PanelKey {
		return nil, ErrUnknownProvider
	}
	stored, err := loadSettings()
	if err != nil {
		return nil, err
	}
	if !stored.active() {
		return nil, ErrUnknownProvider
	}
	clientSecret := ""
	if len(stored.Secret) > 0 {
		if clientSecret, err = secrets.Decrypt(stored.Secret, secretAAD); err != nil {
			return nil, err
		}
	}
	discovery, err := discover(ctx, stored.IssuerURL)
	if err != nil {
		return nil, err
	}
	scopes := append([]string{oidc.ScopeOpenID, "profile", "email"}, stored.AdditionalScopes...)
	slices.Sort(scopes)
	p := newProvider(stored.info(), discovery, stored.ClientID, clientSecret, stored.RedirectURL, slices.Compact(scopes), stored.RoleRules)
	p.CreateAccounts = stored.CreateAccounts
	// Subjects are only unique per issuer: another issuer must not inherit the links.
	p.Identity = fmt.Sprintf("%s:%x", PanelKey, sha256.Sum256([]byte(stored.IssuerURL)))[:32]
	return p, nil
}

func newProvider(info ProviderInfo, discovery *oidc.Provider, clientID, clientSecret, redirectURL string, scopes []string, roles RoleRules) *Provider {
	return &Provider{
		ProviderInfo: info,
		oidc:         discovery,
		oauth: oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			Endpoint:     discovery.Endpoint(),
			RedirectURL:  redirectURL,
			Scopes:       scopes,
		},
		Roles:    roles,
		Identity: info.Key,
	}
}

func discover(ctx context.Context, issuer string) (*oidc.Provider, error) {
	mu.RLock()
	p := discovered[issuer]
	mu.RUnlock()
	if p != nil {
		return p, nil
	}
	// Outside the lock: a slow provider must not block the other logins.
	p, err := oidc.NewProvider(oidc.ClientContext(ctx, httpClient), issuer)
	if err != nil {
		return nil, fmt.Errorf("discovery: %w", err)
	}
	mu.Lock()
	discovered[issuer] = p
	mu.Unlock()
	return p, nil
}

func forgetIssuer(issuer string) {
	mu.Lock()
	delete(discovered, issuer)
	mu.Unlock()
}

// NewPKCEVerifier returns a fresh PKCE code verifier.
func NewPKCEVerifier() string { return oauth2.GenerateVerifier() }

// Init builds the provider registry from config.
func Init() {
	providers := map[string]configProvider{}
	defer func() {
		mu.Lock()
		registry = providers
		mu.Unlock()
	}()
	if !viper.GetBool("auth.sso.enabled") {
		zap.L().Info("No SSO provider from the configuration (auth.sso.enabled=false)")
		return
	}

	for key := range viper.GetStringMap("auth.sso.providers") {
		base := "auth.sso.providers." + key + "."
		issuer := viper.GetString(base + "issuer")
		clientID := viper.GetString(base + "client_id")
		if issuer == "" || clientID == "" {
			zap.L().Warn("SSO provider misconfigured (missing issuer/client_id), skipping", zap.String("provider", key))
			continue
		}

		scopes := viper.GetStringSlice(base + "scopes")
		if len(scopes) == 0 {
			scopes = []string{oidc.ScopeOpenID, "profile", "email"}
		}
		name := viper.GetString(base + "name")
		if name == "" {
			name = strings.ToUpper(key[:1]) + key[1:]
		}
		providers[key] = configProvider{
			ProviderInfo: ProviderInfo{Key: key, Name: name},
			issuer:       issuer,
			clientID:     clientID,
			clientSecret: viper.GetString(base + "client_secret"),
			redirectURL:  viper.GetString(base + "redirect_url"),
			scopes:       scopes,
			// Off by default: anyone with an account at the provider could join.
			createAccounts: viper.GetBool(base + "create_accounts"),
		}
		zap.L().Info("SSO provider registered", zap.String("provider", key), zap.String("issuer", issuer))
	}
}

// AuthURL builds the provider authorization URL for the Authorization Code + PKCE
// flow, binding the CSRF state, the OIDC nonce and the PKCE challenge.
func (p *Provider) AuthURL(state, nonce, verifier string) string {
	return p.oauth.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oidc.Nonce(nonce),
	)
}

// Exchange swaps the authorization code for tokens, verifies the ID token
// signature and nonce, and returns the identity claims.
func (p *Provider) Exchange(ctx context.Context, code, verifier, nonce string) (Claims, error) {
	ctx = oidc.ClientContext(ctx, httpClient)
	tok, err := p.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Claims{}, fmt.Errorf("code exchange: %w", err)
	}

	rawID, ok := tok.Extra("id_token").(string)
	if !ok {
		return Claims{}, errors.New("no id_token in token response")
	}

	idToken, err := p.oidc.Verifier(&oidc.Config{ClientID: p.oauth.ClientID}).Verify(ctx, rawID)
	if err != nil {
		return Claims{}, fmt.Errorf("id_token verify: %w", err)
	}
	if idToken.Nonce != nonce {
		return Claims{}, errors.New("nonce mismatch")
	}

	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		return Claims{}, fmt.Errorf("parse claims: %w", err)
	}
	// Some providers only put the email or the groups in the userinfo answer.
	if p.oidc.UserInfoEndpoint() != "" {
		if extra, err := p.userInfo(ctx, tok, idToken.Subject); err == nil {
			mergeUserInfo(claims, extra)
		} else if roles, rolesErr := claimRoles(claims, p.Roles.RoleClaim); p.Roles.configured() && roles == nil && rolesErr == nil {
			// Unknown roles are not "no roles": going on would remove the managed ones.
			return Claims{}, fmt.Errorf("userinfo, needed for the roles: %w", err)
		} else {
			zap.L().Warn("SSO userinfo failed, using the ID token alone", zap.String("provider", p.Key), zap.Error(err))
		}
	}
	out := readClaims(claims)
	if p.Roles.configured() {
		if out.Roles, err = claimRoles(claims, p.Roles.RoleClaim); err != nil {
			return Claims{}, err
		}
	}
	return out, nil
}

func (p *Provider) userInfo(ctx context.Context, tok *oauth2.Token, subject string) (map[string]any, error) {
	info, err := p.oidc.UserInfo(ctx, oauth2.StaticTokenSource(tok))
	if err != nil {
		return nil, err
	}
	if info.Subject != subject {
		return nil, errors.New("userinfo is about another user")
	}
	extra := map[string]any{}
	return extra, info.Claims(&extra)
}

// mergeUserInfo fills the claims missing from the ID token. The answer must be about the
// same user, and email_verified only counts for the email it came with.
func mergeUserInfo(claims, extra map[string]any) {
	if extra["sub"] != claims["sub"] {
		return
	}
	email, _ := claims["email"].(string)
	if email == "" {
		delete(claims, "email")
		delete(claims, "email_verified")
	} else if other, _ := extra["email"].(string); !strings.EqualFold(email, other) {
		delete(extra, "email_verified")
	}
	for k, v := range extra {
		if _, ok := claims[k]; !ok {
			claims[k] = v
		}
	}
}

func readClaims(claims map[string]any) Claims {
	text := func(key string) string { v, _ := claims[key].(string); return v }
	verified, _ := claims["email_verified"].(bool)
	return Claims{
		Subject:       text("sub"),
		Email:         text("email"),
		EmailVerified: verified,
		Name:          text("name"),
		GivenName:     text("given_name"),
		FamilyName:    text("family_name"),
	}
}
