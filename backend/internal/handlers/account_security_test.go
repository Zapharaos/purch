package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/twofactor"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/Zapharaos/purch-backend/internal/secrets"
	"github.com/Zapharaos/purch-backend/internal/settings"
	"github.com/Zapharaos/purch-backend/internal/totp"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/spf13/viper"
)

const testPassword = "correct-horse"

// newTestDB points the auth repositories at PURCH_TEST_DB_DSN. Skips when it is not set.
func newTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("set PURCH_TEST_DB_DSN to run handler DB integration tests")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	viper.Set("auth.encryption_key", secrets.DevKey)
	t.Cleanup(users.ReplaceGlobals(users.NewPostgresRepository(db)))
	t.Cleanup(roles.ReplaceGlobals(roles.NewPostgresRepository(db)))
	t.Cleanup(permissions.ReplaceGlobals(permissions.NewPostgresRepository(db)))
	t.Cleanup(mcptokens.ReplaceGlobals(mcptokens.NewPostgresRepository(db)))
	t.Cleanup(twofactor.ReplaceGlobals(twofactor.NewPostgresRepository(db)))
	t.Cleanup(kvstore.ReplaceGlobals(kvstore.NewMemoryStore()))
	return db
}

// newTestUser creates an account holding the given permissions.
func newTestUser(t *testing.T, granted ...string) users.UserWithRoles {
	t.Helper()
	form := users.UserFormRegister{
		User:      users.User{Email: uuid.NewString() + "@test.local", FirstName: "Al", LastName: "Ice"},
		Passwords: users.Passwords{Password: testPassword},
	}
	id, err := users.R().Create(form)
	if err != nil {
		t.Fatal(err)
	}
	form.ID = id
	role := roles.RoleWithPermissions{}
	for _, value := range granted {
		role.Permissions = append(role.Permissions, permissions.Permission{Value: value})
	}
	return users.UserWithRoles{User: form.User, Roles: []roles.RoleWithPermissions{role}}
}

// call runs a handler as user, with the {id} route parameter.
func call(h http.HandlerFunc, user users.UserWithRoles, id, body string) *httptest.ResponseRecorder {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(context.Background(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, app.ContextKeyUser, user)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body)).WithContext(ctx))
	return rec
}

func wantAnswer(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status || !strings.Contains(rec.Body.String(), code) {
		t.Errorf("got %d %s, want %d %s", rec.Code, rec.Body.String(), status, code)
	}
}

func emailOf(t *testing.T, id uuid.UUID) string {
	t.Helper()
	u, _, err := users.R().Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return u.Email
}

func TestChangeEmailRequiresPasswordAndSecondFactor(t *testing.T) {
	newTestDB(t)
	user, other := newTestUser(t), newTestUser(t)
	target := uuid.NewString() + "@test.local"
	body := func(email, password, code string) string {
		return `{"email":"` + email + `","currentPassword":"` + password + `","code":"` + code + `"}`
	}

	wantAnswer(t, call(ChangeEmail, user, "", body("not an email", testPassword, "")), 400, "email-invalid")
	wantAnswer(t, call(ChangeEmail, user, "", body(target, "wrong", "")), 400, "current-password-invalid")
	wantAnswer(t, call(ChangeEmail, user, "", body(other.Email, testPassword, "")), 400, "email-already-exists")

	setup, err := twofactor.BeginSetup(user.ID, user.Email)
	if err != nil {
		t.Fatal(err)
	}
	previous, _ := totp.CodeAt(setup.Secret, time.Now().Add(-totp.Period))
	if _, err := twofactor.ConfirmSetup(context.Background(), user.ID, previous); err != nil {
		t.Fatal(err)
	}
	current, _ := totp.CodeAt(setup.Secret, time.Now())

	wantAnswer(t, call(ChangeEmail, user, "", body(target, testPassword, "")), 400, "two-factor-code-required")
	wantAnswer(t, call(ChangeEmail, user, "", body(target, testPassword, previous)), 400, "two-factor-code-invalid")
	if got := emailOf(t, user.ID); got != user.Email {
		t.Fatalf("email changed to %s without the checks", got)
	}
	wantAnswer(t, call(ChangeEmail, user, "", body(target, testPassword, current)), 204, "")
	if got := emailOf(t, user.ID); got != target {
		t.Errorf("email is %s, want %s", got, target)
	}
}

func TestPasswordGuessesAreLimited(t *testing.T) {
	newTestDB(t)
	user := newTestUser(t)
	wrong := `{"currentPassword":"wrong","password":"newpass12","confirmation":"newpass12"}`
	for range maxPasswordAttempts {
		wantAnswer(t, call(ChangePassword, user, "", wrong), 400, "current-password-invalid")
	}
	right := strings.Replace(wrong, "wrong", testPassword, 1)
	wantAnswer(t, call(ChangePassword, user, "", right), 429, "too-many-attempts")
}

// The other ways to write an email must not go around ChangeEmail.
func TestEmailCannotBeChangedElsewhere(t *testing.T) {
	newTestDB(t)
	user, admin := newTestUser(t), newTestUser(t, "admin.users.*")
	body := `{"firstName":"New","lastName":"Name","email":"hijack-` + uuid.NewString() + `@test.local"}`

	wantAnswer(t, call(UpdateUserSelf, user, "", body), 200, "New")
	wantAnswer(t, call(UpdateUser, user, user.ID.String(), body), 403, "")
	wantAnswer(t, call(UpdateUser, admin, admin.ID.String(), body), 400, "own-account-use-profile")
	wantAnswer(t, call(ResetUserPassword, admin, admin.ID.String(), `{"password":"newpass12"}`), 400, "own-account-use-profile")
	wantAnswer(t, call(DisableAdminUserTwoFactor, admin, admin.ID.String(), ""), 400, "own-account-use-profile")
	for _, u := range []users.UserWithRoles{user, admin} {
		if got := emailOf(t, u.ID); got != u.Email {
			t.Errorf("email changed to %s", got)
		}
	}
	wantAnswer(t, call(UpdateUser, admin, user.ID.String(), body), 200, "hijack-")
}

func TestAdminDisablesTwoFactor(t *testing.T) {
	newTestDB(t)
	user, admin := newTestUser(t), newTestUser(t, "admin.users.password")
	setup, _ := twofactor.BeginSetup(user.ID, user.Email)
	code, _ := totp.CodeAt(setup.Secret, time.Now())
	if _, err := twofactor.ConfirmSetup(context.Background(), user.ID, code); err != nil {
		t.Fatal(err)
	}

	wantAnswer(t, call(DisableAdminUserTwoFactor, user, user.ID.String(), ""), 403, "")
	wantAnswer(t, call(DisableAdminUserTwoFactor, admin, user.ID.String(), ""), 204, "")
	if on, _ := twofactor.Enabled(user.ID); on {
		t.Error("still enabled")
	}
	wantAnswer(t, call(DisableAdminUserTwoFactor, admin, user.ID.String(), ""), 409, "two-factor-not-enabled")
}

func TestTwoFactorNeedsAnEncryptionKey(t *testing.T) {
	newTestDB(t)
	user := newTestUser(t)
	viper.Set("app.env", "production")
	t.Cleanup(func() { viper.Set("app.env", "test") })
	wantAnswer(t, call(BeginTwoFactorSetup, user, "", `{"currentPassword":"`+testPassword+`"}`), 503, "encryption-key-missing")
}

func TestTwoFactorSetupRequiresThePassword(t *testing.T) {
	newTestDB(t)
	user, ssoUser := newTestUser(t), newTestUser(t)
	right := `{"currentPassword":"` + testPassword + `"}`

	wantAnswer(t, call(BeginTwoFactorSetup, user, "", `{}`), 400, "current-password-invalid")
	wantAnswer(t, call(BeginTwoFactorSetup, user, "", `{"currentPassword":"wrong"}`), 400, "current-password-invalid")
	wantAnswer(t, call(ConfirmTwoFactorSetup, user, "", `{"code":"123456"}`), 409, "two-factor-not-enabled")
	wantAnswer(t, call(BeginTwoFactorSetup, user, "", right), 200, "otpauthUri")

	if err := users.R().LinkIdentity(ssoUser.ID, "idp", uuid.NewString(), ssoUser.Email, false); err != nil {
		t.Fatal(err)
	}
	wantAnswer(t, call(BeginTwoFactorSetup, ssoUser, "", `{}`), 200, "otpauthUri")
}

func TestSettingsPermissionsAndSignup(t *testing.T) {
	db := newTestDB(t)
	settings.ReplaceGlobals(settings.NewPostgresRepository(db))
	db.MustExec(`DELETE FROM app_settings`)
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM app_settings`) })
	viper.Set("auth.registration.enabled", true)
	user, reader, admin := newTestUser(t), newTestUser(t, "admin.settings.read"), newTestUser(t, "admin.settings.update")
	super := newTestUser(t, "*")

	wantAnswer(t, call(GetSSOSettings, user, "", ""), 403, "")
	wantAnswer(t, call(GetSSOSettings, reader, "", ""), 200, "clientSecretSet")
	wantAnswer(t, call(UpdateSSOSettings, reader, "", "{}"), 403, "")
	wantAnswer(t, call(UpdateSignupSettings, reader, "", `{"enabled":false}`), 403, "")
	wantAnswer(t, call(UpdateSSOSettings, admin, "", "{}"), 403, "insufficient-privileges")
	wantAnswer(t, call(UpdateSSOSettings, super, "", `{"roleMapping":["a:no-such-role"]}`), 400, "sso-role-unknown")
	wantAnswer(t, call(UpdateSSOSettings, super, "", `{"roleMapping":["malformed"]}`), 400, "sso-role-mapping-invalid")

	register := func() *httptest.ResponseRecorder {
		return call(RegisterUser, users.UserWithRoles{}, "", `{"email":"`+uuid.NewString()+`@test.local","firstName":"A","lastName":"B","password":"correct-horse","confirmation":"correct-horse"}`)
	}
	wantConfig := func(enabled, locked bool) {
		t.Helper()
		wantAnswer(t, call(GetAuthConfig, user, "", ""), 200, fmt.Sprintf(`{"signupEnabled":%t,"signupLocked":%t,"providers":[]}`, enabled, locked))
	}
	wantConfig(true, false)
	wantAnswer(t, register(), 201, "")
	wantAnswer(t, call(UpdateSignupSettings, admin, "", `{}`), 400, "")
	wantAnswer(t, call(UpdateSignupSettings, admin, "", `{"enabled":false}`), 204, "")
	wantConfig(false, false)
	wantAnswer(t, register(), 403, "signup-closed")
	wantAnswer(t, call(UpdateSignupSettings, admin, "", `{"enabled":true}`), 204, "")
	wantConfig(true, false)

	viper.Set("auth.registration.enabled", false) // wins over the choice of the administrators
	wantConfig(false, true)
	wantAnswer(t, register(), 403, "signup-closed")
	wantAnswer(t, call(UpdateSignupSettings, admin, "", `{"enabled":true}`), 409, "signup-locked-by-config")
}

func TestRegisterRefusesAnEmailTakenInAnotherCase(t *testing.T) {
	settings.ReplaceGlobals(settings.NewPostgresRepository(newTestDB(t)))
	viper.Set("auth.registration.enabled", true)
	taken := newTestUser(t)
	body := `{"email":"` + strings.ToUpper(taken.Email) + `","firstName":"A","lastName":"B","password":"correct-horse","confirmation":"correct-horse"}`
	wantAnswer(t, call(RegisterUser, users.UserWithRoles{}, "", body), 400, "email-already-exists")
}
