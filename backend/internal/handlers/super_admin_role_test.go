package handlers

import (
	"encoding/json"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/google/uuid"
)

// Not even someone with every right can take the super_admin role apart.
func TestTheSuperAdminRoleStaysWhole(t *testing.T) {
	db := newTestDB(t)
	// Seeds are not run here.
	db.MustExec(`INSERT INTO permissions (value, scope, description) VALUES ('*', 'admin', '') ON CONFLICT (value) DO NOTHING`)
	db.MustExec(`INSERT INTO roles (id, name) VALUES (gen_random_uuid(), 'super_admin') ON CONFLICT (name) DO NOTHING`)
	db.MustExec(`INSERT INTO role_permissions (role_id, permission_id) SELECT r.id, p.id FROM roles r, permissions p
		WHERE r.name = 'super_admin' AND p.value = '*' ON CONFLICT DO NOTHING`)
	role, _, err := roles.R().GetByName(roles.SuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	held, err := permissions.R().GetAllByRoleId(role.Id)
	if err != nil {
		t.Fatal(err)
	}
	extra := permissions.Permission{Value: "test." + uuid.NewString(), Scope: "admin"}
	if extra.Id, err = permissions.R().Create(extra); err != nil {
		t.Fatal(err)
	}
	var everything permissions.Permission
	for _, p := range held {
		if p.Value == "*" {
			everything = p
		}
	}
	admin := newTestUser(t, "*")
	id, wildcard := role.Id.String(), everything.Id.String()
	body := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	const refused = "super-admin-role-protected"

	wantAnswer(t, call(DeleteRole, admin, id, ""), 409, refused)
	wantAnswer(t, call(UpdateRole, admin, id, `{"name":"renamed"}`), 409, refused)
	wantAnswer(t, call(SetRolePermissions, admin, id, `[]`), 409, refused)
	wantAnswer(t, call(SetRolePermissions, admin, id, body([]permissions.Permission{extra})), 409, refused)
	// The permission itself, which the role would lose with it.
	wantAnswer(t, call(DeletePermission, admin, wildcard, ""), 409, refused)
	wantAnswer(t, call(UpdatePermission, admin, wildcard, `{"value":"nothing","scope":"admin"}`), 409, refused)

	// What takes nothing away still works.
	wantAnswer(t, call(UpdateRole, admin, id, `{"name":"super_admin"}`), 200, "super_admin")
	wantAnswer(t, call(SetRolePermissions, admin, id, body(append(held, extra))), 200, "")
	if after, err := permissions.R().GetAllByRoleId(role.Id); err != nil || len(after) != len(held)+1 {
		t.Errorf("permissions %v %v", after, err)
	}
	db.MustExec(`DELETE FROM permissions WHERE id = $1`, extra.Id)

	// Other roles are not concerned.
	other, err := roles.R().Create(roles.Role{Name: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	wantAnswer(t, call(UpdateRole, admin, other.String(), body(map[string]string{"name": uuid.NewString()})), 200, "")
	wantAnswer(t, call(DeleteRole, admin, other.String(), ""), 200, "")
}
