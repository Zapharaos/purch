package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/viper"
)

// The login limit must follow rate_limit in the config, and stay on when unset.
func TestLoginRateLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		config  map[string]any
		allowed int // requests let through out of 12
	}{
		"unset":      {nil, 10},
		"configured": {map[string]any{"rate_limit.auth.max_requests": 3, "rate_limit.auth.window": "1h"}, 3},
		"disabled":   {map[string]any{"rate_limit.enabled": false}, 12},
	} {
		t.Run(name, func(t *testing.T) {
			viper.Reset()
			t.Cleanup(viper.Reset)
			for k, v := range tc.config {
				viper.Set(k, v)
			}
			h := loginRateLimit()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			allowed := 0
			for range 12 {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
				if w.Code == http.StatusOK {
					allowed++
				}
			}
			if allowed != tc.allowed {
				t.Errorf("allowed %d requests, want %d", allowed, tc.allowed)
			}
		})
	}
}
