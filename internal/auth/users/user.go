package users

import (
	"errors"
	"net/mail"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// isEmailValid reports whether s is a syntactically valid email address.
func isEmailValid(s string) bool {
	_, err := mail.ParseAddress(s)
	return err == nil
}

var (
	ErrEmailRequired       = errors.New("email-required")
	ErrEmailInvalid        = errors.New("email-invalid")
	ErrEmailAlreadyExists  = errors.New("email-already-exists")
	ErrFirstNameRequired   = errors.New("firstname-required")
	ErrLastNameRequired    = errors.New("lastname-required")
	ErrCheckboxInvalid     = errors.New("checkbox-invalid")
	ErrUserIDInvalid       = errors.New("user-id-invalid")
	ErrDateOfBirthRequired = errors.New("date-of-birth-required")
	ErrDateOfBirthFuture   = errors.New("date-of-birth-future")
	ErrUserLimited         = errors.New("user-limited")
	// ErrAccountLocked is returned by Authenticate when the account is under a
	// temporary soft lock due to repeated failed login attempts.
	ErrAccountLocked = errors.New("account-locked")
)

type User struct {
	ID              uuid.UUID  `json:"id"`
	Email           string     `json:"email"`
	FirstName       string     `json:"firstName"`
	LastName        string     `json:"lastName"`
	DateOfBirth     utils.Date `json:"dateOfBirth" swaggertype:"string" format:"date" example:"1990-01-15"`
	TermsID         *uuid.UUID `json:"termsId,omitempty"`
	TermsAcceptedAt *time.Time `json:"termsAcceptedAt,omitempty"`
	// LimitedAt records when RGPD Art. 18 restriction was applied.
	// Non-nil means the account is currently restricted (write operations blocked).
	LimitedAt *time.Time `json:"limitedAt,omitempty"`
	// LockedUntil is set when a soft lock is active due to repeated failed logins.
	// Not serialized to JSON — callers should only expose the lock status, not the exact time.
	LockedUntil *time.Time `json:"-"`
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
// * DateOfBirth must not be empty
// * DateOfBirth must not be in the future
func (u *User) IsValid() (bool, error) {
	if u.Email == "" {
		return false, ErrEmailRequired
	}
	if !isEmailValid(u.Email) {
		return false, ErrEmailInvalid
	}
	if u.FirstName == "" {
		return false, ErrFirstNameRequired
	}
	if u.LastName == "" {
		return false, ErrLastNameRequired
	}
	if ok, err := ValidateDateOfBirth(u.DateOfBirth); !ok {
		return false, err
	}
	return true, nil
}

type UserWithRoles struct {
	User
	Roles []roles.RoleWithPermissions `json:"roles"`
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
	Checkbox bool `json:"checkbox"`
}

// IsValid checks if a UserFormRegister input is valid and has no missing
// * User must be valid (see User struct)
// * Passwords must be valid (see Passwords struct)
// * Checkbox must be true
func (u UserFormRegister) IsValid() (bool, error) {
	if ok, err := u.User.IsValid(); !ok {
		return false, err
	}
	if ok, err := u.Passwords.IsValid(); !ok {
		return false, err
	}
	if !u.Checkbox {
		return false, ErrCheckboxInvalid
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

type UserUpdateSelf struct {
	FirstName   string     `json:"firstName"`
	LastName    string     `json:"lastName"`
	Email       string     `json:"email"`
	DateOfBirth utils.Date `json:"dateOfBirth" swaggertype:"string" format:"date" example:"1990-01-15"`
}

// IsValid checks if a UserUpdateSelf input is valid
// * Email must not be empty
// * Email must be valid
// * FirstName must not be empty
// * LastName must not be empty
// * DateOfBirth must not be empty
// * DateOfBirth must not be in the future
func (u UserUpdateSelf) IsValid() (bool, error) {
	if u.Email == "" {
		return false, ErrEmailRequired
	}
	if !isEmailValid(u.Email) {
		return false, ErrEmailInvalid
	}
	if u.FirstName == "" {
		return false, ErrFirstNameRequired
	}
	if u.LastName == "" {
		return false, ErrLastNameRequired
	}
	if ok, err := ValidateDateOfBirth(u.DateOfBirth); !ok {
		return false, err
	}
	return true, nil
}

// ValidateDateOfBirth checks if a date of birth is valid
// * Date must not be empty/zero
// * Date must not be in the future
func ValidateDateOfBirth(dob utils.Date) (bool, error) {
	if dob.IsZero() {
		return false, ErrDateOfBirthRequired
	}
	if dob.Time.After(time.Now()) {
		return false, ErrDateOfBirthFuture
	}
	return true, nil
}
