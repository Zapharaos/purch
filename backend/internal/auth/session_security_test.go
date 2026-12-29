package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/google/uuid"
	"github.com/spf13/viper"
)

func newPasswordUser(t *testing.T) users.User {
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
	return form.User
}

func TestSignOutEverywhereOutlivesARestart(t *testing.T) {
	a, db := newTestDB(t)
	permissions.ReplaceGlobals(permissions.NewPostgresRepository(db))
	u := newPasswordUser(t)
	_, token, _ := post(t, a.GetToken, map[string]string{"email": u.Email, "password": testPassword})
	waitFor(t, func() bool {
		return count(t, db, `SELECT COUNT(*) FROM user_sessions WHERE user_id = $1`, u.ID) == 1
	})
	if err := mcptokens.R().Create(mcptokens.MCPToken{ID: uuid.New(), UserID: u.ID, Name: "t", TokenHash: uuid.NewString(), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	status := func() int {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token.Token)
		rec := httptest.NewRecorder()
		a.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
		return rec.Code
	}
	if got := status(); got != http.StatusOK {
		t.Fatalf("before: %d", got)
	}

	if err := SignOutEverywhere(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	kvstore.ReplaceGlobals(kvstore.NewMemoryStore()) // the restart
	if got := status(); got != http.StatusUnauthorized {
		t.Errorf("after: %d, want 401", got)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM mcp_tokens WHERE user_id = $1 AND revoked_at IS NULL`, u.ID); n != 0 {
		t.Error("MCP token kept")
	}
}

// Someone who types wrong passwords for an account must not lock its owner out.
func TestFailuresLockTheirAddressFirst(t *testing.T) {
	a, _ := newTestDB(t)
	viper.Set("security.soft_lock.account_failed_attempts", 12)
	t.Cleanup(func() { viper.Set("security.soft_lock.account_failed_attempts", nil) })
	for name, u := range map[string]string{"account": newPasswordUser(t).Email, "no account": uuid.NewString() + "@test.local"} {
		login := func(ip, password string) int {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"email":"`+u+`","password":"`+password+`"}`))
			req.RemoteAddr = ip + ":1"
			rec := httptest.NewRecorder()
			a.GetToken(rec, req)
			return rec.Code
		}
		failures := func() string {
			n, _, _ := kvstore.R().Get(context.Background(), failedLoginKeyPrefix+hashKey(u))
			return n
		}
		for range 5 {
			login("203.0.113.1", "wrong")
		}
		waitFor(t, func() bool { return failures() == "5" })
		if got := login("203.0.113.1", testPassword); got != http.StatusTooManyRequests {
			t.Errorf("%s, same address: %d, want 429", name, got)
		}
		if got := login("203.0.113.2", "wrong"); got != http.StatusUnauthorized {
			t.Errorf("%s, other address: %d, want 401", name, got)
		}
		for i := range 6 {
			login("203.0.113."+strconv.Itoa(10+i), "wrong")
		}
		waitFor(t, func() bool { return login("203.0.113.98", "wrong") == http.StatusTooManyRequests })
		if got := login("203.0.113.99", testPassword); got != http.StatusTooManyRequests {
			t.Errorf("%s, new address after many failures: %d, want 429", name, got)
		}
	}
}

// The login must answer the same with an email that has an account, only an SSO one, or none.
func TestLoginDoesNotTellWhichEmailsExist(t *testing.T) {
	a, _ := newTestDB(t)
	sso := newPasswordUser(t)
	if err := users.R().LinkIdentity(sso.ID, "idp", uuid.NewString(), sso.Email, true); err != nil {
		t.Fatal(err)
	}
	for name, email := range map[string]string{
		"account": newPasswordUser(t).Email, "SSO account": sso.Email, "no account": uuid.NewString() + "@test.local",
	} {
		login := func() int {
			status, _, _ := post(t, a.GetToken, map[string]string{"email": email, "password": "wrong"})
			return status
		}
		for i := range 5 {
			if got := login(); got != http.StatusUnauthorized {
				t.Fatalf("%s, try %d: %d, want 401", name, i+1, got)
			}
		}
		waitFor(t, func() bool { return login() == http.StatusTooManyRequests })
	}
}

func TestTheCaseOfTheEmailDoesNotMatterAtLogin(t *testing.T) {
	a, _ := newTestDB(t)
	u := newPasswordUser(t)
	upper := strings.ToUpper(u.Email)
	if status, _, _ := post(t, a.GetToken, map[string]string{"email": upper, "password": testPassword}); status != http.StatusOK {
		t.Errorf("other case: %d, want 200", status)
	}

	for name, spellings := range map[string][2]string{
		"account": {newPasswordUser(t).Email, ""}, "no account": {uuid.NewString() + "@test.local", ""},
	} {
		spellings[1] = strings.ToUpper(spellings[0])
		login := func(i int) int {
			status, _, _ := post(t, a.GetToken, map[string]string{"email": spellings[i%2], "password": "wrong"})
			return status
		}
		for i := range 5 {
			if got := login(i); got != http.StatusUnauthorized {
				t.Fatalf("%s, try %d: %d, want 401", name, i+1, got)
			}
		}
		// The count is asynchronous: wait without trying again, which would count too.
		waitFor(t, func() bool {
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			return loginLocked(req, spellings[0]) && loginLocked(req, spellings[1])
		})
	}
}

// raceRepository runs something between the check of a password and the answer of the login.
type raceRepository struct {
	users.Repository
	during func()
}

func (r raceRepository) Authenticate(email string, password users.Password) (users.User, bool, error) {
	u, ok, err := r.Repository.Authenticate(email, password)
	time.Sleep(5 * time.Millisecond)
	r.during()
	return u, ok, err
}

// A login that checked the old password must not outlive a sign-out that ran meanwhile, even
// within the same second.
func TestSignOutEverywhereStopsTheLoginsInProgress(t *testing.T) {
	a, db := newTestDB(t)
	permissions.ReplaceGlobals(permissions.NewPostgresRepository(db))
	repository := users.R()
	defer users.ReplaceGlobals(repository)
	password, twoFactor := newPasswordUser(t), newTwoFactorUser(t)
	login := func(u users.User) JwtToken {
		users.ReplaceGlobals(raceRepository{repository, func() {
			if err := SignOutEverywhere(context.Background(), u.ID); err != nil {
				t.Error(err)
			}
		}})
		defer users.ReplaceGlobals(repository)
		status, token, body := post(t, a.GetToken, map[string]string{"email": u.Email, "password": testPassword})
		if status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		return token
	}
	use := func(token string) int {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		a.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
		return rec.Code
	}
	if got := use(login(password).Token); got != http.StatusUnauthorized {
		t.Errorf("password: %d, want 401", got)
	}
	if status, _, _ := codeStep(t, a, login(twoFactor.User).ChallengeToken, twoFactor.code(t, 0)); status != http.StatusUnauthorized {
		t.Errorf("second factor: %d, want 401", status)
	}
	// The next login is not concerned.
	_, token, _ := post(t, a.GetToken, map[string]string{"email": password.Email, "password": testPassword})
	if got := use(token.Token); got != http.StatusOK {
		t.Errorf("next login: %d, want 200", got)
	}
}
