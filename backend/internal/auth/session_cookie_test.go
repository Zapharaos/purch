package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/spf13/viper"
)

// A page must never read the session: a browser gets it in the cookie only, a script in the body.
func TestLoginGivesTheSessionInACookie(t *testing.T) {
	a, db := newTestDB(t)
	permissions.ReplaceGlobals(permissions.NewPostgresRepository(db))
	previous := viper.GetString("app.base_url")
	t.Cleanup(func() { setConfig("app.base_url", previous) })
	password, twoFactor := newPasswordUser(t), newTwoFactorUser(t)
	send := func(h http.HandlerFunc, body any, header string) (*http.Cookie, JwtToken) {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(data)))
		if header != "" {
			req.Header.Set(header, "same-origin")
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		var answer JwtToken
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if cookies := rec.Result().Cookies(); len(cookies) == 1 {
			return cookies[0], answer
		}
		return nil, answer
	}
	check := func(name string, cookie *http.Cookie, answer JwtToken, secure, script bool) {
		t.Helper()
		if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api" || cookie.Secure != secure {
			t.Fatalf("%s: cookie %+v", name, cookie)
		}
		if (answer.Token != "") != script {
			t.Errorf("%s: token in the body: %q", name, answer.Token)
		}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		a.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private" {
			t.Errorf("%s: %d %v with the cookie", name, rec.Code, rec.Header())
		}
	}

	form := map[string]string{"email": password.Email, "password": testPassword}
	setConfig("app.base_url", "https://purch.example.com")
	cookie, answer := send(a.GetToken, form, "Origin")
	check("browser", cookie, answer, true, false)
	setConfig("app.base_url", "http://localhost:4200")
	cookie, answer = send(a.GetToken, form, "Sec-Fetch-Site")
	check("browser without Origin", cookie, answer, false, false)
	cookie, answer = send(a.GetToken, form, "")
	check("script", cookie, answer, false, true)

	cookie, answer = send(a.GetToken, map[string]string{"email": twoFactor.Email, "password": testPassword}, "Origin")
	if cookie != nil || answer.ChallengeToken == "" {
		t.Fatalf("session before the second factor: %+v %+v", cookie, answer)
	}
	cookie, answer = send(a.GetTokenTwoFactor, twoFactorTokenRequest{ChallengeToken: answer.ChallengeToken, Code: twoFactor.code(t, 0)}, "Origin")
	check("two-factor", cookie, answer, false, false)
}
