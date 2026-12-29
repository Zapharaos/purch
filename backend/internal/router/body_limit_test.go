package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Anyone can send a body to the login: it must not fill the memory. Files go elsewhere.
func TestBodyLimit(t *testing.T) {
	for path, limited := range map[string]bool{
		"/api/v1/auth/token":                           true,
		"/api/v1/user/purchases":                       true,
		"/api/v1/user/purchases/id/attachments/id":     true,
		"/api/v1/user/wishlists/id/items":              true,
		"/api/v1/user/purchases/id/attachments":        false,
		"/api/v1/user/purchases/id/attachments/":       false,
		"/api/v1/user/purchases/import":                false,
		"/api/v1/user/drafts":                          false,
		"/api/v1/user/me/avatar":                       false,
		"/api/v1/user/notebooks/id/image":              false,
		"/api/v1/user/wishlists/images/item/id":        false,
		"/api/v1/user/payments/accounts/id/logo":       false,
		"/api/v1/admin/shared-references/brand/1/logo": false,
		"/api/v1/mcp":                                  false,
	} {
		var err error
		h := limitBody(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, err = io.ReadAll(r.Body) }))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, path, strings.NewReader(strings.Repeat("x", maxBodyBytes+1))))
		if (err != nil) != limited {
			t.Errorf("%s: err=%v, want limited=%v", path, err, limited)
		}
	}
}
