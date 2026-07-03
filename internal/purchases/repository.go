package purchases

//go:generate go tool mockgen -source=repository.go -destination=mocks/mock_repository.go -package=mocks

import (
	"sync"

	"github.com/google/uuid"
)

// Repository is the persistence contract for purchases and their references. All
// methods are scoped to a userID: a user can only ever read or mutate its own rows.
type Repository interface {
	// --- Purchases ---

	Create(userID uuid.UUID, input PurchaseInput) (uuid.UUID, error)
	Get(userID, id uuid.UUID) (PurchaseWithRelations, bool, error)
	List(userID uuid.UUID, filter ListFilter) ([]PurchaseWithRelations, int64, error)
	Patch(userID, id uuid.UUID, patch PurchasePatch) error
	// Delete soft-deletes a purchase (sets deleted_at). Returns ErrNotFound if
	// the purchase does not exist, is already deleted, or belongs to another user.
	Delete(userID, id uuid.UUID) error
	Stats(userID uuid.UUID, filter ListFilter) (Stats, error)

	// --- References (brands, platforms, brokers, categories, tags) ---

	CreateReference(userID uuid.UUID, ref Reference) (uuid.UUID, error)
	ListReferences(userID uuid.UUID, kind string) ([]Reference, error)
	UpdateReference(userID uuid.UUID, ref Reference) error
	DeleteReference(userID, id uuid.UUID) error
}

var (
	_globalRepositoryMu sync.RWMutex
	_globalRepository   Repository
)

// R is used to access the global repository singleton
func R() Repository {
	_globalRepositoryMu.RLock()
	defer _globalRepositoryMu.RUnlock()

	repository := _globalRepository
	return repository
}

// ReplaceGlobals affect a new repository to the global repository singleton
func ReplaceGlobals(repository Repository) func() {
	_globalRepositoryMu.Lock()
	defer _globalRepositoryMu.Unlock()

	prev := _globalRepository
	_globalRepository = repository
	return func() { ReplaceGlobals(prev) }
}
