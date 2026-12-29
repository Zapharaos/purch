package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// GetUser godoc
//
//	@ID				GetUser
//
//	@Summary		Get a user
//	@Description	Get a user by id. (Permission: <b>admin.users.read</b>)
//	@Tags			Users
//	@Produce		json
//	@Param			id	path	string	true	"user id"	format(uuid)
//	@Security		Bearer
//	@Success		200	{object}	users.User				"user"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users/{id} [get]
func GetUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	userId, err := uuid.Parse(id)
	if err != nil {
		zap.L().Warn("Parse user id", zap.Error(err))
		render.BadRequest(w, r, fmt.Errorf("invalid user id"))
		return
	}

	if !CheckPermission(w, r, "admin.users.read") {
		return
	}

	user, found, err := users.R().Get(userId)
	if err != nil {
		zap.L().Error("Cannot load user", zap.String("uuid", userId.String()), zap.Error(err))
		render.Error(w, r, nil, "")
		return
	}

	if !found {
		zap.L().Debug("User not found", zap.String("uuid", userId.String()))
		w.WriteHeader(http.StatusNotFound)
		return
	}

	render.JSON(w, r, user)
}

// ListUsers godoc
//
//	@ID				ListUsers
//
//	@Summary		Get all users. (Permission: <b>admin.users.list</b>)
//	@Description	Gets a list of all users.
//	@Tags			Users
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		users.User				"list of users"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users [get]
func ListUsers(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.users.list") {
		return
	}

	result, err := users.R().GetAll()

	if err != nil {
		render.Error(w, r, err, "get users")
		return
	}

	render.JSON(w, r, result)
}

// UpdateUser godoc
//
//	@ID				UpdateUser
//
//	@Summary		Update user
//	@Description	Updates the user. (Permission: <b>admin.users.update</b>)
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Param			id		path	string		true	"user ID"
//	@Param			user	body	users.User	true	"user (json)"
//	@Security		Bearer
//	@Success		200	{object}	users.User				"user"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request / own-account-use-profile"
//	@Failure		403	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users/{id} [put]
func UpdateUser(w http.ResponseWriter, r *http.Request) {
	userId, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.update") {
		return
	}

	var user users.User
	err := json.NewDecoder(r.Body).Decode(&user)
	if err != nil {
		zap.L().Warn("User json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	user.ID = userId

	if ok, err := user.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	// Changing one's own email requires the current password (PUT /user/me/email).
	if self, _ := GetUserFromContext(r); self.ID == userId && self.Email != user.Email {
		render.BadRequest(w, r, ErrOwnAccount)
		return
	}

	// Verify if the user exists
	resultUser, emailFound, err := users.R().GetByEmail(user.Email)
	if err != nil {
		zap.L().Error("users.GetByEmail", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	// If the email already exists, return an error
	if emailFound && resultUser.ID != userId {
		render.BadRequest(w, r, users.ErrEmailAlreadyExists)
		return
	}

	if !canManageUser(w, r, userId) {
		return
	}

	err = users.R().Update(user)
	if err != nil {
		zap.L().Error("PutUser.Update", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	user, found, err := users.R().Get(userId)
	if err != nil {
		zap.L().Error("Cannot get user", zap.String("uuid", userId.String()), zap.Error(err))
		render.Error(w, r, nil, "")
		return
	}
	if !found {
		zap.L().Error("User not found after creation", zap.String("uuid", userId.String()))
		render.Error(w, r, nil, "")
		return
	}

	render.JSON(w, r, user)
}

// DeleteUser godoc
//
//	@ID				DeleteUser
//
//	@Summary		Delete user
//	@Description	Deletes a user. (Permission: <b>admin.users.delete</b>)
//	@Tags			Users
//	@Produce		json
//	@Param			id	path	string	true	"user ID"	format(uuid)
//	@Security		Bearer
//	@Success		204
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	render.ErrorResponse	"last-super-admin"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users/{id} [delete]
func DeleteUser(w http.ResponseWriter, r *http.Request) {
	userID, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.delete") {
		return
	}

	// Prevent self-deletion.
	admin, ok := GetUserFromContext(r)
	if !ok {
		zap.L().Warn("No context user provided", zap.String("uuid", userID.String()))
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if admin.ID == userID {
		render.BadRequest(w, r, fmt.Errorf("cannot delete yourself"))
		return
	}

	_, found, err := users.R().Get(userID)
	if err != nil {
		render.Error(w, r, err, "")
		return
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	if !canManageUser(w, r, userID) {
		return
	}

	if err := users.R().Delete(userID); errors.Is(err, users.ErrLastSuperAdmin) {
		render.Conflict(w, r, err)
		return
	} else if err != nil {
		zap.L().Error("DeleteUser", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// SetUserRoles godoc
//
//	@ID				SetUserRoles
//
//	@Summary		Set roles on a user
//	@Description	Set roles on a user. (Permission: <b>admin.users.roles.update</b>)
//	@Tags			Security, Users, Role
//	@Accept			json
//	@Produce		json
//	@Param			id		path	string				true	"user ID"
//	@Param			user	body	users.UserWithRoles	true	"user (json)"
//	@Security		Bearer
//	@Success		200	{object}	users.UserWithRoles		"user"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		409	{object}	render.ErrorResponse	"last-super-admin"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users/{id}/roles [put]
func SetUserRoles(w http.ResponseWriter, r *http.Request) {
	userId, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.roles.update") {
		return
	}

	var user users.UserWithRoles
	err := json.NewDecoder(r.Body).Decode(&user)
	if err != nil {
		zap.L().Warn("User json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	roleUUIDs := make([]uuid.UUID, 0)

	for _, role := range user.Roles {
		roleUUIDs = append(roleUUIDs, role.Id)
	}

	if !canManageUser(w, r, userId) || !canManageRoles(w, r, roleUUIDs...) {
		return
	}

	err = users.R().SetUserRoles(userId, roleUUIDs)
	if errors.Is(err, users.ErrLastSuperAdmin) {
		render.Conflict(w, r, err)
		return
	}
	if err != nil {
		zap.L().Error("PutUser.Update", zap.Error(err))
		render.Error(w, r, err, "Set roles on user")
		return
	}

	render.OK(w, r)
}

// GetUserRoles godoc
//
//	@ID				GetUserRoles
//
//	@Summary		Get all roles for a specified user id
//	@Description	Gets a list of all roles. (Permission: <b>admin.users.roles.list</b>)
//	@Tags			Security, Users, Role
//	@Produce		json
//	@Param			id	path	string	true	"user ID"	format(uuid)
//	@Security		Bearer
//	@Success		200	{array}		roles.RoleWithPermissions	"list of roles"
//	@Failure		400	{object}	render.ErrorResponse		"Bad Request"
//	@Failure		401	{string}	string						"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/admin/users/{id}/roles [get]
func GetUserRoles(w http.ResponseWriter, r *http.Request) {
	userId, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.roles.list") {
		return
	}

	roles, err := auth.LoadFullRoles(userId)
	if err != nil {
		render.Error(w, r, err, "Cannot load roles")
		return
	}

	render.JSON(w, r, roles)
}

// GetUsersCount godoc
//
//	@ID				GetUsersCount
//
//	@Summary		Get users count
//	@Description	Get the number of users. (Permission: <b>admin.users.list</b>)
//	@Tags			Users
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{object}	render.CountResponse	"count"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/users/count [get]
func GetUsersCount(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.users.list") {
		return
	}

	count, err := users.R().GetCount()
	if err != nil {
		render.Error(w, r, err, "Cannot get users count")
		return
	}

	render.Count(w, r, count)
}
