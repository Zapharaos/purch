package auth

import (
	"net/url"
	"strings"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/sso"
)

func TestNamesFromClaims(t *testing.T) {
	cases := []struct {
		name                string
		claims              sso.Claims
		wantFirst, wantLast string
	}{
		{"given+family", sso.Claims{GivenName: "Jane", FamilyName: "Doe", Email: "jane@x.com"}, "Jane", "Doe"},
		{"full name two parts", sso.Claims{Name: "Jane Doe", Email: "jane@x.com"}, "Jane", "Doe"},
		{"full name three parts", sso.Claims{Name: "Jane Van Doe", Email: "jane@x.com"}, "Jane", "Van Doe"},
		{"full name single", sso.Claims{Name: "Jane", Email: "jane@x.com"}, "Jane", ""},
		{"email fallback", sso.Claims{Email: "jane@x.com"}, "jane", ""},
		{"blank name", sso.Claims{Name: " ", Email: "jane@x.com"}, "jane", ""},
		{"given only", sso.Claims{GivenName: "Jane", Email: "jane@x.com"}, "Jane", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			first, last := namesFromClaims(c.claims)
			if first != c.wantFirst || last != c.wantLast {
				t.Fatalf("got (%q,%q), want (%q,%q)", first, last, c.wantFirst, c.wantLast)
			}
			if first == "" {
				t.Fatal("first name must never be empty (users.first_name is NOT NULL)")
			}
		})
	}
}

func TestAppendParam(t *testing.T) {
	got := appendParam("http://app.example.com/auth/callback", "code", "abc123")
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("result not a valid URL: %v", err)
	}
	if u.Query().Get("code") != "abc123" {
		t.Fatalf("expected code=abc123, got %q", u.Query().Get("code"))
	}

	// Existing query params are preserved.
	got = appendParam("http://app.example.com/auth/callback?next=%2Fhome", "code", "abc123")
	u, _ = url.Parse(got)
	if u.Query().Get("code") != "abc123" || u.Query().Get("next") != "/home" {
		t.Fatalf("expected code and next preserved, got %q", got)
	}
	if !strings.HasPrefix(got, "http://app.example.com/auth/callback?") {
		t.Fatalf("unexpected base: %q", got)
	}
}
