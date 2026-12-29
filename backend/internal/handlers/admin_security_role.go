package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/Zapharaos/purch-backend/internal/audit"
	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/users"

	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// CreateRole godoc
//
//	@ID				CreateRole
//
//	@Summary		Create a new role
//	@Description	Create a new role. (Permission: <b>admin.roles.create</b>)
//	@Tags			Security, Role
//	@Accept			json
//	@Produce		json
//	@Param			role	body	roles.Role	true	"role (json)"
//	@Security		Bearer
//	@Success		200	{object}	roles.Role				"role"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role [post]
func CreateRole(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.roles.create") {
		return
	}

	var role roles.Role
	err := json.NewDecoder(r.Body).Decode(&role)
	if err != nil {
		zap.L().Warn("Role json decode", zap.Error(err))
		render.BadRequest(w, r, err)
		return
	}

	if ok, err := role.IsValid(); !ok {
		zap.L().Warn("Role is not valid", zap.Error(err))
		render.BadRequest(w, r, err)
		return
	}

	roleID, err := roles.R().Create(role)
	if err != nil {
		render.Error(w, r, err, "Create role")
		return
	}

	audit.SetResource(r, roleID)

	newRole, found, err := roles.R().Get(roleID)
	if err != nil {
		zap.L().Error("Cannot get role", zap.String("uuid", roleID.String()), zap.Error(err))
		render.Error(w, r, nil, "")
		return
	}
	if !found {
		zap.L().Error("Role not found after creation", zap.String("uuid", roleID.String()))
		render.Error(w, r, nil, "")
		return
	}

	render.JSON(w, r, newRole)
}

// GetRole godoc
//
//	@ID				GetRole
//
//	@Summary		Get a role
//	@Description	Get a role by id. (Permission: <b>admin.roles.read</b>)
//	@Tags			Security, Role
//	@Produce		json
//	@Param			id	path	string	true	"role id"	format(uuid)
//	@Security		Bearer
//	@Success		200	{object}	roles.Role				"role"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		404	{string}	string					"Role not found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role/{id} [get]
func GetRole(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	roleID, err := uuid.Parse(id)
	if err != nil {
		zap.L().Warn("Parse role id", zap.Error(err))
		render.BadRequest(w, r, fmt.Errorf("invalid role id"))
		return
	}

	if !CheckPermission(w, r, "admin.roles.read") {
		return
	}

	role, found, err := roles.R().Get(roleID)
	if err != nil {
		zap.L().Error("Cannot load role", zap.String("uuid", roleID.String()), zap.Error(err))
		render.Error(w, r, nil, "")
		return
	}

	if !found {
		zap.L().Debug("Role not found", zap.String("uuid", roleID.String()))
		w.WriteHeader(http.StatusNotFound)
		return
	}

	render.JSON(w, r, role)
}

// ListRoles godoc
//
//	@ID				ListRoles
//
//	@Summary		Get all roles
//	@Description	Gets a list of all roles. (Permission: <b>admin.roles.list</b>)
//	@Tags			Security, Role
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		roles.Role				"list of roles"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role [get]
func ListRoles(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.roles.list") {
		return
	}

	result, err := roles.R().GetAll()
	if err != nil {
		render.Error(w, r, err, "Get roles")
		return
	}

	render.JSON(w, r, result)
}

// GetRolesCount godoc
//
//	@ID				GetRolesCount
//
//	@Summary		Get the number of roles
//	@Description	Gets the number of roles. (Permission: <b>admin.roles.list</b>)
//	@Tags			Security, Role
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{object}	render.CountResponse	"count"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role/count [get]
func GetRolesCount(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.roles.list") {
		return
	}

	count, err := roles.R().GetCount()
	if err != nil {
		render.Error(w, r, err, "Get roles count")
		return
	}

	render.Count(w, r, count)
}

// UpdateRole godoc
//
//	@ID				UpdateRole
//
//	@Summary		Update role
//	@Description	Updates the role. (Permission: <b>admin.roles.update</b>)
//	@Tags			Security, Role
//	@Accept			json
//	@Produce		json
//	@Param			id		path	string		true	"role ID"
//	@Param			role	body	roles.Role	true	"role (json)"
//	@Security		Bearer
//	@Success		200	{object}	roles.Role				"role"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		409	{object}	render.ErrorResponse	"super-admin-role-protected"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role/{id} [put]
func UpdateRole(w http.ResponseWriter, r *http.Request) {
	roleID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	if !CheckPermission(w, r, "admin.roles.update") {
		return
	}

	var role roles.Role
	err := json.NewDecoder(r.Body).Decode(&role)
	if err != nil {
		zap.L().Warn("Role json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	role.Id = roleID

	if ok, err := role.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	if !canManageRoles(w, r, roleID) {
		return
	}

	if breaksSuperAdmin(w, r, func(stored roles.RoleWithPermissions) bool {
		return stored.Id == roleID && stored.Name != role.Name
	}) {
		return
	}

	err = roles.R().Update(role)
	if err != nil {
		render.Error(w, r, err, "Update role")
		return
	}

	role, found, err := roles.R().Get(roleID)
	if err != nil {
		zap.L().Error("Cannot get role", zap.String("uuid", roleID.String()), zap.Error(err))
		render.Error(w, r, nil, "")
		return
	}
	if !found {
		zap.L().Error("Role not found after update", zap.String("uuid", roleID.String()))
		render.Error(w, r, nil, "")
		return
	}

	render.JSON(w, r, role)
}

// DeleteRole godoc
//
//	@ID				DeleteRole
//
//	@Summary		Delete role
//	@Description	Deletes a role. (Permission: <b>admin.roles.delete</b>)
//	@Tags			Security, Role
//	@Produce		json
//	@Param			id	path	string	true	"role ID"	format(uuid)
//	@Security		Bearer
//	@Success		200	{string}	string					"status OK"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		409	{object}	render.ErrorResponse	"super-admin-role-protected"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role/{id} [delete]
func DeleteRole(w http.ResponseWriter, r *http.Request) {
	roleID, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.roles.delete") {
		return
	}

	if !canManageRoles(w, r, roleID) {
		return
	}

	if breaksSuperAdmin(w, r, func(role roles.RoleWithPermissions) bool { return role.Id == roleID }) {
		return
	}

	err := roles.R().Delete(roleID)
	if err != nil {
		render.Error(w, r, err, "Cannot delete role")
		return
	}

	render.OK(w, r)
}

// SetRolePermissions godoc
//
//	@ID				SetRolePermissions
//
//	@Summary		Set permissions for a given role
//	@Description	Updates the role. (Permission: <b>admin.roles.permissions.update</b>)
//	@Tags			Security, Role, Permission
//	@Accept			json
//	@Produce		json
//	@Param			id		path	string						true	"role ID"
//	@Param			role	body	[]permissions.Permission	true	"List of permissions (json)"
//	@Security		Bearer
//	@Success		200	{object}	roles.RoleWithPermissions	"role"
//	@Failure		400	{object}	render.ErrorResponse		"Bad Request"
//	@Failure		401	{string}	string						"Permission denied"
//	@Failure		409	{object}	render.ErrorResponse		"super-admin-role-protected"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/admin/security/role/{id}/permission [put]
func SetRolePermissions(w http.ResponseWriter, r *http.Request) {
	roleId, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.roles.permissions.update") {
		return
	}

	var perms []permissions.Permission
	err := json.NewDecoder(r.Body).Decode(&perms)
	if err != nil {
		zap.L().Warn("Permissions json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	if len(perms) > 250 {
		render.BadRequest(w, r, fmt.Errorf("too many permissions"))
		return
	}

	permissionUUIDs := make([]uuid.UUID, 0)
	for _, perm := range perms {
		// The value of the body is not trusted: only the id is stored.
		stored, found, err := permissions.R().Get(perm.Id)
		if err != nil {
			render.Error(w, r, err, "Set role permissions")
			return
		}
		if found && !holdsPermissions(w, r, []permissions.Permission{stored}) {
			return
		}
		permissionUUIDs = append(permissionUUIDs, perm.Id)
	}
	if !canManageRoles(w, r, roleId) {
		return
	}

	if breaksSuperAdmin(w, r, func(role roles.RoleWithPermissions) bool {
		return role.Id == roleId && slices.ContainsFunc(role.Permissions, func(held permissions.Permission) bool {
			return !slices.Contains(permissionUUIDs, held.Id)
		})
	}) {
		return
	}

	err = roles.R().SetRolePermissions(roleId, permissionUUIDs)
	if err != nil {
		render.Error(w, r, err, "Set role permissions")
		return
	}

	render.OK(w, r)
}

// GetRolePermissions godoc
//
//	@ID				GetRolePermissions
//
//	@Summary		Get all permissions for a specified role id
//	@Description	Gets a list of all role permissions. (Permission: <b>admin.roles.permissions.list</b>)
//	@Tags			Security, Role, Permission
//	@Produce		json
//	@Param			id	path	string	true	"role ID"	format(uuid)
//	@Security		Bearer
//	@Success		200	{array}		permissions.Permission	"list of permissions"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role/{id}/permission [get]
func GetRolePermissions(w http.ResponseWriter, r *http.Request) {
	roleId, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.roles.permissions.list") {
		return
	}

	perms, err := permissions.R().GetAllByRoleId(roleId)
	if err != nil {
		render.Error(w, r, err, "Get role permissions")
		return
	}

	render.JSON(w, r, perms)
}

// ListUsersForRole godoc
//
//	@ID				ListUsersForRole
//
//	@Summary		List all users for a specified role id
//	@Description	List all role users. (Permission: <b>admin.roles.users.list</b>)
//	@Tags			Security, Role, Users
//	@Produce		json
//	@Param			id	path	string	true	"role ID"
//	@Security		Bearer
//	@Success		200	{array}		users.User				"list of users"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role/{id}/user [get]
func ListUsersForRole(w http.ResponseWriter, r *http.Request) {
	roleId, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.roles.users.list") {
		return
	}

	roleUsers, err := users.R().GetUsersByRoleID(roleId)
	if err != nil {
		render.Error(w, r, err, "Get role users")
		return
	}

	render.JSON(w, r, roleUsers)
}

// AddUsersToRole godoc
//
//	@ID				AddUsersToRole
//
//	@Summary		Add users to a given role
//	@Description	Updates the role. (Permission: <b>admin.roles.users.update</b>)
//	@Tags			Security, Role, Users
//	@Accept			json
//	@Produce		json
//	@Param			id		path	string		true	"role ID"
//	@Param			role	body	[]string	true	"List of user UUIDs (json)"
//	@Security		Bearer
//	@Success		200	{string}	string					"status OK"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role/{id}/user [put]
func AddUsersToRole(w http.ResponseWriter, r *http.Request) {
	roleId, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.roles.users.update") {
		return
	}

	var userUUIDs []uuid.UUID
	err := json.NewDecoder(r.Body).Decode(&userUUIDs)
	if err != nil {
		zap.L().Warn("User UUIDs json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	if len(userUUIDs) == 0 {
		render.BadRequest(w, r, fmt.Errorf("empty user list"))
		return
	}

	if !canManageRoles(w, r, roleId) {
		return
	}

	err = users.R().AddUsersRole(userUUIDs, roleId)
	if err != nil {
		render.Error(w, r, err, "Set user roles")
		return
	}

	render.OK(w, r)
}

// RemoveUsersFromRole godoc
//
//	@ID				RemoveUsersFromRole
//
//	@Summary		Remove users from a given role
//	@Description	Updates the role. (Permission: <b>admin.roles.users.delete</b>)
//	@Tags			Security, Role, Users
//	@Accept			json
//	@Produce		json
//	@Param			id		path	string		true	"role ID"
//	@Param			role	body	[]string	true	"List of user UUIDs (json)"
//	@Security		Bearer
//	@Success		200	{string}	string					"status OK"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		409	{object}	render.ErrorResponse	"last-super-admin"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/role/{id}/user [delete]
func RemoveUsersFromRole(w http.ResponseWriter, r *http.Request) {
	roleId, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.roles.users.delete") {
		return
	}

	var userUUIDs []uuid.UUID
	err := json.NewDecoder(r.Body).Decode(&userUUIDs)
	if err != nil {
		zap.L().Warn("User UUIDs json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	if len(userUUIDs) == 0 {
		render.BadRequest(w, r, fmt.Errorf("empty user list"))
		return
	}

	if !canManageRoles(w, r, roleId) {
		return
	}

	err = users.R().RemoveUsersRole(userUUIDs, roleId)
	if errors.Is(err, users.ErrLastSuperAdmin) {
		render.Conflict(w, r, err)
		return
	}
	if err != nil {
		render.Error(w, r, err, "Delete user roles")
		return
	}

	render.OK(w, r)
}
