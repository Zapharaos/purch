package router

import (
	"net/http/httptest"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/spf13/viper"
)

// Another site must not act with the session cookie of a visitor. 401 = went through, no session here.
func TestCrossSiteWritesAreRefused(t *testing.T) {
	for key, value := range map[string]any{
		"auth.jwt_signing_key": "test-signing-key-that-is-long-enough-32+",
		"app.base_url":         "https://purch.example.com",
		"cors.enabled":         true,
		"cors.allowed_origins": []string{"https://app.example.org", "https://*.example.net"},
	} {
		previous := viper.Get(key)
		viper.Set(key, value)
		t.Cleanup(func() { viper.Set(key, previous) })
	}
	h := New(auth.NewAuth(auth.CheckHeader)).Router
	for _, c := range []struct {
		name, method, path, origin, site string
		want                             int
	}{
		{"other site", "POST", "/user/me/logout", "https://evil.example", "cross-site", 403},
		{"other site, plain HTTP", "POST", "/user/me/logout", "http://evil.example", "", 403},
		{"sibling subdomain", "DELETE", "/user/me", "https://other.example.com", "same-site", 403},
		{"login from another site", "POST", "/auth/token", "https://evil.example", "cross-site", 403},
		{"CORS wildcard", "POST", "/user/me/logout", "https://a.example.net", "cross-site", 403},
		{"same origin", "POST", "/user/me/logout", "https://internal:4000", "same-origin", 401},
		{"proxy that changes the Host", "POST", "/user/me/logout", "https://purch.example.com", "", 401},
		{"CORS origin", "POST", "/user/me/logout", "https://app.example.org", "cross-site", 401},
		{"script", "POST", "/user/me/logout", "", "", 401},
		{"read", "GET", "/user/me", "https://evil.example", "cross-site", 401},
		{"MCP client in a browser", "POST", "/mcp", "https://inspector.example", "cross-site", 401},
	} {
		req := httptest.NewRequest(c.method, "http://backend:3000/api/v1"+c.path, nil)
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if c.site != "" {
			req.Header.Set("Sec-Fetch-Site", c.site)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, rec.Code, c.want)
		}
	}
}
