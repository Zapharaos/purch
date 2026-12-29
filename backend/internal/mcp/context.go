// Package mcp exposes the purchases domain over the Model Context Protocol so an
// LLM agent can create, read, search, update and delete purchases, manage their
// references (brands/platforms/brokers/categories/tags) and read/write documents.
//
// Requests are authenticated by the MCP-token Middleware, which injects the user
// under app.ContextKeyUser; tool handlers read it back via userFromCtx.
package mcp

import (
	"context"
	"errors"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
)

// errUnauthenticated is returned by tools when no user is present in the context.
// In practice the Middleware guarantees one, so this is a defensive guard.
var errUnauthenticated = errors.New("unauthenticated")

// tokenKey holds in the context the mcptokens.MCPToken that authenticated the request.
type tokenKey struct{}

// userFromCtx extracts the authenticated user injected by Middleware.
func userFromCtx(ctx context.Context) (users.UserWithRoles, bool) {
	v := ctx.Value(app.ContextKeyUser)
	if v == nil {
		return users.UserWithRoles{}, false
	}
	u, ok := v.(users.UserWithRoles)
	return u, ok
}
