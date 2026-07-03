package handlers

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/google/uuid"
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
//	@Param			type	formData	string	false	"attachment type"	Enums(invoice, payment_proof, cashback_proof, other)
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
	if storage.R() == nil {
		render.Error(w, r, errors.New("storage backend not configured"), "")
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
		attType = purchases.AttachmentOther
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

	// Sanitize the client-supplied filename (strip any path components).
	fileName := filepath.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	if fileName == "" || fileName == "." {
		fileName = "attachment"
	}

	attID := uuid.New()
	key := "attachments/" + userID.String() + "/" + attID.String() + filepath.Ext(fileName)

	size, err := storage.R().Save(key, file)
	if err != nil {
		render.Error(w, r, err, "Save attachment")
		return
	}

	att := purchases.Attachment{
		ID:         attID,
		PurchaseID: purchaseID,
		UserID:     userID,
		Type:       attType,
		FileName:   fileName,
		StorageKey: key,
		MimeType:   header.Header.Get("Content-Type"),
		SizeBytes:  size,
	}

	if err := purchases.R().CreateAttachment(att); err != nil {
		// Roll back the stored blob since the metadata insert failed.
		if delErr := storage.R().Delete(key); delErr != nil {
			zap.L().Warn("Failed to clean up orphaned attachment blob", zap.String("key", key), zap.Error(delErr))
		}
		if errors.Is(err, purchases.ErrNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Create attachment")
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
//	@Produce		octet-stream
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
	if storage.R() == nil {
		render.Error(w, r, errors.New("storage backend not configured"), "")
		return
	}

	att, found, err := purchases.R().GetAttachment(userID, attID)
	if err != nil {
		render.Error(w, r, err, "Get attachment")
		return
	}
	if !found || att.PurchaseID != purchaseID {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	rc, err := storage.R().Open(att.StorageKey)
	if err != nil {
		zap.L().Error("Cannot open attachment blob", zap.String("key", att.StorageKey), zap.Error(err))
		render.Error(w, r, nil, "")
		return
	}
	defer rc.Close()

	render.StreamReader(w, r, rc, att.FileName, att.MimeType, att.SizeBytes)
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
