package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

const panelSecret = "panel-client-secret"

// fakeIDP is an OIDC provider answering the claims of the current test.
type fakeIDP struct {
	*httptest.Server
	key          *rsa.PrivateKey
	claims       jwt.MapClaims
	userInfoDown bool
	userInfo     map[string]any // on top of the subject
}

func newFakeIDP(t *testing.T) *fakeIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIDP{key: key}
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	idp.Server = httptest.NewServer(mux)
	t.Cleanup(idp.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"issuer": idp.URL, "authorization_endpoint": idp.URL + "/auth", "token_endpoint": idp.URL + "/token", "userinfo_endpoint": idp.URL + "/userinfo",
			"jwks_uri": idp.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"keys": []any{map[string]string{"kty": "RSA", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if idp.userInfoDown {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		answer := map[string]any{"sub": idp.claims["sub"]}
		maps.Copy(answer, idp.userInfo)
		reply(w, answer)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_, secret, _ := r.BasicAuth()
		if secret != panelSecret && r.FormValue("client_secret") != panelSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		token, _ := jwt.NewWithClaims(jwt.SigningMethodRS256, idp.claims).SignedString(key)
		reply(w, map[string]any{"access_token": "a", "token_type": "Bearer", "id_token": token})
	})
	return idp
}

func newSSOTest(t *testing.T) (*Auth, *sqlx.DB, *fakeIDP) {
	t.Helper()
	a, db := newTestDB(t)
	settings.ReplaceGlobals(settings.NewPostgresRepository(db))
	db.MustExec(`DELETE FROM app_settings`)
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM app_settings`) })
	setConfig("auth.registration.enabled", true)
	return a, db, newFakeIDP(t)
}

func (idp *fakeIDP) settings() sso.Settings {
	return sso.Settings{Enabled: true, ProviderName: "Company", IssuerURL: idp.URL, ClientID: "purch", CreateAccounts: true,
		RedirectURL: "https://purch.example.com/api/v1/auth/sso/panel/callback"}
}

// login runs the whole flow with the given claims and returns the query of the final redirect.
func (idp *fakeIDP) login(t *testing.T, a *Auth, claims jwt.MapClaims) url.Values {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/{provider}/login", a.SSOLogin)
	r.Get("/{provider}/callback", a.SSOCallback)
	var cookies []*http.Cookie
	follow := func(target string) *url.URL {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		r.ServeHTTP(rec, req)
		cookies = rec.Result().Cookies()
		if rec.Code != http.StatusFound {
			t.Fatalf("%s: %d %s", target, rec.Code, rec.Body.String())
		}
		location, _ := url.Parse(rec.Header().Get("Location"))
		return location
	}
	q := follow("/panel/login").Query()
	idp.claims = jwt.MapClaims{"iss": idp.URL, "aud": "purch", "exp": time.Now().Add(time.Hour).Unix(), "nonce": q.Get("nonce"), "email_verified": true}
	for k, v := range claims {
		idp.claims[k] = v
	}
	answer := follow("/panel/callback?code=c&state=" + url.QueryEscape(q.Get("state"))).Query()
	if code := answer.Get("code"); code != "" && (len(cookies) != 1 || cookies[0].Name != browserCookiePrefix+code || !cookies[0].HttpOnly) {
		t.Errorf("handoff code not tied to the browser: %v", cookies)
	}
	return answer
}

func exchange(t *testing.T, a *Auth, code string) JwtToken {
	t.Helper()
	// Someone who was only sent the link: refused, and the code still works for its owner.
	if status, _, _ := post(t, a.SSOExchange, ssoExchangeRequest{Code: code}); status != http.StatusUnauthorized {
		t.Fatalf("exchange from another browser: %d, want 401", status)
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"code":"`+code+`"}`))
	req.AddCookie(&http.Cookie{Name: browserCookiePrefix + code, Value: "1"})
	rec := httptest.NewRecorder()
	a.SSOExchange(rec, req)
	var token JwtToken
	if err := json.Unmarshal(rec.Body.Bytes(), &token); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("exchange: %d %s", rec.Code, rec.Body)
	}
	if token.Token != "" && !strings.HasPrefix(rec.Header().Get("Set-Cookie"), sessionCookie+"="+token.Token) {
		t.Errorf("no session cookie: %v", rec.Header())
	}
	return token
}

func TestSSOPanelSecretIsNeverReturnedNorSentElsewhere(t *testing.T) {
	_, db, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	view, err := sso.GetSettings()
	if err != nil || !view.ClientSecretSet {
		t.Fatalf("view=%+v err=%v", view, err)
	}
	if out, _ := json.Marshal(view); strings.Contains(string(out), panelSecret) || strings.Contains(string(out), `"secret"`) {
		t.Errorf("secret returned: %s", out)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM app_settings WHERE value::text LIKE $1`, "%"+panelSecret+"%"); n != 0 {
		t.Error("secret stored in clear")
	}

	elsewhere := idp.settings()
	elsewhere.IssuerURL = "https://attacker.example.com"
	if err := sso.SaveSettings(elsewhere, ""); !errors.Is(err, sso.ErrSecretRequired) {
		t.Errorf("stored secret kept for another issuer: %v", err)
	}
}

func TestSSOPanelValidation(t *testing.T) {
	_, _, idp := newSSOTest(t)
	for name, c := range map[string]struct {
		edit func(*sso.Settings)
		want error
	}{
		"incomplete":     {func(s *sso.Settings) { s.ClientID = " " }, sso.ErrSettingsIncomplete},
		"http issuer":    {func(s *sso.Settings) { s.IssuerURL = "http://idp.example.com" }, sso.ErrURLInvalid},
		"http redirect":  {func(s *sso.Settings) { s.RedirectURL = "http://localhost.example.com" }, sso.ErrURLInvalid},
		"script icon":    {func(s *sso.Settings) { s.IconURL = "javascript:alert(1)" }, sso.ErrIconURLInvalid},
		"broken mapping": {func(s *sso.Settings) { s.RoleMapping = []string{"no-colon"} }, sso.ErrRoleMappingInvalid},
	} {
		s := idp.settings()
		c.edit(&s)
		if err := sso.SaveSettings(s, panelSecret); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// superAdmins makes the given users the only super administrators.
func superAdmins(t *testing.T, db *sqlx.DB, ids ...uuid.UUID) {
	t.Helper()
	db.MustExec(`INSERT INTO roles (id, name) SELECT gen_random_uuid(), 'super_admin'
		WHERE NOT EXISTS (SELECT 1 FROM roles WHERE name = 'super_admin')`) // seeds are not run here
	db.MustExec(`DELETE FROM user_roles WHERE role_id IN (SELECT id FROM roles WHERE name = 'super_admin')`)
	for _, id := range ids {
		db.MustExec(`INSERT INTO user_roles (user_id, role_id) SELECT $1, id FROM roles WHERE name = 'super_admin'`, id)
	}
}

func isSuperAdmin(t *testing.T, id uuid.UUID) bool {
	t.Helper()
	held, err := roles.R().GetRolesByUserId(id)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(held, func(r roles.Role) bool { return r.Name == "super_admin" })
}

func TestSSOPanelLogin(t *testing.T) {
	a, db, idp := newSSOTest(t)
	superAdmins(t, db)
	s := idp.settings()
	s.RoleClaim = "realm.groups"
	s.AllowedRoles = []string{"staff", "boss"}
	s.AdminRoles = []string{"boss"}
	if err := sso.SaveSettings(s, panelSecret); err != nil {
		t.Fatal(err)
	}
	claims := func(role string) jwt.MapClaims {
		return jwt.MapClaims{"sub": "s-" + t.Name(), "email": uuid.NewString() + "@test.local", "given_name": "Al", "realm": map[string]any{"groups": []string{role}}}
	}

	if got := idp.login(t, a, claims("stranger")).Get("error"); got != "sso-role-not-allowed" {
		t.Errorf("role not allowed: error=%q", got)
	}
	unverified := claims("staff")
	unverified["email_verified"] = false
	if got := idp.login(t, a, unverified).Get("error"); got != "email-not-verified" {
		t.Errorf("unverified email: error=%q", got)
	}

	superAdmins(t, db, newPasswordUser(t).ID) // the last one would keep the role
	c := claims("boss")
	c["sub"] = uuid.NewString()
	if got := idp.login(t, a, c).Get("code"); got == "" {
		t.Error("first login refused")
	}

	isAdmin := func() bool {
		user, found, err := users.R().GetByEmail(c["email"].(string))
		if err != nil || !found {
			t.Fatalf("found=%v err=%v", found, err)
		}
		return isSuperAdmin(t, user.ID)
	}
	if token := exchange(t, a, idp.login(t, a, c).Get("code")); token.Token == "" {
		t.Error("no JWT")
	}
	if !isAdmin() {
		t.Error("super_admin not granted")
	}
	// The roles are unknown, not empty: the login fails and changes nothing.
	idp.userInfoDown = true
	noRoles := maps.Clone(c)
	delete(noRoles, "realm")
	if got := idp.login(t, a, noRoles).Get("error"); got != "sso-failed" {
		t.Errorf("userinfo down: error=%q", got)
	}
	if !isAdmin() {
		t.Error("super_admin removed while the roles were unknown")
	}
	if got := idp.login(t, a, c).Get("error"); got != "" {
		t.Errorf("userinfo down, roles in the ID token: error=%q", got)
	}
	idp.userInfoDown = false
	c["realm"] = map[string]any{"groups": []string{"staff"}}
	idp.login(t, a, c)
	if isAdmin() {
		t.Error("super_admin kept without the provider role")
	}
}

// Whoever registered the email first must not keep an access to the account once linked.
func TestFirstSSOLinkDropsTheLocalCredentials(t *testing.T) {
	a, db, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	email := uuid.NewString() + "@test.local"
	id, err := users.R().Create(users.UserFormRegister{
		User:      users.User{Email: email, FirstName: "Al", LastName: "Ice"},
		Passwords: users.Passwords{Password: testPassword},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mcptokens.R().Create(mcptokens.MCPToken{ID: uuid.New(), UserID: id, Name: "t", TokenHash: uuid.NewString(), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}

	c := jwt.MapClaims{"sub": uuid.NewString(), "email": email}
	if token := exchange(t, a, idp.login(t, a, c).Get("code")); token.Token == "" {
		t.Fatal("no JWT")
	}
	if status, token, _ := post(t, a.GetToken, map[string]string{"email": email, "password": testPassword}); status == http.StatusOK || token.Token != "" {
		t.Errorf("the password still logs in: %d", status)
	}
	if !isTokenInvalidated(context.Background(), id.String(), time.Now().Add(-time.Minute)) {
		t.Error("previous sessions kept")
	}
	if n := count(t, db, `SELECT COUNT(*) FROM mcp_tokens WHERE user_id = $1 AND revoked_at IS NULL`, id); n != 0 {
		t.Error("MCP token kept")
	}

	// Only the first link does it.
	mcp := mcptokens.MCPToken{ID: uuid.New(), UserID: id, Name: "t", TokenHash: uuid.NewString(), CreatedAt: time.Now()}
	if err := mcptokens.R().Create(mcp); err != nil {
		t.Fatal(err)
	}
	idp.login(t, a, c)
	if n := count(t, db, `SELECT COUNT(*) FROM mcp_tokens WHERE user_id = $1 AND revoked_at IS NULL`, id); n != 1 {
		t.Error("MCP token revoked by a later login")
	}
}

// A callback link sent by someone else must not log the visitor in to that person's account.
func TestSSOCallbackNeedsTheBrowserOfTheLogin(t *testing.T) {
	a, _, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Get("/{provider}/login", a.SSOLogin)
	r.Get("/{provider}/callback", a.SSOCallback)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panel/login", nil))
	location, _ := url.Parse(rec.Header().Get("Location"))
	state := location.Query().Get("state")

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panel/callback?code=c&state="+state, nil))
	if got := rec.Header().Get("Location"); !strings.Contains(got, "error=sso-failed") {
		t.Errorf("redirected to %s", got)
	}
	if _, ok, _ := sso.PopState(context.Background(), state); !ok {
		t.Error("the refused callback spent the login of the real browser")
	}
}

func TestSSOPanelKeepsTheIssuerSlash(t *testing.T) {
	_, _, idp := newSSOTest(t)
	s := idp.settings()
	s.IssuerURL = " https://idp.example.com/application/o/purch/ "
	if err := sso.SaveSettings(s, panelSecret); err != nil {
		t.Fatal(err)
	}
	if view, err := sso.GetSettings(); err != nil || view.IssuerURL != strings.TrimSpace(s.IssuerURL) {
		t.Errorf("issuer=%q err=%v", view.IssuerURL, err)
	}
}

func TestSSOPanelAsksTheCodeOfAnExistingAccount(t *testing.T) {
	a, _, idp := newSSOTest(t)
	u := newTwoFactorUser(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	c := jwt.MapClaims{"sub": uuid.NewString(), "email": u.Email}
	first := exchange(t, a, idp.login(t, a, c).Get("code"))
	if first.Token != "" || !first.TwoFactorRequired {
		t.Fatalf("second factor skipped: %+v", first)
	}
	if status, _, body := codeStep(t, a, first.ChallengeToken, u.code(t, 0)); status != http.StatusOK {
		t.Fatalf("code step: %d %s", status, body)
	}
	// Linked: the provider is now in charge of the second factor.
	if again := exchange(t, a, idp.login(t, a, c).Get("code")); again.Token == "" {
		t.Errorf("linked login: %+v", again)
	}
}

func TestSSOProvidersAreSafeUnderConcurrentSaves(t *testing.T) {
	_, _, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 20)
	for i := range 20 {
		go func() {
			if i%2 == 0 {
				done <- sso.SaveSettings(idp.settings(), "")
				return
			}
			_, err := sso.Get(context.Background(), sso.PanelKey)
			done <- err
		}()
	}
	for range 20 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// A provider of the configuration may start after the app: a failed discovery must not need a restart.
func TestSSOConfigProviderIsDiscoveredOnUse(t *testing.T) {
	a, _, idp := newSSOTest(t)
	down := true
	front := httptest.NewUnstartedServer(nil)
	front.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": front.URL, "authorization_endpoint": idp.URL + "/auth", "token_endpoint": idp.URL + "/token", "jwks_uri": idp.URL + "/keys"})
	})
	front.Start()
	t.Cleanup(front.Close)
	setConfig("auth.sso.enabled", true)
	setConfig("auth.sso.providers", map[string]any{"company": map[string]any{"issuer": front.URL, "client_id": "purch"}})
	t.Cleanup(func() {
		setConfig("auth.sso.enabled", false)
		setConfig("auth.sso.providers", map[string]any{})
		sso.Init()
	})
	sso.Init()

	r := chi.NewRouter()
	r.Get("/{provider}/login", a.SSOLogin)
	location := func() string {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/company/login", nil))
		return rec.Header().Get("Location")
	}
	if got := location(); !strings.Contains(got, "error=sso-failed") {
		t.Errorf("provider down: %q", got)
	}
	down = false
	if got := location(); !strings.HasPrefix(got, idp.URL+"/auth?") {
		t.Errorf("provider back: %q", got)
	}
}

func TestSSOCallbackTellsARefusalFromAFailure(t *testing.T) {
	a, _, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{"error=access_denied&state=s": "sso-access-denied", "error=server_error&state=s": "sso-failed"} {
		rec := httptest.NewRecorder()
		a.SSOCallback(rec, httptest.NewRequest(http.MethodGet, "/?"+query, nil))
		if got := rec.Header().Get("Location"); !strings.HasSuffix(got, "error="+want) {
			t.Errorf("%s: %q, want %s", query, got, want)
		}
	}
}

func passwordLogin(t *testing.T, a *Auth, email string) int {
	t.Helper()
	status, _, _ := post(t, a.GetToken, map[string]string{"email": email, "password": testPassword})
	return status
}

func TestSSONeverLocksTheLastSuperAdminOut(t *testing.T) {
	a, db, idp := newSSOTest(t)
	s := idp.settings()
	s.AdminRoles = []string{"boss"}
	if err := sso.SaveSettings(s, panelSecret); err != nil {
		t.Fatal(err)
	}
	admin := newPasswordUser(t)
	superAdmins(t, db, admin.ID)
	c := jwt.MapClaims{"sub": uuid.NewString(), "email": admin.Email} // no groups at all
	for _, step := range []string{"first login", "next login"} {
		if got := idp.login(t, a, c).Get("code"); got == "" {
			t.Fatalf("%s refused", step)
		}
		if !isSuperAdmin(t, admin.ID) {
			t.Errorf("%s: the last super_admin lost the role", step)
		}
		if got := passwordLogin(t, a, admin.Email); got != http.StatusOK {
			t.Errorf("%s: password login: %d, want 200", step, got)
		}
	}

	superAdmins(t, db, admin.ID, newPasswordUser(t).ID)
	if got := idp.login(t, a, c).Get("error"); got != "sso-roles-missing" {
		t.Errorf("no role claim: error=%q", got)
	}
	if !isSuperAdmin(t, admin.ID) {
		t.Error("super_admin removed because the provider sent no role claim")
	}
	c["groups"] = []string{}
	idp.login(t, a, c)
	if isSuperAdmin(t, admin.ID) {
		t.Error("super_admin kept without the provider role, although there is another one")
	}
	if got := passwordLogin(t, a, admin.Email); got != http.StatusUnauthorized {
		t.Errorf("no longer super_admin: password login: %d, want 401", got)
	}
}

func TestConcurrentSSOLoginsKeepASuperAdmin(t *testing.T) {
	_, db, _ := newSSOTest(t)
	one, two := newPasswordUser(t).ID, newPasswordUser(t).ID
	for range 20 {
		superAdmins(t, db, one, two)
		done := make(chan error, 2)
		for _, id := range []uuid.UUID{one, two} {
			go func() {
				done <- ssoGrant{Provider: "p", Subject: id.String(), ManagedRoles: []string{"super_admin"}}.syncRoles(id)
			}()
		}
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if isSuperAdmin(t, one) == isSuperAdmin(t, two) {
			t.Fatalf("super_admin: one=%v two=%v, want exactly one", isSuperAdmin(t, one), isSuperAdmin(t, two))
		}
	}
}

func TestSSOCreatesAccountsOnlyWhenAllowed(t *testing.T) {
	a, db, idp := newSSOTest(t)
	setConfig("auth.registration.enabled", false)
	// Settings saved before the switch existed: read as off.
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	db.MustExec(`UPDATE app_settings SET value = value - 'createAccounts'`)
	if view, err := sso.GetSettings(); err != nil || view.CreateAccounts {
		t.Errorf("createAccounts=%v err=%v, want off", view.CreateAccounts, err)
	}

	c := jwt.MapClaims{"sub": uuid.NewString(), "email": uuid.NewString() + "@test.local"}
	if got := idp.login(t, a, c).Get("error"); got != "signup-disabled" {
		t.Errorf("off, unknown email: error=%q", got)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM users WHERE email = $1`, c["email"]); n != 0 {
		t.Error("off: account created")
	}
	existing := jwt.MapClaims{"sub": uuid.NewString(), "email": newPasswordUser(t).Email}
	for _, step := range []string{"linking", "linked"} {
		if got := idp.login(t, a, existing).Get("code"); got == "" {
			t.Errorf("off, existing account, %s: refused", step)
		}
	}

	if err := sso.SaveSettings(idp.settings(), ""); err != nil {
		t.Fatal(err)
	}
	if got := idp.login(t, a, c).Get("code"); got == "" {
		t.Error("on, unknown email: refused")
	}
	if n := count(t, db, `SELECT COUNT(*) FROM users WHERE email = $1`, c["email"]); n != 1 {
		t.Error("on: no account created")
	}
}

// The providers of the configuration have the same switch, which the environment can set.
func TestSSOConfigProviderCreatesAccountsOnlyWhenAllowed(t *testing.T) {
	_, _, idp := newSSOTest(t)
	setConfig("auth.sso.enabled", true)
	t.Cleanup(func() {
		setConfig("auth.sso.enabled", false)
		setConfig("auth.sso.providers", map[string]any{})
		sso.Init()
	})
	for _, on := range []bool{false, true} {
		settings := map[string]any{"issuer": idp.URL, "client_id": "purch"}
		if on {
			settings["create_accounts"] = "true"
		}
		setConfig("auth.sso.providers", map[string]any{"company": settings})
		sso.Init()
		if p, err := sso.Get(context.Background(), "company"); err != nil || p.CreateAccounts != on {
			t.Errorf("create_accounts=%v: provider=%+v err=%v", on, p, err)
		}
	}
}

func TestSSOLinksWhateverTheCaseOfTheEmail(t *testing.T) {
	a, db, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	u := newPasswordUser(t)
	if got := idp.login(t, a, jwt.MapClaims{"sub": uuid.NewString(), "email": strings.ToUpper(u.Email)}).Get("code"); got == "" {
		t.Fatal("refused")
	}
	if n := count(t, db, `SELECT COUNT(*) FROM users WHERE lower(email) = lower($1)`, u.Email); n != 1 {
		t.Errorf("%d accounts, want 1", n)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM auth_identities WHERE user_id = $1`, u.ID); n != 1 {
		t.Error("not linked to the existing account")
	}
}

func TestSSOUnreadableRolesChangeNothing(t *testing.T) {
	a, db, idp := newSSOTest(t)
	s := idp.settings()
	s.AdminRoles = []string{"boss"}
	if err := sso.SaveSettings(s, panelSecret); err != nil {
		t.Fatal(err)
	}
	u := newPasswordUser(t)
	superAdmins(t, db, u.ID, newPasswordUser(t).ID)
	c := jwt.MapClaims{"sub": uuid.NewString(), "email": u.Email, "groups": map[string]any{"boss": true}}
	if got := idp.login(t, a, c).Get("error"); got != "sso-roles-unreadable" {
		t.Errorf("error=%q", got)
	}
	if !isSuperAdmin(t, u.ID) {
		t.Error("super_admin removed")
	}

	// Without a rule the claim is not used: its form does not matter.
	if err := sso.SaveSettings(idp.settings(), ""); err != nil {
		t.Fatal(err)
	}
	if got := idp.login(t, a, c).Get("code"); got == "" {
		t.Error("refused for roles that nothing uses")
	}
}

func TestSSOLongNamesAreCut(t *testing.T) {
	a, _, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("é", 101)
	c := jwt.MapClaims{"sub": uuid.NewString(), "email": uuid.NewString() + "@test.local", "given_name": long, "family_name": long}
	if got := idp.login(t, a, c).Get("code"); got == "" {
		t.Fatal("refused")
	}
	u, _, err := users.R().GetByEmail(c["email"].(string))
	if want := strings.Repeat("é", 100); err != nil || u.FirstName != want || u.LastName != want {
		t.Errorf("first=%q last=%q err=%v", u.FirstName, u.LastName, err)
	}
}

// The browser is on a redirect: an internal error must bring it back to the app, not show JSON.
func TestSSOCallbackErrorsGoBackToTheLogin(t *testing.T) {
	a, _, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	c := jwt.MapClaims{"sub": uuid.NewString(), "email": strings.Repeat("a", 100) + "@test.local"} // over the column size
	if got := idp.login(t, a, c).Get("error"); got != "sso-failed" {
		t.Errorf("error=%q", got)
	}
}

func TestSSOEmailVerifiedNeedsItsEmail(t *testing.T) {
	a, _, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	idp.userInfo = map[string]any{"email": uuid.NewString() + "@test.local", "email_verified": false}
	c := jwt.MapClaims{"sub": uuid.NewString()} // the ID token says email_verified, of no email
	if got := idp.login(t, a, c).Get("error"); got != "email-not-verified" {
		t.Errorf("error=%q", got)
	}
	idp.userInfo["email_verified"] = true
	if got := idp.login(t, a, c).Get("code"); got == "" {
		t.Error("verified by the userinfo: refused")
	}
}

// lower() also turns some letters outside ASCII into ASCII ones: these are other addresses.
func TestSSONeverLinksALookalikeEmail(t *testing.T) {
	a, db, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	u := newPasswordUser(t)
	db.MustExec(`UPDATE users SET email = 'k' || email WHERE id = $1`, u.ID)
	if got := idp.login(t, a, jwt.MapClaims{"sub": uuid.NewString(), "email": "\u212a" + u.Email}).Get("error"); got != "sso-failed" {
		t.Errorf("error=%q", got)
	}
	if isSSO, _ := users.R().IsSSO(u.ID); isSSO {
		t.Error("linked to the account of another address")
	}
	// The very same address links.
	db.MustExec(`UPDATE users SET email = $2 WHERE id = $1`, u.ID, "\u00e9"+u.Email)
	if got := idp.login(t, a, jwt.MapClaims{"sub": uuid.NewString(), "email": "\u00e9" + u.Email}).Get("code"); got == "" {
		t.Error("same address refused")
	}
}

func TestSSOFailedLinkKeepsThePassword(t *testing.T) {
	a, _, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	u := newPasswordUser(t)
	c := jwt.MapClaims{"sub": strings.Repeat("s", 256), "email": u.Email} // over the column size
	if got := idp.login(t, a, c).Get("error"); got != "sso-failed" {
		t.Errorf("error=%q", got)
	}
	if got := passwordLogin(t, a, u.Email); got != http.StatusOK {
		t.Errorf("password login: %d, want 200", got)
	}
}

func TestSSOCallbackAfterTheProviderIsDisabled(t *testing.T) {
	a, _, idp := newSSOTest(t)
	s := idp.settings()
	s.Enabled = false
	if err := sso.SaveSettings(s, panelSecret); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.SSOCallback(rec, httptest.NewRequest(http.MethodGet, "/?code=c&state=s", nil))
	if got := rec.Header().Get("Location"); !strings.HasSuffix(got, "error=sso-failed") {
		t.Errorf("%d %q", rec.Code, got)
	}
}
