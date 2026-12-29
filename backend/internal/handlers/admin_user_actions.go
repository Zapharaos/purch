package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"go.uber.org/zap"
)

// ResetUserPassword godoc
//
//	@ID			ResetUserPassword
//	@Summary	Reset a user's password (admin)
//	@Description	Sets a new password for the target user without requiring the current one. Refused on one's own account, unless it is an SSO one. All active sessions and MCP tokens are revoked. Works for SSO users too (adds a local credential). (Permission: <b>admin.users.password</b>)
//	@Tags		Users
//	@Accept		json
//	@Param		id		path	string					true	"user ID"	format(uuid)
//	@Param		body	body	users.UserAdminPassword	true	"new password"
//	@Security	Bearer
//	@Success	204
//	@Failure	400	{object}	render.ErrorResponse	"Bad Request / own-account-use-profile"
//	@Failure	401	{string}	string					"Permission denied"
//	@Failure	404	{string}	string					"Not Found"
//	@Failure	500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router		/api/v1/admin/users/{id}/password [put]
func ResetUserPassword(w http.ResponseWriter, r *http.Request) {
	userID, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.password") {
		return
	}

	if _, found, err := users.R().Get(userID); err != nil {
		render.Error(w, r, err, "")
		return
	} else if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	// Changing one's own password requires the current one (PUT /user/me/password). An SSO
	// administrator has none: this is how they add a local credential.
	if selfID, _ := GetUserIDFromContext(r); selfID == userID {
		if isSSO, err := users.R().IsSSO(userID); err != nil {
			render.Error(w, r, err, "")
			return
		} else if !isSSO {
			render.BadRequest(w, r, ErrOwnAccount)
			return
		}
	}

	if !canManageUser(w, r, userID) {
		return
	}

	var form users.UserAdminPassword
	if err := json.NewDecoder(r.Body).Decode(&form); err != nil {
		render.BadRequest(w, r, nil)
		return
	}
	if ok, err := form.Password.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	if err := users.R().SetPassword(userID, form.Password); err != nil {
		zap.L().Error("ResetUserPassword", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	if err := auth.SignOutEverywhere(r.Context(), userID); err != nil {
		zap.L().Error("ResetUserPassword: failed to sign out everywhere", zap.Error(err))
	}

	w.WriteHeader(http.StatusNoContent)
}

// RevokeAdminUserSessions godoc
//
//	@ID			RevokeAdminUserSessions
//	@Summary	Revoke all sessions for a user (admin)
//	@Description	Revokes every active session for the target user, immediately invalidating all their tokens. (Permission: <b>admin.users.update</b>)
//	@Tags		Users
//	@Param		id	path	string	true	"user ID"	format(uuid)
//	@Security	Bearer
//	@Success	204
//	@Failure	400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure	403	{object}	render.ErrorResponse	"Permission denied / insufficient-privileges"
//	@Failure	404	{string}	string					"Not Found"
//	@Failure	500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router		/api/v1/admin/users/{id}/sessions [delete]
func RevokeAdminUserSessions(w http.ResponseWriter, r *http.Request) {
	userID, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.update") {
		return
	}

	if _, found, err := users.R().Get(userID); err != nil {
		render.Error(w, r, err, "")
		return
	} else if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	if !canManageUser(w, r, userID) {
		return
	}

	revoked, err := users.R().RevokeAllUserSessions(userID)
	if err != nil {
		zap.L().Error("RevokeAdminUserSessions", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	// Evict each session from the key-value store so the middleware rejects
	// in-flight tokens without waiting for their natural expiry.
	for _, s := range revoked {
		auth.RevokeSession(r.Context(), s.JTI.String(), time.Until(s.ExpiresAt))
	}

	w.WriteHeader(http.StatusNoContent)
}

// BlockUser godoc
//
//	@ID			BlockUser
//	@Summary	Block a user (admin)
//	@Description	Refuses every access to the account, which keeps its data. All active sessions and MCP tokens are revoked. Refused on one's own account and on the last super administrator. (Permission: <b>admin.users.update</b>)
//	@Tags		Users
//	@Param		id	path	string	true	"user ID"	format(uuid)
//	@Security	Bearer
//	@Success	204
//	@Failure	400	{object}	render.ErrorResponse	"Bad Request / cannot-block-self"
//	@Failure	403	{object}	render.ErrorResponse	"Permission denied / insufficient-privileges"
//	@Failure	404	{string}	string					"Not Found"
//	@Failure	409	{object}	render.ErrorResponse	"last-super-admin"
//	@Failure	500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router		/api/v1/admin/users/{id}/block [put]
func BlockUser(w http.ResponseWriter, r *http.Request) {
	setBlocked(w, r, true)
}

// UnblockUser godoc
//
//	@ID			UnblockUser
//	@Summary	Unblock a user (admin)
//	@Description	Lets a blocked user sign in again. (Permission: <b>admin.users.update</b>)
//	@Tags		Users
//	@Param		id	path	string	true	"user ID"	format(uuid)
//	@Security	Bearer
//	@Success	204
//	@Failure	400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure	403	{object}	render.ErrorResponse	"Permission denied / insufficient-privileges"
//	@Failure	404	{string}	string					"Not Found"
//	@Failure	500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router		/api/v1/admin/users/{id}/block [delete]
func UnblockUser(w http.ResponseWriter, r *http.Request) {
	setBlocked(w, r, false)
}

func setBlocked(w http.ResponseWriter, r *http.Request, blocked bool) {
	userID, ok := ParseParamUUID(w, r, "id")
	if !ok || !CheckPermission(w, r, "admin.users.update") {
		return
	}
	if selfID, _ := GetUserIDFromContext(r); selfID == userID {
		render.BadRequest(w, r, errors.New("cannot-block-self"))
		return
	}
	if _, found, err := users.R().Get(userID); err != nil {
		render.Error(w, r, err, "setBlocked")
		return
	} else if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if !canManageUser(w, r, userID) {
		return
	}
	if err := users.R().SetBlocked(userID, blocked); errors.Is(err, users.ErrLastSuperAdmin) {
		render.Conflict(w, r, err)
		return
	} else if err != nil {
		render.Error(w, r, err, "setBlocked")
		return
	}
	if blocked {
		if err := auth.SignOutEverywhere(r.Context(), userID); err != nil {
			zap.L().Error("BlockUser: failed to sign out everywhere", zap.Error(err))
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
