package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const browserCookiePrefix = "purch_sso_"

// bindToBrowser ties a value sent back in a link (state, handoff code) to this browser: without
// it, someone could send their own link and log a victim in to the wrong account. One cookie per
// value, for two tabs at once.
func bindToBrowser(w http.ResponseWriter, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: browserCookiePrefix + value, Value: "1", Path: "/", MaxAge: int(ttl.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(utils.BaseURL(""), "https://"),
	})
}

func boundToBrowser(r *http.Request, value string) bool {
	_, err := r.Cookie(browserCookiePrefix + value)
	return err == nil
}

// SSOLogin starts the OIDC Authorization Code + PKCE flow for {provider}: it
// generates the CSRF state, nonce and PKCE verifier, stores them in Redis and
// redirects the browser to the identity provider.
//
//	@ID				SSOLogin
//	@Summary		Start an SSO (OIDC) login
//	@Description	Begins the backend-driven OIDC Authorization Code + PKCE flow for {provider}: generates the CSRF state, nonce and PKCE verifier, stores them, then redirects the browser to the identity provider.
//	@Tags			Auth, SSO
//	@Param			provider	path		string	true	"SSO provider key (see GET /auth/config)"
//	@Success		302			{string}	string					"redirect to the identity provider, or to the front-end with ?error=sso-failed when it cannot be reached"
//	@Failure		404			{string}	string					"SSO disabled or unknown provider"
//	@Failure		500			{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/auth/sso/{provider}/login [get]
func (a *Auth) SSOLogin(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "provider")
	provider, err := sso.Get(r.Context(), key)
	if errors.Is(err, sso.ErrUnknownProvider) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		zap.L().Error("SSO login: provider unavailable", zap.String("provider", key), zap.Error(err))
		ssoFailed(w, r, errSSOFailed)
		return
	}

	state, err := sso.RandomToken()
	if err != nil {
		render.Error(w, r, err, "SSO")
		return
	}
	nonce, err := sso.RandomToken()
	if err != nil {
		render.Error(w, r, err, "SSO")
		return
	}
	verifier := sso.NewPKCEVerifier()

	if err := sso.StoreState(r.Context(), state, sso.FlowState{Provider: key, Nonce: nonce, Verifier: verifier}); err != nil {
		render.Error(w, r, err, "SSO")
		return
	}

	bindToBrowser(w, state, sso.StateTTL)
	http.Redirect(w, r, provider.AuthURL(state, nonce, verifier), http.StatusFound)
}

// SSOCallback handles the redirect back from the identity provider: it validates
// the state, exchanges the code, verifies the ID token, resolves (find/link/JIT)
// the local user, issues our JWT and hands it off to the front-end via a
// one-time code.
//
//	@ID				SSOCallback
//	@Summary		SSO (OIDC) callback
//	@Description	Handles the identity provider redirect: validates the CSRF state, exchanges the code, verifies the ID token, resolves (find/link/JIT) the local user, issues a JWT and redirects to the front-end with a one-time ?code=<ticket> handoff, or with ?error=<code> (sso-failed, sso-access-denied, email-not-verified, sso-role-not-allowed, sso-roles-unreadable, sso-roles-missing, signup-disabled, account-blocked).
//	@Tags			Auth, SSO
//	@Param			provider	path		string	true	"SSO provider key"
//	@Param			code		query		string	false	"authorization code from the IdP"
//	@Param			state		query		string	false	"CSRF state returned by the IdP"
//	@Success		302			{string}	string					"redirect to the front-end with ?code=<ticket> or ?error=<code>"
//	@Router			/api/v1/auth/sso/{provider}/callback [get]
func (a *Auth) SSOCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("error") == "access_denied" {
		// Refused by the provider, e.g. a user outside the group allowed to use the app.
		ssoFailed(w, r, errSSOAccessDenied)
		return
	}
	code, state := q.Get("code"), q.Get("state")
	if code == "" || state == "" {
		// Typically a login cancelled at the provider.
		ssoFailed(w, r, errSSOFailed)
		return
	}

	if !boundToBrowser(r, state) {
		zap.L().Warn("SSO callback: not the browser that started the login")
		ssoFailed(w, r, errSSOFailed)
		return
	}

	fs, ok, err := sso.PopState(r.Context(), state)
	if err != nil {
		ssoFailed(w, r, err)
		return
	}
	if !ok {
		// Unknown or expired state — likely CSRF or a stale/replayed callback.
		ssoFailed(w, r, errSSOFailed)
		return
	}

	provider, err := sso.Get(r.Context(), fs.Provider)
	if err != nil {
		zap.L().Warn("SSO callback: provider unavailable", zap.String("provider", fs.Provider), zap.Error(err))
		ssoFailed(w, r, errSSOFailed)
		return
	}

	claims, err := provider.Exchange(r.Context(), code, fs.Verifier, fs.Nonce)
	if err != nil {
		zap.L().Warn("SSO callback: exchange/verify failed", zap.String("provider", fs.Provider), zap.Error(err))
		if errors.Is(err, sso.ErrRolesUnreadable) {
			ssoFailed(w, r, sso.ErrRolesUnreadable)
			return
		}
		ssoFailed(w, r, errSSOFailed)
		return
	}

	// Require a verified email: it is the linking key between SSO and local accounts.
	if claims.Email == "" || !claims.EmailVerified {
		ssoFailed(w, r, errEmailNotVerified)
		return
	}
	if !provider.Roles.Allows(claims.Roles) {
		ssoFailed(w, r, errSSORoleNotAllowed)
		return
	}

	user, linked, err := a.resolveSSOUser(provider, claims)
	if err != nil {
		ssoFailed(w, r, err)
		return
	}
	if user.BlockedAt != nil { // before the link, which changes the account
		background.Go(func() { events.LogFailure(r, user.Email, &user.ID) })
		ssoFailed(w, r, users.ErrAccountBlocked)
		return
	}
	grant := ssoGrant{Provider: provider.Identity, Subject: claims.Subject, Email: claims.Email}
	grant.ManagedRoles, grant.GrantedRoles = provider.Roles.Map(claims.Roles)
	if claims.Roles == nil {
		// Absent is not empty: a provider that stopped sending the roles must not remove them all.
		if loses, err := grant.losesRole(user.ID); err != nil {
			ssoFailed(w, r, err)
			return
		} else if loses {
			ssoFailed(w, r, errSSORolesMissing)
			return
		}
	}

	// The second factor of a linked account is left to its identity provider. Linking is
	// another matter: an account with two-factor authentication asks for its code first,
	// or the provider would be a way around it.
	var token JwtToken
	challenged := false
	if !linked {
		if token, challenged, err = newLoginChallenge(r.Context(), user.ID, time.Now(), &grant); err != nil {
			ssoFailed(w, r, err)
			return
		}
	}
	if !challenged {
		if linked {
			err = grant.syncRoles(user.ID)
		} else {
			err = grant.link(r.Context(), user.ID)
		}
		if err != nil {
			ssoFailed(w, r, err)
			return
		}
		if token, err = a.CompleteLogin(r, user, time.Now()); err != nil {
			ssoFailed(w, r, err)
			return
		}
	}

	// Handoff: store the JWT under a one-time code and redirect the browser to
	// the front-end, which exchanges the code for the token (avoids the JWT
	// appearing in URLs / logs / history).
	ticket, err := sso.RandomToken()
	if err != nil {
		ssoFailed(w, r, err)
		return
	}
	answer, err := json.Marshal(token)
	if err != nil {
		ssoFailed(w, r, err)
		return
	}
	if err := sso.StoreTicket(r.Context(), ticket, string(answer)); err != nil {
		ssoFailed(w, r, err)
		return
	}

	bindToBrowser(w, ticket, sso.TicketTTL)
	http.Redirect(w, r, appendParam(sso.PostLoginRedirect(), "code", ticket), http.StatusFound)
}

var (
	errSSOFailed         = errors.New("sso-failed")
	errSSOAccessDenied   = errors.New("sso-access-denied")
	errEmailNotVerified  = errors.New("email-not-verified")
	errSSORoleNotAllowed = errors.New("sso-role-not-allowed")
	errSSORolesMissing   = errors.New("sso-roles-missing")
	errSignupDisabled    = errors.New("signup-disabled")
)

// ssoFailed sends the browser back to the front-end with an error code: it is on a
// redirect here, not in a call of the application. An error without a code is logged.
func ssoFailed(w http.ResponseWriter, r *http.Request, reason error) {
	switch reason {
	case errSSOFailed, errSSOAccessDenied, errEmailNotVerified, errSSORoleNotAllowed, errSignupDisabled, errSSORolesMissing, sso.ErrRolesUnreadable, users.ErrAccountBlocked:
	default:
		zap.L().Error("SSO callback", zap.Error(reason))
		reason = errSSOFailed
	}
	http.Redirect(w, r, appendParam(sso.PostLoginRedirect(), "error", reason.Error()), http.StatusFound)
}

type ssoExchangeRequest struct {
	Code string `json:"code"`
}

// ssoGrant is what a verified SSO login gives to the local account.
type ssoGrant struct {
	Provider string `json:"provider"`
	Subject  string `json:"subject"`
	Email    string `json:"email"`
	// ManagedRoles are the Purch roles driven by the provider, GrantedRoles those among
	// them the user must have.
	ManagedRoles []string `json:"managedRoles,omitempty"`
	GrantedRoles []string `json:"grantedRoles,omitempty"`
}

// link attaches the identity to an existing account at its first SSO login, and removes every
// local way into it. Emails are not verified at registration: someone else may have created the
// account with the email of the SSO user, and would share it (and its new roles) with them. A
// super administrator keeps the password: it is the way in when the provider is down or
// misconfigured, and only an administrator can have given that role.
func (g ssoGrant) link(ctx context.Context, userID uuid.UUID) error {
	held, err := roles.R().GetRolesByUserId(userID)
	if err != nil {
		return err
	}
	superAdmin := slices.ContainsFunc(held, func(role roles.Role) bool { return role.Name == roles.SuperAdmin })
	// Before, so that a failure leaves the account unlinked and the next login tries again. After,
	// for the logins of the old password in between.
	if err := SignOutEverywhere(ctx, userID); err != nil {
		return err
	}
	if err := users.R().LinkIdentity(userID, g.Provider, g.Subject, g.Email, !superAdmin); err != nil {
		return err
	}
	if err := SignOutEverywhere(ctx, userID); err != nil {
		return err
	}
	return g.syncRoles(userID)
}

// losesRole reports whether the synchronization would remove a role, granting none. The last
// super_admin keeps it (see SyncUserRoles).
func (g ssoGrant) losesRole(userID uuid.UUID) (bool, error) {
	held, err := roles.R().GetRolesByUserId(userID)
	if err != nil {
		return false, err
	}
	for _, role := range held {
		if !slices.Contains(g.ManagedRoles, role.Name) {
			continue
		}
		if role.Name != roles.SuperAdmin {
			return true, nil
		}
		admins, err := users.R().GetUsersByRoleID(role.Id)
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(admins, func(u users.User) bool { return u.ID != userID && u.BlockedAt == nil }) {
			return true, nil
		}
	}
	return false, nil
}

// syncRoles synchronizes the roles driven by the provider.
func (g ssoGrant) syncRoles(userID uuid.UUID) error {
	if len(g.ManagedRoles) == 0 {
		return nil
	}
	for _, name := range g.GrantedRoles {
		if _, found, err := roles.R().GetByName(name); err != nil {
			return err
		} else if !found { // renamed or deleted since the settings were saved
			zap.L().Warn("SSO: mapped role not found", zap.String("role", name))
		}
	}
	return users.R().SyncUserRoles(userID, g.ManagedRoles, g.GrantedRoles)
}

// SSOExchange swaps a one-time handoff code (from the callback redirect) for the
// issued JWT.
//
//	@ID				SSOExchange
//	@Summary		Exchange an SSO handoff code for a JWT
//	@Description	Swaps the one-time code delivered to the front-end by the callback redirect for the issued JWT, delivered as by POST /auth/token (keeps the token out of URLs, logs and history). The first SSO login to an existing account with two-factor authentication answers twoFactorRequired instead: complete it with POST /auth/token/2fa.
//	@Tags			Auth, SSO
//	@Accept			json
//	@Produce		json
//	@Param			request	body		auth.ssoExchangeRequest		true	"one-time handoff code"
//	@Success		200		{object}	auth.JwtToken				"JWT token, or second factor required"
//	@Failure		400		{object}	render.ErrorResponse		"missing code"
//	@Failure		401		{string}	string						"invalid or expired code, or not the browser that logged in"
//	@Failure		404		{string}	string						"SSO disabled"
//	@Failure		500		{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/auth/sso/exchange [post]
func (a *Auth) SSOExchange(w http.ResponseWriter, r *http.Request) {
	if !sso.Enabled() {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	var req ssoExchangeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Code == "" {
		render.BadRequest(w, r, errors.New("missing code"))
		return
	}
	if !boundToBrowser(r, req.Code) {
		zap.L().Warn("SSO exchange: not the browser that logged in")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	answer, ok, err := sso.PopTicket(r.Context(), req.Code)
	if err != nil {
		render.Error(w, r, err, "SSO")
		return
	}
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	var token JwtToken
	if err := json.Unmarshal([]byte(answer), &token); err != nil {
		render.Error(w, r, err, "SSO exchange")
		return
	}
	renderLogin(w, r, token)
}

// resolveSSOUser maps verified OIDC claims to a local user: an already-linked
// identity, otherwise a same-email account (not linked yet: linked is false), otherwise
// a freshly provisioned (JIT) user with the default roles, when the provider may create accounts.
func (a *Auth) resolveSSOUser(provider *sso.Provider, claims sso.Claims) (user users.User, linked bool, err error) {
	if u, found, err := users.R().GetUserByIdentity(provider.Identity, claims.Subject); err != nil || found {
		return u, found, err
	}
	if u, found, err := users.R().GetByEmail(claims.Email); err != nil {
		return u, false, err
	} else if found {
		// lower() also turns some letters outside ASCII into ASCII ones: these are other addresses.
		if u.Email != claims.Email && !isASCII(u.Email+claims.Email) {
			return users.User{}, false, errSSOFailed
		}
		return u, false, nil
	}

	if !provider.CreateAccounts {
		return users.User{}, false, errSignupDisabled
	}

	// JIT provisioning.
	first, last := namesFromClaims(claims)
	newUser := users.User{Email: claims.Email, FirstName: first, LastName: last}
	id, err := users.R().CreateSSOUser(newUser, provider.Identity, claims.Subject)
	if err != nil {
		return users.User{}, false, err
	}
	newUser.ID = id

	if defaults, err := roles.R().GetDefaultRoles(); err != nil {
		zap.L().Warn("SSO JIT: cannot load default roles", zap.Error(err))
	} else if len(defaults) > 0 {
		ids := make([]uuid.UUID, 0, len(defaults))
		for _, role := range defaults {
			ids = append(ids, role.Id)
		}
		if err := users.R().SetUserRoles(id, ids); err != nil {
			zap.L().Warn("SSO JIT: cannot assign default roles", zap.Error(err))
		}
	}

	return newUser, true, nil
}

func isASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII })
}

// namesFromClaims derives first/last names from OIDC claims, falling back to the
// full name then the email local-part so the NOT NULL first_name is never empty,
// and cuts them to the size of their columns.
func namesFromClaims(c sso.Claims) (first, last string) {
	first, last = strings.TrimSpace(c.GivenName), strings.TrimSpace(c.FamilyName)
	if first == "" {
		if parts := strings.Fields(c.Name); len(parts) > 0 {
			first = parts[0]
			if len(parts) > 1 {
				last = strings.Join(parts[1:], " ")
			}
		} else if at := strings.IndexByte(c.Email, '@'); at > 0 {
			first = c.Email[:at]
		} else {
			first = c.Email
		}
	}
	return cutName(first), cutName(last)
}

func cutName(name string) string {
	if runes := []rune(name); len(runes) > users.NameMaxLength {
		return string(runes[:users.NameMaxLength])
	}
	return name
}

// appendParam adds a query parameter to a redirect URL, preserving the existing query.
func appendParam(raw, key, value string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}
