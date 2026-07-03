package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
)

func requestWithUser(u *users.UserWithRoles) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
	if u != nil {
		ctx := context.WithValue(req.Context(), app.ContextKeyUser, *u)
		req = req.WithContext(ctx)
	}
	return req
}

func userWithPermissions(values ...string) *users.UserWithRoles {
	perms := make([]permissions.Permission, 0, len(values))
	for _, v := range values {
		perms = append(perms, permissions.Permission{Value: v})
	}
	return &users.UserWithRoles{
		Roles: []roles.RoleWithPermissions{{Permissions: perms}},
	}
}

func TestCheckPermission(t *testing.T) {
	cases := []struct {
		name       string
		user       *users.UserWithRoles
		permission string
		wantOK     bool
		wantStatus int
	}{
		{"granted", userWithPermissions("admin.users.list"), "admin.users.list", true, http.StatusOK},
		{"denied", userWithPermissions("admin.users.read"), "admin.users.delete", false, http.StatusForbidden},
		{"wildcard grants", userWithPermissions("*"), "admin.users.delete", true, http.StatusOK},
		{"no context user", nil, "admin.users.list", false, http.StatusUnauthorized},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := requestWithUser(c.user)

			ok := CheckPermission(rec, req, c.permission)
			if ok != c.wantOK {
				t.Fatalf("expected ok=%v, got %v", c.wantOK, ok)
			}
			// On success CheckPermission writes nothing (status stays 200 default).
			if rec.Code != c.wantStatus {
				t.Fatalf("expected status=%d, got %d", c.wantStatus, rec.Code)
			}
		})
	}
}
