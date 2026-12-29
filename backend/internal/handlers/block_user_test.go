package handlers

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/google/uuid"
)

func TestBlockUser(t *testing.T) {
	newTestDB(t)
	admin, user := newTestUser(t, "admin.users.update"), newTestUser(t)
	accessible := func() bool {
		t.Helper()
		_, found, err := auth.LoadFullUser(user.ID)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	wantAnswer(t, call(BlockUser, user, admin.ID.String(), ""), 403, "")
	wantAnswer(t, call(BlockUser, admin, admin.ID.String(), ""), 400, "cannot-block-self")
	wantAnswer(t, call(BlockUser, admin, uuid.NewString(), ""), 404, "")
	wantAnswer(t, call(BlockUser, admin, user.ID.String(), ""), 204, "")
	if accessible() {
		t.Error("a blocked user still has access")
	}
	wantAnswer(t, call(UnblockUser, admin, user.ID.String(), ""), 204, "")
	if !accessible() {
		t.Error("an unblocked user has no access")
	}
}

// Whatever the way, someone must stay able to administer the instance.
func TestTheLastSuperAdminStays(t *testing.T) {
	db := newTestDB(t)
	db.MustExec(`INSERT INTO roles (id, name) SELECT gen_random_uuid(), 'super_admin'
		WHERE NOT EXISTS (SELECT 1 FROM roles WHERE name = 'super_admin')`) // seeds are not run here
	role, _, err := roles.R().GetByName(roles.SuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	db.MustExec(`DELETE FROM user_roles WHERE role_id = $1`, role.Id)
	admin, boss, other := newTestUser(t, "*"), newTestUser(t), newTestUser(t)
	if err := users.R().AddUsersRole([]uuid.UUID{boss.ID, other.ID}, role.Id); err != nil {
		t.Fatal(err)
	}
	id := boss.ID.String()

	// A blocked one does not count.
	wantAnswer(t, call(BlockUser, admin, other.ID.String(), ""), 204, "")
	const refused = "last-super-admin"
	wantAnswer(t, call(BlockUser, admin, id, ""), 409, refused)
	wantAnswer(t, call(DeleteUser, admin, id, ""), 409, refused)
	wantAnswer(t, call(DeleteUserSelf, boss, "", ""), 409, refused)
	wantAnswer(t, call(SetUserRoles, admin, id, `{"roles":[]}`), 409, refused)
	wantAnswer(t, call(RemoveUsersFromRole, admin, role.Id.String(), `["`+id+`"]`), 409, refused)
	if err := users.R().SyncUserRoles(boss.ID, []string{roles.SuperAdmin}, nil); err != nil {
		t.Fatal(err)
	}
	if held, err := roles.R().GetRolesByUserId(boss.ID); err != nil || len(held) != 1 {
		t.Errorf("roles %v %v", held, err)
	}

	wantAnswer(t, call(UnblockUser, admin, other.ID.String(), ""), 204, "")
	wantAnswer(t, call(SetUserRoles, admin, id, `{"roles":[]}`), 200, "")
}
