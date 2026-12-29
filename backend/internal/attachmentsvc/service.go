// Package attachmentsvc centralises the orchestration of purchase attachments —
// writing the file blob to storage and the metadata row to the database as one
// logical unit — so both the HTTP handlers and the MCP tools share identical
// behaviour (including rollback on failure).
package attachmentsvc

import (
	"errors"
	"io"
	"path/filepath"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/Zapharaos/purch-backend/internal/textextract"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// ErrStorageUnavailable is returned when the storage backend is not configured.
var ErrStorageUnavailable = errors.New("storage backend not configured")

// Upload stores the blob then records its metadata. If the metadata insert fails
// (e.g. the purchase is not owned by userID → purchases.ErrNotFound) the stored
// blob is removed so no orphan is left behind.
func Upload(userID, purchaseID uuid.UUID, attType, fileName, mimeType string, src io.Reader) (purchases.Attachment, error) {
	return UploadForItem(userID, purchaseID, nil, attType, fileName, mimeType, src)
}

// UploadForItem is Upload with the file tied to one item of the purchase (nil = the
// whole purchase). The item must belong to the purchase.
func UploadForItem(userID, purchaseID uuid.UUID, itemID *uuid.UUID, attType, fileName, mimeType string, src io.Reader) (purchases.Attachment, error) {
	if storage.R() == nil {
		return purchases.Attachment{}, ErrStorageUnavailable
	}

	fileName = SanitizeFileName(fileName)
	attID := uuid.New()
	key := "attachments/" + userID.String() + "/" + attID.String() + filepath.Ext(fileName)

	size, err := storage.R().Save(key, src)
	if err != nil {
		return purchases.Attachment{}, err
	}

	att := purchases.Attachment{
		ID:         attID,
		PurchaseID: purchaseID,
		UserID:     userID,
		Type:       attType,
		FileName:   fileName,
		StorageKey: key,
		MimeType:   mimeType,
		SizeBytes:  size,
		ItemID:     itemID,
	}

	if err := purchases.R().CreateAttachment(att); err != nil {
		if delErr := storage.R().Delete(key); delErr != nil {
			zap.L().Warn("Failed to clean up orphaned attachment blob", zap.String("key", key), zap.Error(delErr))
		}
		return purchases.Attachment{}, err
	}

	// Kick off background text extraction so the document's content becomes
	// searchable. Best-effort and non-blocking; a no-op when the worker is off.
	textextract.Enqueue(textextract.Job{
		AttachmentID: att.ID,
		UserID:       att.UserID,
		StorageKey:   att.StorageKey,
		MimeType:     att.MimeType,
	})

	return att, nil
}

// Open returns an attachment's metadata together with a reader over its bytes.
// The caller must Close the returned reader. Returns purchases.ErrAttachmentNotFound
// when the attachment does not exist or is not owned by the user.
func Open(userID, attachmentID uuid.UUID) (purchases.Attachment, io.ReadCloser, error) {
	if storage.R() == nil {
		return purchases.Attachment{}, nil, ErrStorageUnavailable
	}

	att, found, err := purchases.R().GetAttachment(userID, attachmentID)
	if err != nil {
		return purchases.Attachment{}, nil, err
	}
	if !found {
		return purchases.Attachment{}, nil, purchases.ErrAttachmentNotFound
	}

	rc, err := storage.R().Open(att.StorageKey)
	if err != nil {
		return purchases.Attachment{}, nil, err
	}
	return att, rc, nil
}

// SanitizeFileName strips any path components from a client-supplied filename.
func SanitizeFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." {
		return "attachment"
	}
	return name
}
