package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/google/uuid"
	"github.com/spf13/viper"
)

func newTestAuth(t *testing.T) *Auth {
	t.Helper()
	viper.Set("auth.jwt_signing_key", "test-signing-key-that-is-long-enough-32+")
	viper.Set("app.env", "test")
	return NewAuth(CheckHeader)
}

func TestGenerateAndValidateToken(t *testing.T) {
	a := newTestAuth(t)
	id := uuid.New()

	tok, err := a.GenerateToken(users.User{ID: id}, time.Now())
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	if tok.Token == "" {
		t.Fatal("expected a non-empty token")
	}

	claims, err := a.ValidateToken(tok.Token)
	if err != nil {
		t.Fatalf("ValidateToken: %v", err)
	}
	if claims["id"] != id.String() {
		t.Fatalf("expected id=%s in claims, got %v", id, claims["id"])
	}
	if _, ok := claims["jti"]; !ok {
		t.Fatal("expected a jti claim")
	}
}

func TestValidateTokenRejectsTampered(t *testing.T) {
	a := newTestAuth(t)
	tok, _ := a.GenerateToken(users.User{ID: uuid.New()}, time.Now())

	if _, err := a.ValidateToken(tok.Token + "tampered"); err == nil {
		t.Fatal("expected tampered token to be rejected")
	}
	if _, err := a.ValidateToken("not.a.jwt"); err == nil {
		t.Fatal("expected garbage token to be rejected")
	}

	// A token signed with a different key must be rejected.
	other := &Auth{signingKey: []byte("a-completely-different-signing-key-32+"), checks: CheckHeader}
	if _, err := a.ValidateToken(mustToken(t, other)); err == nil {
		t.Fatal("expected token signed with another key to be rejected")
	}
}

func mustToken(t *testing.T, a *Auth) string {
	t.Helper()
	tok, err := a.GenerateToken(users.User{ID: uuid.New()}, time.Now())
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	return tok.Token
}

func TestMiddlewareRejectsUnauthenticated(t *testing.T) {
	a := newTestAuth(t)
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })
	h := a.Middleware(next)

	cases := []struct {
		name   string
		header string
	}{
		{"no header", ""},
		{"garbage token", "Bearer not.a.jwt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			called = false
			req := httptest.NewRequest(http.MethodGet, "/user/me", nil)
			if c.header != "" {
				req.Header.Set("Authorization", c.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("expected 401, got %d", rec.Code)
			}
			if called {
				t.Fatal("next handler must not be called for an unauthenticated request")
			}
		})
	}
}

// stubUsers answers every lookup with err, or "not found" without one.
type stubUsers struct {
	users.Repository
	err error
}

// The middleware of an earlier test may still be recording its activity.
func (stubUsers) UpdateLastActivity(uuid.UUID) error { return nil }
func (stubUsers) TouchUserSession(uuid.UUID) error   { return nil }

func (s stubUsers) Get(uuid.UUID) (users.User, bool, error) { return users.User{}, false, s.err }

func (s stubUsers) IsSessionRevoked(uuid.UUID) (bool, error) { return false, s.err }

func (s stubUsers) Authenticate(string, users.Password) (users.User, bool, error) {
	return users.User{}, false, s.err
}

func TestDatabaseDownIsNotUnauthorized(t *testing.T) {
	a := newTestAuth(t)
	setupMiniredis(t)
	down := errors.New("connection refused")

	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"unknown user":  {nil, http.StatusUnauthorized},
		"database down": {down, http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(users.ReplaceGlobals(stubUsers{err: tc.err}))
			req := httptest.NewRequest(http.MethodGet, "/user/me", nil)
			req.Header.Set("Authorization", "Bearer "+mustToken(t, a))
			rec := httptest.NewRecorder()
			a.Middleware(http.NotFoundHandler()).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}

	t.Run("login", func(t *testing.T) {
		t.Cleanup(users.ReplaceGlobals(stubUsers{err: down}))
		rec := httptest.NewRecorder()
		a.GetToken(rec, httptest.NewRequest(http.MethodPost, "/auth/token", strings.NewReader(`{"email":"a@b.c","password":"x"}`)))
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rec.Code)
		}
	})
}
