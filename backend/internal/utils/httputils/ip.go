package httputils

import (
	"net"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"
)

// ResolveClientIP stores the client IP in the request context for ClientIP. It reads the
// X-Forwarded-For entry added by the outermost of the trustedProxies proxies in front of the
// API, so a client cannot forge its address. With none, the peer address is used.
func ResolveClientIP(trustedProxies int) func(http.Handler) http.Handler {
	if trustedProxies < 1 {
		return middleware.ClientIPFromRemoteAddr
	}
	return middleware.ClientIPFromXFFTrustedProxies(trustedProxies)
}

// ClientIP returns the IP resolved by ResolveClientIP, or the peer address (port
// stripped) when X-Forwarded-For has fewer entries than trusted proxies.
func ClientIP(r *http.Request) string {
	if ip := middleware.GetClientIP(r.Context()); ip != "" {
		return ip
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// RateLimitKey is an httprate key function that buckets requests by client IP.
func RateLimitKey(r *http.Request) (string, error) {
	return httprate.CanonicalizeIP(ClientIP(r)), nil
}
