package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/notebooks"
	"github.com/google/uuid"
)

// notebookError maps notebook domain errors to HTTP responses.
func notebookError(w http.ResponseWriter, r *http.Request, err error, op string) {
	switch {
	case errors.Is(err, notebooks.ErrNotFound), errors.Is(err, notebooks.ErrSectionNotFound),
		errors.Is(err, notebooks.ErrEntryNotFound), errors.Is(err, notebooks.ErrPurchaseNotFound),
		errors.Is(err, notebooks.ErrSubscriptionNotFound):
		render.NotFound(w, r, err)
	case errors.Is(err, notebooks.ErrEntryConflict), errors.Is(err, notebooks.ErrSectionNameTaken):
		render.Conflict(w, r, err)
	case errors.Is(err, notebooks.ErrItemInvalid), errors.Is(err, notebooks.ErrSectionOrder),
		errors.Is(err, notebooks.ErrTargetInvalid):
		render.BadRequest(w, r, err)
	default:
		render.Error(w, r, err, op)
	}
}

// notebookOwner parses {id} for an authenticated user.
func notebookOwner(w http.ResponseWriter, r *http.Request) (userID, notebookID uuid.UUID, ok bool) {
	userID, ok = GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	notebookID, ok = ParseParamUUID(w, r, "id")
	return
}

// renderNotebookDetail answers with the fresh detail of a notebook.
func renderNotebookDetail(w http.ResponseWriter, r *http.Request, userID, notebookID uuid.UUID, op string) {
	detail, found, err := notebooks.LoadDetail(userID, notebookID)
	if err != nil {
		render.Error(w, r, err, op)
		return
	}
	if !found {
		render.NotFound(w, r, notebooks.ErrNotFound)
		return
	}
	render.JSON(w, r, detail)
}

func decodeNotebookInput(w http.ResponseWriter, r *http.Request) (notebooks.Input, bool) {
	var in notebooks.Input
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return in, false
	}
	in.Normalize()
	if ok, err := in.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return in, false
	}
	return in, true
}

func decodeSectionInput(w http.ResponseWriter, r *http.Request) (notebooks.SectionInput, bool) {
	var in notebooks.SectionInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return in, false
	}
	in.Normalize()
	if ok, err := in.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return in, false
	}
	return in, true
}

// ListNotebooks godoc
//
//	@ID				ListNotebooks
//	@Summary		List your notebooks
//	@Description	Every notebook of the user (archived last) with its totals, as cards.
//	@Tags			Notebooks
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		notebooks.Summary
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/notebooks [get]
func ListNotebooks(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	out, err := notebooks.LoadSummaries(userID)
	if err != nil {
		render.Error(w, r, err, "ListNotebooks")
		return
	}
	render.JSON(w, r, out)
}

// CreateNotebook godoc
//
//	@ID				CreateNotebook
//	@Summary		Create a notebook
//	@Tags			Notebooks
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body		notebooks.Input	true	"notebook"
//	@Success		200		{object}	notebooks.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/notebooks [post]
func CreateNotebook(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	in, ok := decodeNotebookInput(w, r)
	if !ok {
		return
	}
	id, err := notebooks.R().Create(userID, in)
	if err != nil {
		render.Error(w, r, err, "CreateNotebook")
		return
	}
	renderNotebookDetail(w, r, userID, id, "CreateNotebook.Get")
}

// GetNotebook godoc
//
//	@ID				GetNotebook
//	@Summary		Get a notebook
//	@Description	The notebook with its sections, its entries (whole purchases or single items, with what each one cost) and the totals per section and overall.
//	@Tags			Notebooks
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"notebook id"	format(uuid)
//	@Success		200	{object}	notebooks.Detail
//	@Failure		401	{string}	string	"Unauthorized"
//	@Failure		404	{string}	string	"Not Found"
//	@Router			/api/v1/user/notebooks/{id} [get]
func GetNotebook(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	renderNotebookDetail(w, r, userID, id, "GetNotebook")
}

// UpdateNotebook godoc
//
//	@ID				UpdateNotebook
//	@Summary		Update a notebook
//	@Description	Full replace of the notebook fields (name, description, color, icon, budget, currency, archived).
//	@Tags			Notebooks
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string			true	"notebook id"	format(uuid)
//	@Param			body	body		notebooks.Input	true	"notebook"
//	@Success		200		{object}	notebooks.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{string}	string					"Not Found"
//	@Router			/api/v1/user/notebooks/{id} [put]
func UpdateNotebook(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	in, ok := decodeNotebookInput(w, r)
	if !ok {
		return
	}
	if err := notebooks.R().Update(userID, id, in); err != nil {
		notebookError(w, r, err, "UpdateNotebook")
		return
	}
	renderNotebookDetail(w, r, userID, id, "UpdateNotebook.Get")
}

// DeleteNotebook godoc
//
//	@ID				DeleteNotebook
//	@Summary		Delete a notebook
//	@Description	Removes the notebook, its sections and entries. The purchases themselves are untouched.
//	@Tags			Notebooks
//	@Security		Bearer
//	@Param			id	path	string	true	"notebook id"	format(uuid)
//	@Success		204
//	@Failure		404	{string}	string	"Not Found"
//	@Router			/api/v1/user/notebooks/{id} [delete]
func DeleteNotebook(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	if err := notebooks.R().Delete(userID, id); err != nil {
		notebookError(w, r, err, "DeleteNotebook")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CreateNotebookSection godoc
//
//	@ID				CreateNotebookSection
//	@Summary		Add a section to a notebook
//	@Description	Sections are the notebook's own labels (CPU, GPU, RAM…); names are unique within a notebook.
//	@Tags			Notebooks
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string					true	"notebook id"	format(uuid)
//	@Param			body	body		notebooks.SectionInput	true	"section"
//	@Success		200		{object}	notebooks.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{string}	string					"Not Found"
//	@Failure		409		{object}	render.ErrorResponse	"Conflict"
//	@Router			/api/v1/user/notebooks/{id}/sections [post]
func CreateNotebookSection(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	in, ok := decodeSectionInput(w, r)
	if !ok {
		return
	}
	if _, err := notebooks.R().CreateSection(userID, id, in); err != nil {
		notebookError(w, r, err, "CreateNotebookSection")
		return
	}
	renderNotebookDetail(w, r, userID, id, "CreateNotebookSection.Get")
}

// UpdateNotebookSection godoc
//
//	@ID				UpdateNotebookSection
//	@Summary		Rename / recolor a notebook section
//	@Tags			Notebooks
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id			path		string					true	"notebook id"	format(uuid)
//	@Param			sectionId	path		string					true	"section id"	format(uuid)
//	@Param			body		body		notebooks.SectionInput	true	"section"
//	@Success		200			{object}	notebooks.Detail
//	@Failure		400			{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404			{string}	string					"Not Found"
//	@Failure		409			{object}	render.ErrorResponse	"Conflict"
//	@Router			/api/v1/user/notebooks/{id}/sections/{sectionId} [put]
func UpdateNotebookSection(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	sectionID, ok := ParseParamUUID(w, r, "sectionId")
	if !ok {
		return
	}
	in, ok := decodeSectionInput(w, r)
	if !ok {
		return
	}
	if err := notebooks.R().UpdateSection(userID, id, sectionID, in); err != nil {
		notebookError(w, r, err, "UpdateNotebookSection")
		return
	}
	renderNotebookDetail(w, r, userID, id, "UpdateNotebookSection.Get")
}

// DeleteNotebookSection godoc
//
//	@ID				DeleteNotebookSection
//	@Summary		Delete a notebook section
//	@Description	Its entries stay in the notebook, without section.
//	@Tags			Notebooks
//	@Produce		json
//	@Security		Bearer
//	@Param			id			path		string	true	"notebook id"	format(uuid)
//	@Param			sectionId	path		string	true	"section id"	format(uuid)
//	@Success		200			{object}	notebooks.Detail
//	@Failure		404			{string}	string	"Not Found"
//	@Router			/api/v1/user/notebooks/{id}/sections/{sectionId} [delete]
func DeleteNotebookSection(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	sectionID, ok := ParseParamUUID(w, r, "sectionId")
	if !ok {
		return
	}
	if err := notebooks.R().DeleteSection(userID, id, sectionID); err != nil {
		notebookError(w, r, err, "DeleteNotebookSection")
		return
	}
	renderNotebookDetail(w, r, userID, id, "DeleteNotebookSection.Get")
}

// ReorderNotebookSections godoc
//
//	@ID				ReorderNotebookSections
//	@Summary		Reorder the sections of a notebook
//	@Description	Takes the full ordered list of the notebook's section ids.
//	@Tags			Notebooks
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string					true	"notebook id"	format(uuid)
//	@Param			body	body		notebooks.SectionOrder	true	"ordered section ids"
//	@Success		200		{object}	notebooks.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{string}	string					"Not Found"
//	@Router			/api/v1/user/notebooks/{id}/sections/order [put]
func ReorderNotebookSections(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	var body notebooks.SectionOrder
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if err := notebooks.R().ReorderSections(userID, id, body.SectionIDs); err != nil {
		notebookError(w, r, err, "ReorderNotebookSections")
		return
	}
	renderNotebookDetail(w, r, userID, id, "ReorderNotebookSections.Get")
}

// AddNotebookEntries godoc
//
//	@ID				AddNotebookEntries
//	@Summary		File a purchase in a notebook
//	@Description	Files the whole purchase (itemIds empty) or the listed items of it, optionally under a section. 409 when the purchase is already filed in a way that would count it twice (whole vs items, or the same item again).
//	@Tags			Notebooks
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string					true	"notebook id"	format(uuid)
//	@Param			body	body		notebooks.EntryInput	true	"entry"
//	@Success		200		{object}	notebooks.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{string}	string					"Not Found"
//	@Failure		409		{object}	render.ErrorResponse	"Conflict"
//	@Router			/api/v1/user/notebooks/{id}/entries [post]
func AddNotebookEntries(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	var in notebooks.EntryInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if ok, err := in.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}
	if _, err := notebooks.R().AddEntries(userID, id, in); err != nil {
		notebookError(w, r, err, "AddNotebookEntries")
		return
	}
	renderNotebookDetail(w, r, userID, id, "AddNotebookEntries.Get")
}

// UpdateNotebookEntry godoc
//
//	@ID				UpdateNotebookEntry
//	@Summary		Move a notebook entry to another section / edit its note
//	@Description	Partial update: sectionId (null = no section) and/or note.
//	@Tags			Notebooks
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string					true	"notebook id"	format(uuid)
//	@Param			entryId	path		string					true	"entry id"		format(uuid)
//	@Param			body	body		notebooks.EntryPatch	true	"patch"
//	@Success		200		{object}	notebooks.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{string}	string					"Not Found"
//	@Router			/api/v1/user/notebooks/{id}/entries/{entryId} [patch]
func UpdateNotebookEntry(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	entryID, ok := ParseParamUUID(w, r, "entryId")
	if !ok {
		return
	}
	var patch notebooks.EntryPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if ok, err := patch.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}
	if err := notebooks.R().UpdateEntry(userID, id, entryID, patch); err != nil {
		notebookError(w, r, err, "UpdateNotebookEntry")
		return
	}
	renderNotebookDetail(w, r, userID, id, "UpdateNotebookEntry.Get")
}

// SplitNotebookEntry godoc
//
//	@ID				SplitNotebookEntry
//	@Summary		File a whole-purchase entry item by item
//	@Description	Replaces a whole-purchase entry by one entry per item of the purchase (same section, status and note), so each item can be filed under its own section.
//	@Tags			Notebooks
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"notebook id"	format(uuid)
//	@Param			entryId	path		string	true	"entry id"		format(uuid)
//	@Success		200		{object}	notebooks.Detail
//	@Failure		400		{object}	render.ErrorResponse	"notebook-entry-target-invalid"
//	@Failure		404		{string}	string					"Not Found"
//	@Router			/api/v1/user/notebooks/{id}/entries/{entryId}/split [post]
func SplitNotebookEntry(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	entryID, ok := ParseParamUUID(w, r, "entryId")
	if !ok {
		return
	}
	if err := notebooks.R().SplitEntry(userID, id, entryID); err != nil {
		notebookError(w, r, err, "SplitNotebookEntry")
		return
	}
	renderNotebookDetail(w, r, userID, id, "SplitNotebookEntry.Get")
}

// DeleteNotebookEntry godoc
//
//	@ID				DeleteNotebookEntry
//	@Summary		Remove an entry from a notebook
//	@Description	The purchase itself is untouched.
//	@Tags			Notebooks
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"notebook id"	format(uuid)
//	@Param			entryId	path		string	true	"entry id"		format(uuid)
//	@Success		200		{object}	notebooks.Detail
//	@Failure		404		{string}	string	"Not Found"
//	@Router			/api/v1/user/notebooks/{id}/entries/{entryId} [delete]
func DeleteNotebookEntry(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	entryID, ok := ParseParamUUID(w, r, "entryId")
	if !ok {
		return
	}
	if err := notebooks.R().DeleteEntry(userID, id, entryID); err != nil {
		notebookError(w, r, err, "DeleteNotebookEntry")
		return
	}
	renderNotebookDetail(w, r, userID, id, "DeleteNotebookEntry.Get")
}

// GetPurchaseNotebooks godoc
//
//	@ID				GetPurchaseNotebooks
//	@Summary		List where one of your purchases is filed
//	@Description	The notebook entries of the purchase (whole or per item), with notebook and section names.
//	@Tags			Notebooks, Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"purchase id"	format(uuid)
//	@Success		200	{array}		notebooks.PurchaseEntry
//	@Failure		401	{string}	string	"Unauthorized"
//	@Router			/api/v1/user/purchases/{id}/notebooks [get]
func GetPurchaseNotebooks(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	out, err := notebooks.R().PurchaseEntries(userID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "GetPurchaseNotebooks")
		return
	}
	render.JSON(w, r, out)
}

// GetSubscriptionNotebooks godoc
//
//	@ID				GetSubscriptionNotebooks
//	@Summary		List the notebooks a subscription is filed in
//	@Tags			Notebooks, Subscriptions
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"subscription id"	format(uuid)
//	@Success		200	{array}		notebooks.PurchaseEntry
//	@Failure		401	{string}	string	"Unauthorized"
//	@Router			/api/v1/user/subscriptions/{id}/notebooks [get]
func GetSubscriptionNotebooks(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	subscriptionID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	out, err := notebooks.R().SubscriptionEntries(userID, subscriptionID)
	if err != nil {
		render.Error(w, r, err, "GetSubscriptionNotebooks")
		return
	}
	render.JSON(w, r, out)
}
