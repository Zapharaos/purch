package handlers

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// An administrator with a few rights must not be able to get, or act on, more than these.
func TestAdminsCannotExceedTheirOwnRights(t *testing.T) {
	db := newTestDB(t)
	permission := func(value string) permissions.Permission {
		var id uuid.UUID
		if err := db.Get(&id, `INSERT INTO permissions (value, scope, description) VALUES ($1, 'admin', '')
			ON CONFLICT (value) DO UPDATE SET value = EXCLUDED.value RETURNING id`, value); err != nil {
			t.Fatal(err)
		}
		return permissions.Permission{Id: id, Value: value, Scope: "admin"}
	}
	role := func(p permissions.Permission) uuid.UUID {
		id, err := roles.R().Create(roles.Role{Name: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		if err := roles.R().SetRolePermissions(id, []uuid.UUID{p.Id}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	everything, small := permission("*"), permission("admin.users.list")
	bossRole, smallRole := role(everything), role(small)
	boss, user := newTestUser(t), newTestUser(t)
	if err := users.R().SetUserRoles(boss.ID, []uuid.UUID{bossRole}); err != nil {
		t.Fatal(err)
	}
	admin := newTestUser(t, "admin.*")
	body := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	rolesBody := func(id uuid.UUID) string { return body(map[string]any{"roles": []any{map[string]any{"id": id}}}) }
	const refused = "insufficient-privileges"

	wantAnswer(t, call(ResetUserPassword, admin, boss.ID.String(), `{"password":"newpass12"}`), 403, refused)
	wantAnswer(t, call(DisableAdminUserTwoFactor, admin, boss.ID.String(), ""), 403, refused)
	wantAnswer(t, call(UpdateUser, admin, boss.ID.String(), `{"firstName":"A","lastName":"B","email":"`+uuid.NewString()+`@test.local"}`), 403, refused)
	wantAnswer(t, call(DeleteUser, admin, boss.ID.String(), ""), 403, refused)
	wantAnswer(t, call(SetUserRoles, admin, boss.ID.String(), `{"roles":[]}`), 403, refused)
	wantAnswer(t, call(SetUserRoles, admin, admin.ID.String(), rolesBody(bossRole)), 403, refused)
	wantAnswer(t, call(AddUsersToRole, admin, bossRole.String(), body([]uuid.UUID{admin.ID})), 403, refused)
	wantAnswer(t, call(RemoveUsersFromRole, admin, bossRole.String(), body([]uuid.UUID{boss.ID})), 403, refused)
	wantAnswer(t, call(UpdateRole, admin, bossRole.String(), `{"name":"renamed","isAddedByDefault":true}`), 403, refused)
	wantAnswer(t, call(DeleteRole, admin, bossRole.String(), ""), 403, refused)
	// The value sent with the id is a lie.
	wantAnswer(t, call(SetRolePermissions, admin, smallRole.String(), body([]permissions.Permission{{Id: everything.Id, Value: "admin.users.list"}})), 403, refused)
	wantAnswer(t, call(UpdatePermission, admin, small.Id.String(), body(permissions.Permission{Value: "*", Scope: "admin"})), 403, refused)
	wantAnswer(t, call(DeletePermission, admin, everything.Id.String(), ""), 403, refused)

	wantAnswer(t, call(SetUserRoles, admin, user.ID.String(), rolesBody(smallRole)), 200, "")
	wantAnswer(t, call(SetRolePermissions, admin, smallRole.String(), body([]permissions.Permission{small})), 200, "")
	wantAnswer(t, call(ResetUserPassword, admin, user.ID.String(), `{"password":"newpass12"}`), 204, "")

	// The session of the boss, under the id of the boss or of someone the admin may manage.
	jti := uuid.New()
	if err := users.R().CreateUserSession(users.UserSession{JTI: jti, UserID: &boss.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	revokeOne := func(w http.ResponseWriter, r *http.Request) {
		chi.RouteContext(r.Context()).URLParams.Add("jti", jti.String())
		RevokeAdminUserSession(w, r)
	}
	wantAnswer(t, call(RevokeAdminUserSessions, admin, boss.ID.String(), ""), 403, refused)
	wantAnswer(t, call(revokeOne, admin, boss.ID.String(), ""), 403, refused)
	wantAnswer(t, call(revokeOne, admin, user.ID.String(), ""), 404, "")
	if revoked, err := users.R().IsSessionRevoked(jti); err != nil || revoked {
		t.Errorf("session of the boss: revoked=%v err=%v", revoked, err)
	}
	everyRight := newTestUser(t, "*")
	wantAnswer(t, call(revokeOne, everyRight, boss.ID.String(), ""), 204, "")

	reader := newTestUser(t, "admin.users.read")
	wantAnswer(t, call(RevokeAdminUserSessions, reader, user.ID.String(), ""), 403, "")
	wantAnswer(t, call(RevokeAdminUserSession, reader, user.ID.String(), ""), 403, "")
}
