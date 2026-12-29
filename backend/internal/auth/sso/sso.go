// Package sso implements the backend-driven OpenID Connect (Authorization Code +
// PKCE) login flow. It is provider-agnostic: any OIDC issuer (Authelia, Authentik,
// Keycloak, Google…) is configured under auth.sso.providers.<key> in config.
package sso

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/spf13/viper"
	"go.uber.org/zap"
	"golang.org/x/oauth2"
)

// Provider is a configured OIDC relying-party client for a single issuer.
type Provider struct {
	Key      string
	verifier *oidc.IDTokenVerifier
	oauth    oauth2.Config
}

// Claims holds the identity attributes extracted from a verified ID token.
type Claims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	GivenName     string
	FamilyName    string
}

var (
	registry  = map[string]*Provider{}
	enabled   bool
	postLogin string
)

// Enabled reports whether SSO is turned on (auth.sso.enabled).
func Enabled() bool { return enabled }

// PostLoginRedirect returns the front-end URL the callback redirects to with the
// one-time handoff code.
func PostLoginRedirect() string { return postLogin }

// Get returns the provider registered under key.
func Get(key string) (*Provider, bool) {
	p, ok := registry[key]
	return p, ok
}

// NewPKCEVerifier returns a fresh PKCE code verifier.
func NewPKCEVerifier() string { return oauth2.GenerateVerifier() }

// Init builds the provider registry from config. OIDC discovery runs once per
// provider; a provider whose discovery fails is skipped (logged, not fatal).
func Init() {
	registry = map[string]*Provider{}
	enabled = viper.GetBool("auth.sso.enabled")
	if !enabled {
		zap.L().Info("SSO disabled (auth.sso.enabled=false)")
		return
	}
	postLogin = viper.GetString("auth.sso.post_login_redirect")

	for key := range viper.GetStringMap("auth.sso.providers") {
		base := "auth.sso.providers." + key + "."
		issuer := viper.GetString(base + "issuer")
		clientID := viper.GetString(base + "client_id")
		if issuer == "" || clientID == "" {
			zap.L().Warn("SSO provider misconfigured (missing issuer/client_id), skipping", zap.String("provider", key))
			continue
		}

		// Bound OIDC discovery so an unreachable IdP cannot hang startup.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		oidcProvider, err := oidc.NewProvider(ctx, issuer)
		cancel()
		if err != nil {
			zap.L().Error("SSO provider discovery failed, skipping", zap.String("provider", key), zap.Error(err))
			continue
		}

		scopes := viper.GetStringSlice(base + "scopes")
		if len(scopes) == 0 {
			scopes = []string{oidc.ScopeOpenID, "profile", "email"}
		}

		registry[key] = &Provider{
			Key:      key,
			verifier: oidcProvider.Verifier(&oidc.Config{ClientID: clientID}),
			oauth: oauth2.Config{
				ClientID:     clientID,
				ClientSecret: viper.GetString(base + "client_secret"),
				Endpoint:     oidcProvider.Endpoint(),
				RedirectURL:  viper.GetString(base + "redirect_url"),
				Scopes:       scopes,
			},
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
	tok, err := p.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Claims{}, fmt.Errorf("code exchange: %w", err)
	}

	rawID, ok := tok.Extra("id_token").(string)
	if !ok {
		return Claims{}, errors.New("no id_token in token response")
	}

	idToken, err := p.verifier.Verify(ctx, rawID)
	if err != nil {
		return Claims{}, fmt.Errorf("id_token verify: %w", err)
	}
	if idToken.Nonce != nonce {
		return Claims{}, errors.New("nonce mismatch")
	}

	var c struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		GivenName     string `json:"given_name"`
		FamilyName    string `json:"family_name"`
	}
	if err := idToken.Claims(&c); err != nil {
		return Claims{}, fmt.Errorf("parse claims: %w", err)
	}

	return Claims{
		Subject:       idToken.Subject,
		Email:         c.Email,
		EmailVerified: c.EmailVerified,
		Name:          c.Name,
		GivenName:     c.GivenName,
		FamilyName:    c.FamilyName,
	}, nil
}
