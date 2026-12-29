package httputils

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	for name, tc := range map[string]struct {
		proxies           int
		remote, xff, want string
	}{
		"direct":                   {0, "203.0.113.7:1234", "", "203.0.113.7"},
		"direct client forging":    {0, "203.0.113.7:1234", "198.51.100.1", "203.0.113.7"},
		"UI only":                  {1, "172.18.0.3:1234", "203.0.113.7", "203.0.113.7"},
		"reverse proxy and UI":     {2, "172.18.0.3:1234", "203.0.113.7, 172.18.0.2", "203.0.113.7"},
		"tunnel, proxy and UI":     {3, "172.18.0.3:1234", "203.0.113.7, 192.168.1.5, 172.18.0.2", "203.0.113.7"},
		"forged entry":             {2, "172.18.0.3:1234", "198.51.100.1, 203.0.113.7, 172.18.0.2", "203.0.113.7"},
		"fewer hops than expected": {3, "172.18.0.3:1234", "203.0.113.7", "172.18.0.3"},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.remote
			r.Header.Set("X-Real-IP", "198.51.100.1")
			r.Header.Set("True-Client-IP", "198.51.100.1")
			if tc.xff != "" {
				r.Header.Set("X-Forwarded-For", tc.xff)
			}
			var got string
			ResolveClientIP(tc.proxies)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = ClientIP(r)
			})).ServeHTTP(httptest.NewRecorder(), r)
			if got != tc.want {
				t.Errorf("ClientIP = %q, want %q", got, tc.want)
			}
		})
	}
}
