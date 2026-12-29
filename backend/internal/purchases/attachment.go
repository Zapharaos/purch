package purchases

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Attachment types (mirrors the DB CHECK).
const (
	AttachmentInvoice       = "invoice"
	AttachmentReceipt       = "receipt"
	AttachmentDeliveryNote  = "delivery_note"
	AttachmentPaymentProof  = "payment_proof"
	AttachmentCashbackProof = "cashback_proof"
	AttachmentDispute       = "dispute"
	AttachmentWarranty      = "warranty"
	AttachmentImage         = "image"
	AttachmentOther         = "other"
)

// MaxAttachmentLabel bounds the free label of a document.
const MaxAttachmentLabel = 80

var validAttachmentTypes = map[string]struct{}{
	AttachmentInvoice:       {},
	AttachmentReceipt:       {},
	AttachmentDeliveryNote:  {},
	AttachmentDispute:       {},
	AttachmentWarranty:      {},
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
	Type       string    `json:"type" db:"type" enums:"invoice,receipt,delivery_note,payment_proof,cashback_proof,dispute,warranty,image,other"`
	// Label names the document freely (mostly for type "other").
	Label      string    `json:"label" db:"label"`
	FileName   string    `json:"fileName" db:"file_name"`
	StorageKey string    `json:"-" db:"storage_key"`
	MimeType   string    `json:"mimeType" db:"mime_type"`
	SizeBytes  int64     `json:"sizeBytes" db:"size_bytes"`
	CreatedAt  time.Time `json:"createdAt" db:"created_at"`
	// ItemID ties the file to one article of the purchase (e.g. its picture).
	ItemID *uuid.UUID `json:"itemId,omitempty" db:"item_id"`
}

// AttachmentPatch changes the type and/or label of a document.
type AttachmentPatch struct {
	Type  *string `json:"type" enums:"invoice,receipt,delivery_note,payment_proof,cashback_proof,dispute,warranty,image,other"`
	Label *string `json:"label"`
}
