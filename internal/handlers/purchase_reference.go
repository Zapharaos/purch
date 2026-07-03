package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"go.uber.org/zap"
)

// parseKind reads and validates the {kind} path parameter.
func parseKind(w http.ResponseWriter, r *http.Request) (string, bool) {
	kind, ok := ParseParamString(w, r, "kind")
	if !ok {
		return "", false
	}
	if !purchases.IsValidKind(kind) {
		render.BadRequest(w, r, fmt.Errorf("invalid reference kind: %s", kind))
		return "", false
	}
	return kind, true
}

// ListReferences godoc
//
//	@ID				ListReferences
//	@Summary		List references of a kind
//	@Description	Lists the authenticated user's references (brand, platform, broker, category or tag).
//	@Tags			Purchases, References
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string	true	"reference kind"	Enums(brand, platform, broker, category, tag)
//	@Success		200		{array}		purchases.Reference		"references"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/references/{kind} [get]
func ListReferences(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	kind, ok := parseKind(w, r)
	if !ok {
		return
	}

	refs, err := purchases.R().ListReferences(userID, kind)
	if err != nil {
		render.Error(w, r, err, "List references")
		return
	}
	render.JSON(w, r, refs)
}

// CreateReference godoc
//
//	@ID				CreateReference
//	@Summary		Create a reference
//	@Description	Creates a reference of the given kind for the authenticated user.
//	@Tags			Purchases, References
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string				true	"reference kind"	Enums(brand, platform, broker, category, tag)
//	@Param			request	body		purchases.Reference	true	"reference payload (name, color)"
//	@Success		200		{object}	purchases.Reference		"created reference"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		409		{object}	render.ErrorResponse	"Conflict"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/references/{kind} [post]
func CreateReference(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	kind, ok := parseKind(w, r)
	if !ok {
		return
	}

	var ref purchases.Reference
	if err := json.NewDecoder(r.Body).Decode(&ref); err != nil {
		zap.L().Warn("Reference json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	ref.Kind = kind

	if ok, err := ref.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	id, err := purchases.R().CreateReference(userID, ref)
	if err != nil {
		if utils.UniqueViolation(err) != nil {
			render.Conflict(w, r, fmt.Errorf("a %s named %q already exists", kind, ref.Name))
			return
		}
		render.Error(w, r, err, "Create reference")
		return
	}

	ref.ID = id
	ref.UserID = userID
	render.JSON(w, r, ref)
}

// UpdateReference godoc
//
//	@ID				UpdateReference
//	@Summary		Update a reference
//	@Description	Updates the name/color of one of the authenticated user's references.
//	@Tags			Purchases, References
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string				true	"reference kind"	Enums(brand, platform, broker, category, tag)
//	@Param			id		path		string				true	"reference id"	format(uuid)
//	@Param			request	body		purchases.Reference	true	"reference payload (name, color)"
//	@Success		200		{object}	purchases.Reference		"updated reference"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		404		{string}	string					"Not Found"
//	@Failure		409		{object}	render.ErrorResponse	"Conflict"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/references/{kind}/{id} [put]
func UpdateReference(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	kind, ok := parseKind(w, r)
	if !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	var ref purchases.Reference
	if err := json.NewDecoder(r.Body).Decode(&ref); err != nil {
		zap.L().Warn("Reference json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	ref.ID = id
	ref.Kind = kind

	if ok, err := ref.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	if err := purchases.R().UpdateReference(userID, ref); err != nil {
		switch {
		case errors.Is(err, purchases.ErrReferenceNotFound):
			w.WriteHeader(http.StatusNotFound)
		case utils.UniqueViolation(err) != nil:
			render.Conflict(w, r, fmt.Errorf("a %s named %q already exists", kind, ref.Name))
		default:
			render.Error(w, r, err, "Update reference")
		}
		return
	}

	ref.UserID = userID
	render.JSON(w, r, ref)
}

// DeleteReference godoc
//
//	@ID				DeleteReference
//	@Summary		Delete a reference
//	@Description	Deletes one of the authenticated user's references. Purchases referencing it keep their other data (link is nulled or removed).
//	@Tags			Purchases, References
//	@Security		Bearer
//	@Param			kind	path	string	true	"reference kind"	Enums(brand, platform, broker, category, tag)
//	@Param			id		path	string	true	"reference id"	format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/references/{kind}/{id} [delete]
func DeleteReference(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if _, ok := parseKind(w, r); !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	if err := purchases.R().DeleteReference(userID, id); err != nil {
		if errors.Is(err, purchases.ErrReferenceNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Delete reference")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
