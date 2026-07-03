package auth

import (
	"context"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/database"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// setupMiniredis starts an in-memory Redis and injects it as the global client
// so the token-invalidation / session-revocation helpers can be exercised.
func setupMiniredis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	database.DB().SetRedis(database.RedisDB{Client: redis.NewClient(&redis.Options{Addr: mr.Addr()})})
	return mr
}

// TestTokenInvalidation verifies the bulk invalidation used after a password
// change: tokens issued before the invalidation timestamp are rejected, later
// ones are accepted, and the invalidation is scoped per user.
func TestTokenInvalidation(t *testing.T) {
	setupMiniredis(t)
	ctx := context.Background()
	userID := "11111111-1111-1111-1111-111111111111"

	if isTokenInvalidated(ctx, userID, time.Now().Unix()) {
		t.Fatal("token must not be invalidated before InvalidateUserTokens")
	}

	if err := InvalidateUserTokens(ctx, userID); err != nil {
		t.Fatalf("InvalidateUserTokens: %v", err)
	}

	if !isTokenInvalidated(ctx, userID, time.Now().Add(-time.Hour).Unix()) {
		t.Fatal("token issued before invalidation must be rejected")
	}
	if isTokenInvalidated(ctx, userID, time.Now().Add(time.Hour).Unix()) {
		t.Fatal("token issued after invalidation must remain valid")
	}
	if isTokenInvalidated(ctx, "22222222-2222-2222-2222-222222222222", time.Now().Add(-time.Hour).Unix()) {
		t.Fatal("invalidation must be scoped per user")
	}
}

// TestSessionRevocation verifies per-JTI revocation (e.g. logout / admin revoke).
func TestSessionRevocation(t *testing.T) {
	setupMiniredis(t)
	ctx := context.Background()
	jti := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"

	if isSessionRevoked(ctx, jti) {
		t.Fatal("session must not be revoked initially")
	}

	RevokeSessionInRedis(ctx, jti, time.Hour)
	if !isSessionRevoked(ctx, jti) {
		t.Fatal("session must be revoked after RevokeSessionInRedis")
	}

	if isSessionRevoked(ctx, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb") {
		t.Fatal("revocation must be scoped per jti")
	}

	// A non-positive TTL is a no-op (avoids storing an immediately-stale key).
	other := "cccccccc-cccc-cccc-cccc-cccccccccccc"
	RevokeSessionInRedis(ctx, other, 0)
	if isSessionRevoked(ctx, other) {
		t.Fatal("zero-ttl revocation must be a no-op")
	}
}
