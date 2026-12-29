package auth

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// setupMiniredis starts an in-memory Redis and points the global kvstore at a
// Redis-backed store over it, so the token-invalidation / session-revocation
// helpers are exercised through the real Redis backend.
func setupMiniredis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(kvstore.ReplaceGlobals(kvstore.NewRedisStore(func() *redis.Client { return client })))
	return mr
}

// TestTokenInvalidation verifies the bulk invalidation used after a password
// change: tokens issued before the invalidation timestamp are rejected, later
// ones are accepted, and the invalidation is scoped per user.
func TestTokenInvalidation(t *testing.T) {
	setupMiniredis(t)
	ctx := context.Background()
	userID := "11111111-1111-1111-1111-111111111111"

	if isTokenInvalidated(ctx, userID, time.Now()) {
		t.Fatal("token must not be invalidated before InvalidateUserTokens")
	}

	if err := InvalidateUserTokens(ctx, userID); err != nil {
		t.Fatalf("InvalidateUserTokens: %v", err)
	}

	if !isTokenInvalidated(ctx, userID, time.Now().Add(-time.Hour)) {
		t.Fatal("token issued before invalidation must be rejected")
	}
	if isTokenInvalidated(ctx, userID, time.Now().Add(time.Hour)) {
		t.Fatal("token issued after invalidation must remain valid")
	}
	if isTokenInvalidated(ctx, "22222222-2222-2222-2222-222222222222", time.Now().Add(-time.Hour)) {
		t.Fatal("invalidation must be scoped per user")
	}

	// Written in seconds by an older version, just before an upgrade.
	_ = kvstore.R().Set(ctx, buildTokenInvalidationKey(userID), strconv.FormatInt(time.Now().Unix(), 10), time.Hour)
	if !isTokenInvalidated(ctx, userID, time.Now().Add(-time.Hour)) || isTokenInvalidated(ctx, userID, time.Now().Add(time.Second)) {
		t.Fatal("invalidation in seconds not read")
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

	RevokeSession(ctx, jti, time.Hour)
	if !isSessionRevoked(ctx, jti) {
		t.Fatal("session must be revoked after RevokeSession")
	}

	if isSessionRevoked(ctx, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb") {
		t.Fatal("revocation must be scoped per jti")
	}

	// A non-positive TTL is a no-op (avoids storing an immediately-stale key).
	other := "cccccccc-cccc-cccc-cccc-cccccccccccc"
	RevokeSession(ctx, other, 0)
	if isSessionRevoked(ctx, other) {
		t.Fatal("zero-ttl revocation must be a no-op")
	}
}
