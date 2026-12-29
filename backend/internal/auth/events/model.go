package events

import (
	"time"

	"github.com/google/uuid"
)

// EventType identifies the kind of authentication action that was recorded.
type EventType string

const (
	EventLoginSuccess     EventType = "login_success"
	EventLoginFailure     EventType = "login_failure"
	EventLoginSuspicious  EventType = "login_suspicious" // country change detected at login
	EventPasswordReset    EventType = "password_reset"
	EventPasswordChange   EventType = "password_change"
	EventLogout           EventType = "logout"
	EventTokenInvalidated EventType = "token_invalidated"
	EventTwoFactorOn      EventType = "two_factor_enabled"
	EventTwoFactorOff     EventType = "two_factor_disabled"
)

// SuspiciousLoginRecord is a denormalised view of a login_suspicious auth event
// joined to the user's row. Used by the admin security drill-down list.
type SuspiciousLoginRecord struct {
	EventID       uuid.UUID  `json:"eventId"`
	UserID        *uuid.UUID `json:"userId"`
	UserEmail     *string    `json:"userEmail"`
	UserFirstName *string    `json:"userFirstName"`
	UserLastName  *string    `json:"userLastName"`
	CountryCode   *string    `json:"countryCode"`
	UserAgent     *string    `json:"userAgent"`
	OccurredAt    time.Time  `json:"occurredAt"`
}

// LoginCountryStats holds the aggregated login counts per country, including
// the number of flagged suspicious-login events. Used by the admin country map.
type LoginCountryStats struct {
	CountryCode     string `db:"country_code"     json:"countryCode"`
	Count           int    `db:"count"            json:"count"`
	SuspiciousCount int    `db:"suspicious_count" json:"suspiciousCount"`
}

// SuspiciousLoginFilter holds optional filter parameters for ListSuspiciousLogins.
type SuspiciousLoginFilter struct {
	From     *time.Time
	To       *time.Time
	Page     int
	PageSize int
}

// SuspiciousLoginPage is the paginated response returned by ListSuspiciousLogins.
type SuspiciousLoginPage struct {
	Items    []SuspiciousLoginRecord `json:"items"`
	Total    int                     `json:"total"`
	Page     int                     `json:"page"`
	PageSize int                     `json:"pageSize"`
}

// AuthEventFilter holds optional filter parameters for ListAuthEvents.
type AuthEventFilter struct {
	// Types limits results to the given event types. Empty means all types.
	Types []EventType
	// From and To are optional inclusive date bounds (UTC).
	From *time.Time
	To   *time.Time
	// Page is the 1-based page number. Defaults to 1 when zero.
	Page int
	// PageSize is the maximum number of entries per page. Defaults to 20 when zero.
	PageSize int
}

// AuthEventPage is the paginated response returned by ListAuthEvents.
type AuthEventPage struct {
	Items    []AuthEvent `json:"items"`
	Total    int         `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"pageSize"`
}

// AuthEvent is a single security-relevant authentication event for a user.
// IPs are stored both as plaintext (ip_raw, for active response
// within the 7-day window) and as HMAC-SHA256 (ip_hash, for long-term
// forensic correlation). ip_raw is nulled by the cleanup job after
// cleanup.ip_anonymize_after_days. Rows expire after 1 year.
type AuthEvent struct {
	ID          uuid.UUID  `db:"id"           json:"id"`
	UserID      *uuid.UUID `db:"user_id"      json:"userID,omitempty"`
	EmailHash   string     `db:"email_hash"   json:"emailHash"`
	EventType   EventType  `db:"event_type"   json:"eventType"`
	IPRaw       *string    `db:"ip_raw"       json:"ipraw,omitempty"`
	IPHash      *string    `db:"ip_hash"      json:"iphash,omitempty"`
	UserAgent   *string    `db:"user_agent"   json:"userAgent,omitempty"`
	CountryCode *string    `db:"country_code" json:"countryCode,omitempty"`
	OccurredAt  time.Time  `db:"occurred_at"  json:"occurredAt"`
	ExpiresAt   time.Time  `db:"expires_at"   json:"expiresAt"`
}
