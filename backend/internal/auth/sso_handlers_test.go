package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSSOHandlersDisabled is a defense-in-depth check: even if an SSO route were
// reachable, the handlers themselves must refuse while SSO is disabled. The browser is on a redirect at
// the callback: it goes back to the application.
func TestSSOHandlersDisabled(t *testing.T) {
	a := newTestAuth(t)
	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    int
	}{
		{"login", a.SSOLogin, http.StatusNotFound},
		{"callback", a.SSOCallback, http.StatusFound},
		{"exchange", a.SSOExchange, http.StatusNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/x", nil)
			rec := httptest.NewRecorder()
			c.handler(rec, req)
			if rec.Code != c.want {
				t.Fatalf("expected %d while SSO disabled, got %d", c.want, rec.Code)
			}
		})
	}
}
