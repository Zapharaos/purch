package purchases

import (
	"errors"

	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// Shared reference kinds. Unlike the private references (category, tag), these are
// application-wide: a single global catalog every user draws from. Brands,
// platforms and brokers are single-valued on a purchase; payment methods are
// many-to-many (a purchase can be paid with several).
const (
	KindBrand         = "brand"
	KindPlatform      = "platform"
	KindBroker        = "broker"
	KindPaymentMethod = "payment_method"
)

var validSharedKinds = map[string]struct{}{
	KindBrand:         {},
	KindPlatform:      {},
	KindBroker:        {},
	KindPaymentMethod: {},
}

// IsValidSharedKind reports whether k is a known shared reference kind.
func IsValidSharedKind(k string) bool {
	_, ok := validSharedKinds[k]
	return ok
}

var (
	ErrSharedReferenceNameRequired = errors.New("shared-reference-name-required")
	ErrSharedReferenceKindInvalid  = errors.New("shared-reference-kind-invalid")
	ErrSharedReferenceNotFound     = errors.New("shared-reference-not-found")
	// ErrSharedReferenceMergeSame is returned when a merge targets the same id.
	ErrSharedReferenceMergeSame = errors.New("shared-reference-merge-same")
	// ErrSharedReferenceMergeKind is returned when merging two references of
	// different kinds (e.g. a brand into a platform).
	ErrSharedReferenceMergeKind = errors.New("shared-reference-merge-kind")
	// ErrSharedReferenceLogoNotFound is returned when a reference has no logo.
	ErrSharedReferenceLogoNotFound = errors.New("shared-reference-logo-not-found")
	// ErrSharedReferenceLocked is returned when a user tries to mutate a reference
	// an admin has locked.
	ErrSharedReferenceLocked = errors.New("shared-reference-locked")
	// ErrLogoUnsupportedType is returned when an uploaded logo is neither an SVG
	// nor a supported raster image.
	ErrLogoUnsupportedType = errors.New("shared-reference-logo-unsupported-type")
	// ErrLogoTooLarge is returned when an uploaded logo exceeds the size cap.
	ErrLogoTooLarge = errors.New("shared-reference-logo-too-large")
	// ErrLogoExists is returned when a non-admin uploads a logo onto a reference
	// that already has one (only admins may replace it).
	ErrLogoExists = errors.New("shared-reference-logo-exists")
)

// SharedReference is a globally shared, crowd-sourced label (a brand, platform,
// broker or payment method) that any user's purchases can point to. It has no
// owner and no color: uniqueness is enforced application-wide on (kind, lower(name)).
//
// It can carry a single manually-provided logo (bytes in storage under
// LogoStorageKey, metadata inline). When Locked, users may no longer mutate it —
// only admins can (the lock exists to freeze a validated entry against crowd edits).
type SharedReference struct {
	ID             uuid.UUID `json:"id" db:"id"`
	Kind           string    `json:"kind" db:"kind"`
	Name           string    `json:"name" db:"name"`
	LogoStorageKey string    `json:"-" db:"logo_storage_key"`
	LogoMimeType   string    `json:"logoMimeType,omitempty" db:"logo_mime_type"`
	LogoSizeBytes  int64     `json:"logoSizeBytes,omitempty" db:"logo_size_bytes"`
	Locked         bool      `json:"locked" db:"locked"`
	// HasLogo is derived (LogoStorageKey != "") so clients know to load GET .../logo.
	HasLogo bool `json:"hasLogo" db:"-"`
	dbutils.ModelTimes
}

// fillLogo derives the read-only HasLogo flag from the stored key. Call it after
// scanning rows so listings/gets expose logo presence without leaking the key.
func (ref *SharedReference) fillLogo() {
	ref.HasLogo = ref.LogoStorageKey != ""
}

// IsValid checks a shared reference before persistence.
func (ref SharedReference) IsValid() (bool, error) {
	if ref.Name == "" {
		return false, ErrSharedReferenceNameRequired
	}
	if !IsValidSharedKind(ref.Kind) {
		return false, ErrSharedReferenceKindInvalid
	}
	return true, nil
}

// SharedReferenceUsage counts how many purchases and subscriptions reference a
// shared reference (in any role). Admins use it to gauge impact before renaming,
// deleting or merging an entry.
type SharedReferenceUsage struct {
	PurchaseCount     int64 `json:"purchaseCount"`
	SubscriptionCount int64 `json:"subscriptionCount"`
}

// SharedReferenceWithUsage is a shared reference together with its usage counts,
// returned by the admin observability endpoints.
type SharedReferenceWithUsage struct {
	SharedReference
	Usage SharedReferenceUsage `json:"usage"`
}
