package mcp

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
)

func TestRateLimiter(t *testing.T) {
	for name, tc := range map[string]struct {
		token func(i int) string
		want  int
	}{
		"one token":      {func(int) string { return "same" }, mcpRateLimit},
		"made-up tokens": {func(i int) string { return fmt.Sprint(i) }, mcpIPRateLimit},
	} {
		t.Run(name, func(t *testing.T) {
			accepted := 0
			h := RateLimiter()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { accepted++ }))
			for i := range mcpIPRateLimit + 50 {
				r := httptest.NewRequest(http.MethodPost, "/", nil)
				r.Header.Set("Authorization", "Bearer "+tc.token(i))
				h.ServeHTTP(httptest.NewRecorder(), r)
			}
			if accepted != tc.want {
				t.Errorf("%d requests accepted, want %d", accepted, tc.want)
			}
		})
	}
}

// tokenLookup is a repository of which only the lookup is used.
type tokenLookup struct {
	mcptokens.Repository
	err error
}

func (l tokenLookup) GetByHash(string) (mcptokens.MCPToken, bool, error) {
	return mcptokens.MCPToken{}, false, l.err
}

func TestMiddlewareStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"unknown token": {nil, http.StatusUnauthorized},
		"database down": {errors.New("connection refused"), http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(mcptokens.ReplaceGlobals(tokenLookup{err: tc.err}))
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			r.Header.Set("Authorization", "Bearer x")
			w := httptest.NewRecorder()
			Middleware(http.NotFoundHandler()).ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("status = %d, want %d", w.Code, tc.want)
			}
		})
	}
}
