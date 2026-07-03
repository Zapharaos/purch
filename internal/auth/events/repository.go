package events

//go:generate go tool mockgen -source=repository.go -destination=mocks/mock_repository.go -package=mocks

import (
	"sync"

	"github.com/google/uuid"
)

// Repository defines the persistence operations for authentication events.
type Repository interface {
	// Log records a single authentication event. Errors are non-fatal and should
	// only be logged by the caller — the caller must never block on this.
	Log(event AuthEvent) error

	// CountLoginsByCountry aggregates successful and suspicious login events by
	// country code. Pass nil to aggregate across all users (admin global view);
	// pass a userID to scope to a single advisor.
	CountLoginsByCountry(userID *uuid.UUID) ([]LoginCountryStats, error)

	// ListSuspiciousLogins returns a paginated list of suspicious login events joined
	// to advisor user rows so the admin can identify and act on flagged accounts.
	ListSuspiciousLogins(filter SuspiciousLoginFilter) (SuspiciousLoginPage, error)

	// ListAuthEvents returns a paginated list of auth events for a specific user,
	// with optional filters on event type and date range.
	ListAuthEvents(userID uuid.UUID, filter AuthEventFilter) (AuthEventPage, error)
}

var (
	_mu   sync.RWMutex
	_repo Repository
)

func R() Repository {
	_mu.RLock()
	defer _mu.RUnlock()
	return _repo
}

func ReplaceGlobals(r Repository) func() {
	_mu.Lock()
	defer _mu.Unlock()
	prev := _repo
	_repo = r
	return func() { ReplaceGlobals(prev) }
}
