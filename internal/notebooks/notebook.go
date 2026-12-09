// Package notebooks manages notebooks — user-scoped "mini ledgers" grouping
// purchases around one project (a self-built PC, a bike, a renovation…).
//
// A notebook is independent from the purchase's single category and from the
// global tags: a purchase can belong to several notebooks and always stays in the
// global purchase list. Each notebook has its own sections (its private tags: CPU,
// GPU, RAM…). An entry links the notebook to a whole purchase or to one item of it,
// optionally filed under a section.
//
//go:generate go tool mockgen -source=notebook.go -destination=mocks/mock_repository.go -package=mocks
package notebooks

import (
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// Field limits.
const (
	MaxNameLength        = 80
	MaxDescriptionLength = 2000
	MaxNoteLength        = 500
	MaxIconLength        = 40
)

var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// Entry statuses: whether a part is still in the project (current build) or
// belongs to its history.
const (
	StatusInUse    = "in_use"   // currently in use
	StatusReplaced = "replaced" // swapped out, still owned
	StatusSold     = "sold"     // sold or given away
	StatusLost     = "lost"     // broken, lost or thrown away
	StatusReturned = "returned" // sent back to the seller
	StatusRefunded = "refunded" // refunded by the seller
)

// IsValidStatus reports whether s is a known entry status.
func IsValidStatus(s string) bool {
	switch s {
	case StatusInUse, StatusReplaced, StatusSold, StatusLost, StatusReturned, StatusRefunded:
		return true
	}
	return false
}

var (
	ErrNotFound         = errors.New("notebook-not-found")
	ErrNameRequired     = errors.New("notebook-name-required")
	ErrNameTooLong      = errors.New("notebook-name-too-long")
	ErrDescriptionLong  = errors.New("notebook-description-too-long")
	ErrColorInvalid     = errors.New("notebook-color-invalid")
	ErrIconInvalid      = errors.New("notebook-icon-invalid")
	ErrCurrencyInvalid  = errors.New("notebook-currency-invalid")
	ErrBudgetNegative   = errors.New("notebook-budget-negative")
	ErrSectionNotFound  = errors.New("notebook-section-not-found")
	ErrSectionNameTaken = errors.New("notebook-section-name-taken")
	ErrSectionOrder     = errors.New("notebook-section-order-invalid")
	ErrEntryNotFound    = errors.New("notebook-entry-not-found")
	ErrPurchaseNotFound = errors.New("notebook-purchase-not-found")
	ErrItemInvalid      = errors.New("notebook-item-invalid")
	ErrEntryConflict    = errors.New("notebook-entry-conflict")
	ErrNoteTooLong      = errors.New("notebook-note-too-long")
	ErrPurchaseRequired = errors.New("notebook-purchase-required")
	ErrStatusInvalid    = errors.New("notebook-entry-status-invalid")

	ErrSubscriptionNotFound = errors.New("notebook-subscription-not-found")
	ErrTargetInvalid        = errors.New("notebook-entry-target-invalid")
)

// Notebook is a named project grouping purchases.
type Notebook struct {
	ID          uuid.UUID `json:"id" db:"id"`
	UserID      uuid.UUID `json:"userId" db:"user_id"`
	Name        string    `json:"name" db:"name"`
	Description string    `json:"description" db:"description"`
	Color       string    `json:"color" db:"color"`
	Icon        string    `json:"icon" db:"icon"`
	// BudgetCents is an optional spending target, in Currency.
	BudgetCents *int64     `json:"budgetCents,omitempty" db:"budget_cents"`
	Currency    string     `json:"currency" db:"currency"`
	ArchivedAt  *time.Time `json:"archivedAt,omitempty" db:"archived_at"`
	// Cover image (never exposed: served by GET /notebooks/{id}/image).
	ImageStorageKey string `json:"-" db:"image_storage_key"`
	ImageMimeType   string `json:"-" db:"image_mime_type"`
	HasImage        bool   `json:"hasImage" db:"has_image"`
	dbutils.ModelTimes
}

// Section is one of a notebook's private labels (CPU, GPU, RAM…).
type Section struct {
	ID         uuid.UUID `json:"id" db:"id"`
	NotebookID uuid.UUID `json:"notebookId" db:"notebook_id"`
	Name       string    `json:"name" db:"name"`
	Color      string    `json:"color" db:"color"`
	Position   int       `json:"position" db:"position"`
	CreatedAt  time.Time `json:"createdAt" db:"created_at"`
}

// Entry links a notebook to a whole purchase (ItemID nil) or one of its items.
type Entry struct {
	ID         uuid.UUID `json:"id" db:"id"`
	NotebookID uuid.UUID `json:"notebookId" db:"notebook_id"`
	// PurchaseID is set for a purchase entry (whole or one item), SubscriptionID
	// for a subscription entry (it stands for every purchase it generates).
	PurchaseID     *uuid.UUID `json:"purchaseId,omitempty" db:"purchase_id"`
	SubscriptionID *uuid.UUID `json:"subscriptionId,omitempty" db:"subscription_id"`
	ItemID         *uuid.UUID `json:"itemId,omitempty" db:"item_id"`
	SectionID      *uuid.UUID `json:"sectionId,omitempty" db:"section_id"`
	// IncludeCharges (subscription entries): true = the entry sums every
	// purchase the subscription generated; false = a single line for the
	// subscription itself (only its running monthly cost counts).
	IncludeCharges bool   `json:"includeCharges" db:"include_charges"`
	Note           string `json:"note" db:"note"`
	// Status is one of in_use, replaced, sold, lost, returned, refunded.
	Status    string    `json:"status" db:"status" enums:"in_use,replaced,sold,lost,returned,refunded"`
	Position  int       `json:"position" db:"position"`
	CreatedAt time.Time `json:"createdAt" db:"created_at"`
}

// PurchaseEntry is an entry seen from a purchase: which notebook (and section)
// the purchase or one of its items is filed in.
type PurchaseEntry struct {
	Entry
	NotebookName  string `json:"notebookName" db:"notebook_name"`
	NotebookColor string `json:"notebookColor" db:"notebook_color"`
	SectionName   string `json:"sectionName" db:"section_name"`
}

// Input is the create/update payload of a notebook.
type Input struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
	BudgetCents *int64 `json:"budgetCents"`
	Currency    string `json:"currency"`
	Archived    bool   `json:"archived"`
}

// Normalize trims the fields and applies defaults.
func (in *Input) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Icon = strings.TrimSpace(in.Icon)
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = "EUR"
	}
}

// IsValid checks a normalized notebook payload.
func (in Input) IsValid() (bool, error) {
	if in.Name == "" {
		return false, ErrNameRequired
	}
	if len([]rune(in.Name)) > MaxNameLength {
		return false, ErrNameTooLong
	}
	if len([]rune(in.Description)) > MaxDescriptionLength {
		return false, ErrDescriptionLong
	}
	if in.Color != "" && !hexColorRe.MatchString(in.Color) {
		return false, ErrColorInvalid
	}
	if len(in.Icon) > MaxIconLength {
		return false, ErrIconInvalid
	}
	if len(in.Currency) != 3 {
		return false, ErrCurrencyInvalid
	}
	if in.BudgetCents != nil && *in.BudgetCents < 0 {
		return false, ErrBudgetNegative
	}
	return true, nil
}

// SectionInput is the create/update payload of a section.
type SectionInput struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// Normalize trims the fields.
func (in *SectionInput) Normalize() { in.Name = strings.TrimSpace(in.Name) }

// IsValid checks a normalized section payload.
func (in SectionInput) IsValid() (bool, error) {
	if in.Name == "" {
		return false, ErrNameRequired
	}
	if len([]rune(in.Name)) > MaxNameLength {
		return false, ErrNameTooLong
	}
	if in.Color != "" && !hexColorRe.MatchString(in.Color) {
		return false, ErrColorInvalid
	}
	return true, nil
}

// EntryInput adds a purchase to a notebook: the whole purchase when ItemIDs is
// empty, otherwise one entry per listed item. All new entries go to SectionID.
type EntryInput struct {
	// Either PurchaseID (optionally with ItemIDs) or SubscriptionID.
	PurchaseID     uuid.UUID   `json:"purchaseId"`
	SubscriptionID *uuid.UUID  `json:"subscriptionId"`
	ItemIDs        []uuid.UUID `json:"itemIds"`
	SectionID      *uuid.UUID  `json:"sectionId"`
	// IncludeCharges (subscription only): sum the generated purchases (default
	// false: the entry is a single line for the subscription).
	IncludeCharges bool   `json:"includeCharges"`
	Note           string `json:"note"`
	// Status of the new entries (default in_use).
	Status string `json:"status" enums:"in_use,replaced,sold,lost,returned,refunded"`
}

// IsValid checks an entry payload.
func (in EntryInput) IsValid() (bool, error) {
	hasSubscription := in.SubscriptionID != nil && *in.SubscriptionID != uuid.Nil
	switch {
	case in.PurchaseID == uuid.Nil && !hasSubscription:
		return false, ErrPurchaseRequired
	case in.PurchaseID != uuid.Nil && hasSubscription:
		return false, ErrTargetInvalid
	case hasSubscription && len(in.ItemIDs) > 0:
		return false, ErrItemInvalid
	}
	if len([]rune(in.Note)) > MaxNoteLength {
		return false, ErrNoteTooLong
	}
	if in.Status != "" && !IsValidStatus(in.Status) {
		return false, ErrStatusInvalid
	}
	return true, nil
}

// EntryPatch moves an entry to another section (null = no section), changes its
// note and/or its status. Absent fields are left untouched.
type EntryPatch struct {
	SectionID utils.Optional[*uuid.UUID] `json:"sectionId" swaggertype:"string" format:"uuid"`
	Note      utils.Optional[string]     `json:"note" swaggertype:"string"`
	Status    utils.Optional[string]     `json:"status" swaggertype:"string" enums:"in_use,replaced,sold,lost,returned,refunded"`
	// IncludeCharges switches a subscription entry between summing its charges
	// and a single subscription line.
	IncludeCharges utils.Optional[bool] `json:"includeCharges" swaggertype:"boolean"`
}

// IsValid checks an entry patch.
func (p EntryPatch) IsValid() (bool, error) {
	if p.Note.Present && len([]rune(p.Note.Value)) > MaxNoteLength {
		return false, ErrNoteTooLong
	}
	if p.Status.Present && !IsValidStatus(p.Status.Value) {
		return false, ErrStatusInvalid
	}
	return true, nil
}

// SectionOrder is the full ordered list of a notebook's section ids.
type SectionOrder struct {
	SectionIDs []uuid.UUID `json:"sectionIds"`
}

// BaseAmounts is the frozen base-currency projection of a purchase (see the fx
// migration). A nil field means the matching amount has not been projected.
type BaseAmounts struct {
	BaseCurrency      string
	PriceBaseCents    *int64
	RetailBaseCents   *int64
	CashbackBaseCents *int64
	RefundedBaseCents *int64
	ResaleBaseCents   *int64
}

// Repository is the persistence contract for notebooks. Every method is scoped to
// the owner: a user only ever sees or mutates their own notebooks.
type Repository interface {
	List(userID uuid.UUID) ([]Notebook, error)
	Get(userID, id uuid.UUID) (Notebook, bool, error)
	Create(userID uuid.UUID, in Input) (uuid.UUID, error)
	Update(userID, id uuid.UUID, in Input) error
	Delete(userID, id uuid.UUID) error
	// SetImage records (or clears, with key "") the cover image and returns the
	// previous storage key. ErrNotFound when the notebook is not the user's.
	SetImage(userID, id uuid.UUID, key, mimeType string) (string, error)

	ListSections(userID, notebookID uuid.UUID) ([]Section, error)
	CreateSection(userID, notebookID uuid.UUID, in SectionInput) (uuid.UUID, error)
	UpdateSection(userID, notebookID, sectionID uuid.UUID, in SectionInput) error
	DeleteSection(userID, notebookID, sectionID uuid.UUID) error
	// ReorderSections sets the positions from the full ordered list of ids
	// (ErrSectionOrder when it is not exactly the notebook's sections).
	ReorderSections(userID, notebookID uuid.UUID, sectionIDs []uuid.UUID) error

	// ListEntries returns the entries of the given notebooks of the user.
	ListEntries(userID uuid.UUID, notebookIDs []uuid.UUID) ([]Entry, error)
	// AddEntries files a purchase (whole, or the listed items) in the notebook.
	// ErrPurchaseNotFound when the purchase is not the user's, ErrItemInvalid when
	// an item is not the purchase's, ErrEntryConflict when the purchase is already
	// filed in a way that would count it twice.
	AddEntries(userID, notebookID uuid.UUID, in EntryInput) ([]uuid.UUID, error)
	UpdateEntry(userID, notebookID, entryID uuid.UUID, patch EntryPatch) error
	// SplitEntry replaces a whole-purchase entry by one entry per item of the
	// purchase, each keeping the entry's section, status and note, so items can
	// then be filed under different sections. ErrEntryNotFound when the entry is
	// not the notebook's, ErrTargetInvalid when it is not a whole-purchase entry
	// or the purchase has no item.
	SplitEntry(userID, notebookID, entryID uuid.UUID) error
	DeleteEntry(userID, notebookID, entryID uuid.UUID) error
	// PurchaseEntries lists where a purchase of the user is filed.
	PurchaseEntries(userID, purchaseID uuid.UUID) ([]PurchaseEntry, error)
	// SubscriptionEntries lists where a subscription of the user is filed.
	SubscriptionEntries(userID, subscriptionID uuid.UUID) ([]PurchaseEntry, error)

	// ItemImages returns, per purchase item, its first picture (an image
	// attachment), and, keyed by purchase id, the purchase's own first picture
	// (an image attachment tied to no item).
	ItemImages(userID uuid.UUID, purchaseIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error)

	// BaseAmounts returns the base-currency projection of the user's purchases.
	BaseAmounts(userID uuid.UUID, purchaseIDs []uuid.UUID) (map[uuid.UUID]BaseAmounts, error)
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
