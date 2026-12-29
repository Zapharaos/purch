package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/google/uuid"
)

// TestChangePasswordValidation covers the request-validation branches of
// ChangePassword, which run before any repository/Redis access.
func TestChangePasswordValidation(t *testing.T) {
	ctxUser := users.UserWithRoles{User: users.User{ID: uuid.New(), Email: "jane@example.com"}}

	cases := []struct {
		name       string
		withUser   bool
		body       string
		wantStatus int
	}{
		{"no context user", false, `{"currentPassword":"secret12","password":"newpass12","confirmation":"newpass12"}`, http.StatusUnauthorized},
		{"missing current password", true, `{"password":"newpass12","confirmation":"newpass12"}`, http.StatusBadRequest},
		{"confirmation mismatch", true, `{"currentPassword":"secret12","password":"newpass12","confirmation":"different"}`, http.StatusBadRequest},
		{"new password too short", true, `{"currentPassword":"secret12","password":"short","confirmation":"short"}`, http.StatusBadRequest},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/user/me/password", strings.NewReader(c.body))
			if c.withUser {
				req = req.WithContext(context.WithValue(req.Context(), app.ContextKeyUser, ctxUser))
			}
			rec := httptest.NewRecorder()

			ChangePassword(rec, req)

			if rec.Code != c.wantStatus {
				t.Fatalf("expected status=%d, got %d (body: %s)", c.wantStatus, rec.Code, rec.Body.String())
			}
		})
	}
}
