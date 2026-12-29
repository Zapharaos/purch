// Package wishlists manages wishlists — user-owned lists of things not bought
// yet. A wishlist is private by default; a public one is readable by anyone who
// holds its share link (no account needed), and visitors may reserve an item
// gift-list style (in parts for an item wanted several times, or as one of the
// contributors of a group gift). The owner never sees reservations unless they
// turn the surprise mode off (ShowReservations).
//
//go:generate go tool mockgen -source=wishlist.go -destination=mocks/mock_repository.go -package=mocks
package wishlists

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

// Field limits.
const (
	MaxNameLength        = 80
	MaxDescriptionLength = 2000
	MaxLabelLength       = 200
	MaxNoteLength        = 500
	MaxLinkLength        = 2000
	MaxReserverLength    = 80
	MaxMessageLength     = 300
	MaxTags              = 10
	MaxTagLength         = 30
	MaxQuantity          = 999
	MaxLinkMetaLength    = 300

	// EndedGraceDays: a wishlist whose event date is older than this is ended
	// (reservations frozen, shown as archived).
	EndedGraceDays = 7
)

// Visibilities.
const (
	VisibilityPrivate = "private"
	VisibilityPublic  = "public"
)

var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

var (
	ErrNotFound          = errors.New("wishlist-not-found")
	ErrItemNotFound      = errors.New("wishlist-item-not-found")
	ErrSectionNotFound   = errors.New("wishlist-section-not-found")
	ErrNameRequired      = errors.New("wishlist-name-required")
	ErrNameTooLong       = errors.New("wishlist-name-too-long")
	ErrDescriptionLong   = errors.New("wishlist-description-too-long")
	ErrVisibilityInvalid = errors.New("wishlist-visibility-invalid")
	ErrColorInvalid      = errors.New("wishlist-color-invalid")
	ErrBudgetNegative    = errors.New("wishlist-budget-negative")
	ErrTitleRequired     = errors.New("wishlist-section-title-required")
	ErrLabelRequired     = errors.New("wishlist-item-label-required")
	ErrLabelTooLong      = errors.New("wishlist-item-label-too-long")
	ErrNoteTooLong       = errors.New("wishlist-item-note-too-long")
	ErrLinkInvalid       = errors.New("wishlist-item-link-invalid")
	ErrPriceNegative     = errors.New("wishlist-item-price-negative")
	ErrCurrencyInvalid   = errors.New("wishlist-item-currency-invalid")
	ErrPriorityInvalid   = errors.New("wishlist-item-priority-invalid")
	ErrQuantityInvalid   = errors.New("wishlist-item-quantity-invalid")
	ErrTagsInvalid       = errors.New("wishlist-item-tags-invalid")
	ErrItemOrder         = errors.New("wishlist-item-order-invalid")
	ErrSectionOrder      = errors.New("wishlist-section-order-invalid")
	ErrAlreadyReserved   = errors.New("wishlist-item-already-reserved")
	ErrNotEnoughLeft     = errors.New("wishlist-item-not-enough-left")
	ErrNotReserved       = errors.New("wishlist-item-not-reserved")
	ErrReserverTooLong   = errors.New("wishlist-reserver-name-too-long")
	ErrMessageTooLong    = errors.New("wishlist-reservation-message-too-long")
	ErrItemNotReservable = errors.New("wishlist-item-not-reservable")
	ErrWishlistEnded     = errors.New("wishlist-ended")
	ErrPreviewImage      = errors.New("wishlist-preview-image-invalid")
	ErrAlreadyPurchased  = errors.New("wishlist-item-already-purchased")
	ErrPurchaseNotFound  = errors.New("wishlist-purchase-not-found")
)

// Wishlist is a named list of wished items. ShareToken is only set once the
// list has been published at least once.
type Wishlist struct {
	ID               uuid.UUID  `json:"id" db:"id"`
	UserID           uuid.UUID  `json:"userId" db:"user_id"`
	Name             string     `json:"name" db:"name"`
	Description      string     `json:"description" db:"description"`
	Visibility       string     `json:"visibility" db:"visibility" enums:"private,public"`
	ShareToken       *string    `json:"shareToken,omitempty" db:"share_token"`
	ThemeColor       string     `json:"themeColor" db:"theme_color"`
	BudgetCents      *int64     `json:"budgetCents,omitempty" db:"budget_cents"`
	Currency         string     `json:"currency" db:"currency"`
	EventDate        utils.Date `json:"eventDate" db:"event_date" swaggertype:"string" format:"date"`
	ArchivedAt       *time.Time `json:"archivedAt,omitempty" db:"archived_at"`
	ShowReservations bool       `json:"showReservations" db:"show_reservations"`
	HasCover         bool       `json:"hasCover" db:"has_cover"`
	ItemCount        int        `json:"itemCount" db:"item_count"`
	// Ended is true once archived or EndedGraceDays after the event date.
	Ended bool `json:"ended" db:"-"`
	dbutils.ModelTimes
}

// Section groups items under a title (and optional image).
type Section struct {
	ID          uuid.UUID `json:"id" db:"id"`
	WishlistID  uuid.UUID `json:"wishlistId" db:"wishlist_id"`
	Title       string    `json:"title" db:"title"`
	Description string    `json:"description" db:"description"`
	HasImage    bool      `json:"hasImage" db:"has_image"`
	Position    int       `json:"position" db:"position"`
	CreatedAt   time.Time `json:"createdAt" db:"created_at"`
}

// Item is one wished thing. Priority: 0 low, 1 normal, 2 high. A group gift
// collects any number of contributors; otherwise up to Quantity copies can be
// reserved.
type Item struct {
	ID          uuid.UUID      `json:"id" db:"id"`
	WishlistID  uuid.UUID      `json:"wishlistId" db:"wishlist_id"`
	SectionID   *uuid.UUID     `json:"sectionId,omitempty" db:"section_id"`
	Label       string         `json:"label" db:"label"`
	Link        string         `json:"link" db:"link"`
	LinkTitle   string         `json:"linkTitle" db:"link_title"`
	LinkSite    string         `json:"linkSite" db:"link_site"`
	Note        string         `json:"note" db:"note"`
	PriceCents  *int64         `json:"priceCents,omitempty" db:"price_cents"`
	Currency    string         `json:"currency" db:"currency"`
	Priority    int            `json:"priority" db:"priority"`
	Quantity    int            `json:"quantity" db:"quantity"`
	GroupGift   bool           `json:"groupGift" db:"group_gift"`
	Tags        pq.StringArray `json:"tags" db:"tags" swaggertype:"array,string"`
	HasImage    bool           `json:"hasImage" db:"has_image"`
	Position    int            `json:"position" db:"position"`
	PurchasedAt *time.Time     `json:"purchasedAt,omitempty" db:"purchased_at"`
	PurchaseID  *uuid.UUID     `json:"purchaseId,omitempty" db:"purchase_id"`
	CreatedAt   time.Time      `json:"createdAt" db:"created_at"`
	// LinkDomain is derived from Link (e.g. "amazon.fr").
	LinkDomain string `json:"linkDomain" db:"-"`
}

// Contribution is one visitor's reservation on an item.
type Contribution struct {
	ID        uuid.UUID `json:"id" db:"id"`
	ItemID    uuid.UUID `json:"itemId" db:"item_id"`
	Name      string    `json:"name" db:"reserver_name"`
	Quantity  int       `json:"quantity" db:"quantity"`
	Message   string    `json:"message" db:"message"`
	CreatedAt time.Time `json:"createdAt" db:"created_at"`
}

// OwnerItem is an item seen by its owner; Contributions is only filled when the
// wishlist's surprise mode is off.
type OwnerItem struct {
	Item
	Contributions []Contribution `json:"contributions,omitempty"`
}

// Detail is the owner's view of a wishlist.
type Detail struct {
	Wishlist
	Sections []Section   `json:"sections"`
	Items    []OwnerItem `json:"items"`
	// Tags used across the wishlist's items, sorted (for suggestions/filters).
	Tags []string `json:"tags"`
}

// PublicItem is an item as seen through the share link: how much is taken,
// never by whom.
type PublicItem struct {
	Item
	ReservedQty  int  `json:"reservedQty" db:"reserved_qty"`
	Contributors int  `json:"contributors" db:"contributors"`
	Full         bool `json:"full" db:"-"`
	// ReservedBy lists the names left by those who reserved the item. Only
	// filled when the owner turned the surprise mode off (anyone holding the
	// link, the owner included, can read it).
	ReservedBy pq.StringArray `json:"reservedBy" db:"reserved_by" swaggertype:"array,string"`
}

// PublicWishlist is the visitor's view of a public wishlist.
type PublicWishlist struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	OwnerName   string     `json:"ownerName"`
	ThemeColor  string     `json:"themeColor"`
	EventDate   utils.Date `json:"eventDate" swaggertype:"string" format:"date"`
	HasCover    bool       `json:"hasCover"`
	// ShowReservations mirrors the owner's setting: when true, items carry
	// the names of who reserved them.
	ShowReservations bool         `json:"showReservations"`
	Ended            bool         `json:"ended"`
	Sections         []Section    `json:"sections"`
	Items            []PublicItem `json:"items"`
	Tags             []string     `json:"tags"`
}

// Reservation is returned to the visitor who reserved: keep ReleaseToken to
// cancel the reservation later.
type Reservation struct {
	ItemID       uuid.UUID `json:"itemId"`
	Quantity     int       `json:"quantity"`
	ReleaseToken string    `json:"releaseToken"`
}

// IsEnded reports whether a wishlist is over (archived, or its event passed
// more than EndedGraceDays ago).
func IsEnded(archivedAt *time.Time, eventDate utils.Date, now time.Time) bool {
	if archivedAt != nil {
		return true
	}
	if eventDate.IsZero() {
		return false
	}
	return now.After(eventDate.Time.AddDate(0, 0, EndedGraceDays+1))
}

// LinkDomain returns the host of a link without "www." (empty when invalid).
func LinkDomain(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// Input is the create/update payload of a wishlist.
type Input struct {
	Name             string     `json:"name"`
	Description      string     `json:"description"`
	Visibility       string     `json:"visibility" enums:"private,public"`
	ThemeColor       string     `json:"themeColor"`
	BudgetCents      *int64     `json:"budgetCents"`
	Currency         string     `json:"currency"`
	EventDate        utils.Date `json:"eventDate" swaggertype:"string" format:"date"`
	Archived         bool       `json:"archived"`
	ShowReservations bool       `json:"showReservations"`
}

// Normalize trims the fields and applies defaults.
func (in *Input) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Visibility = strings.ToLower(strings.TrimSpace(in.Visibility))
	if in.Visibility == "" {
		in.Visibility = VisibilityPrivate
	}
	in.ThemeColor = strings.TrimSpace(in.ThemeColor)
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = "EUR"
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
	case in.ThemeColor != "" && !hexColorRe.MatchString(in.ThemeColor):
		return false, ErrColorInvalid
	case in.BudgetCents != nil && *in.BudgetCents < 0:
		return false, ErrBudgetNegative
	case len(in.Currency) != 3:
		return false, ErrCurrencyInvalid
	}
	return true, nil
}

// SectionInput is the create/update payload of a section.
type SectionInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// Normalize trims the fields.
func (in *SectionInput) Normalize() {
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
}

// IsValid checks a normalized section payload.
func (in SectionInput) IsValid() (bool, error) {
	switch {
	case in.Title == "":
		return false, ErrTitleRequired
	case len([]rune(in.Title)) > MaxNameLength:
		return false, ErrNameTooLong
	case len([]rune(in.Description)) > MaxDescriptionLength:
		return false, ErrDescriptionLong
	}
	return true, nil
}

// ItemInput is the create/update payload of an item.
type ItemInput struct {
	SectionID  *uuid.UUID `json:"sectionId"`
	Label      string     `json:"label"`
	Link       string     `json:"link"`
	LinkTitle  string     `json:"linkTitle"`
	LinkSite   string     `json:"linkSite"`
	Note       string     `json:"note"`
	PriceCents *int64     `json:"priceCents"`
	Currency   string     `json:"currency"`
	Priority   *int       `json:"priority"`
	Quantity   int        `json:"quantity"`
	GroupGift  bool       `json:"groupGift"`
	Tags       []string   `json:"tags"`
	Purchased  bool       `json:"purchased"`
	// PreviewImageID adopts the image fetched by a link preview as the item's
	// image (only when the item has none or it is being replaced).
	PreviewImageID string `json:"previewImageId"`
}

// Normalize trims the fields and applies defaults.
func (in *ItemInput) Normalize() {
	in.Label = strings.TrimSpace(in.Label)
	in.Link = strings.TrimSpace(in.Link)
	in.LinkTitle = truncate(strings.TrimSpace(in.LinkTitle), MaxLinkMetaLength)
	in.LinkSite = truncate(strings.TrimSpace(in.LinkSite), MaxLinkMetaLength)
	if in.Link == "" {
		in.LinkTitle, in.LinkSite = "", ""
	}
	in.Note = strings.TrimSpace(in.Note)
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = "EUR"
	}
	if in.Priority == nil {
		p := 1
		in.Priority = &p
	}
	if in.Quantity == 0 {
		in.Quantity = 1
	}
	if in.GroupGift {
		in.Quantity = 1
	}
	in.Tags = NormalizeTags(in.Tags)
	in.PreviewImageID = strings.TrimSpace(in.PreviewImageID)
	if in.SectionID != nil && *in.SectionID == uuid.Nil {
		in.SectionID = nil
	}
}

// NormalizeTags lower-cases, trims and de-duplicates tags, keeping their order.
func NormalizeTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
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
	case in.Quantity < 1 || in.Quantity > MaxQuantity:
		return false, ErrQuantityInvalid
	case len(in.Tags) > MaxTags:
		return false, ErrTagsInvalid
	}
	for _, t := range in.Tags {
		if len([]rune(t)) > MaxTagLength {
			return false, ErrTagsInvalid
		}
	}
	if in.Link != "" && !IsHTTPURL(in.Link) {
		return false, ErrLinkInvalid
	}
	return true, nil
}

// IsHTTPURL reports whether s is an absolute http(s) URL of reasonable length.
func IsHTTPURL(s string) bool {
	if len(s) > MaxLinkLength {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ItemOrder is the full ordered list of a wishlist's item ids.
type ItemOrder struct {
	ItemIDs []uuid.UUID `json:"itemIds"`
}

// SectionOrder is the full ordered list of a wishlist's section ids.
type SectionOrder struct {
	SectionIDs []uuid.UUID `json:"sectionIds"`
}

// ReserveInput is the visitor's reservation payload.
type ReserveInput struct {
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
	Message  string `json:"message"`
}

// Normalize trims the fields and applies defaults.
func (in *ReserveInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Message = strings.TrimSpace(in.Message)
	if in.Quantity == 0 {
		in.Quantity = 1
	}
}

// IsValid checks a normalized reservation payload.
func (in ReserveInput) IsValid() (bool, error) {
	switch {
	case len([]rune(in.Name)) > MaxReserverLength:
		return false, ErrReserverTooLong
	case len([]rune(in.Message)) > MaxMessageLength:
		return false, ErrMessageTooLong
	case in.Quantity < 1 || in.Quantity > MaxQuantity:
		return false, ErrQuantityInvalid
	}
	return true, nil
}

// ReleaseInput cancels a reservation.
type ReleaseInput struct {
	ReleaseToken string `json:"releaseToken"`
}

// FromPurchaseInput copies one of the user's purchases into a wishlist.
type FromPurchaseInput struct {
	PurchaseID uuid.UUID  `json:"purchaseId"`
	SectionID  *uuid.UUID `json:"sectionId"`
}

// PurchaseResult tells which purchase was created from a wishlist item.
type PurchaseResult struct {
	PurchaseID uuid.UUID `json:"purchaseId"`
	Detail     Detail    `json:"detail"`
}

// NewToken returns a random URL-safe secret (32 bytes).
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// ImageKind is what an image is attached to.
type ImageKind string

const (
	ImageCover   ImageKind = "cover"
	ImageSection ImageKind = "section"
	ImageItem    ImageKind = "item"
)

// ImageTarget designates one image slot: the wishlist cover, or a section's /
// an item's image (RefID).
type ImageTarget struct {
	Kind       ImageKind
	WishlistID uuid.UUID
	RefID      uuid.UUID
}

// ImageRef is a stored image's location and type.
type ImageRef struct {
	Key  string
	Mime string
}

// Repository is the persistence contract for wishlists. Owner methods are
// scoped to the user; public methods go through the share token and only ever
// match a wishlist whose visibility is public.
type Repository interface {
	List(userID uuid.UUID) ([]Wishlist, error)
	Get(userID, id uuid.UUID) (Wishlist, bool, error)
	Create(userID uuid.UUID, in Input) (uuid.UUID, error)
	Update(userID, id uuid.UUID, in Input) error
	// Delete removes the wishlist and returns the storage keys of its images.
	Delete(userID, id uuid.UUID) ([]string, error)
	// RegenerateToken replaces the share token (old links stop working).
	RegenerateToken(userID, id uuid.UUID) error

	ListSections(userID, wishlistID uuid.UUID) ([]Section, error)
	CreateSection(userID, wishlistID uuid.UUID, in SectionInput) (uuid.UUID, error)
	UpdateSection(userID, wishlistID, sectionID uuid.UUID, in SectionInput) error
	// DeleteSection removes the section (its items fall back to no section) and
	// returns its image key, if any.
	DeleteSection(userID, wishlistID, sectionID uuid.UUID) (*string, error)
	ReorderSections(userID, wishlistID uuid.UUID, sectionIDs []uuid.UUID) error

	ListItems(userID, wishlistID uuid.UUID) ([]Item, error)
	GetItem(userID, wishlistID, itemID uuid.UUID) (Item, bool, error)
	CreateItem(userID, wishlistID uuid.UUID, in ItemInput) (uuid.UUID, error)
	UpdateItem(userID, wishlistID, itemID uuid.UUID, in ItemInput) error
	// DeleteItem removes the item and returns its image key, if any.
	DeleteItem(userID, wishlistID, itemID uuid.UUID) (*string, error)
	ReorderItems(userID, wishlistID uuid.UUID, itemIDs []uuid.UUID) error
	// MarkPurchased links an item to the purchase made for it.
	MarkPurchased(userID, wishlistID, itemID, purchaseID uuid.UUID) error
	// ListContributions returns the contributions on the wishlist's items.
	ListContributions(userID, wishlistID uuid.UUID) ([]Contribution, error)

	// SetImage records an image on the target and returns the previous key.
	SetImage(userID uuid.UUID, t ImageTarget, ref ImageRef) (*string, error)
	// ClearImage removes the target's image and returns the previous key.
	ClearImage(userID uuid.UUID, t ImageTarget) (*string, error)
	// Image returns the target's image for its owner.
	Image(userID uuid.UUID, t ImageTarget) (ImageRef, bool, error)
	// PublicImage returns the target's image through the share token.
	PublicImage(token string, kind ImageKind, refID uuid.UUID) (ImageRef, bool, error)

	// GetPublic returns the public view (found=false when the token is unknown
	// or the wishlist is private).
	GetPublic(token string) (PublicWishlist, bool, error)
	// Reserve records a contribution on an item of a public wishlist and
	// returns its release token.
	Reserve(token string, itemID uuid.UUID, in ReserveInput) (string, error)
	// Release cancels a contribution given its release token.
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
