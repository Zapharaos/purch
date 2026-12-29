package handlers

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"net/http"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/attachmentsvc"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// defaultMaxUploadMB is used when storage.max_upload_mb is unset.
const defaultMaxUploadMB = 10

// maxUploadBytes returns the configured per-file upload limit in bytes.
func maxUploadBytes() int64 {
	mb := viper.GetInt64("storage.max_upload_mb")
	if mb <= 0 {
		mb = defaultMaxUploadMB
	}
	return mb << 20
}

// UploadAttachment godoc
//
//	@ID				UploadAttachment
//	@Summary		Upload a purchase attachment
//	@Description	Uploads a file (invoice, payment/cashback proof, …) attached to one of the authenticated user's purchases. Multipart form: "file" (the file) and optional "type".
//	@Tags			Purchases, Attachments
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"purchase id"	format(uuid)
//	@Param			type	formData	string	false	"attachment type (default invoice)"	Enums(invoice, receipt, delivery_note, payment_proof, cashback_proof, dispute, warranty, image, other)
//	@Param			label	formData	string	false	"free label of the document"
//	@Param			itemId	formData	string	false	"item of the purchase the file belongs to (e.g. its picture)"	format(uuid)
//	@Param			file	formData	file	true	"file to upload"
//	@Success		200	{object}	purchases.Attachment	"created attachment"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		413	{object}	render.ErrorResponse	"Payload Too Large"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/attachments [post]
func UploadAttachment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	maxBytes := maxUploadBytes()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := r.ParseMultipartForm(maxBytes); err != nil {
		render.BadRequest(w, r, errors.New("file too large or invalid multipart form"))
		return
	}

	attType := r.FormValue("type")
	if attType == "" {
		attType = purchases.AttachmentInvoice
	}
	if !purchases.IsValidAttachmentType(attType) {
		render.BadRequest(w, r, errors.New("invalid attachment type"))
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		render.BadRequest(w, r, errors.New("missing file field"))
		return
	}
	defer file.Close()

	var itemID *uuid.UUID
	if raw := r.FormValue("itemId"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			render.BadRequest(w, r, errors.New("invalid itemId"))
			return
		}
		itemID = &id
	}

	att, err := attachmentsvc.UploadForItem(userID, purchaseID, itemID, attType, header.Filename, header.Header.Get("Content-Type"), file)
	if err == nil {
		if label := strings.TrimSpace(r.FormValue("label")); label != "" {
			att, err = purchases.R().PatchAttachment(userID, att.ID, purchases.AttachmentPatch{Label: &label})
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, purchases.ErrNotFound):
			w.WriteHeader(http.StatusNotFound)
		case errors.Is(err, attachmentsvc.ErrStorageUnavailable):
			render.Error(w, r, err, "")
		default:
			render.Error(w, r, err, "Upload attachment")
		}
		return
	}

	render.JSON(w, r, att)
}

// ListAttachments godoc
//
//	@ID				ListAttachments
//	@Summary		List purchase attachments
//	@Description	Lists the attachments of one of the authenticated user's purchases.
//	@Tags			Purchases, Attachments
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"purchase id"	format(uuid)
//	@Success		200	{array}		purchases.Attachment	"attachments"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/attachments [get]
func ListAttachments(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	attachments, err := purchases.R().ListAttachments(userID, purchaseID)
	if err != nil {
		render.Error(w, r, err, "List attachments")
		return
	}
	render.JSON(w, r, attachments)
}

// DownloadAttachment godoc
//
//	@ID				DownloadAttachment
//	@Summary		Download a purchase attachment
//	@Description	Streams the file bytes of one of the authenticated user's attachments.
//	@Tags			Purchases, Attachments
//	@Produce		application/octet-stream
//	@Security		Bearer
//	@Param			id				path	string	true	"purchase id"		format(uuid)
//	@Param			attachmentId	path	string	true	"attachment id"		format(uuid)
//	@Success		200	{file}		binary					"file"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/attachments/{attachmentId} [get]
func DownloadAttachment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	attID, ok := ParseParamUUID(w, r, "attachmentId")
	if !ok {
		return
	}

	att, rc, err := attachmentsvc.Open(userID, attID)
	if err != nil {
		if errors.Is(err, purchases.ErrAttachmentNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Open attachment")
		return
	}
	defer rc.Close()

	// Guard against cross-purchase access via a mismatched path id.
	if att.PurchaseID != purchaseID {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	render.StreamReader(w, r, rc, att.FileName, att.MimeType, att.SizeBytes)
}

// PatchAttachment godoc
//
//	@ID				PatchAttachment
//	@Summary		Change the type or label of a purchase attachment
//	@Tags			Purchases, Attachments
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id				path		string						true	"purchase id"	format(uuid)
//	@Param			attachmentId	path		string						true	"attachment id"	format(uuid)
//	@Param			body			body		purchases.AttachmentPatch	true	"patch"
//	@Success		200				{object}	purchases.Attachment
//	@Router			/api/v1/user/purchases/{id}/attachments/{attachmentId} [patch]
func PatchAttachment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	attID, ok := ParseParamUUID(w, r, "attachmentId")
	if !ok {
		return
	}
	var in purchases.AttachmentPatch
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if in.Type != nil && !purchases.IsValidAttachmentType(*in.Type) {
		render.BadRequest(w, r, errors.New("invalid attachment type"))
		return
	}
	if in.Label != nil {
		l := strings.TrimSpace(*in.Label)
		if len([]rune(l)) > purchases.MaxAttachmentLabel {
			l = string([]rune(l)[:purchases.MaxAttachmentLabel])
		}
		in.Label = &l
	}
	att, err := purchases.R().PatchAttachment(userID, attID, in)
	if err != nil {
		if errors.Is(err, purchases.ErrAttachmentNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Patch attachment")
		return
	}
	render.JSON(w, r, att)
}

// DeleteAttachment godoc
//
//	@ID				DeleteAttachment
//	@Summary		Delete a purchase attachment
//	@Description	Deletes one of the authenticated user's attachments (metadata and stored file).
//	@Tags			Purchases, Attachments
//	@Security		Bearer
//	@Param			id				path	string	true	"purchase id"		format(uuid)
//	@Param			attachmentId	path	string	true	"attachment id"		format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/{id}/attachments/{attachmentId} [delete]
func DeleteAttachment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if _, ok := ParseParamUUID(w, r, "id"); !ok {
		return
	}
	attID, ok := ParseParamUUID(w, r, "attachmentId")
	if !ok {
		return
	}

	att, err := purchases.R().DeleteAttachment(userID, attID)
	if err != nil {
		if errors.Is(err, purchases.ErrAttachmentNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Delete attachment")
		return
	}

	if storage.R() != nil {
		if delErr := storage.R().Delete(att.StorageKey); delErr != nil {
			zap.L().Warn("Failed to delete attachment blob", zap.String("key", att.StorageKey), zap.Error(delErr))
		}
	}

	w.WriteHeader(http.StatusNoContent)
}
