package purchases

import (
	"errors"
	"regexp"

	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// hexColorRe matches a 6-digit hex color like "#4F46E5". An empty color (no
// color set) is allowed and checked separately.
var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// Private reference kinds. Categories and tags are user-scoped labels used to
// organize a user's own purchases: a purchase has a single category (FK) and
// many tags (M2M). The shared kinds (brand, platform, broker, payment_method)
// live in shared_reference.go.
const (
	KindCategory = "category"
	KindTag      = "tag"
)

var validKinds = map[string]struct{}{
	KindCategory: {},
	KindTag:      {},
}

// IsValidKind reports whether k is a known private reference kind (category or
// tag). Shared kinds are validated by IsValidSharedKind.
func IsValidKind(k string) bool {
	_, ok := validKinds[k]
	return ok
}

var (
	ErrReferenceNameRequired = errors.New("reference-name-required")
	ErrReferenceKindInvalid  = errors.New("reference-kind-invalid")
	ErrReferenceColorInvalid = errors.New("reference-color-invalid")
	ErrReferenceNotFound     = errors.New("reference-not-found")
)

// Reference is a reusable, user-scoped label (a category or tag) that purchases
// point to. Color is only meaningful for categories/tags — which is why the
// shared references (brand/platform/broker/payment_method) don't carry one.
type Reference struct {
	ID     uuid.UUID `json:"id" db:"id"`
	UserID uuid.UUID `json:"userId" db:"user_id"`
	Kind   string    `json:"kind" db:"kind"`
	Name   string    `json:"name" db:"name"`
	Color  string    `json:"color" db:"color"`
	dbutils.ModelTimes
}

// IsValid checks a reference before persistence.
func (ref Reference) IsValid() (bool, error) {
	if ref.Name == "" {
		return false, ErrReferenceNameRequired
	}
	if !IsValidKind(ref.Kind) {
		return false, ErrReferenceKindInvalid
	}
	// Color is optional; when set it must be a "#RRGGBB" hex string.
	if ref.Color != "" && !hexColorRe.MatchString(ref.Color) {
		return false, ErrReferenceColorInvalid
	}
	return true, nil
}
