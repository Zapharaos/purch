package httputils

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP extracts the real client IP from a request, checking common
// reverse-proxy headers before falling back to RemoteAddr (port stripped).
// X-Forwarded-For may be comma-separated; only the leftmost (client) IP is used.
func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.Index(xff, ","); i >= 0 {
			return strings.TrimSpace(xff[:i])
		}
		return strings.TrimSpace(xff)
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
