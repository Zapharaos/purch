// Package documents covers the purchase documents of a user: the cross-purchase
// document library (every attachment, searchable by its extracted text) and the
// document inbox — drafts created from an uploaded invoice / receipt or from an
// e-mail forwarded to the user's personal inbound address, read by an LLM
// (package invoiceai) into a purchase suggestion the user reviews before saving.
package documents

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Draft sources and statuses (mirror the DB CHECK constraints).
const (
	SourceUpload = "upload"
	SourceEmail  = "email"

	StatusProcessing = "processing"
	StatusReady      = "ready"
	StatusFailed     = "failed"
	StatusDone       = "done"
)

var (
	// ErrDraftNotFound is returned for a missing draft or one owned by another user.
	ErrDraftNotFound = errors.New("draft-not-found")
	// ErrDraftNotOpen is returned when completing / retrying a draft already done.
	ErrDraftNotOpen = errors.New("draft-not-open")
	// ErrUnsupportedFile is returned for a file the inbox cannot read.
	ErrUnsupportedFile = errors.New("draft-unsupported-file")
	// ErrStorageUnavailable is returned when no storage backend is configured.
	ErrStorageUnavailable = errors.New("storage backend not configured")
)

// Draft is one document waiting to become a purchase.
type Draft struct {
	ID           uuid.UUID   `json:"id" db:"id"`
	UserID       uuid.UUID   `json:"userId" db:"user_id"`
	Source       string      `json:"source" db:"source"`
	Status       string      `json:"status" db:"status"`
	FileName     string      `json:"fileName" db:"file_name"`
	MimeType     string      `json:"mimeType" db:"mime_type"`
	SizeBytes    int64       `json:"sizeBytes" db:"size_bytes"`
	StorageKey   string      `json:"-" db:"storage_key"`
	EmailFrom    string      `json:"emailFrom,omitempty" db:"email_from"`
	EmailSubject string      `json:"emailSubject,omitempty" db:"email_subject"`
	EmailDate    *time.Time  `json:"emailDate,omitempty" db:"email_date"`
	EmailText    string      `json:"-" db:"email_text"`
	Suggestion   *Suggestion `json:"suggestion,omitempty" db:"suggestion"`
	Model        string      `json:"model,omitempty" db:"model"`
	// Error is a stable code (e.g. "ai-disabled", "ai-refused") when reading failed
	// or was skipped; the draft can still be completed by hand.
	Error      string     `json:"error,omitempty" db:"error"`
	Attempts   int        `json:"attempts" db:"attempts"`
	PurchaseID *uuid.UUID `json:"purchaseId,omitempty" db:"purchase_id"`
	CreatedAt  time.Time  `json:"createdAt" db:"created_at"`
	UpdatedAt  time.Time  `json:"updatedAt" db:"updated_at"`
}

// SuggestedItem is one purchase line read from the document.
type SuggestedItem struct {
	Label          string `json:"label"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents *int64 `json:"unitPriceCents,omitempty"`
}

// Suggestion pre-fills the purchase form. Every field is optional; the client
// resolves platform / brand / payment-method names to references itself.
type Suggestion struct {
	DocumentType   string          `json:"documentType,omitempty"`
	Label          string          `json:"label,omitempty"`
	Platform       string          `json:"platform,omitempty"`
	Brand          string          `json:"brand,omitempty"`
	OrderNumber    string          `json:"orderNumber,omitempty"`
	PurchasedAt    string          `json:"purchasedAt,omitempty"`
	Currency       string          `json:"currency,omitempty"`
	PriceCents     *int64          `json:"priceCents,omitempty"`
	ShippingCents  *int64          `json:"shippingCents,omitempty"`
	DiscountCents  *int64          `json:"discountCents,omitempty"`
	Items          []SuggestedItem `json:"items,omitempty"`
	PaymentMethod  string          `json:"paymentMethod,omitempty"`
	Status         string          `json:"status,omitempty"`
	ReturnDeadline string          `json:"returnDeadline,omitempty"`
	WarrantyUntil  string          `json:"warrantyUntil,omitempty"`
	Link           string          `json:"link,omitempty"`
	Note           string          `json:"note,omitempty"`
}

// Scan implements sql.Scanner for the JSONB suggestion column.
func (s *Suggestion) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case nil:
		return nil
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return errors.New("suggestion: unsupported column type")
	}
	return json.Unmarshal(b, s)
}

// Document is an attachment of one of the user's purchases, as listed by the
// document library.
type Document struct {
	ID         uuid.UUID `json:"id" db:"id"`
	PurchaseID uuid.UUID `json:"purchaseId" db:"purchase_id"`
	Type       string    `json:"type" db:"type"`
	// Label names the document (free text, mostly for "other" documents).
	Label         string     `json:"label,omitempty" db:"label"`
	FileName      string     `json:"fileName" db:"file_name"`
	MimeType      string     `json:"mimeType" db:"mime_type"`
	SizeBytes     int64      `json:"sizeBytes" db:"size_bytes"`
	TextStatus    string     `json:"textStatus" db:"text_status"`
	CreatedAt     time.Time  `json:"createdAt" db:"created_at"`
	PurchaseLabel string     `json:"purchaseLabel" db:"purchase_label"`
	PurchasedAt   *time.Time `json:"purchasedAt,omitempty" db:"purchased_at" swaggertype:"string" format:"date"`
	Platform      string     `json:"platform,omitempty" db:"platform"`
	// Snippet is a short extract of the document text around the search terms
	// (matches wrapped in « »), only when a query was given.
	Snippet string `json:"snippet,omitempty" db:"snippet"`
}

// DocumentFilter selects documents of the library.
type DocumentFilter struct {
	// Query is a free-text search over the document text, file name and purchase label.
	Query  string
	// Types restricts the results to these attachment types (any of them); empty = all.
	Types  []string
	Limit  uint64
	Offset uint64
}

// DocumentPage is a page of the library.
type DocumentPage struct {
	Items  []Document `json:"items"`
	Total  int64      `json:"total"`
	Limit  uint64     `json:"limit"`
	Offset uint64     `json:"offset"`
}

// InboxInfo describes the user's personal inbound address.
type InboxInfo struct {
	// Enabled is false when e-mail ingestion is not configured on the server.
	Enabled bool   `json:"enabled"`
	Address string `json:"address,omitempty"`
}

// Repository is the persistence contract of the package; every user-facing
// method is scoped to the owner.
type Repository interface {
	ListDocuments(userID uuid.UUID, f DocumentFilter) (DocumentPage, error)

	CreateDraft(d Draft) error
	GetDraft(userID, id uuid.UUID) (Draft, bool, error)
	ListDrafts(userID uuid.UUID, statuses []string) ([]Draft, error)
	CountOpenDrafts(userID uuid.UUID) (int64, error)
	// SaveResult stores the outcome of reading a draft (any user).
	SaveResult(id uuid.UUID, status string, suggestion json.RawMessage, model, errCode string) error
	// MarkProcessing puts a draft back in the queue (retry) and counts the attempt.
	MarkProcessing(userID, id uuid.UUID) error
	MarkDone(userID, id, purchaseID uuid.UUID) error
	DeleteDraft(userID, id uuid.UUID) (Draft, error)
	// ListProcessing returns drafts still waiting to be read (startup backfill).
	ListProcessing(limit uint64) ([]Draft, error)

	// InboxToken returns the user's token, creating one on first use.
	InboxToken(userID uuid.UUID) (string, error)
	RotateInboxToken(userID uuid.UUID) (string, error)
	UserByInboxToken(token string) (uuid.UUID, bool, error)
}

var (
	_globalRepositoryMu sync.RWMutex
	_globalRepository   Repository
)

// R accesses the global repository singleton.
func R() Repository {
	_globalRepositoryMu.RLock()
	defer _globalRepositoryMu.RUnlock()
	return _globalRepository
}

// ReplaceGlobals sets the global repository singleton and returns a restore func.
func ReplaceGlobals(repository Repository) func() {
	_globalRepositoryMu.Lock()
	defer _globalRepositoryMu.Unlock()
	prev := _globalRepository
	_globalRepository = repository
	return func() { ReplaceGlobals(prev) }
}
