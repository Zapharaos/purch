package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/database"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/utils/httputils"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

const (
	CheckHeader = 1 << iota
	CheckQuery
)

type JwtToken struct {
	Token     string    `json:"token"`
	jti       uuid.UUID // not serialized — used internally to record the session
	expiresAt time.Time // not serialized — used internally for Redis TTL on revoke
}

type Auth struct {
	signingKey []byte
	checks     int8
}

// NewAuth initialize a new instance of Auth and returns a pointer of it.
// The signing key is loaded from configuration (auth.jwt_signing_key).
// In production, this should be set via environment variable: PURCH_AUTH_JWT_SIGNING_KEY.
// The checks parameter is a bitfield to enable or disable checks.
// how to use it: auth.NewAuth(auth.CheckHeader)
func NewAuth(checks int8) *Auth {
	if checks == 0 {
		zap.L().Fatal("no checks are enabled")
	}

	// Load signing key from configuration
	signingKey := viper.GetString("auth.jwt_signing_key")

	if signingKey == "" {
		zap.L().Fatal("JWT signing key is not configured. Please set auth.jwt_signing_key in config.yaml or PURCH_AUTH_JWT_SIGNING_KEY environment variable")
	}

	// Validate signing key security
	authMode := viper.GetString("app.env")
	if authMode == "production" {
		if signingKey == "dev-auth-key-CHANGE-THIS-IN-PRODUCTION" || len(signingKey) < 32 {
			zap.L().Fatal("Insecure JWT signing key detected in production mode. Please set a secure random key (minimum 32 characters). Generate one with: openssl rand -base64 64")
		}
		zap.L().Info("JWT signing key loaded from configuration (production mode)")
	} else {
		if signingKey == "dev-signing-key-CHANGE-THIS-IN-PRODUCTION" {
			zap.L().Warn("Using default development JWT signing key. This is INSECURE for production!")
		}
		zap.L().Info("JWT signing key loaded from configuration (development mode)")
	}

	return &Auth{
		signingKey: []byte(signingKey),
		checks:     checks,
	}
}

// Authenticate a user with a email and a password
func (a *Auth) Authenticate(user users.UserFormSignIn) (JwtToken, error) {
	if users.R() == nil {
		zap.L().Fatal("users repository is not initialized")
	}
	found, ok, err := users.R().Authenticate(user.Email, user.Password)
	if err != nil || !ok {
		return JwtToken{}, err
	}
	return a.GenerateToken(found)
}

// GenerateToken generates a JWT token for a specific user. It includes a JTI
// (JWT ID) claim so individual sessions can be tracked and revoked.
func (a *Auth) GenerateToken(user users.User) (JwtToken, error) {
	jti := uuid.New()
	exp := time.Now().Add(time.Hour * 12)
	claims := &jwt.MapClaims{
		"exp": jwt.NewNumericDate(exp),
		"iat": jwt.NewNumericDate(time.Now()),
		"nbf": jwt.NewNumericDate(time.Now()),
		"id":  user.ID,
		"jti": jti.String(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString(a.signingKey)
	if err != nil {
		return JwtToken{}, err
	}

	return JwtToken{Token: tokenString, jti: jti, expiresAt: exp}, nil
}

// recordUserSession persists a newly issued JWT as a trackable user session row.
// Best-effort: errors are only logged. Must be called as a goroutine.
func recordUserSession(r *http.Request, token JwtToken, userID uuid.UUID, country string) {
	rawIP := httputils.ClientIP(r)
	ipHash := events.HashIP(rawIP)
	ua := r.UserAgent()
	uid := userID

	s := users.UserSession{
		JTI:       token.jti,
		UserID:    &uid,
		IPRaw:     &rawIP,
		IPHash:    &ipHash,
		ExpiresAt: token.expiresAt,
	}
	if ua != "" {
		s.UserAgent = &ua
	}
	if country != "" {
		s.CountryCode = &country
	}
	if err := users.R().CreateUserSession(s); err != nil {
		zap.L().Warn("recordUserSession: failed", zap.Error(err))
	}
}

// ValidateToken validate a JWT token
func (a *Auth) ValidateToken(tokenString string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		// Enforce HMAC signing method to prevent algorithm confusion attacks.
		// Without this check, an attacker could forge tokens using "alg: none"
		// or switch to an asymmetric algorithm with a known public key.
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return a.signingKey, nil
	})
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return nil, jwt.ErrInvalidKey
	}

	return claims, nil
}

// Middleware is a middleware to authenticate and validate JWT tokens
func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only accept token from Authorization header (Bearer scheme).
		// Query-string tokens are intentionally not supported: they appear in
		// server logs, browser history and HTTP Referer headers.
		var tokenString string
		if a.checks&CheckHeader != 0 {
			tokenString = r.Header.Get("Authorization")
			// Strip "Bearer " prefix per RFC 7235 — clients may send either format.
			tokenString = strings.TrimPrefix(tokenString, "Bearer ")
		}

		if tokenString == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		claims, err := a.ValidateToken(tokenString)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// get the id from the claims
		rawUserID, ok := claims["id"]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// parse uuid
		userId, err := uuid.Parse(rawUserID.(string))
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// Check bulk token invalidation (e.g. after a password change).
		// The iat claim is a json.Number when parsed by jwt-go's MapClaims.
		if iatRaw, exists := claims["iat"]; exists {
			var iat int64
			switch v := iatRaw.(type) {
			case float64:
				iat = int64(v)
			case json.Number:
				iat, _ = v.Int64()
			}
			if isTokenInvalidated(r.Context(), userId.String(), iat) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}

		// Check per-session revocation via the JTI claim.
		var jti string
		if jtiRaw, exists := claims["jti"]; exists {
			jti, _ = jtiRaw.(string)
			if jti != "" && isSessionRevoked(r.Context(), jti) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}

		// get the user from the repository
		user, found, err := LoadFullUser(userId)
		if err != nil {
			zap.L().Error("Cannot load full user", zap.Error(err))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !found {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		go func() {
			if err := users.R().UpdateLastActivity(userId); err != nil {
				zap.L().Warn("failed to update last_activity_at", zap.String("userID", userId.String()), zap.Error(err))
			}
			if jti != "" {
				jtiUUID, err := uuid.Parse(jti)
				if err == nil {
					if err := users.R().TouchUserSession(jtiUUID); err != nil {
						zap.L().Warn("failed to touch user session", zap.Error(err))
					}
				}
			}
		}()

		ctx := context.WithValue(r.Context(), app.ContextKeyUser, *user)
		if jti != "" {
			ctx = context.WithValue(ctx, app.ContextKeyJTI, jti)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GetToken godoc
//
//	@Summary		Get a JWT token (authenticate)
//	@Description	Authenticates a user with email + password and returns a JWT token.
//	@Description	After repeated failed attempts the account is soft-locked and HTTP 429 is returned with a Retry-After header (seconds).
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			user	body	users.UserFormSignIn	true	"email & password (json)"
//	@Success		200	{object}	auth.JwtToken			"JWT token issued"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Authentication failed"
//	@Failure		429	{string}	string					"Account soft-locked — retry after Retry-After seconds"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/auth/token [post]
func (a *Auth) GetToken(w http.ResponseWriter, r *http.Request) {
	var credentials users.UserFormSignIn

	body, err := io.ReadAll(r.Body)
	if err != nil {
		zap.L().Error("GetToken.ReadAll:", zap.Error(err))
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	err = json.Unmarshal(body, &credentials)
	if err != nil {
		zap.L().Error("GetToken.Decode:", zap.Error(err))
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	found, ok, err := users.R().Authenticate(credentials.Email, credentials.Password)
	if err != nil || !ok {
		if errors.Is(err, users.ErrAccountLocked) {
			// Account is soft-locked — return 429 with a Retry-After hint.
			lockMinutes := viper.GetInt("security.soft_lock.lock_duration_minutes")
			if lockMinutes <= 0 {
				lockMinutes = 30
			}
			w.Header().Set("Retry-After", fmt.Sprintf("%d", lockMinutes*60))
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		zap.L().Warn("Authentication failed", zap.Error(err))
		var failedUserID *uuid.UUID
		if found.ID != uuid.Nil {
			failedUserID = &found.ID
		}
		go events.LogFailure(r, credentials.Email, failedUserID)
		go handleFailedLoginAttempt(r, credentials.Email)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// Successful login: clear the failed-attempt counter.
	go clearFailedLoginCounter(context.WithoutCancel(r.Context()), credentials.Email)

	token, err := a.CompleteLogin(r, found)
	if err != nil {
		zap.L().Error("GetToken.GenerateToken:", zap.Error(err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	render.JSON(w, r, token)
}

// CompleteLogin performs the post-authentication steps shared by every login
// method (password, SSO): audit logging, last-login country update, JWT issuance
// and session recording. It returns the issued token; the caller renders the
// response (JSON for password login, redirect/handoff for SSO).
func (a *Auth) CompleteLogin(r *http.Request, user users.User) (JwtToken, error) {
	// Geo-IP: look up country for audit / last-login baseline.
	country := database.DB().GeoIP().CountryForIP(httputils.ClientIP(r))
	go events.LogSuccess(r, user.Email, user.ID, country)
	if country != "" {
		go users.R().UpdateLastLoginCountry(user.ID, country)
	}

	token, err := a.GenerateToken(user)
	if err != nil {
		return JwtToken{}, err
	}
	go recordUserSession(r, token, user.ID, country)
	return token, nil
}

const failedLoginRedisPrefix = "failed-login:"

// hashForRedis returns a plain SHA-256 hex of s for use as a Redis key suffix.
// Not security-sensitive — used only for key namespacing, not token storage.
func hashForRedis(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}

// handleFailedLoginAttempt increments the per-account failure counter and soft-locks
// the account once the threshold is reached.
func handleFailedLoginAttempt(r *http.Request, email string) {
	ctx := context.WithoutCancel(r.Context())
	attempts := viper.GetInt("security.soft_lock.failed_attempts")
	if attempts <= 0 {
		attempts = 5
	}
	windowMinutes := viper.GetInt("security.soft_lock.window_minutes")
	if windowMinutes <= 0 {
		windowMinutes = 15
	}
	lockMinutes := viper.GetInt("security.soft_lock.lock_duration_minutes")
	if lockMinutes <= 0 {
		lockMinutes = 30
	}

	key := failedLoginRedisPrefix + hashForRedis(email)
	pipe := database.DB().Redis().Client.TxPipeline()
	incrCmd := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, time.Duration(windowMinutes)*time.Minute)
	if _, err := pipe.Exec(ctx); err != nil {
		return
	}

	count := int(incrCmd.Val())
	if count < attempts {
		return
	}

	// Threshold reached — look up user to get the ID.
	u, found, err := users.R().GetByEmail(email)
	if err != nil || !found {
		return
	}

	until := time.Now().Add(time.Duration(lockMinutes) * time.Minute)
	if err := users.R().SetSoftLock(u.ID, until); err != nil {
		zap.L().Error("auth: SetSoftLock failed", zap.Error(err))
		return
	}
}

func clearFailedLoginCounter(ctx context.Context, email string) {
	key := failedLoginRedisPrefix + hashForRedis(email)
	database.DB().Redis().Client.Del(ctx, key)
}
