package mcptokens

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/spf13/viper"
)

// TokenPrefix is prepended to every generated MCP token so it is recognizable
// (and greppable) in client configs and logs.
const TokenPrefix = "purch_mcp_"

// tokenRandomLength is the number of random [A-Za-z0-9] characters after the prefix.
const tokenRandomLength = 40

var ErrTokenNameRequired = errors.New("mcp-token-name-required")
var ErrTokenNotFound = errors.New("mcp-token-not-found")

// MCPToken is a personal access token for the MCP endpoint. Only TokenHash is
// persisted; the plaintext is shown to the user exactly once, at creation.
type MCPToken struct {
	ID         uuid.UUID  `json:"id" db:"id"`
	UserID     uuid.UUID  `json:"userId" db:"user_id"`
	Name       string     `json:"name" db:"name"`
	ReadOnly   bool       `json:"readOnly" db:"read_only"`
	TokenHash  string     `json:"-" db:"token_hash"`
	CreatedAt  time.Time  `json:"createdAt" db:"created_at"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty" db:"expires_at"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty" db:"last_used_at"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty" db:"revoked_at"`
}

// Action is a change made by an assistant with a token. ResourceID is what the tool acted on,
// when known. What was sent is never recorded.
type Action struct {
	Tool       string     `json:"tool" db:"tool"`
	ResourceID *uuid.UUID `json:"resourceId,omitempty" db:"resource_id"`
	Failed     bool       `json:"failed" db:"failed"`
	OccurredAt time.Time  `json:"occurredAt" db:"occurred_at"`
}

// UserAction is an Action seen by an administrator: who the assistant acted for, and with
// which token.
type UserAction struct {
	Action
	UserID    uuid.UUID `json:"userId" db:"user_id"`
	UserEmail string    `json:"userEmail" db:"user_email"`
	UserName  string    `json:"userName" db:"user_name"`
	TokenName string    `json:"tokenName" db:"token_name"`
}

// ActionFilter narrows the actions of every user. Zero values do not filter.
type ActionFilter struct {
	// Search matches the email of the user, the name of the token, the tool or the resource id.
	Search   string
	From, To *time.Time
	Page     int // 1-based
	PageSize int // 20 when zero, 100 at most
}

// ActionPage is a page of the actions of every user.
type ActionPage struct {
	Items    []UserAction `json:"items"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"pageSize"`
}

// IsValid reports whether the token has the mandatory fields set.
func (t MCPToken) IsValid() (bool, error) {
	if t.Name == "" {
		return false, ErrTokenNameRequired
	}
	return true, nil
}

// NewPlaintextToken returns a fresh, cryptographically random plaintext token.
func NewPlaintextToken() string {
	return TokenPrefix + utils.RandString(tokenRandomLength)
}

// HashToken returns the hex-encoded HMAC-SHA256 of raw, keyed with the configured
// mcp.token_secret. The same input always maps to the same hash, so lookups are a
// simple equality match on the stored hash.
func HashToken(raw string) string {
	secret := viper.GetString("mcp.token_secret")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(raw))
	return hex.EncodeToString(mac.Sum(nil))
}
