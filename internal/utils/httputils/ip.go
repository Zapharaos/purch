package httputils

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP returns the client address of a request, for logs, sessions and the
// sign-in audit (country, unusual-location alerts).
//
// It trusts X-Real-IP, which the reverse proxy in front of the API sets to the
// address it received the connection from, replacing any value sent by the
// client (see the frontend Caddyfile). X-Forwarded-For is deliberately ignored:
// a proxy appends to it, so its leftmost entry is whatever the client chose to
// send. Without X-Real-IP, the connection's own address (RemoteAddr) is used.
func ClientIP(r *http.Request) string {
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
