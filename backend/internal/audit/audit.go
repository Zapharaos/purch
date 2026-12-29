// Package audit records the account and administration changes in the audit trail, next to the
// logins of the events package.
//
// The middleware wraps the routes: once the handler answered, the request is looked up by its
// method and route pattern. Only the route, the result and the id of what was changed are kept,
// never the request body.
package audit

import (
	"context"
	"net/http"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
)

const basePath = "/api/v1"

// Action is what a route does. ResourceType is empty when users act on their own account.
type Action struct {
	Type         events.EventType
	ResourceType string
}

// Routes are the audited requests. The logins are recorded by the login itself.
var Routes = map[string]Action{
	"POST /auth/register": {events.EventUserRegister, ""},

	"PUT /user/me":                     {events.EventUserUpdate, ""},
	"DELETE /user/me":                  {events.EventUserDelete, ""},
	"PUT /user/me/password":            {events.EventPasswordChange, ""},
	"PUT /user/me/email":               {events.EventEmailChange, ""},
	"POST /user/me/2fa/setup/confirm":  {events.EventTwoFactorOn, ""},
	"POST /user/me/2fa/disable":        {events.EventTwoFactorOff, ""},
	"POST /user/me/2fa/recovery-codes": {events.EventRecoveryCodes, ""},
	"POST /user/me/logout":             {events.EventLogout, ""},
	"DELETE /user/me/sessions/{jti}":   {events.EventSessionRevoke, "session"},
	"POST /user/mcp/tokens":            {events.EventMCPTokenCreate, "mcp_token"},
	"DELETE /user/mcp/tokens/{id}":     {events.EventMCPTokenRevoke, "mcp_token"},

	"PUT /admin/users/{id}":                   {events.EventUserUpdate, "user"},
	"DELETE /admin/users/{id}":                {events.EventUserDelete, "user"},
	"PUT /admin/users/{id}/block":             {events.EventUserBlock, "user"},
	"DELETE /admin/users/{id}/block":          {events.EventUserUnblock, "user"},
	"PUT /admin/users/{id}/password":          {events.EventPasswordReset, "user"},
	"DELETE /admin/users/{id}/2fa":            {events.EventTwoFactorOff, "user"},
	"PUT /admin/users/{id}/roles":             {events.EventUserRolesChange, "user"},
	"DELETE /admin/users/{id}/sessions":       {events.EventSessionRevoke, "user"},
	"DELETE /admin/users/{id}/sessions/{jti}": {events.EventSessionRevoke, "user"},

	"POST /admin/security/role":                {events.EventRoleChange, "role"},
	"PUT /admin/security/role/{id}":            {events.EventRoleChange, "role"},
	"DELETE /admin/security/role/{id}":         {events.EventRoleChange, "role"},
	"PUT /admin/security/role/{id}/permission": {events.EventRoleChange, "role"},
	"PUT /admin/security/role/{id}/user":       {events.EventUserRolesChange, "role"},
	"DELETE /admin/security/role/{id}/user":    {events.EventUserRolesChange, "role"},
	"POST /admin/security/permission":          {events.EventPermissionChange, "permission"},
	"PUT /admin/security/permission/{id}":      {events.EventPermissionChange, "permission"},
	"DELETE /admin/security/permission/{id}":   {events.EventPermissionChange, "permission"},

	"PUT /admin/settings/sso":    {events.EventSettingsChange, "settings"},
	"PUT /admin/settings/signup": {events.EventSettingsChange, "settings"},
}

// RouteKey returns the key of a request in Routes, from its method and chi pattern.
func RouteKey(method, pattern string) string {
	return method + " " + strings.TrimPrefix(strings.TrimRight(pattern, "/"), basePath)
}

type contextKey struct{}

// subject is what only the handler knows about the event of its request.
type subject struct {
	userID     *uuid.UUID
	email      string
	resourceID *uuid.UUID
}

// SetUser attributes the event of the request to a user, where the context has none (a
// registration) or must not be used (a deleted account: userID is then nil).
func SetUser(r *http.Request, userID *uuid.UUID, email string) {
	if s, _ := r.Context().Value(contextKey{}).(*subject); s != nil {
		s.userID, s.email = userID, email
	}
}

// SetResource gives the id of what the request created: its route has none.
func SetResource(r *http.Request, id uuid.UUID) {
	if s, _ := r.Context().Value(contextKey{}).(*subject); s != nil {
		s.resourceID = &id
	}
}

// Middleware records the requests of Routes. It must come after the authentication, which
// provides the user.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := &subject{}
		if user, ok := r.Context().Value(app.ContextKeyUser).(users.UserWithRoles); ok {
			s.userID, s.email = &user.ID, user.Email
		}
		r = r.WithContext(context.WithValue(r.Context(), contextKey{}, s))
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

		next.ServeHTTP(ww, r)

		// The pattern is complete once the request was routed.
		route := RouteKey(r.Method, chi.RouteContext(r.Context()).RoutePattern())
		action, ok := Routes[route]
		if !ok {
			return
		}
		if s.resourceID == nil {
			s.resourceID = resourceID(r)
		}
		metadata := map[string]any{"route": route}
		status := ww.Status()
		if status >= http.StatusBadRequest {
			metadata["httpStatus"] = status
		}
		events.Record(r, events.Action{
			UserID: s.userID, Email: s.email, Type: action.Type, Failed: status >= http.StatusBadRequest,
			ResourceType: action.ResourceType, ResourceID: s.resourceID, Metadata: metadata,
		})
	})
}

// resourceID returns the id in the route, nil when there is none or when it is not an id.
func resourceID(r *http.Request) *uuid.UUID {
	for _, param := range []string{"id", "jti"} {
		if id, err := uuid.Parse(chi.URLParam(r, param)); err == nil {
			return &id
		}
	}
	return nil
}
