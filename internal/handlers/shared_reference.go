package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// parseSharedKind reads and validates the {kind} path parameter against the shared
// reference kinds (brand, platform, broker, payment_method).
func parseSharedKind(w http.ResponseWriter, r *http.Request) (string, bool) {
	kind, ok := ParseParamString(w, r, "kind")
	if !ok {
		return "", false
	}
	if !purchases.IsValidSharedKind(kind) {
		render.BadRequest(w, r, fmt.Errorf("invalid shared reference kind: %s", kind))
		return "", false
	}
	return kind, true
}

// sharedReferenceNameInput is the create/resolve/update payload (name only; kind
// comes from the path, ids are server-assigned).
type sharedReferenceNameInput struct {
	Name string `json:"name"`
}

// ListSharedReferences godoc
//
//	@ID				ListSharedReferences
//	@Summary		List shared references of a kind
//	@Description	Lists the application-wide catalog of shared references (brand, platform, broker or payment_method). Visible to any authenticated user.
//	@Tags			Purchases, References
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string	true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Success		200		{array}		purchases.SharedReference	"shared references"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/shared-references/{kind} [get]
func ListSharedReferences(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserIDFromContext(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	kind, ok := parseSharedKind(w, r)
	if !ok {
		return
	}

	refs, err := purchases.R().ListSharedReferences(kind)
	if err != nil {
		render.Error(w, r, err, "List shared references")
		return
	}
	render.JSON(w, r, refs)
}

// ResolveSharedReference godoc
//
//	@ID				ResolveSharedReference
//	@Summary		Find-or-create a shared reference
//	@Description	Returns the shared reference matching the given name (case-insensitive), creating it in the global catalog if it does not exist yet. This is the crowd-source entry point: any authenticated user contributes to the shared catalog.
//	@Tags			Purchases, References
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string						true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			request	body		sharedReferenceNameInput	true	"reference name"
//	@Success		200		{object}	purchases.SharedReference	"resolved reference"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/shared-references/{kind} [post]
func ResolveSharedReference(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserIDFromContext(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	kind, ok := parseSharedKind(w, r)
	if !ok {
		return
	}

	var in sharedReferenceNameInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		zap.L().Warn("Shared reference json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	id, err := purchases.R().ResolveSharedReference(kind, in.Name)
	if err != nil {
		if errors.Is(err, purchases.ErrSharedReferenceNameRequired) {
			render.BadRequest(w, r, err)
			return
		}
		render.Error(w, r, err, "Resolve shared reference")
		return
	}

	render.JSON(w, r, purchases.SharedReference{ID: id, Kind: kind, Name: in.Name})
}

// AdminListSharedReferences godoc
//
//	@ID				AdminListSharedReferences
//	@Summary		List shared references with usage (admin)
//	@Description	Lists the shared references of a kind, each with its usage counts (purchases + subscriptions referencing it). (Permission: <b>admin.references.list</b>)
//	@Tags			Security, References
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string	true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Success		200		{array}		purchases.SharedReferenceWithUsage	"shared references with usage"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Permission denied"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind} [get]
func AdminListSharedReferences(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.list") {
		return
	}
	kind, ok := parseSharedKind(w, r)
	if !ok {
		return
	}

	refs, err := purchases.R().ListSharedReferencesWithUsage(kind)
	if err != nil {
		render.Error(w, r, err, "Admin list shared references")
		return
	}
	render.JSON(w, r, refs)
}

// AdminGetSharedReference godoc
//
//	@ID				AdminGetSharedReference
//	@Summary		Read a shared reference with usage (admin)
//	@Description	Returns a single shared reference together with its usage counts. (Permission: <b>admin.references.read</b>)
//	@Tags			Security, References
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string	true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path		string	true	"reference id"	format(uuid)
//	@Success		200		{object}	purchases.SharedReferenceWithUsage	"shared reference with usage"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Permission denied"
//	@Failure		404		{string}	string					"Not Found"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind}/{id} [get]
func AdminGetSharedReference(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.read") {
		return
	}
	kind, ok := parseSharedKind(w, r)
	if !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	ref, found, err := purchases.R().GetSharedReference(id)
	if err != nil {
		render.Error(w, r, err, "Admin get shared reference")
		return
	}
	if !found || ref.Kind != kind {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	usage, err := purchases.R().SharedReferenceUsage(id)
	if err != nil {
		render.Error(w, r, err, "Admin shared reference usage")
		return
	}
	render.JSON(w, r, purchases.SharedReferenceWithUsage{SharedReference: ref, Usage: usage})
}

// sharedReferenceMergeInput is the merge payload: the id of the reference the
// current one should be merged into.
type sharedReferenceMergeInput struct {
	TargetID string `json:"targetId"`
}

// AdminMergeSharedReferences godoc
//
//	@ID				AdminMergeSharedReferences
//	@Summary		Merge two shared references (admin)
//	@Description	Repoints every purchase/subscription from the reference {id} onto the target reference (same kind), then deletes {id}. Used to deduplicate the crowd-sourced catalog. (Permission: <b>admin.references.delete</b>)
//	@Tags			Security, References
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string						true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path		string						true	"source reference id (removed)"	format(uuid)
//	@Param			request	body		sharedReferenceMergeInput	true	"target reference id"
//	@Success		204
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind}/{id}/merge [post]
func AdminMergeSharedReferences(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.delete") {
		return
	}
	if _, ok := parseSharedKind(w, r); !ok {
		return
	}
	sourceID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	var in sharedReferenceMergeInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		zap.L().Warn("Shared reference merge json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}
	targetID, err := uuid.Parse(in.TargetID)
	if err != nil {
		render.BadRequest(w, r, fmt.Errorf("invalid targetId: %s", in.TargetID))
		return
	}

	if err := purchases.R().MergeSharedReferences(sourceID, targetID); err != nil {
		switch {
		case errors.Is(err, purchases.ErrSharedReferenceNotFound):
			w.WriteHeader(http.StatusNotFound)
		case errors.Is(err, purchases.ErrSharedReferenceMergeSame),
			errors.Is(err, purchases.ErrSharedReferenceMergeKind):
			render.BadRequest(w, r, err)
		default:
			render.Error(w, r, err, "Admin merge shared references")
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// AdminCreateSharedReference godoc
//
//	@ID				AdminCreateSharedReference
//	@Summary		Create a shared reference (admin)
//	@Description	Creates a shared reference of the given kind. (Permission: <b>admin.references.create</b>)
//	@Tags			Security, References
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string						true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			request	body		sharedReferenceNameInput	true	"reference name"
//	@Success		200		{object}	purchases.SharedReference	"created reference"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Permission denied"
//	@Failure		409		{object}	render.ErrorResponse	"Conflict"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind} [post]
func AdminCreateSharedReference(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.create") {
		return
	}
	kind, ok := parseSharedKind(w, r)
	if !ok {
		return
	}

	var in sharedReferenceNameInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		zap.L().Warn("Shared reference json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	ref := purchases.SharedReference{Kind: kind, Name: in.Name}
	if ok, err := ref.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	id, err := purchases.R().CreateSharedReference(ref)
	if err != nil {
		if utils.UniqueViolation(err) != nil {
			render.Conflict(w, r, fmt.Errorf("a %s named %q already exists", kind, ref.Name))
			return
		}
		render.Error(w, r, err, "Admin create shared reference")
		return
	}

	ref.ID = id
	render.JSON(w, r, ref)
}

// AdminUpdateSharedReference godoc
//
//	@ID				AdminUpdateSharedReference
//	@Summary		Update a shared reference (admin)
//	@Description	Renames a shared reference. (Permission: <b>admin.references.update</b>)
//	@Tags			Security, References
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string						true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path		string						true	"reference id"	format(uuid)
//	@Param			request	body		sharedReferenceNameInput	true	"reference name"
//	@Success		200		{object}	purchases.SharedReference	"updated reference"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Permission denied"
//	@Failure		404		{string}	string					"Not Found"
//	@Failure		409		{object}	render.ErrorResponse	"Conflict"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind}/{id} [put]
func AdminUpdateSharedReference(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.update") {
		return
	}
	kind, ok := parseSharedKind(w, r)
	if !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	var in sharedReferenceNameInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		zap.L().Warn("Shared reference json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	ref := purchases.SharedReference{ID: id, Kind: kind, Name: in.Name}
	if ok, err := ref.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}

	if err := purchases.R().UpdateSharedReference(ref); err != nil {
		switch {
		case errors.Is(err, purchases.ErrSharedReferenceNotFound):
			w.WriteHeader(http.StatusNotFound)
		case utils.UniqueViolation(err) != nil:
			render.Conflict(w, r, fmt.Errorf("a %s named %q already exists", kind, ref.Name))
		default:
			render.Error(w, r, err, "Admin update shared reference")
		}
		return
	}

	render.JSON(w, r, ref)
}

// AdminDeleteSharedReference godoc
//
//	@ID				AdminDeleteSharedReference
//	@Summary		Delete a shared reference (admin)
//	@Description	Deletes a shared reference. Purchases/subscriptions referencing it keep their other data (single-valued FKs are nulled, payment-method links removed). (Permission: <b>admin.references.delete</b>)
//	@Tags			Security, References
//	@Security		Bearer
//	@Param			kind	path	string	true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path	string	true	"reference id"	format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind}/{id} [delete]
func AdminDeleteSharedReference(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.delete") {
		return
	}
	if _, ok := parseSharedKind(w, r); !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	if err := purchases.R().DeleteSharedReference(id); err != nil {
		if errors.Is(err, purchases.ErrSharedReferenceNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Admin delete shared reference")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
