package events

import (
	"time"

	"github.com/google/uuid"
)

// EventType identifies the kind of action that was recorded.
type EventType string

const (
	EventLoginSuccess    EventType = "login_success"
	EventLoginFailure    EventType = "login_failure"
	EventLoginSuspicious EventType = "login_suspicious" // country change detected at login
	EventLogout          EventType = "logout"
	EventSessionRevoke   EventType = "session_revoke"

	EventPasswordReset  EventType = "password_reset" // by an administrator
	EventPasswordChange EventType = "password_change"
	EventEmailChange    EventType = "email_change"
	EventTwoFactorOn    EventType = "two_factor_enabled"
	EventTwoFactorOff   EventType = "two_factor_disabled"
	EventRecoveryCodes  EventType = "recovery_codes_regenerate"
	EventMCPTokenCreate EventType = "mcp_token_create"
	EventMCPTokenRevoke EventType = "mcp_token_revoke"

	EventUserRegister     EventType = "user_register"
	EventUserUpdate       EventType = "user_update"
	EventUserDelete       EventType = "user_delete"
	EventUserBlock        EventType = "user_block"
	EventUserUnblock      EventType = "user_unblock"
	EventUserRolesChange  EventType = "user_roles_change"
	EventRoleChange       EventType = "role_change"
	EventPermissionChange EventType = "permission_change"
	EventSettingsChange   EventType = "settings_change"
)

// Results of a recorded action.
const (
	StatusSuccess = "success"
	StatusFailure = "failure"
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
	// UserID limits results to what a user did and to what was done to their account.
	UserID *uuid.UUID
	// Status limits results to StatusSuccess or StatusFailure.
	Status string
	// Search matches a part of the email of either user, exactly the email typed at a login, the
	// IP address or the id of the resource.
	Search string
	// Types limits results to the given event types. Empty means all types.
	Types []EventType
	// From and To are optional inclusive date bounds (UTC).
	From *time.Time
	To   *time.Time
	// Page is the 1-based page number. Defaults to 1 when zero.
	Page int
	// PageSize is the maximum number of entries per page. Defaults to 20 when zero, capped at 100.
	PageSize int
}

// AuthEventPage is the paginated response returned by ListAuthEvents.
type AuthEventPage struct {
	Items    []AuthEvent `json:"items"`
	Total    int         `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"pageSize"`
}

// AuthEvent is a single entry of the audit trail: a login, an account or an administration change.
// IPs are stored both as plaintext (ip_raw, for active response
// within the 7-day window) and as HMAC-SHA256 (ip_hash, for long-term
// forensic correlation). The daily janitor (app.startJanitor) nulls ip_raw after those
// 7 days and deletes the rows past expires_at (1 year).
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

	Status       string         `db:"status"        json:"status" enums:"success,failure"`
	ResourceType *string        `db:"resource_type" json:"resourceType,omitempty"`
	ResourceID   *uuid.UUID     `db:"resource_id"   json:"resourceId,omitempty"`
	Metadata     map[string]any `db:"metadata"      json:"metadata,omitempty"`

	// Joined from users, empty once the account is deleted.
	UserEmail   string `json:"userEmail,omitempty"`
	UserName    string `json:"userName,omitempty"`
	TargetEmail string `json:"targetEmail,omitempty"` // when the resource is a user
}
