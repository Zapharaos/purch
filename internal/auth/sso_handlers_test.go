package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSSOHandlersDisabled is a defense-in-depth check: even if an SSO route were
// reachable, the handlers themselves must refuse (404) while SSO is disabled.
func TestSSOHandlersDisabled(t *testing.T) {
	a := newTestAuth(t)
	cases := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"login", a.SSOLogin},
		{"callback", a.SSOCallback},
		{"exchange", a.SSOExchange},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/x", nil)
			rec := httptest.NewRecorder()
			c.handler(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("expected 404 while SSO disabled, got %d", rec.Code)
			}
		})
	}
}
