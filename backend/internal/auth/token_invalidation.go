package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const tokenInvalidationTTL = sessionTTL + time.Hour // must outlive every JWT it refuses

func buildTokenInvalidationKey(userID string) string {
	return fmt.Sprintf("token-invalidated:%s", userID)
}

// InvalidateUserTokens stores the current timestamp for a user in the key-value
// store. Any JWT whose iat is before this timestamp will be rejected by the
// middleware.
func InvalidateUserTokens(ctx context.Context, userID string) error {
	key := buildTokenInvalidationKey(userID)
	val := strconv.FormatInt(time.Now().UnixMilli(), 10)
	err := kvstore.R().Set(ctx, key, val, tokenInvalidationTTL)
	if err != nil {
		zap.L().Error("failed to invalidate user tokens", zap.String("user_id", userID), zap.Error(err))
	}
	return err
}

// SignOutEverywhere removes every access opened before now: the sessions and the MCP tokens. The
// sessions are also revoked in the database, because the key-value store may not outlive a restart.
func SignOutEverywhere(ctx context.Context, userID uuid.UUID) error {
	_, err := users.R().RevokeAllUserSessions(userID)
	return errors.Join(InvalidateUserTokens(ctx, userID.String()), err, mcptokens.R().RevokeAll(userID))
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
func isTokenInvalidated(ctx context.Context, userID string, issuedAt time.Time) bool {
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
	if invalidatedAt < 1e12 { // written in seconds by an older version
		invalidatedAt *= 1000
	}
	return issuedAt.UnixMilli() < invalidatedAt
}
