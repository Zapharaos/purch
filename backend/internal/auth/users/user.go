package users

import (
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// emailMaxLength is the size of the users.email column.
const emailMaxLength = 100

// NameMaxLength is the size of the users.first_name and last_name columns, in characters.
const NameMaxLength = 100

// isEmailValid reports whether s is a syntactically valid email address.
func isEmailValid(s string) bool {
	// The parser also accepts "Name <address>", which is not an address.
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && len(s) <= emailMaxLength
}

var (
	ErrEmailRequired      = errors.New("email-required")
	ErrEmailInvalid       = errors.New("email-invalid")
	ErrEmailAlreadyExists = errors.New("email-already-exists")
	ErrFirstNameRequired  = errors.New("firstname-required")
	ErrLastNameRequired   = errors.New("lastname-required")
	ErrUserIDInvalid      = errors.New("user-id-invalid")
	// ErrAccountLocked is returned by Authenticate when the account is under a
	// temporary soft lock due to repeated failed login attempts.
	ErrAccountLocked = errors.New("account-locked")
	// ErrAccountBlocked is returned at the login of an account blocked by an administrator.
	ErrAccountBlocked = errors.New("account-blocked")
	// ErrLastSuperAdmin is returned when a change would leave nobody to administer the instance.
	ErrLastSuperAdmin = errors.New("last-super-admin")
	// ErrInvalidCredentials is returned by Authenticate for an unknown email or a wrong password.
	ErrInvalidCredentials = errors.New("invalid-credentials")
	// ErrSSOEmailReadOnly is returned when an SSO user attempts to change their
	// email, which is owned by the identity provider.
	ErrSSOEmailReadOnly = errors.New("sso-email-read-only")
	// ErrSSOPasswordNotAllowed is returned when an SSO user attempts to set a
	// local password through the self-service flow.
	ErrSSOPasswordNotAllowed = errors.New("sso-password-not-allowed")
	// ErrBaseCurrencyInvalid is returned when the analytics base currency is not a
	// 3-letter ISO code.
	ErrBaseCurrencyInvalid = errors.New("base-currency-invalid")
)

type User struct {
	ID        uuid.UUID `json:"id"`
	Email     string    `json:"email"`
	FirstName string    `json:"firstName"`
	LastName  string    `json:"lastName"`
	// BaseCurrency is the ISO currency code all analytics amounts are converted into
	// (per-user). Defaults to EUR.
	BaseCurrency string `json:"baseCurrency"`
	// AvatarKey / AvatarMime are the storage key and MIME type of the user's profile
	// picture (NULL = none). Kept out of JSON; the client learns of the avatar via the
	// HasAvatar flag and streams the bytes from GET /me/avatar.
	AvatarKey  *string `json:"-"`
	AvatarMime *string `json:"-"`
	// HasAvatar is a derived flag exposed to clients so they know whether to render
	// (and fetch) the profile picture.
	HasAvatar bool `json:"hasAvatar"`
	// LockedUntil is set when a soft lock is active due to repeated failed logins.
	// Not serialized to JSON — callers should only expose the lock status, not the exact time.
	LockedUntil *time.Time `json:"-"`
	// BlockedAt is set while an administrator refuses every access to the account.
	BlockedAt *time.Time `json:"blockedAt,omitempty"`
	dbutils.ModelTimes
}

// FullName returns the full name of the user.
func (u *User) FullName() string {
	return u.FirstName + " " + u.LastName
}

// IsValid checks if a user is valid and has no missing mandatory PGFields
// * Email must not be empty
// * Email must be valid
// * FirstName must not be empty
// * LastName must not be empty
func (u *User) IsValid() (bool, error) {
	if err := ValidateEmail(u.Email); err != nil {
		return false, err
	}
	if u.FirstName == "" {
		return false, ErrFirstNameRequired
	}
	if u.LastName == "" {
		return false, ErrLastNameRequired
	}
	return true, nil
}

type UserWithRoles struct {
	User
	Roles []roles.RoleWithPermissions `json:"roles"`
	// IsSSO is only set by GET /user/me: the email and the password of an account linked
	// to an identity provider cannot be changed in Purch.
	IsSSO bool `json:"isSso"`
}

// HasPermission returns true if the user has the given permission.
// Wildcards (*) in permissions are supported.
func (u *UserWithRoles) HasPermission(permission string) bool {
	for _, r := range u.Roles {
		for _, p := range r.Permissions {
			if utils.MatchPermission(p.Value, permission) {
				return true
			}
		}
	}
	return false
}

type UserFormSignIn struct {
	User
	Password Password `json:"password"`
}

type UserFormRegister struct {
	User
	Passwords
}

// IsValid checks if a UserFormRegister input is valid and has no missing
// * User must be valid (see User struct)
// * Passwords must be valid (see Passwords struct)
func (u UserFormRegister) IsValid() (bool, error) {
	if ok, err := u.User.IsValid(); !ok {
		return false, err
	}
	if ok, err := u.Passwords.IsValid(); !ok {
		return false, err
	}
	return true, nil
}

type UserFormPasswords struct {
	UserID uuid.UUID `json:"id"`
	Passwords
}

// IsValid checks if a UserFormPasswords input is valid
// * UserID must be valid
// * Passwords must be valid (see Passwords struct)
func (u UserFormPasswords) IsValid() (bool, error) {
	if err := uuid.Validate(u.UserID.String()); err != nil {
		return false, ErrUserIDInvalid
	}
	if ok, err := u.Passwords.IsValid(); !ok {
		return false, err
	}
	return true, nil
}

// UserUpdateSelf has no email: changing it requires the current password (PUT /user/me/email).
type UserUpdateSelf struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	// BaseCurrency is the analytics base currency (ISO code). Empty defaults to EUR.
	BaseCurrency string `json:"baseCurrency"`
}

// Normalize defaults and upper-cases the base currency so lookups are consistent.
func (u *UserUpdateSelf) Normalize() {
	u.BaseCurrency = strings.ToUpper(strings.TrimSpace(u.BaseCurrency))
	if u.BaseCurrency == "" {
		u.BaseCurrency = "EUR"
	}
}

// ValidateEmail checks an email address on its own.
func ValidateEmail(email string) error {
	if email == "" {
		return ErrEmailRequired
	}
	if !isEmailValid(email) {
		return ErrEmailInvalid
	}
	return nil
}

// IsValid checks if a UserUpdateSelf input is valid
// * FirstName must not be empty
// * LastName must not be empty
// * BaseCurrency must be a 3-letter ISO code
func (u UserUpdateSelf) IsValid() (bool, error) {
	if u.FirstName == "" {
		return false, ErrFirstNameRequired
	}
	if u.LastName == "" {
		return false, ErrLastNameRequired
	}
	if u.BaseCurrency != "" && len(u.BaseCurrency) != 3 {
		return false, ErrBaseCurrencyInvalid
	}
	return true, nil
}

// UserAdminPassword is the payload for admin-initiated password reset.
type UserAdminPassword struct {
	Password Password `json:"password"`
}
