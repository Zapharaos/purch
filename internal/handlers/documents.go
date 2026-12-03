package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/documents"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/google/uuid"
)

// DraftListResponse is the body of GET /user/drafts.
type DraftListResponse struct {
	Items []documents.Draft `json:"items"`
	// AIEnabled is false when the server has no AI key: drafts are then filled by hand.
	AIEnabled bool `json:"aiEnabled"`
}

// CompleteDraftRequest is the body of POST /user/drafts/{id}/complete.
type CompleteDraftRequest struct {
	PurchaseID uuid.UUID `json:"purchaseId"`
}

// ListDocuments godoc
//
//	@ID				ListDocuments
//	@Summary		List your documents
//	@Description	Lists every attachment of your purchases (invoices, payment and cashback proofs…), newest purchase first. q searches the extracted document text (PDF text layer or OCR), the file name and the purchase label; with q, each item carries a highlighted snippet of the matching text.
//	@Tags			Documents
//	@Produce		json
//	@Security		Bearer
//	@Param			q		query		string	false	"free-text search"
//	@Param			type	query		string	false	"attachment types, comma-separated (any of them): invoice, receipt, delivery_note, payment_proof, cashback_proof, warranty, dispute, image, other"
//	@Param			limit	query		integer	false	"page size (default 25, max 100)"
//	@Param			offset	query		integer	false	"page offset"
//	@Success		200	{object}	documents.DocumentPage	"page of documents"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/documents [get]
func ListDocuments(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	q := r.URL.Query()
	f := documents.DocumentFilter{Query: q.Get("q")}
	for _, t := range strings.Split(q.Get("type"), ",") {
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		if !purchases.IsValidAttachmentType(t) {
			render.BadRequest(w, r, errors.New("invalid type"))
			return
		}
		f.Types = append(f.Types, t)
	}
	var err error
	if f.Limit, err = parseUintParam(q.Get("limit")); err != nil {
		render.BadRequest(w, r, errors.New("invalid limit"))
		return
	}
	if f.Offset, err = parseUintParam(q.Get("offset")); err != nil {
		render.BadRequest(w, r, errors.New("invalid offset"))
		return
	}
	page, err := documents.R().ListDocuments(userID, f)
	if err != nil {
		render.Error(w, r, err, "List documents")
		return
	}
	render.JSON(w, r, page)
}

// ListDrafts godoc
//
//	@ID				ListDrafts
//	@Summary		List your document inbox
//	@Description	Lists drafts created from uploaded documents or forwarded e-mails. status=open (default) returns those still to review (processing, ready, failed), done the ones turned into purchases, all everything.
//	@Tags			Documents
//	@Produce		json
//	@Security		Bearer
//	@Param			status	query		string	false	"open (default), done or all"
//	@Success		200	{object}	handlers.DraftListResponse	"drafts"
//	@Failure		400	{object}	render.ErrorResponse		"Bad Request"
//	@Failure		401	{string}	string						"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse		"Internal Server Error"
//	@Router			/api/v1/user/drafts [get]
func ListDrafts(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var statuses []string
	switch r.URL.Query().Get("status") {
	case "", "open":
		statuses = []string{documents.StatusProcessing, documents.StatusReady, documents.StatusFailed}
	case "done":
		statuses = []string{documents.StatusDone}
	case "all":
	default:
		render.BadRequest(w, r, errors.New("invalid status"))
		return
	}
	items, err := documents.R().ListDrafts(userID, statuses)
	if err != nil {
		render.Error(w, r, err, "List drafts")
		return
	}
	render.JSON(w, r, DraftListResponse{Items: items, AIEnabled: documents.AIEnabled()})
}

// CreateDraft godoc
//
//	@ID				CreateDraft
//	@Summary		Add a document to the inbox
//	@Description	Uploads an invoice, receipt or order confirmation (PDF, JPEG, PNG, WebP, GIF; multipart field "file") and creates a draft. The document is read in the background (merchant, items, amounts, dates, order number…); poll the draft until its status leaves "processing", then open the purchase form prefilled with its suggestion.
//	@Tags			Documents
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			file	formData	file	true	"document"
//	@Success		200	{object}	documents.Draft			"created draft (status processing)"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		413	{object}	render.ErrorResponse	"Payload Too Large"
//	@Failure		415	{object}	render.ErrorResponse	"Unsupported Media Type"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/drafts [post]
func CreateDraft(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	maxBytes := maxUploadBytes()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+1<<20)
	if err := r.ParseMultipartForm(maxBytes + 1<<20); err != nil {
		render.TooLarge(w, r, errors.New("file too large or invalid multipart form"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		render.BadRequest(w, r, errors.New("missing file field"))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		render.Error(w, r, err, "Create draft")
		return
	}
	if int64(len(data)) > maxBytes {
		render.TooLarge(w, r, errors.New("file too large"))
		return
	}

	d, err := documents.CreateDraft(userID, documents.NewDraft{
		Source:   documents.SourceUpload,
		FileName: header.Filename,
		MimeType: documents.SniffMime(data, header.Header.Get("Content-Type")),
		Data:     data,
	})
	if err != nil {
		switch {
		case errors.Is(err, documents.ErrUnsupportedFile):
			render.UnsupportedMediaType(w, r, err)
		default:
			render.Error(w, r, err, "Create draft")
		}
		return
	}
	render.JSON(w, r, d)
}

// GetDraft godoc
//
//	@ID				GetDraft
//	@Summary		Get a draft
//	@Description	Returns one draft of the document inbox, with its suggestion once read.
//	@Tags			Documents
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"draft id"	format(uuid)
//	@Success		200	{object}	documents.Draft			"draft"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/drafts/{id} [get]
func GetDraft(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	d, found, err := documents.R().GetDraft(userID, id)
	if err != nil {
		render.Error(w, r, err, "Get draft")
		return
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	render.JSON(w, r, d)
}

// DownloadDraftFile godoc
//
//	@ID				DownloadDraftFile
//	@Summary		Download a draft's document
//	@Description	Streams the file of an open draft (for preview while reviewing).
//	@Tags			Documents
//	@Produce		octet-stream
//	@Security		Bearer
//	@Param			id	path		string	true	"draft id"	format(uuid)
//	@Success		200	{file}		binary					"file"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/drafts/{id}/file [get]
func DownloadDraftFile(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	d, rc, err := documents.OpenFile(userID, id)
	if err != nil {
		if errors.Is(err, documents.ErrDraftNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Open draft file")
		return
	}
	defer rc.Close()
	render.StreamReader(w, r, rc, d.FileName, d.MimeType, d.SizeBytes)
}

// RetryDraft godoc
//
//	@ID				RetryDraft
//	@Summary		Read a draft again
//	@Description	Puts a ready or failed draft back in the reading queue (e.g. after "ai-unavailable").
//	@Tags			Documents
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"draft id"	format(uuid)
//	@Success		200	{object}	documents.Draft			"draft (status processing)"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	render.ErrorResponse	"Conflict (draft already done)"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/drafts/{id}/retry [post]
func RetryDraft(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	d, err := documents.Retry(userID, id)
	if err != nil {
		draftError(w, r, err, "Retry draft")
		return
	}
	render.JSON(w, r, d)
}

// CompleteDraft godoc
//
//	@ID				CompleteDraft
//	@Summary		Close a draft with the purchase created from it
//	@Description	Attaches the draft's document to the given purchase (as an invoice, made searchable) and marks the draft done. Call it right after creating the purchase from the draft's suggestion.
//	@Tags			Documents
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string							true	"draft id"	format(uuid)
//	@Param			body	body		handlers.CompleteDraftRequest	true	"purchase"
//	@Success		200	{object}	documents.Draft			"draft (status done)"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	render.ErrorResponse	"Conflict (draft already done)"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/drafts/{id}/complete [post]
func CompleteDraft(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var body CompleteDraftRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PurchaseID == uuid.Nil {
		render.BadRequest(w, r, errors.New("purchaseId required"))
		return
	}
	d, err := documents.Complete(userID, id, body.PurchaseID)
	if err != nil {
		draftError(w, r, err, "Complete draft")
		return
	}
	render.JSON(w, r, d)
}

// DeleteDraft godoc
//
//	@ID				DeleteDraft
//	@Summary		Discard a draft
//	@Description	Deletes a draft and its file (a done draft's file already belongs to its purchase and is kept there).
//	@Tags			Documents
//	@Security		Bearer
//	@Param			id	path	string	true	"draft id"	format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/drafts/{id} [delete]
func DeleteDraft(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	if err := documents.Discard(userID, id); err != nil {
		draftError(w, r, err, "Delete draft")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetInbox godoc
//
//	@ID				GetInbox
//	@Summary		Get your inbound e-mail address
//	@Description	Returns your personal address for forwarding invoices and order confirmations (each forwarded e-mail becomes a draft), or enabled=false when the server has no inbound mailbox configured.
//	@Tags			Documents
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{object}	documents.InboxInfo		"inbound address"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/inbox [get]
func GetInbox(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	info, err := documents.Inbox(userID)
	if err != nil {
		render.Error(w, r, err, "Get inbox")
		return
	}
	render.JSON(w, r, info)
}

// RotateInbox godoc
//
//	@ID				RotateInbox
//	@Summary		Change your inbound e-mail address
//	@Description	Issues a new personal inbound address; the previous one stops working immediately.
//	@Tags			Documents
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{object}	documents.InboxInfo		"new inbound address"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/inbox/rotate [post]
func RotateInbox(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	info, err := documents.RotateInbox(userID)
	if err != nil {
		render.Error(w, r, err, "Rotate inbox")
		return
	}
	render.JSON(w, r, info)
}

func draftError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, documents.ErrDraftNotFound), errors.Is(err, purchases.ErrNotFound):
		w.WriteHeader(http.StatusNotFound)
	case errors.Is(err, documents.ErrDraftNotOpen):
		render.Conflict(w, r, err)
	default:
		render.Error(w, r, err, msg)
	}
}

func parseUintParam(v string) (uint64, error) {
	if strings.TrimSpace(v) == "" {
		return 0, nil
	}
	return strconv.ParseUint(v, 10, 64)
}
