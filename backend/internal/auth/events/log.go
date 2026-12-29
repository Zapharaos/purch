package events

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/utils/httputils"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// hashEmail returns a hex-encoded SHA-256 of the email address, consistent
// with the pseudonymized storage in auth_events.
func hashEmail(email string) string {
	sum := sha256.Sum256([]byte(email))
	return fmt.Sprintf("%x", sum)
}

// HashIP returns an HMAC-SHA256 of the IP using the JWT signing key with an
// "auth_ip:" domain prefix so hashes from this domain cannot be correlated
// with other subsystems' IP hashes (e.g. MCP) even if the keys were ever shared.
// Exported so the auth package can reuse it for user session IP hashing.
func HashIP(ip string) string {
	key := []byte(viper.GetString("auth.jwt_signing_key"))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("auth_ip:"))
	mac.Write([]byte(ip))
	return hex.EncodeToString(mac.Sum(nil))
}

// LogSuccess records a successful login. country may be "" when geo-IP is disabled.
// Must be called as a goroutine — never blocks the request path.
func LogSuccess(r *http.Request, email string, userID uuid.UUID, country string) {
	logEvent(r, email, &userID, EventLoginSuccess, country)
}

// LogFailure records a failed login attempt. Pass userID when the email matched
// a known account (wrong password) so the event appears in per-user audit queries.
// Must be called as a goroutine.
func LogFailure(r *http.Request, email string, userID *uuid.UUID) {
	logEvent(r, email, userID, EventLoginFailure, "")
}

// LogSuspicious records a successful login where the country differs from the
// last known login country — possible credential stuffing or account takeover.
// Must be called as a goroutine.
func LogSuspicious(r *http.Request, email string, userID uuid.UUID, country string) {
	logEvent(r, email, &userID, EventLoginSuspicious, country)
}

func logEvent(r *http.Request, email string, userID *uuid.UUID, t EventType, country string) {
	Record(r, Action{UserID: userID, Email: email, Type: t, Country: country, Failed: t == EventLoginFailure})
}

// Action is an event to record: who did what, from where (taken from the request).
type Action struct {
	UserID       *uuid.UUID
	Email        string // only its hash is stored
	Type         EventType
	Country      string
	Failed       bool
	ResourceType string
	ResourceID   *uuid.UUID
	Metadata     map[string]any
}

// Record stores an event of the audit trail, best effort: a failure is only logged.
func Record(r *http.Request, a Action) {
	if R() == nil {
		return
	}
	rawIP := httputils.ClientIP(r)
	ipHash := HashIP(rawIP)
	ua := r.UserAgent()
	ev := AuthEvent{
		UserID:     a.UserID,
		EmailHash:  hashEmail(a.Email),
		EventType:  a.Type,
		IPRaw:      &rawIP,
		IPHash:     &ipHash,
		UserAgent:  &ua,
		Status:     StatusSuccess,
		ResourceID: a.ResourceID,
		Metadata:   a.Metadata,
	}
	if a.Failed {
		ev.Status = StatusFailure
	}
	if a.Country != "" {
		ev.CountryCode = &a.Country
	}
	if a.ResourceType != "" {
		ev.ResourceType = &a.ResourceType
	}
	if err := R().Log(ev); err != nil {
		zap.L().Warn("auth_events: log event failed",
			zap.String("type", string(a.Type)), zap.Error(err))
	}
}
