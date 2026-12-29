package auth

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"go.uber.org/zap"
)

const tokenInvalidationTTL = 13 * time.Hour // slightly longer than JWT expiry (12h)

func buildTokenInvalidationKey(userID string) string {
	return fmt.Sprintf("token-invalidated:%s", userID)
}

// InvalidateUserTokens stores the current timestamp for a user in the key-value
// store. Any JWT whose iat is before this timestamp will be rejected by the
// middleware.
func InvalidateUserTokens(ctx context.Context, userID string) error {
	key := buildTokenInvalidationKey(userID)
	val := strconv.FormatInt(time.Now().Unix(), 10)
	err := kvstore.R().Set(ctx, key, val, tokenInvalidationTTL)
	if err != nil {
		zap.L().Error("failed to invalidate user tokens", zap.String("user_id", userID), zap.Error(err))
	}
	return err
}

// RevokeSession stores a key that causes the middleware to reject the specific JTI
// immediately, without waiting for the JWT to expire naturally. ttl should be the
// remaining lifetime of the token (expires_at - now).
func RevokeSession(ctx context.Context, jti string, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	key := fmt.Sprintf("session-revoked:%s", jti)
	if err := kvstore.R().Set(ctx, key, "1", ttl); err != nil {
		zap.L().Warn("RevokeSession: failed", zap.String("jti", jti), zap.Error(err))
	}
}

// isSessionRevoked returns true when a specific JTI has been explicitly revoked
// (as opposed to the bulk invalidation used by isTokenInvalidated).
func isSessionRevoked(ctx context.Context, jti string) bool {
	key := fmt.Sprintf("session-revoked:%s", jti)
	exists, err := kvstore.R().Exists(ctx, key)
	return err == nil && exists
}

// isTokenInvalidated returns true if the JWT was issued before the stored invalidation timestamp.
func isTokenInvalidated(ctx context.Context, userID string, iat int64) bool {
	key := buildTokenInvalidationKey(userID)
	val, found, err := kvstore.R().Get(ctx, key)
	if err != nil || !found {
		// No invalidation recorded (or a transient lookup error → fail open).
		return false
	}
	invalidatedAt, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return false
	}
	return iat < invalidatedAt
}
