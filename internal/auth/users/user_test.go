package users

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/utils"
)

func validUser() User {
	return User{
		Email:       "jane@example.com",
		FirstName:   "Jane",
		LastName:    "Doe",
		DateOfBirth: utils.NewDate(1990, 1, 15),
	}
}

func TestUserIsValid(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(u *User)
		wantErr error
	}{
		{"valid", func(u *User) {}, nil},
		{"empty email", func(u *User) { u.Email = "" }, ErrEmailRequired},
		{"invalid email", func(u *User) { u.Email = "not-an-email" }, ErrEmailInvalid},
		{"empty first name", func(u *User) { u.FirstName = "" }, ErrFirstNameRequired},
		{"empty last name", func(u *User) { u.LastName = "" }, ErrLastNameRequired},
		{"zero dob", func(u *User) { u.DateOfBirth = utils.Date{} }, ErrDateOfBirthRequired},
		{"future dob", func(u *User) { u.DateOfBirth = utils.NewDate(3000, 1, 1) }, ErrDateOfBirthFuture},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u := validUser()
			c.mutate(&u)
			ok, err := u.IsValid()
			if c.wantErr == nil {
				if !ok || err != nil {
					t.Fatalf("expected valid, got ok=%v err=%v", ok, err)
				}
				return
			}
			if ok || err != c.wantErr {
				t.Fatalf("expected err=%v, got ok=%v err=%v", c.wantErr, ok, err)
			}
		})
	}
}

func TestPasswordsIsValid(t *testing.T) {
	cases := []struct {
		name         string
		password     Password
		confirmation Password
		wantOK       bool
	}{
		{"ok", "secret12", "secret12", true},
		{"too short", "short", "short", false},
		{"mismatch", "secret12", "secret34", false},
		{"empty", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ok, _ := Passwords{Password: c.password, Confirmation: c.confirmation}.IsValid()
			if ok != c.wantOK {
				t.Fatalf("expected ok=%v, got %v", c.wantOK, ok)
			}
		})
	}
}

func TestUserWithRolesHasPermission(t *testing.T) {
	withPerm := func(values ...string) UserWithRoles {
		perms := make([]permissions.Permission, 0, len(values))
		for _, v := range values {
			perms = append(perms, permissions.Permission{Value: v})
		}
		return UserWithRoles{
			Roles: []roles.RoleWithPermissions{{Permissions: perms}},
		}
	}

	u := withPerm("admin.users.read", "admin.users.list")
	if !u.HasPermission("admin.users.read") {
		t.Fatal("should have admin.users.read")
	}
	if u.HasPermission("admin.users.delete") {
		t.Fatal("should not have admin.users.delete")
	}

	// Wildcard grants everything (super_admin).
	su := withPerm("*")
	if !su.HasPermission("admin.users.delete") {
		t.Fatal("wildcard should grant admin.users.delete")
	}

	// No roles → no permissions.
	var empty UserWithRoles
	if empty.HasPermission("admin.users.read") {
		t.Fatal("empty user should have no permissions")
	}
}
