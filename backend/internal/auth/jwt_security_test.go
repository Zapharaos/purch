package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// TestValidateToken_RejectsAlgNone ensures a token with "alg": "none" is rejected.
// Accepting it would let anyone forge unsigned tokens.
func TestValidateToken_RejectsAlgNone(t *testing.T) {
	a := newTestAuth(t)
	claims := jwt.MapClaims{
		"id":  uuid.NewString(),
		"exp": jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	s, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none: %v", err)
	}
	if _, err := a.ValidateToken(s); err == nil {
		t.Fatal("alg:none token must be rejected")
	}
}

// TestValidateToken_RejectsAsymmetric ensures a token signed with an asymmetric
// algorithm (RS256) is rejected — the HMAC-only guard is the defense against
// algorithm-confusion attacks.
func TestValidateToken_RejectsAsymmetric(t *testing.T) {
	a := newTestAuth(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa keygen: %v", err)
	}
	claims := jwt.MapClaims{
		"id":  uuid.NewString(),
		"exp": jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign rs256: %v", err)
	}
	if _, err := a.ValidateToken(s); err == nil {
		t.Fatal("RS256 token must be rejected (algorithm confusion defense)")
	}
}

// TestValidateToken_RejectsExpired ensures an expired token is rejected.
func TestValidateToken_RejectsExpired(t *testing.T) {
	a := newTestAuth(t)
	claims := jwt.MapClaims{
		"id":  uuid.NewString(),
		"iat": jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
		"exp": jwt.NewNumericDate(time.Now().Add(-time.Hour)),
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.signingKey)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := a.ValidateToken(s); err == nil {
		t.Fatal("expired token must be rejected")
	}
}

// TestValidateToken_RejectsNotYetValid ensures a token whose nbf is in the future
// is rejected.
func TestValidateToken_RejectsNotYetValid(t *testing.T) {
	a := newTestAuth(t)
	claims := jwt.MapClaims{
		"id":  uuid.NewString(),
		"nbf": jwt.NewNumericDate(time.Now().Add(time.Hour)),
		"exp": jwt.NewNumericDate(time.Now().Add(2 * time.Hour)),
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.signingKey)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := a.ValidateToken(s); err == nil {
		t.Fatal("not-yet-valid (nbf in future) token must be rejected")
	}
}

// TestGenerateToken_ExpiryWindow ensures issued tokens carry a bounded (~12h)
// expiry and a jti, and are accepted by ValidateToken.
func TestGenerateToken_ExpiryWindow(t *testing.T) {
	a := newTestAuth(t)
	tok, err := a.GenerateToken(users.User{ID: uuid.New()}, time.Now())
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	claims, err := a.ValidateToken(tok.Token)
	if err != nil {
		t.Fatalf("ValidateToken: %v", err)
	}

	expF, ok := claims["exp"].(float64)
	if !ok {
		t.Fatal("missing exp claim")
	}
	exp, now := int64(expF), time.Now().Unix()
	if exp <= now {
		t.Fatal("exp must be in the future")
	}
	if exp > now+13*3600 {
		t.Fatalf("exp too far in the future: %d seconds ahead", exp-now)
	}

	if jti, _ := claims["jti"].(string); jti == "" {
		t.Fatal("missing jti claim")
	} else if _, err := uuid.Parse(jti); err != nil {
		t.Fatalf("jti is not a valid uuid: %v", err)
	}
}

// TestGenerateToken_UniqueJTI ensures every issued token gets a distinct session
// id, so sessions can be revoked individually.
func TestGenerateToken_UniqueJTI(t *testing.T) {
	a := newTestAuth(t)
	t1, _ := a.GenerateToken(users.User{ID: uuid.New()}, time.Now())
	t2, _ := a.GenerateToken(users.User{ID: uuid.New()}, time.Now())
	c1, _ := a.ValidateToken(t1.Token)
	c2, _ := a.ValidateToken(t2.Token)
	if c1["jti"] == c2["jti"] {
		t.Fatal("jti must be unique per issued token")
	}
}
