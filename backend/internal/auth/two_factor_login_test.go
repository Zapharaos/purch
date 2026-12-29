package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/auth/twofactor"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/Zapharaos/purch-backend/internal/secrets"
	"github.com/Zapharaos/purch-backend/internal/totp"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/spf13/viper"
)

const testPassword = "correct-horse"

// newTestDB points the auth repositories at PURCH_TEST_DB_DSN. Skips when it is not set.
func newTestDB(t *testing.T) (*Auth, *sqlx.DB) {
	t.Helper()
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("set PURCH_TEST_DB_DSN to run auth DB integration tests")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	a := newTestAuth(t)
	viper.Set("auth.encryption_key", secrets.DevKey)
	// Not restored: the login goroutines may outlive the test.
	users.ReplaceGlobals(users.NewPostgresRepository(db))
	roles.ReplaceGlobals(roles.NewPostgresRepository(db))
	events.ReplaceGlobals(events.NewPostgresRepository(db))
	mcptokens.ReplaceGlobals(mcptokens.NewPostgresRepository(db))
	twofactor.ReplaceGlobals(twofactor.NewPostgresRepository(db))
	kvstore.ReplaceGlobals(kvstore.NewMemoryStore())
	return a, db
}

type testUser struct {
	users.User
	secret   string
	recovery []string
}

func (u testUser) code(t *testing.T, periods int) string {
	t.Helper()
	code, err := totp.CodeAt(u.secret, time.Now().Add(time.Duration(periods)*totp.Period))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// newTwoFactorUser enables two-factor authentication with the previous code, so that the
// current one and the next one are still usable.
func newTwoFactorUser(t *testing.T) testUser {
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
	u := testUser{User: form.User}
	setup, err := twofactor.BeginSetup(id, u.Email)
	if err != nil {
		t.Fatal(err)
	}
	u.secret = setup.Secret
	if on, _ := twofactor.Enabled(id); on {
		t.Fatal("enabled before the confirmation")
	}
	if u.recovery, err = twofactor.ConfirmSetup(context.Background(), id, u.code(t, -1)); err != nil {
		t.Fatal(err)
	}
	return u
}

func post(t *testing.T, h http.HandlerFunc, body any) (int, JwtToken, string) {
	t.Helper()
	data, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(data))))
	var token JwtToken
	_ = json.Unmarshal(rec.Body.Bytes(), &token)
	return rec.Code, token, rec.Body.String()
}

func passwordStep(t *testing.T, a *Auth, u testUser) JwtToken {
	t.Helper()
	status, answer, body := post(t, a.GetToken, map[string]string{"email": u.Email, "password": testPassword})
	if status != http.StatusOK || !answer.TwoFactorRequired || answer.ChallengeToken == "" || answer.Token != "" {
		t.Fatalf("password step: %d %s", status, body)
	}
	return answer
}

func codeStep(t *testing.T, a *Auth, challenge, code string) (int, JwtToken, string) {
	t.Helper()
	return post(t, a.GetTokenTwoFactor, twoFactorTokenRequest{ChallengeToken: challenge, Code: code})
}

func TestPasswordAloneOpensNothing(t *testing.T) {
	a, db := newTestDB(t)
	u := newTwoFactorUser(t)

	post(t, a.GetToken, map[string]string{"email": u.Email, "password": "wrong"})
	failures := failedLoginKeyPrefix + hashKey(u.Email)
	waitFor(t, func() bool { n, _, _ := kvstore.R().Get(context.Background(), failures); return n == "1" })

	challenge := passwordStep(t, a, u).ChallengeToken
	time.Sleep(100 * time.Millisecond) // what must not happen would be asynchronous
	if n := count(t, db, `SELECT COUNT(*) FROM user_sessions WHERE user_id = $1`, u.ID); n != 0 {
		t.Error("session recorded before the second step")
	}
	if n := count(t, db, `SELECT COUNT(*) FROM auth_events WHERE user_id = $1 AND event_type = 'login_success'`, u.ID); n != 0 {
		t.Error("login_success recorded before the second step")
	}
	if n, _, _ := kvstore.R().Get(context.Background(), failures); n != "1" {
		t.Error("failure counter reset before the second step")
	}

	code := u.code(t, 0) // kept: 30 seconds later, u.code returns another one
	status, answer, body := codeStep(t, a, challenge, code)
	if status != http.StatusOK || answer.Token == "" {
		t.Fatalf("code step: %d %s", status, body)
	}
	waitFor(t, func() bool {
		return count(t, db, `SELECT COUNT(*) FROM user_sessions WHERE user_id = $1`, u.ID) == 1
	})

	// The challenge is spent, and so is the code on a new one.
	if status, _, _ := codeStep(t, a, challenge, u.code(t, 1)); status != http.StatusUnauthorized {
		t.Errorf("challenge reused: %d", status)
	}
	if status, _, _ := codeStep(t, a, passwordStep(t, a, u).ChallengeToken, code); status != http.StatusBadRequest {
		t.Errorf("code replayed: %d", status)
	}
}

func TestRecoveryCodeIsSingleUse(t *testing.T) {
	a, _ := newTestDB(t)
	u := newTwoFactorUser(t)

	typed := strings.ToUpper(u.recovery[0])
	if status, answer, body := codeStep(t, a, passwordStep(t, a, u).ChallengeToken, typed); status != http.StatusOK || answer.Token == "" {
		t.Fatalf("recovery code refused: %d %s", status, body)
	}
	if status, _, _ := codeStep(t, a, passwordStep(t, a, u).ChallengeToken, typed); status != http.StatusBadRequest {
		t.Errorf("recovery code reused: %d", status)
	}
	if status, _ := twofactor.GetStatus(u.ID); status.RecoveryCodesRemaining != totp.RecoveryCodeCount-1 {
		t.Errorf("%d codes remaining", status.RecoveryCodesRemaining)
	}
}

func TestChallengeAttemptsAreLimited(t *testing.T) {
	a, _ := newTestDB(t)
	u := newTwoFactorUser(t)
	challenge := passwordStep(t, a, u).ChallengeToken

	for range challengeMaxAttempts {
		if status, _, _ := codeStep(t, a, challenge, "aaaaaa"); status != http.StatusBadRequest {
			t.Fatalf("wrong code: %d", status)
		}
	}
	if status, _, _ := codeStep(t, a, challenge, u.code(t, 0)); status != http.StatusUnauthorized {
		t.Errorf("attempt over the limit accepted: %d", status)
	}
	// The failures also lock the login, like wrong passwords.
	waitFor(t, func() bool {
		status, _, _ := post(t, a.GetToken, map[string]string{"email": u.Email, "password": testPassword})
		return status == http.StatusTooManyRequests
	})
}

func TestUserAttemptsAreLimitedAcrossChallenges(t *testing.T) {
	a, _ := newTestDB(t)
	u := newTwoFactorUser(t)
	ctx := context.Background()

	var status int
	for range 11 {
		answer, _, err := newLoginChallenge(ctx, u.ID, time.Now(), nil)
		if err != nil {
			t.Fatal(err)
		}
		status, _, _ = codeStep(t, a, answer.ChallengeToken, "aaaaaa")
	}
	if status != http.StatusTooManyRequests {
		t.Errorf("11th wrong code: %d", status)
	}
	if err := twofactor.Verify(ctx, u.ID, u.code(t, 0), true); !errors.Is(err, twofactor.ErrTooManyAttempts) {
		t.Errorf("valid code over the limit: %v", err)
	}
}

func TestChallengeDiesWithThePasswordChange(t *testing.T) {
	a, _ := newTestDB(t)
	u := newTwoFactorUser(t)
	data, _ := json.Marshal(loginChallenge{UserID: u.ID, IssuedAt: time.Now().Add(-time.Minute)})
	_ = kvstore.R().Set(context.Background(), challengePrefix+hashKey("old"), string(data), challengeTTL)
	_ = InvalidateUserTokens(context.Background(), u.ID.String())
	if status, _, _ := codeStep(t, a, "old", u.code(t, 0)); status != http.StatusUnauthorized {
		t.Errorf("challenge outlived the password change: %d", status)
	}
}

// An identity provider sharing the email of an account must not be a way around its second factor.
func TestSSOLinkRequiresTheSecondFactor(t *testing.T) {
	a, _ := newTestDB(t)
	u := newTwoFactorUser(t)
	claims := sso.Claims{Subject: uuid.NewString(), Email: u.Email, EmailVerified: true}

	user, linked, err := a.resolveSSOUser(&sso.Provider{Identity: "idp"}, claims)
	if err != nil || linked || user.ID != u.ID {
		t.Fatalf("user=%v linked=%v err=%v", user.ID, linked, err)
	}
	answer, required, err := newLoginChallenge(context.Background(), u.ID, time.Now(), &ssoGrant{Provider: "idp", Subject: claims.Subject, Email: u.Email})
	if err != nil || !required || answer.Token != "" {
		t.Fatalf("answer=%+v required=%v err=%v", answer, required, err)
	}
	if isSSO, _ := users.R().IsSSO(u.ID); isSSO {
		t.Fatal("linked before the second factor")
	}
	if status, answer, body := codeStep(t, a, answer.ChallengeToken, u.code(t, 0)); status != http.StatusOK || answer.Token == "" {
		t.Fatalf("code step: %d %s", status, body)
	}
	if _, linked, _ := a.resolveSSOUser(&sso.Provider{Identity: "idp"}, claims); !linked {
		t.Error("not linked after the second factor")
	}
	if status, _, _ := post(t, a.GetToken, map[string]string{"email": u.Email, "password": testPassword}); status != http.StatusUnauthorized {
		t.Errorf("the password still works once linked: %d, want 401", status)
	}
}

func TestSecretIsEncryptedAndSetupCannotReplaceIt(t *testing.T) {
	_, db := newTestDB(t)
	u := newTwoFactorUser(t)
	if n := count(t, db, `SELECT COUNT(*) FROM user_two_factor WHERE user_id = $1 AND position($2::bytea in secret) > 0`, u.ID, []byte(u.secret)); n != 0 {
		t.Error("secret stored in clear")
	}
	if n := count(t, db, `SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = $1 AND code_hash LIKE $2`, u.ID, totp.NormalizeRecoveryCode(u.recovery[0])+"%"); n != 0 {
		t.Error("recovery code stored in clear")
	}
	if _, err := twofactor.BeginSetup(u.ID, u.Email); !errors.Is(err, twofactor.ErrAlreadyEnabled) {
		t.Errorf("setup over an enabled configuration: %v", err)
	}
}

func count(t *testing.T, db *sqlx.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Get(&n, query, args...); err != nil {
		t.Fatal(err)
	}
	return n
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 100 {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

func TestLoginFromAnotherCountryIsSuspicious(t *testing.T) {
	a, db := newTestDB(t)
	u := newTwoFactorUser(t)
	t.Cleanup(func() { viper.Set("geoip.dev_country", "") })
	for i, want := range []string{"login_success", "login_success", "login_suspicious"} {
		viper.Set("geoip.dev_country", []string{"FR", "FR", "BR"}[i])
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.RemoteAddr = "127.0.0.1:1"
		if _, err := a.CompleteLogin(req, u.User, time.Now()); err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return count(t, db, `SELECT COUNT(*) FROM auth_events WHERE user_id = $1`, u.ID) == i+1 })
		if n := count(t, db, `SELECT COUNT(*) FROM auth_events WHERE user_id = $1 AND event_type = $2`, u.ID, want); n == 0 {
			t.Errorf("login %d: no %s", i+1, want)
		}
	}
}
