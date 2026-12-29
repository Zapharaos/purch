package auth

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestBlockedUsersCannotLogIn(t *testing.T) {
	a, db, idp := newSSOTest(t)
	if err := sso.SaveSettings(idp.settings(), panelSecret); err != nil {
		t.Fatal(err)
	}
	const blocked = "account-blocked"
	block := func(id uuid.UUID) {
		t.Helper()
		if err := users.R().SetBlocked(id, true); err != nil {
			t.Fatal(err)
		}
	}
	password, twoFactor := newPasswordUser(t), newTwoFactorUser(t)

	block(password.ID)
	status, _, body := post(t, a.GetToken, map[string]string{"email": password.Email, "password": testPassword})
	if status != http.StatusForbidden || !strings.Contains(body, blocked) {
		t.Errorf("password: %d %s", status, body)
	}
	// Without the password, nothing tells that the account is blocked.
	if status, _, body = post(t, a.GetToken, map[string]string{"email": password.Email, "password": "wrong"}); status != http.StatusUnauthorized {
		t.Errorf("wrong password: %d %s", status, body)
	}

	// Blocked between the password and the code.
	challenge := passwordStep(t, a, twoFactor).ChallengeToken
	block(twoFactor.ID)
	if status, _, body = codeStep(t, a, challenge, twoFactor.code(t, 0)); status != http.StatusForbidden || !strings.Contains(body, blocked) {
		t.Errorf("code: %d %s", status, body)
	}

	claims := jwt.MapClaims{"sub": uuid.NewString(), "email": password.Email}
	if got := idp.login(t, a, claims).Get("error"); got != blocked {
		t.Errorf("SSO: %q", got)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM auth_identities WHERE user_id = $1`, password.ID); n != 0 {
		t.Error("a refused login linked the account")
	}
}
