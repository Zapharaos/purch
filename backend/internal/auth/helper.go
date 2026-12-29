package auth

import (
	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// LoadFullUser loads a user with the roles. A blocked user is not found: every session and MCP token
// goes through here.
func LoadFullUser(userId uuid.UUID) (*users.UserWithRoles, bool, error) {
	if users.R() == nil {
		zap.L().Fatal("users repository is not initialized")
		return nil, false, nil
	}
	user, ok, err := users.R().Get(userId)
	if err != nil {
		return nil, false, err
	}
	if !ok || user.BlockedAt != nil {
		return nil, false, nil
	}

	fullRoles, err := LoadFullRoles(user.ID)
	if err != nil {
		return nil, false, err
	}

	return &users.UserWithRoles{
		User:  user,
		Roles: fullRoles,
	}, true, nil
}

// LoadFullRoles loads the roles from the database
func LoadFullRoles(userId uuid.UUID) ([]roles.RoleWithPermissions, error) {
	if roles.R() == nil {
		zap.L().Fatal("rolesByUserId repository is not initialized")
		return nil, nil
	}
	if permissions.R() == nil {
		zap.L().Fatal("permissions repository is not initialized")
		return nil, nil
	}
	rolesByUserId, err := roles.R().GetRolesByUserId(userId)
	if err != nil {
		return nil, err
	}

	result := make([]roles.RoleWithPermissions, 0)

	for _, role := range rolesByUserId {
		perms, err := permissions.R().GetAllByRoleId(role.Id)
		if err != nil {
			return nil, err
		}
		result = append(result, roles.RoleWithPermissions{
			Role:        role,
			Permissions: perms,
		})
	}

	return result, nil
}
