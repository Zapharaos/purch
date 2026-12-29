package mcp

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/httputils"
	"github.com/go-chi/httprate"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// mcpRateLimit caps how many MCP calls a single token may make per minute,
// shielding the endpoint (and the token lookup itself) from a runaway agent or
// a compromised token.
const mcpRateLimit = 120

// mcpIPRateLimit caps the MCP calls per minute of a client IP, all tokens together. The
// tokens are not verified yet at this point: without it, sending a new made-up token each
// time would never be throttled. It leaves room for several users behind one address.
const mcpIPRateLimit = 600

// RateLimiter throttles MCP requests per client IP, then per token. Mount it
// outermost on the /mcp route so an abusive caller is rejected (O(1), 429)
// before the body is wrapped and the (DB-backed) token lookup runs.
func RateLimiter() func(http.Handler) http.Handler {
	perIP := httprate.Limit(mcpIPRateLimit, time.Minute, httprate.WithKeyFuncs(httputils.RateLimitKey))
	perToken := httprate.Limit(mcpRateLimit, time.Minute, httprate.WithKeyFuncs(rateLimitKey))
	return func(next http.Handler) http.Handler { return perIP(perToken(next)) }
}

// rateLimitKey buckets the rate limit per MCP token — hashed, never the raw
// secret, and namespaced with a "tok:" prefix so a token hash can never collide
// with the client IP fallback bucket. It falls back to the client IP when the
// Authorization header carries no bearer token.
func rateLimitKey(r *http.Request) (string, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if raw == "" {
		return httputils.RateLimitKey(r)
	}
	return "tok:" + mcptokens.HashToken(raw), nil
}

// maxRequestBytes caps the /mcp request body. attachment_upload/attachment_read
// wrap file bytes in JSON+base64 (inflating them ~35%), so we allow twice the
// per-file upload limit — comfortably fitting one legitimate upload while still
// bounding memory.
func maxRequestBytes() int64 { return maxUploadBytes() * 2 }

// LimitBody caps the request body size before any handler reads it, guarding the
// stateless MCP endpoint against a memory-exhaustion DoS from an over-large
// (base64) payload — the JSON body is otherwise fully read and decoded into
// memory before any per-tool size check. Mount it just inside RateLimiter (which
// stays outermost) and before Middleware on the /mcp route.
func LimitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes())
		next.ServeHTTP(w, r)
	})
}

// touchSem bounds concurrent best-effort "last used" updates so a slow database
// cannot let per-request goroutines (and their DB connections) pile up without
// limit. When the bound is reached the update is simply skipped — it is
// non-critical bookkeeping.
var touchSem = make(chan struct{}, 32)

// touchLastUsed records the token's last-used time in the background, bounded by
// touchSem and detached from the request context so the request timeout cannot
// cancel a mid-flight write. Best-effort: silently dropped under load.
func touchLastUsed(tokenID uuid.UUID) {
	select {
	case touchSem <- struct{}{}:
	default:
		return // too many updates in flight; skip this one
	}
	go utils.Safely("mcp token use", func() {
		defer func() { <-touchSem }()
		if err := mcptokens.R().TouchLastUsed(tokenID); err != nil {
			zap.L().Warn("mcp: TouchLastUsed failed", zap.Error(err))
		}
	})
}

// Middleware authenticates an MCP request via a bearer MCP token, then injects
// the resolved user into the request context (under app.ContextKeyUser) so tool
// handlers are scoped exactly like the HTTP API. A refused token returns 401, a failed
// lookup 503: a client must not take its token for invalid because the database is down.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if raw == "" {
			unauthorized(w)
			return
		}

		tok, found, err := mcptokens.R().GetByHash(mcptokens.HashToken(raw))
		if err != nil {
			unavailable(w, err)
			return
		}
		if !found || tok.RevokedAt != nil {
			unauthorized(w)
			return
		}
		if tok.ExpiresAt != nil && tok.ExpiresAt.Before(time.Now()) {
			unauthorized(w)
			return
		}

		user, found, err := auth.LoadFullUser(tok.UserID)
		if err != nil {
			unavailable(w, err)
			return
		}
		if !found {
			unauthorized(w)
			return
		}

		touchLastUsed(tok.ID)

		ctx := context.WithValue(r.Context(), app.ContextKeyUser, *user)
		ctx = context.WithValue(ctx, tokenKey{}, tok)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	w.WriteHeader(http.StatusUnauthorized)
}

func unavailable(w http.ResponseWriter, err error) {
	zap.L().Error("mcp: authentication failed", zap.Error(err))
	w.WriteHeader(http.StatusServiceUnavailable)
}
