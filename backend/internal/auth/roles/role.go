package roles

import (
	"errors"
	"fmt"

	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/google/uuid"
)

// SuperAdmin is the role with every permission, created by the seeds.
const SuperAdmin = "super_admin"

// ErrSuperAdminProtected is returned when a change would take the super_admin role apart.
var ErrSuperAdminProtected = errors.New("super-admin-role-protected")

type Role struct {
	Id               uuid.UUID `json:"id" db:"id"`
	Name             string    `json:"name" db:"name"`
	IsAddedByDefault bool      `json:"isAddedByDefault" db:"is_added_by_default"`
}

// IsValid checks if a role is valid and has no missing mandatory fields
func (r Role) IsValid() (bool, error) {
	if r.Name == "" {
		return false, fmt.Errorf("missing name")
	}
	if len(r.Name) < 3 {
		return false, fmt.Errorf("name is too short (less than 3 characters)")
	}
	return true, nil
}

type RoleWithPermissions struct {
	Role
	Permissions []permissions.Permission `json:"permissions"`
}
