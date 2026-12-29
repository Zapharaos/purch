package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/audit"
	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/twofactor"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/Zapharaos/purch-backend/internal/settings"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/spf13/viper"
)

func newTestRouter(t *testing.T) (http.Handler, *auth.Auth) {
	t.Helper()
	viper.Set("auth.jwt_signing_key", "test-signing-key-that-is-long-enough-32+")
	viper.Set("auth.registration.enabled", true)
	t.Cleanup(viper.Reset)
	a := auth.NewAuth(auth.CheckHeader)
	return New(a).Router, a
}

// The audit refers to the routes by their pattern: a renamed one would silently leave the audit
// trail, and a new one must be a choice.
func TestAuditedRoutes(t *testing.T) {
	notAudited := []string{
		"POST /user/me/2fa/setup", // audited once confirmed
		"POST /user/me/avatar", "DELETE /user/me/avatar",
		"POST /user/me/inbox/rotate",
	}
	h, _ := newTestRouter(t)
	routes := map[string]bool{}
	_ = chi.Walk(h.(chi.Routes), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		route := audit.RouteKey(method, pattern)
		routes[route] = true
		_, path, _ := strings.Cut(route, " ")
		sensitive := strings.HasPrefix(path, "/user/me") || strings.HasPrefix(path, "/user/mcp") ||
			strings.HasPrefix(path, "/admin") && !strings.HasPrefix(path, "/admin/references")
		if _, audited := audit.Routes[route]; method != http.MethodGet && sensitive && !audited && !slices.Contains(notAudited, route) {
			t.Errorf("%s: neither audited nor listed as not audited", route)
		}
		return nil
	})
	for route := range audit.Routes {
		if !routes[route] {
			t.Errorf("%s: no such route", route)
		}
	}
}

func TestAuditTrail(t *testing.T) {
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("set PURCH_TEST_DB_DSN to run audit DB integration tests")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	h, a := newTestRouter(t)
	t.Cleanup(users.ReplaceGlobals(users.NewPostgresRepository(db)))
	t.Cleanup(roles.ReplaceGlobals(roles.NewPostgresRepository(db)))
	t.Cleanup(permissions.ReplaceGlobals(permissions.NewPostgresRepository(db)))
	t.Cleanup(mcptokens.ReplaceGlobals(mcptokens.NewPostgresRepository(db)))
	t.Cleanup(twofactor.ReplaceGlobals(twofactor.NewPostgresRepository(db)))
	t.Cleanup(events.ReplaceGlobals(events.NewPostgresRepository(db)))
	t.Cleanup(kvstore.ReplaceGlobals(kvstore.NewMemoryStore()))
	t.Cleanup(settings.ReplaceGlobals(settings.NewPostgresRepository(db)))

	const secret = "secret-in-body"
	var token string // of the user who sends the requests
	send := func(method, path, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d %s, want %d", method, path, rec.Code, rec.Body, want)
		}
		return rec.Body.String()
	}
	signIn := func(id uuid.UUID) {
		t.Helper()
		signed, err := a.GenerateToken(users.User{ID: id}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		token = signed.Token
	}
	register := func(first string) (uuid.UUID, string) {
		t.Helper()
		email := uuid.NewString() + "@test.local"
		send("POST", "/auth/register", `{"email":"`+email+`","firstName":"`+first+`","lastName":"Test","password":"`+secret+`","confirmation":"`+secret+`"}`, 201)
		user, _, err := users.R().GetByEmail(email)
		if err != nil {
			t.Fatal(err)
		}
		return user.ID, email
	}
	last := func(actor *uuid.UUID) (e struct {
		Type     string     `db:"event_type"`
		Status   string     `db:"status"`
		Resource string     `db:"resource"`
		ID       *uuid.UUID `db:"resource_id"`
		Row      string     `db:"row"`
	}) {
		t.Helper()
		if err := db.Get(&e, `SELECT event_type, status, COALESCE(resource_type, '') AS resource, resource_id, to_jsonb(e)::text AS row
			FROM auth_events e WHERE user_id IS NOT DISTINCT FROM $1 ORDER BY occurred_at DESC LIMIT 1`, actor); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(e.Row, secret) {
			t.Errorf("content of the request recorded: %s", e.Row)
		}
		return e
	}
	expect := func(actor *uuid.UUID, eventType events.EventType, status, resource string, id *uuid.UUID) {
		t.Helper()
		e := last(actor)
		if e.Type != string(eventType) || e.Status != status || e.Resource != resource || (e.ID == nil) != (id == nil) || id != nil && *e.ID != *id {
			t.Errorf("recorded %s, want %s %s %s %v", e.Row, eventType, status, resource, id)
		}
	}
	created := func(body string) *uuid.UUID {
		t.Helper()
		var out struct{ ID uuid.UUID }
		if err := json.Unmarshal([]byte(body), &out); err != nil || out.ID == uuid.Nil {
			t.Fatalf("no id in %s", body)
		}
		return &out.ID
	}

	user, email := register("Al")
	expect(&user, events.EventUserRegister, "success", "", nil)
	admin, _ := register("Boss")
	var superAdmin uuid.UUID
	if err := db.Get(&superAdmin, `INSERT INTO permissions (value, scope, description) VALUES ('*', 'admin', '')
		ON CONFLICT (value) DO UPDATE SET value = EXCLUDED.value RETURNING id`); err != nil {
		t.Fatal(err)
	}
	role, err := roles.R().Create(roles.Role{Name: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if err := roles.R().SetRolePermissions(role, []uuid.UUID{superAdmin}); err != nil {
		t.Fatal(err)
	}
	if err := users.R().SetUserRoles(admin, []uuid.UUID{role}); err != nil {
		t.Fatal(err)
	}

	// The account of the user.
	signIn(user)
	send("PUT", "/user/me/email", `{"email":"`+secret+`@test.local","currentPassword":"wrong"}`, 400)
	expect(&user, events.EventEmailChange, "failure", "", nil)
	email = "new-" + email
	send("PUT", "/user/me/email", `{"email":"`+email+`","currentPassword":"`+secret+`"}`, 204)
	expect(&user, events.EventEmailChange, "success", "", nil)
	mcpToken := created(send("POST", "/user/mcp/tokens", `{"name":"`+secret+`"}`, 200))
	expect(&user, events.EventMCPTokenCreate, "success", "mcp_token", mcpToken)
	send("DELETE", "/user/mcp/tokens/"+mcpToken.String(), "", 204)
	expect(&user, events.EventMCPTokenRevoke, "success", "mcp_token", mcpToken)
	session := uuid.New()
	if err := users.R().CreateUserSession(users.UserSession{JTI: session, UserID: &user, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	send("DELETE", "/user/me/sessions/"+session.String(), "", 204)
	expect(&user, events.EventSessionRevoke, "success", "session", &session)
	send("DELETE", "/admin/users/"+admin.String(), "", 403)
	expect(&user, events.EventUserDelete, "failure", "user", &admin)
	send("DELETE", "/admin/users/not-an-id", "", 400)
	expect(&user, events.EventUserDelete, "failure", "user", nil)

	// The administration.
	signIn(admin)
	send("PUT", "/admin/users/"+user.String()+"/password", `{"password":"`+secret+`"}`, 204)
	expect(&admin, events.EventPasswordReset, "success", "user", &user)
	send("DELETE", "/admin/users/"+user.String()+"/sessions", "", 204)
	expect(&admin, events.EventSessionRevoke, "success", "user", &user)
	send("PUT", "/admin/users/"+user.String()+"/roles", `{"roles":[]}`, 200)
	expect(&admin, events.EventUserRolesChange, "success", "user", &user)
	newRole := created(send("POST", "/admin/security/role", `{"name":"`+uuid.NewString()+`"}`, 200))
	expect(&admin, events.EventRoleChange, "success", "role", newRole)
	send("DELETE", "/admin/security/permission/"+uuid.NewString(), "", 404)
	expect(&admin, events.EventPermissionChange, "failure", "permission", last(&admin).ID)

	// Listing: administrators only, with filters that add up.
	list := func(query string) (page events.AuthEventPage) {
		t.Helper()
		if err := json.Unmarshal([]byte(send("GET", "/admin/security/audit/events?"+query, "", 200)), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	of := "userId=" + user.String()
	for query, want := range map[string]int{
		of:                           11, // 8 by the user, 3 by the administrator
		of + "&pageSize=2&page=2":    11,
		of + "&status=failure":       3,
		of + "&types=password_reset": 1,
		of + "&types=password_reset,session_revoke": 3,
		of + "&from=2100-01-01":                     0,
		of + "&to=2100-01-01":                       11,
		of + "&search=" + email[:20]:                11,
		of + "&search=nothing-like-this":            0,
		"search=" + mcpToken.String():               2,
		"search=" + newRole.String():                1,
	} {
		page := list(query)
		if page.Total != want {
			t.Errorf("%s: %d events, want %d", query, page.Total, want)
		}
	}
	if page := list(""); page.Total < 11 || len(page.Items) == 0 || page.Items[0].UserID == nil || *page.Items[0].UserID != admin {
		t.Errorf("events of every user, newest first: %+v", page)
	}
	if e := list(of + "&types=password_reset").Items[0]; e.TargetEmail != email || *e.UserID != admin || e.UserName != "Boss Test" || e.Metadata["route"] != "PUT /admin/users/{id}/password" {
		t.Errorf("reset listed as %+v", e)
	}
	send("GET", "/admin/security/audit/events?userId=nope", "", 400)
	signIn(user)
	send("GET", "/admin/security/audit/events", "", 403)
	token = ""
	send("GET", "/admin/security/audit/events", "", 401)

	// A deleted account leaves its event, without the user.
	signIn(user)
	send("DELETE", "/user/me", "", 204)
	expect(nil, events.EventUserDelete, "success", "", nil)
	if n := 0; db.Get(&n, `SELECT COUNT(*) FROM auth_events WHERE event_type = 'user_delete' AND status = 'success' AND email_hash = encode(sha256($1::bytea), 'hex')`, email) != nil || n != 1 {
		t.Errorf("%d deletions recorded under the email of the account, want 1", n)
	}
}
