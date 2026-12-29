package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/audit"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"go.uber.org/zap"
)

// RegisterUser godoc
//
//	@ID			RegisterUser
//	@Summary	Register a new user
//	@Description	Creates a new user account from an email, password and personal information.
//	@Tags		Auth
//	@Accept		json
//	@Produce	json
//	@Param		user	body	users.UserFormRegister	true	"registration payload"
//	@Success	201	{string}	string					"Created"
//	@Failure	400	{object}	render.ErrorResponse	"Bad Request (includes email-already-exists, password-invalid, confirmation-invalid…)"
//	@Failure	404	{string}	string					"registration disabled (auth.registration.enabled=false)"
//	@Failure	500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router		/api/v1/auth/register [post]
func RegisterUser(w http.ResponseWriter, r *http.Request) {
	var form users.UserFormRegister
	if err := json.NewDecoder(r.Body).Decode(&form); err != nil {
		zap.L().Warn("RegisterUser json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	if ok, err := form.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	audit.SetUser(r, nil, form.Email)

	// Reject duplicate emails up front for a clearer error.
	exists, err := users.R().Exists(form.Email)
	if err != nil {
		zap.L().Error("RegisterUser.Exists", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}
	if exists {
		render.BadRequest(w, r, users.ErrEmailAlreadyExists)
		return
	}

	userID, err := users.R().Create(form)
	if err != nil {
		zap.L().Error("RegisterUser.Create", zap.Error(err))
		render.Error(w, r, err, "")
		return
	}

	audit.SetUser(r, &userID, form.Email)
	w.WriteHeader(http.StatusCreated)
}
