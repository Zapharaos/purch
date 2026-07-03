package purchases

import (
	"errors"

	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// Reference kinds. Brands, platforms and brokers are single-valued on a purchase;
// categories and tags are many-to-many.
const (
	KindBrand    = "brand"
	KindPlatform = "platform"
	KindBroker   = "broker"
	KindCategory = "category"
	KindTag      = "tag"
)

var validKinds = map[string]struct{}{
	KindBrand:    {},
	KindPlatform: {},
	KindBroker:   {},
	KindCategory: {},
	KindTag:      {},
}

// IsValidKind reports whether k is a known reference kind.
func IsValidKind(k string) bool {
	_, ok := validKinds[k]
	return ok
}

var (
	ErrReferenceNameRequired = errors.New("reference-name-required")
	ErrReferenceKindInvalid  = errors.New("reference-kind-invalid")
	ErrReferenceNotFound     = errors.New("reference-not-found")
)

// Reference is a reusable, user-scoped label (a brand, platform, broker, category
// or tag) that purchases point to. Color is only meaningful for categories/tags.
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
	return true, nil
}
