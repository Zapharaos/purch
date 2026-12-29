package app

// ContextKey is the type used for all request-context keys to avoid collisions
// with third-party middleware that uses plain strings.
type ContextKey string

const (
	// ContextKeyUser is the key under which the authenticated user is stored in
	// the request context.
	ContextKeyUser ContextKey = "user"
	// ContextKeyJTI holds the JWT ID (jti claim) of the current request's token so
	// handlers can identify and protect the current session when listing/revoking
	// sessions.
	ContextKeyJTI ContextKey = "jti"
)
