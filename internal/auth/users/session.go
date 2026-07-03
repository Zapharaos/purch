package users

import (
	"time"

	"github.com/google/uuid"
)

// UserSession represents a single active JWT session for an advisor. One row
// is created per issued token. The JTI (JWT ID) is stored as the primary key
// so individual sessions can be listed and revoked without invalidating all tokens.
type UserSession struct {
	JTI         uuid.UUID  `json:"jti"                   db:"jti"`
	UserID      *uuid.UUID `json:"-"                     db:"user_id"`
	IPRaw       *string    `json:"-"                     db:"ip_raw"`
	IPHash      *string    `json:"-"                     db:"ip_hash"`
	CountryCode *string    `json:"countryCode,omitempty" db:"country_code"`
	UserAgent   *string    `json:"userAgent,omitempty"   db:"user_agent"`
	CreatedAt   time.Time  `json:"createdAt"             db:"created_at"`
	LastSeenAt  time.Time  `json:"lastSeenAt"            db:"last_seen_at"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"   db:"revoked_at"`
	ExpiresAt   time.Time  `json:"-"                     db:"expires_at"`
	IsCurrent   bool       `json:"isCurrent"             db:"-"`
}
