package mcp

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"go.uber.org/zap"
)

// Middleware authenticates an MCP request via a bearer MCP token, then injects
// the resolved user into the request context (under app.ContextKeyUser) so tool
// handlers are scoped exactly like the HTTP API. Any failure returns 401.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if raw == "" {
			unauthorized(w)
			return
		}

		tok, found, err := mcptokens.R().GetByHash(mcptokens.HashToken(raw))
		if err != nil || !found || tok.RevokedAt != nil {
			unauthorized(w)
			return
		}
		if tok.ExpiresAt != nil && tok.ExpiresAt.Before(time.Now()) {
			unauthorized(w)
			return
		}

		user, found, err := auth.LoadFullUser(tok.UserID)
		if err != nil || !found {
			unauthorized(w)
			return
		}

		go func() {
			if err := mcptokens.R().TouchLastUsed(tok.ID); err != nil {
				zap.L().Warn("mcp: TouchLastUsed failed", zap.Error(err))
			}
		}()

		ctx := context.WithValue(r.Context(), app.ContextKeyUser, *user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	w.WriteHeader(http.StatusUnauthorized)
}
