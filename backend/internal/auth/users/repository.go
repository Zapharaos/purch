package users

//go:generate go tool mockgen -source=repository.go -destination=mocks/mock_repository.go -package=mocks

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

type Repository interface {
	Get(uuid uuid.UUID) (User, bool, error)
	GetByEmail(email string) (User, bool, error)
	Create(user UserFormRegister) (uuid.UUID, error)
	Exists(email string) (bool, error)
	Update(user User) error

	// --- SSO (external OIDC identities) ---

	// GetUserByIdentity returns the user linked to the given provider+subject.
	GetUserByIdentity(provider, subject string) (User, bool, error)
	// LinkIdentity attaches an external identity to an existing user (idempotent).
	// dropPassword also removes the password of the user, who can then only log in with SSO.
	LinkIdentity(userID uuid.UUID, provider, subject, email string, dropPassword bool) error
	// CreateSSOUser creates a password-less user and links the identity. Role
	// assignment is left to the caller.
	CreateSSOUser(u User, provider, subject string) (uuid.UUID, error)

	UpdateSelf(userUUID uuid.UUID, updateData UserUpdateSelf) error

	// UpdateEmail changes the email of a user, ErrEmailAlreadyExists when another account has it.
	UpdateEmail(userID uuid.UUID, email string) error

	UpdateWithPassword(user UserFormPasswords) error
	GetAll() ([]User, error)
	Authenticate(email string, password Password) (User, bool, error)
	// SetUserRoles, RemoveUsersRole, SetBlocked and Delete return ErrLastSuperAdmin rather than
	// leave no super_admin who can log in.
	SetUserRoles(userUUID uuid.UUID, roleUUIDs []uuid.UUID) error
	// SyncUserRoles gives the granted roles and removes the other managed ones, by name. The
	// last super_admin keeps the role; another one loses the password with it.
	SyncUserRoles(userID uuid.UUID, managed, granted []string) error

	GetUsersByRoleID(roleUUID uuid.UUID) ([]User, error)
	AddUsersRole(userUUIDs []uuid.UUID, id uuid.UUID) error
	RemoveUsersRole(userUUIDs []uuid.UUID, roleUUID uuid.UUID) error
	GetCount() (int64, error)

	Search(query string, limit uint64) ([]User, error)

	UpdateLastActivity(userID uuid.UUID) error

	// Delete removes the user row. Related rows are handled by ON DELETE
	// CASCADE / SET NULL constraints.
	Delete(userID uuid.UUID) error

	// SwapLastLoginCountry stores the country of the current login and returns the
	// previous one ("" when unknown).
	SwapLastLoginCountry(userID uuid.UUID, country string) (previous string, err error)

	// SetBlocked blocks an account, or gives its access back.
	SetBlocked(userID uuid.UUID, blocked bool) error

	// SetSoftLock sets a temporary account lock expiring at `until`.
	SetSoftLock(userID uuid.UUID, until time.Time) error

	// --- User sessions (per-device JWT tracking) ---

	// CreateUserSession records a newly issued JWT as a trackable session row.
	CreateUserSession(session UserSession) error

	// ListActiveUserSessions returns all non-expired sessions for a user ordered
	// by last_seen_at descending. Revoked sessions are included so the UI can
	// show recently terminated devices.
	ListActiveUserSessions(userID uuid.UUID) ([]UserSession, error)

	// TouchUserSession updates last_seen_at on a session. Best-effort; errors
	// should only be logged.
	TouchUserSession(jti uuid.UUID) error

	// IsSessionRevoked reports whether a session was revoked (false when it is unknown).
	IsSessionRevoked(jti uuid.UUID) (bool, error)

	// RevokeUserSession marks a session as revoked scoped to userID. Returns
	// the session's expires_at so the caller can set a Redis TTL.
	// Returns sql.ErrNoRows if the session does not exist or is already revoked.
	RevokeUserSession(jti, userID uuid.UUID) (expiresAt time.Time, err error)

	// RevokeAllUserSessions revokes every active session for userID. Returns
	// the revoked sessions so the caller can evict them from the key-value store.
	RevokeAllUserSessions(userID uuid.UUID) ([]UserSession, error)

	// SetPassword sets a new hashed password for any user (admin operation).
	SetPassword(userID uuid.UUID, password Password) error

	// IsSSO reports whether the user has at least one external identity (i.e.
	// authenticates via an SSO provider). Used to guard email/password self-service.
	IsSSO(userID uuid.UUID) (bool, error)

	// SetAvatar stores (or replaces) the user's profile-picture storage key and MIME type.
	SetAvatar(userID uuid.UUID, key, mime string) error
	// ClearAvatar removes the user's profile-picture reference (blob cleanup is the
	// caller's responsibility). Idempotent.
	ClearAvatar(userID uuid.UUID) error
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
