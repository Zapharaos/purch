package handlers

import (
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// GetUserSessions godoc
//
//	@ID			GetUserSessions
//	@Summary	List the authenticated user's active sessions
//	@Description	Returns all non-expired JWT sessions (devices) for the currently authenticated user, ordered by last activity. The current session is flagged with isCurrent: true.
//	@Tags		Auth
//	@Produce	json
//	@Security	Bearer
//	@Success	200	{array}		users.UserSession
//	@Failure	401	{string}	string
//	@Failure	500	{object}	render.ErrorResponse
//	@Router		/api/v1/user/me/sessions [get]
func GetUserSessions(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	currentJTI := GetJTIFromContext(r)

	sessions, err := users.R().ListActiveUserSessions(userID)
	if err != nil {
		zap.L().Error("GetUserSessions", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	for i := range sessions {
		sessions[i].IsCurrent = currentJTI != uuid.Nil && sessions[i].JTI == currentJTI
	}
	render.JSON(w, r, sessions)
}

// RevokeUserSession godoc
//
//	@ID			RevokeUserSession
//	@Summary	Revoke a specific user session
//	@Description	Revokes a JWT session by JTI. The session is immediately invalidated (via the key-value store) so subsequent requests using that token are rejected. Cannot be used to revoke the current session — use POST /user/logout instead.
//	@Tags		Auth
//	@Security	Bearer
//	@Param		jti	path	string	true	"session JTI"	format(uuid)
//	@Success	204
//	@Failure	400	{object}	render.ErrorResponse
//	@Failure	401	{string}	string
//	@Failure	404	{string}	string	"session not found or already revoked"
//	@Failure	500	{object}	render.ErrorResponse
//	@Router		/api/v1/user/me/sessions/{jti} [delete]
func RevokeUserSession(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	jti, err := uuid.Parse(chi.URLParam(r, "jti"))
	if err != nil {
		render.BadRequest(w, r, fmt.Errorf("invalid jti"))
		return
	}
	// Prevent revoking the current session via this endpoint — use /logout instead.
	if currentJTI := GetJTIFromContext(r); currentJTI != uuid.Nil && currentJTI == jti {
		render.BadRequest(w, r, fmt.Errorf("use POST /user/logout to end the current session"))
		return
	}

	expiresAt, err := users.R().RevokeUserSession(jti, userID)
	if err == sql.ErrNoRows {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		zap.L().Error("RevokeUserSession", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}
	ttl := time.Until(expiresAt)
	auth.RevokeSession(r.Context(), jti.String(), ttl)
	w.WriteHeader(http.StatusNoContent)
}

// GetAdminUserSessions godoc
//
//	@ID			GetAdminUserSessions
//	@Summary	List sessions for a specific user (admin)
//	@Description	Returns all non-expired JWT sessions for the given user. (Permission: admin.users.read)
//	@Tags		Admin
//	@Produce	json
//	@Security	Bearer
//	@Param		id	path	string	true	"user id"	format(uuid)
//	@Success	200	{array}		users.UserSession
//	@Failure	400	{object}	render.ErrorResponse
//	@Failure	401	{string}	string
//	@Failure	500	{object}	render.ErrorResponse
//	@Router		/api/v1/admin/users/{id}/sessions [get]
func GetAdminUserSessions(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.users.read") {
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		render.BadRequest(w, r, fmt.Errorf("invalid user id"))
		return
	}
	sessions, err := users.R().ListActiveUserSessions(userID)
	if err != nil {
		zap.L().Error("GetAdminUserSessions", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}
	render.JSON(w, r, sessions)
}

// RevokeAdminUserSession godoc
//
//	@ID			RevokeAdminUserSession
//	@Summary	Revoke a specific user session (admin)
//	@Description	Admin revokes a JWT session of the user by JTI. (Permission: admin.users.update)
//	@Tags		Admin
//	@Security	Bearer
//	@Param		id	path	string	true	"user id"	format(uuid)
//	@Param		jti	path	string	true	"session JTI"	format(uuid)
//	@Success	204
//	@Failure	400	{object}	render.ErrorResponse
//	@Failure	403	{object}	render.ErrorResponse	"Permission denied / insufficient-privileges"
//	@Failure	404	{string}	string
//	@Failure	500	{object}	render.ErrorResponse
//	@Router		/api/v1/admin/users/{id}/sessions/{jti} [delete]
func RevokeAdminUserSession(w http.ResponseWriter, r *http.Request) {
	userID, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.update") {
		return
	}
	jti, err := uuid.Parse(chi.URLParam(r, "jti"))
	if err != nil {
		render.BadRequest(w, r, fmt.Errorf("invalid jti"))
		return
	}
	if !canManageUser(w, r, userID) {
		return
	}
	expiresAt, err := users.R().RevokeUserSession(jti, userID)
	if err == sql.ErrNoRows {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		zap.L().Error("RevokeAdminUserSession", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}
	auth.RevokeSession(r.Context(), jti.String(), time.Until(expiresAt))
	w.WriteHeader(http.StatusNoContent)
}
