package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/database"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/httputils"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

const CheckHeader = 1

// sessionTTL is the lifetime of a JWT.
const sessionTTL = 12 * time.Hour

// JwtToken is the answer of a login: either the JWT, or a challenge to complete with
// POST /auth/token/2fa when the account has two-factor authentication.
type JwtToken struct {
	// Token is left out for a browser, which gets it in an HttpOnly cookie
	Token             string `json:"token,omitempty"`
	TwoFactorRequired bool   `json:"twoFactorRequired,omitempty"`
	ChallengeToken    string `json:"challengeToken,omitempty"`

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

// background runs what the answer of a request does not wait for. The tests wait for it before
// they change the configuration it reads.
var background jobs

// jobs is a WaitGroup that survives the panic of a job.
type jobs struct{ sync.WaitGroup }

func (j *jobs) Go(job func()) {
	j.WaitGroup.Go(func() { utils.Safely("login", job) })
}

// Authenticate a user with a email and a password
func (a *Auth) Authenticate(user users.UserFormSignIn) (JwtToken, error) {
	if users.R() == nil {
		zap.L().Fatal("users repository is not initialized")
	}
	start := time.Now()
	found, ok, err := users.R().Authenticate(user.Email, user.Password)
	if err != nil || !ok {
		return JwtToken{}, err
	}
	return a.GenerateToken(found, start)
}

// GenerateToken generates a JWT token for a specific user. It includes a JTI
// (JWT ID) claim so individual sessions can be tracked and revoked.
// start is a time before the credentials were checked: a sign-out during the login must refuse
// the token too.
func (a *Auth) GenerateToken(user users.User, start time.Time) (JwtToken, error) {
	jti := uuid.New()
	exp := time.Now().Add(sessionTTL)
	claims := &jwt.MapClaims{
		"exp": jwt.NewNumericDate(exp),
		"iat": float64(start.UnixMilli()) / 1000, // jwt.NumericDate would cut it to the second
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
		// Never from the URL, which ends up in the logs and the browser history.
		var tokenString string
		if a.checks&CheckHeader != 0 {
			tokenString = r.Header.Get("Authorization")
			// Strip "Bearer " prefix per RFC 7235 — clients may send either format.
			tokenString = strings.TrimPrefix(tokenString, "Bearer ")
		}
		if tokenString == "" {
			if cookie, err := r.Cookie(sessionCookie); err == nil {
				tokenString = cookie.Value
			}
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
		if iatRaw, exists := claims["iat"]; exists {
			iat, _ := iatRaw.(float64)
			if isTokenInvalidated(r.Context(), userId.String(), time.UnixMilli(int64(math.Round(iat*1000)))) {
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
			// The key-value store may have lost it: in memory, it does not outlive a restart.
			if id, err := uuid.Parse(jti); err == nil {
				revoked, err := users.R().IsSessionRevoked(id)
				if err != nil {
					zap.L().Error("Cannot check the session", zap.Error(err))
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				if revoked {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
			}
		}

		// get the user from the repository
		user, found, err := LoadFullUser(userId)
		if err != nil {
			// Not a 401: the UI logs out on it, and the token may be valid.
			zap.L().Error("Cannot load full user", zap.Error(err))
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if !found {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// Without an Authorization header, a shared cache may otherwise keep the answer.
		w.Header().Set("Cache-Control", "private")

		background.Go(func() {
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
		})

		ctx := context.WithValue(r.Context(), app.ContextKeyUser, *user)
		if jti != "" {
			ctx = context.WithValue(ctx, app.ContextKeyJTI, jti)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GetToken godoc
//
//	@ID				GetToken
//	@Summary		Get a JWT token (authenticate)
//	@Description	Authenticates a user with email + password. The JWT is set in the HttpOnly cookie purch_session, and returned in the body when the request does not come from a browser.
//	@Description	When the account has two-factor authentication, no JWT is issued: the answer is twoFactorRequired with a short-lived challengeToken for POST /auth/token/2fa.
//	@Description	After repeated failed attempts from one address, or many more from any, HTTP 429 is returned with a Retry-After header (seconds).
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			user	body	users.UserFormSignIn	true	"email & password (json)"
//	@Success		200	{object}	auth.JwtToken			"JWT token issued, or second factor required"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Authentication failed"
//	@Failure		403	{object}	render.ErrorResponse	"account-blocked"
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

	start := time.Now()
	var found users.User
	var ok bool
	if loginLocked(r, credentials.Email) {
		err = users.ErrAccountLocked
	} else {
		found, ok, err = users.R().Authenticate(credentials.Email, credentials.Password)
	}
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
		if err != nil && !errors.Is(err, users.ErrInvalidCredentials) {
			// Not a wrong password: it must not count towards the lock of the account.
			render.Error(w, r, err, "GetToken.Authenticate")
			return
		}
		zap.L().Warn("Authentication failed", zap.Error(err))
		var failedUserID *uuid.UUID
		if found.ID != uuid.Nil {
			failedUserID = &found.ID
		}
		background.Go(func() { events.LogFailure(r, credentials.Email, failedUserID) })
		background.Go(func() { handleFailedLoginAttempt(r, credentials.Email) })
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	if refuseBlocked(w, r, found) {
		return
	}

	// The password alone proves nothing yet: no session, no audit success, and the
	// failed-attempt counter is kept until the second factor is verified.
	challenge, required, err := newLoginChallenge(r.Context(), found.ID, start, nil)
	if err != nil {
		render.Error(w, r, err, "GetToken.newLoginChallenge")
		return
	}
	if required {
		render.JSON(w, r, challenge)
		return
	}

	// Successful login: clear the failed-attempt counter.
	background.Go(func() { clearFailedLoginCounter(r, credentials.Email) })

	token, err := a.CompleteLogin(r, found, start)
	if err != nil {
		zap.L().Error("GetToken.GenerateToken:", zap.Error(err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	renderLogin(w, r, token)
}

// refuseBlocked answers the login of a blocked account, once the password proved who asks.
func refuseBlocked(w http.ResponseWriter, r *http.Request, user users.User) bool {
	if user.BlockedAt == nil {
		return false
	}
	background.Go(func() { events.LogFailure(r, user.Email, &user.ID) })
	render.Forbidden(w, r, users.ErrAccountBlocked)
	return true
}

// CompleteLogin performs the post-authentication steps shared by every login
// method (password, SSO): audit logging, last-login country update, JWT issuance
// and session recording. It returns the issued token; the caller renders the
// response (JSON for password login, redirect/handoff for SSO). See GenerateToken for start.
func (a *Auth) CompleteLogin(r *http.Request, user users.User, start time.Time) (JwtToken, error) {
	// Geo-IP: look up country for audit / last-login baseline.
	country := database.DB().GeoIP().CountryForIP(httputils.ClientIP(r))
	background.Go(func() { recordLogin(r, user, country) })

	token, err := a.GenerateToken(user, start)
	if err != nil {
		return JwtToken{}, err
	}
	background.Go(func() { recordUserSession(r, token, user.ID, country) })
	return token, nil
}

// recordLogin audits a login, flagged as suspicious when its country is not the one of the
// previous login. Must be called as a goroutine.
func recordLogin(r *http.Request, user users.User, country string) {
	if country != "" {
		previous, err := users.R().SwapLastLoginCountry(user.ID, country)
		if err != nil {
			zap.L().Warn("recordLogin: last login country", zap.Error(err))
		}
		if previous != "" && previous != country {
			events.LogSuspicious(r, user.Email, user.ID, country)
			return
		}
	}
	events.LogSuccess(r, user.Email, user.ID, country)
}

const (
	failedLoginKeyPrefix = "failed-login:"
	loginLockPrefix      = "login-locked:"
)

// hashKey returns a plain SHA-256 hex of s for use as a key suffix. Not
// security-sensitive — used only for key namespacing, not token storage.
func hashKey(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}

// emailKey is the key of an email. Like the lookup of the account, it ignores the case: another
// spelling must not give more attempts.
func emailKey(email string) string {
	return hashKey(strings.ToLower(email))
}

// fromAddress is the key of an email tried from the address of the request.
func fromAddress(r *http.Request, email string) string {
	ip, _ := httputils.RateLimitKey(r)
	return emailKey(email + "|" + ip)
}

// loginLocked reports whether the email is locked for this address, or for all when it has no
// account. The lock of a real account is in the database, see users.Authenticate.
func loginLocked(r *http.Request, email string) bool {
	for _, key := range []string{fromAddress(r, email), emailKey(email)} {
		if locked, _ := kvstore.R().Exists(r.Context(), loginLockPrefix+key); locked {
			return true
		}
	}
	return false
}

// handleFailedLoginAttempt counts the failures of an email, per address and in total. The address
// is locked first: with a low limit on the account itself, anyone could lock someone else out.
func handleFailedLoginAttempt(r *http.Request, email string) {
	ctx := context.WithoutCancel(r.Context())
	setting := func(name string, fallback int) int {
		if n := viper.GetInt("security.soft_lock." + name); n > 0 {
			return n
		}
		return fallback
	}
	window := time.Duration(setting("window_minutes", 15)) * time.Minute
	lock := time.Duration(setting("lock_duration_minutes", 30)) * time.Minute

	address := fromAddress(r, email)
	if n, err := kvstore.R().Incr(ctx, failedLoginKeyPrefix+address, window); err == nil && int(n) >= setting("failed_attempts", 5) {
		_ = kvstore.R().Set(ctx, loginLockPrefix+address, "1", lock)
	}

	n, err := kvstore.R().Incr(ctx, failedLoginKeyPrefix+emailKey(email), window)
	if err != nil || int(n) < setting("account_failed_attempts", 50) {
		return
	}
	u, found, err := users.R().GetByEmail(email)
	if err != nil {
		return
	}
	if !found {
		// Like a real account: the answers of the login must not tell which emails have one.
		_ = kvstore.R().Set(ctx, loginLockPrefix+emailKey(email), "1", lock)
		return
	}
	if err := users.R().SetSoftLock(u.ID, time.Now().Add(lock)); err != nil {
		zap.L().Error("auth: SetSoftLock failed", zap.Error(err))
	}
}

func clearFailedLoginCounter(r *http.Request, email string) {
	ctx := context.WithoutCancel(r.Context())
	_ = kvstore.R().Del(ctx, failedLoginKeyPrefix+fromAddress(r, email))
	_ = kvstore.R().Del(ctx, failedLoginKeyPrefix+emailKey(email))
}
