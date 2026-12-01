package purchases

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Attachment types (mirrors the DB CHECK).
const (
	AttachmentInvoice       = "invoice"
	AttachmentPaymentProof  = "payment_proof"
	AttachmentCashbackProof = "cashback_proof"
	AttachmentImage         = "image"
	AttachmentOther         = "other"
)

var validAttachmentTypes = map[string]struct{}{
	AttachmentInvoice:       {},
	AttachmentPaymentProof:  {},
	AttachmentCashbackProof: {},
	AttachmentImage:         {},
	AttachmentOther:         {},
}

// IsValidAttachmentType reports whether t is a known attachment type.
func IsValidAttachmentType(t string) bool {
	_, ok := validAttachmentTypes[t]
	return ok
}

var ErrAttachmentNotFound = errors.New("attachment-not-found")

// Attachment is metadata about a file attached to a purchase. The file bytes live
// in the storage backend under StorageKey, which is never exposed over the API.
type Attachment struct {
	ID         uuid.UUID `json:"id" db:"id"`
	PurchaseID uuid.UUID `json:"purchaseId" db:"purchase_id"`
	UserID     uuid.UUID `json:"userId" db:"user_id"`
	Type       string    `json:"type" db:"type"`
	FileName   string    `json:"fileName" db:"file_name"`
	StorageKey string    `json:"-" db:"storage_key"`
	MimeType   string    `json:"mimeType" db:"mime_type"`
	SizeBytes  int64     `json:"sizeBytes" db:"size_bytes"`
	CreatedAt  time.Time `json:"createdAt" db:"created_at"`
	// ItemID ties the file to one article of the purchase (e.g. its picture).
	ItemID *uuid.UUID `json:"itemId,omitempty" db:"item_id"`
}
