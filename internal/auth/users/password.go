package users

import (
	"errors"
)

var (
	ErrPasswordRequired     = errors.New("password-required")
	ErrPasswordInvalid      = errors.New("password-invalid")
	ErrConfirmationRequired = errors.New("confirmation-required")
	ErrConfirmationInvalid  = errors.New("confirmation-invalid")
)

const (
	PasswordMinLength = 8
	PasswordMaxLength = 64
)

type Password string

// IsValid checks if a password is valid
// * Password must not be empty
// * Password must not be shorter than 8 characters
// * Password must not be longer than 64 characters
func (p *Password) IsValid() (bool, error) {
	if p == nil {
		return false, ErrPasswordRequired
	}
	if *p == "" {
		return false, ErrPasswordRequired
	}
	if len(*p) < PasswordMinLength {
		return false, ErrPasswordInvalid
	}
	if len(*p) > PasswordMaxLength {
		return false, ErrPasswordInvalid
	}
	return true, nil
}

type Passwords struct {
	Password     Password `json:"password"`
	Confirmation Password `json:"confirmation"`
}

// IsValid checks if a password and a confirmation are valid
// * Passwords must not be empty
// * Passwords must be equal to password
func (p Passwords) IsValid() (bool, error) {
	ok, err := p.Password.IsValid()
	if !ok || err != nil {
		return false, err
	}

	ok, err = p.Confirmation.IsValid()
	if errors.Is(err, ErrPasswordRequired) {
		return false, ErrConfirmationRequired
	}
	if !ok || err != nil || p.Confirmation != p.Password {
		return false, ErrConfirmationInvalid
	}
	return true, nil
}
