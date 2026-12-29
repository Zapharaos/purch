package mcptokens

import (
	"sync"

	"github.com/google/uuid"
)

// Repository is the persistence contract for MCP tokens.
type Repository interface {
	// Create inserts a new token (with its already-computed hash).
	Create(token MCPToken) error
	// GetByHash returns the token matching the given hash, if any. Expiry and
	// revocation are NOT filtered here — the caller decides how to treat them.
	GetByHash(hash string) (MCPToken, bool, error)
	// ListByUser returns a user's tokens, newest first (hashes are not exposed via JSON).
	ListByUser(userID uuid.UUID) ([]MCPToken, error)
	// Revoke marks a token revoked. Returns ErrTokenNotFound if it does not exist,
	// is already revoked, or belongs to another user.
	Revoke(userID, id uuid.UUID) error
	// RevokeAll revokes every active token of a user.
	RevokeAll(userID uuid.UUID) error
	// TouchLastUsed updates last_used_at. Best-effort; errors should only be logged.
	TouchLastUsed(id uuid.UUID) error
	// RecordAction adds a change made with a token to its history.
	RecordAction(tokenID uuid.UUID, action Action) error
	// ListActions returns the last changes made with a token of the user, newest first.
	// Empty when the token belongs to another user.
	ListActions(userID, tokenID uuid.UUID, limit int) ([]Action, error)
	// ListAllActions returns the changes made with the tokens of every user, newest first.
	ListAllActions(filter ActionFilter) (ActionPage, error)
}

var (
	_globalRepositoryMu sync.RWMutex
	_globalRepository   Repository
)

// R returns the global repository singleton.
func R() Repository {
	_globalRepositoryMu.RLock()
	defer _globalRepositoryMu.RUnlock()
	return _globalRepository
}

// ReplaceGlobals sets the global repository singleton and returns a restore func.
func ReplaceGlobals(repository Repository) func() {
	_globalRepositoryMu.Lock()
	defer _globalRepositoryMu.Unlock()

	prev := _globalRepository
	_globalRepository = repository
	return func() { ReplaceGlobals(prev) }
}
