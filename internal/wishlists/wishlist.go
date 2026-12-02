// Package wishlists manages wishlists — user-owned lists of things not bought
// yet. A wishlist is private by default; a public one is readable by anyone who
// holds its share link (no account needed), and visitors may reserve an item
// gift-list style. The owner never sees reservations, to keep the surprise.
//
//go:generate go tool mockgen -source=wishlist.go -destination=mocks/mock_repository.go -package=mocks
package wishlists

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// Field limits.
const (
	MaxNameLength        = 80
	MaxDescriptionLength = 2000
	MaxLabelLength       = 200
	MaxNoteLength        = 500
	MaxLinkLength        = 2000
	MaxReserverLength    = 80
)

// Visibilities.
const (
	VisibilityPrivate = "private"
	VisibilityPublic  = "public"
)

var (
	ErrNotFound          = errors.New("wishlist-not-found")
	ErrItemNotFound      = errors.New("wishlist-item-not-found")
	ErrNameRequired      = errors.New("wishlist-name-required")
	ErrNameTooLong       = errors.New("wishlist-name-too-long")
	ErrDescriptionLong   = errors.New("wishlist-description-too-long")
	ErrVisibilityInvalid = errors.New("wishlist-visibility-invalid")
	ErrLabelRequired     = errors.New("wishlist-item-label-required")
	ErrLabelTooLong      = errors.New("wishlist-item-label-too-long")
	ErrNoteTooLong       = errors.New("wishlist-item-note-too-long")
	ErrLinkInvalid       = errors.New("wishlist-item-link-invalid")
	ErrPriceNegative     = errors.New("wishlist-item-price-negative")
	ErrCurrencyInvalid   = errors.New("wishlist-item-currency-invalid")
	ErrPriorityInvalid   = errors.New("wishlist-item-priority-invalid")
	ErrItemOrder         = errors.New("wishlist-item-order-invalid")
	ErrAlreadyReserved   = errors.New("wishlist-item-already-reserved")
	ErrNotReserved       = errors.New("wishlist-item-not-reserved")
	ErrReserverTooLong   = errors.New("wishlist-reserver-name-too-long")
	ErrItemNotReservable = errors.New("wishlist-item-not-reservable")
)

// Wishlist is a named list of wished items. ShareToken is only set once the
// list has been published at least once.
type Wishlist struct {
	ID          uuid.UUID `json:"id" db:"id"`
	UserID      uuid.UUID `json:"userId" db:"user_id"`
	Name        string    `json:"name" db:"name"`
	Description string    `json:"description" db:"description"`
	Visibility  string    `json:"visibility" db:"visibility" enums:"private,public"`
	ShareToken  *string   `json:"shareToken,omitempty" db:"share_token"`
	ItemCount   int       `json:"itemCount" db:"item_count"`
	dbutils.ModelTimes
}

// Item is one wished thing. Priority: 0 low, 1 normal, 2 high.
type Item struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	WishlistID  uuid.UUID  `json:"wishlistId" db:"wishlist_id"`
	Label       string     `json:"label" db:"label"`
	Link        string     `json:"link" db:"link"`
	Note        string     `json:"note" db:"note"`
	PriceCents  *int64     `json:"priceCents,omitempty" db:"price_cents"`
	Currency    string     `json:"currency" db:"currency"`
	Priority    int        `json:"priority" db:"priority"`
	Position    int        `json:"position" db:"position"`
	PurchasedAt *time.Time `json:"purchasedAt,omitempty" db:"purchased_at"`
	CreatedAt   time.Time  `json:"createdAt" db:"created_at"`
}

// Detail is the owner's view of a wishlist (never includes reservations).
type Detail struct {
	Wishlist
	Items []Item `json:"items"`
}

// PublicItem is an item as seen through the share link.
type PublicItem struct {
	Item
	Reserved bool `json:"reserved" db:"reserved"`
}

// PublicWishlist is the visitor's view of a public wishlist.
type PublicWishlist struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	OwnerName   string       `json:"ownerName"`
	Items       []PublicItem `json:"items"`
}

// Reservation is returned to the visitor who reserved: keep ReleaseToken to
// cancel the reservation later.
type Reservation struct {
	ItemID       uuid.UUID `json:"itemId"`
	ReleaseToken string    `json:"releaseToken"`
}

// Input is the create/update payload of a wishlist.
type Input struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Visibility  string `json:"visibility" enums:"private,public"`
}

// Normalize trims the fields and applies defaults.
func (in *Input) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Visibility = strings.ToLower(strings.TrimSpace(in.Visibility))
	if in.Visibility == "" {
		in.Visibility = VisibilityPrivate
	}
}

// IsValid checks a normalized wishlist payload.
func (in Input) IsValid() (bool, error) {
	switch {
	case in.Name == "":
		return false, ErrNameRequired
	case len([]rune(in.Name)) > MaxNameLength:
		return false, ErrNameTooLong
	case len([]rune(in.Description)) > MaxDescriptionLength:
		return false, ErrDescriptionLong
	case in.Visibility != VisibilityPrivate && in.Visibility != VisibilityPublic:
		return false, ErrVisibilityInvalid
	}
	return true, nil
}

// ItemInput is the create/update payload of an item.
type ItemInput struct {
	Label      string `json:"label"`
	Link       string `json:"link"`
	Note       string `json:"note"`
	PriceCents *int64 `json:"priceCents"`
	Currency   string `json:"currency"`
	Priority   *int   `json:"priority"`
	Purchased  bool   `json:"purchased"`
}

// Normalize trims the fields and applies defaults.
func (in *ItemInput) Normalize() {
	in.Label = strings.TrimSpace(in.Label)
	in.Link = strings.TrimSpace(in.Link)
	in.Note = strings.TrimSpace(in.Note)
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = "EUR"
	}
	if in.Priority == nil {
		p := 1
		in.Priority = &p
	}
}

// IsValid checks a normalized item payload.
func (in ItemInput) IsValid() (bool, error) {
	switch {
	case in.Label == "":
		return false, ErrLabelRequired
	case len([]rune(in.Label)) > MaxLabelLength:
		return false, ErrLabelTooLong
	case len([]rune(in.Note)) > MaxNoteLength:
		return false, ErrNoteTooLong
	case in.PriceCents != nil && *in.PriceCents < 0:
		return false, ErrPriceNegative
	case len(in.Currency) != 3:
		return false, ErrCurrencyInvalid
	case in.Priority != nil && (*in.Priority < 0 || *in.Priority > 2):
		return false, ErrPriorityInvalid
	}
	if in.Link != "" {
		u, err := url.Parse(in.Link)
		if err != nil || len(in.Link) > MaxLinkLength || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return false, ErrLinkInvalid
		}
	}
	return true, nil
}

// ItemOrder is the full ordered list of a wishlist's item ids.
type ItemOrder struct {
	ItemIDs []uuid.UUID `json:"itemIds"`
}

// ReserveInput is the visitor's reservation payload.
type ReserveInput struct {
	Name string `json:"name"`
}

// ReleaseInput cancels a reservation.
type ReleaseInput struct {
	ReleaseToken string `json:"releaseToken"`
}

// NewToken returns a random URL-safe secret (32 bytes).
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Repository is the persistence contract for wishlists. Owner methods are
// scoped to the user; public methods go through the share token and only ever
// match a wishlist whose visibility is public.
type Repository interface {
	List(userID uuid.UUID) ([]Wishlist, error)
	Get(userID, id uuid.UUID) (Wishlist, bool, error)
	Create(userID uuid.UUID, in Input) (uuid.UUID, error)
	Update(userID, id uuid.UUID, in Input) error
	Delete(userID, id uuid.UUID) error
	// RegenerateToken replaces the share token (old links stop working).
	RegenerateToken(userID, id uuid.UUID) error

	ListItems(userID, wishlistID uuid.UUID) ([]Item, error)
	CreateItem(userID, wishlistID uuid.UUID, in ItemInput) (uuid.UUID, error)
	UpdateItem(userID, wishlistID, itemID uuid.UUID, in ItemInput) error
	DeleteItem(userID, wishlistID, itemID uuid.UUID) error
	ReorderItems(userID, wishlistID uuid.UUID, itemIDs []uuid.UUID) error

	// GetPublic returns the public view (found=false when the token is unknown
	// or the wishlist is private).
	GetPublic(token string) (PublicWishlist, bool, error)
	// Reserve reserves an item of a public wishlist and returns the release token.
	Reserve(token string, itemID uuid.UUID, name string) (string, error)
	// Release cancels a reservation given its release token.
	Release(token string, itemID uuid.UUID, releaseToken string) error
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

// LoadDetail returns the owner's view of a wishlist with its items.
func LoadDetail(userID, id uuid.UUID) (Detail, bool, error) {
	w, found, err := R().Get(userID, id)
	if err != nil || !found {
		return Detail{}, found, err
	}
	items, err := R().ListItems(userID, id)
	if err != nil {
		return Detail{}, false, err
	}
	return Detail{Wishlist: w, Items: items}, true, nil
}
