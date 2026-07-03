package purchases

import (
	"errors"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// Purchase status workflow. A purchase typically moves from ordered to closed,
// but cancelled / disputed are terminal side states reachable from any point.
const (
	StatusOrdered           = "ordered"
	StatusPaid              = "paid"
	StatusReceived          = "received"
	StatusCashbackRequested = "cashback_requested"
	StatusRefunded          = "refunded"
	StatusClosed            = "closed"
	StatusCancelled         = "cancelled"
	StatusDisputed          = "disputed"
)

// validStatuses is the set of accepted purchase statuses (mirrors the DB CHECK).
var validStatuses = map[string]struct{}{
	StatusOrdered:           {},
	StatusPaid:              {},
	StatusReceived:          {},
	StatusCashbackRequested: {},
	StatusRefunded:          {},
	StatusClosed:            {},
	StatusCancelled:         {},
	StatusDisputed:          {},
}

// IsValidStatus reports whether s is a known purchase status.
func IsValidStatus(s string) bool {
	_, ok := validStatuses[s]
	return ok
}

var (
	ErrNotFound           = errors.New("purchase-not-found")
	ErrStatusInvalid      = errors.New("purchase-status-invalid")
	ErrPurchasedAtInvalid = errors.New("purchase-purchased-at-required")
	ErrCurrencyInvalid    = errors.New("purchase-currency-invalid")
	ErrAmountNegative     = errors.New("purchase-amount-negative")
	ErrReferenceNotOwned  = errors.New("purchase-reference-not-found")
)

// Purchase is a single tracked purchase belonging to a user. Monetary fields are
// integer cents. The FinalCost/Margin/CashbackRate/ROI fields are derived at read
// time via fillComputed and never persisted.
type Purchase struct {
	ID         uuid.UUID  `json:"id" db:"id"`
	UserID     uuid.UUID  `json:"userId" db:"user_id"`
	Label      string     `json:"label" db:"label"`
	BrandID    *uuid.UUID `json:"brandId,omitempty" db:"brand_id"`
	PlatformID *uuid.UUID `json:"platformId,omitempty" db:"platform_id"`
	BrokerID   *uuid.UUID `json:"brokerId,omitempty" db:"broker_id"`
	Currency   string     `json:"currency" db:"currency"`

	PriceCents       int64 `json:"priceCents" db:"price_cents"`
	RetailPriceCents int64 `json:"retailPriceCents" db:"retail_price_cents"`
	CashbackCents    int64 `json:"cashbackCents" db:"cashback_cents"`
	RefundedCents    int64 `json:"refundedCents" db:"refunded_cents"`

	Status           string     `json:"status" db:"status"`
	PurchasedAt      utils.Date `json:"purchasedAt" db:"purchased_at" swaggertype:"string" format:"date"`
	ExpectedRefundAt utils.Date `json:"expectedRefundAt" db:"expected_refund_at" swaggertype:"string" format:"date"`
	RefundedAt       *time.Time `json:"refundedAt,omitempty" db:"refunded_at"`

	OrderNumber   string `json:"orderNumber" db:"order_number"`
	Link          string `json:"link" db:"link"`
	PaymentMethod string `json:"paymentMethod" db:"payment_method"`
	Note          string `json:"note" db:"note"`

	dbutils.ModelTimes

	// Derived, read-only fields (not stored). Populated by fillComputed.
	FinalCostCents int64   `json:"finalCostCents" db:"-"`
	MarginCents    int64   `json:"marginCents" db:"-"`
	CashbackRate   float64 `json:"cashbackRate" db:"-"`
	ROI            float64 `json:"roi" db:"-"`
}

// fillComputed derives the read-only financial indicators from the stored cents.
//   - FinalCost = price − cashback − refunded (what the purchase really cost)
//   - Margin    = retail − FinalCost (potential gain if resold at retail)
//   - CashbackRate = cashback / price (percentage, 2 decimals)
//   - ROI          = margin / FinalCost (percentage, 2 decimals)
func (p *Purchase) fillComputed() {
	p.FinalCostCents = p.PriceCents - p.CashbackCents - p.RefundedCents
	p.MarginCents = p.RetailPriceCents - p.FinalCostCents
	p.CashbackRate = pct(p.CashbackCents, p.PriceCents)
	p.ROI = pct(p.MarginCents, p.FinalCostCents)
}

// pct returns num/den as a percentage rounded to 2 decimals, guarding div-by-zero.
func pct(num, den int64) float64 {
	if den == 0 {
		return 0
	}
	v := float64(num) / float64(den) * 100
	return float64(int64(v*100+0.5*sign(v))) / 100
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

// PurchaseWithRelations is a Purchase together with its linked categories and
// tags. It is the shape returned by the read endpoints.
type PurchaseWithRelations struct {
	Purchase
	Categories []Reference `json:"categories"`
	Tags       []Reference `json:"tags"`
}

// PurchaseInput is the create payload. CategoryIDs / TagIDs reference existing
// user-owned references of the matching kind; unknown or foreign ids are ignored.
type PurchaseInput struct {
	Label      string     `json:"label"`
	BrandID    *uuid.UUID `json:"brandId"`
	PlatformID *uuid.UUID `json:"platformId"`
	BrokerID   *uuid.UUID `json:"brokerId"`
	Currency   string     `json:"currency"`

	PriceCents       int64 `json:"priceCents"`
	RetailPriceCents int64 `json:"retailPriceCents"`
	CashbackCents    int64 `json:"cashbackCents"`
	RefundedCents    int64 `json:"refundedCents"`

	Status           string     `json:"status"`
	PurchasedAt      utils.Date `json:"purchasedAt" swaggertype:"string" format:"date"`
	ExpectedRefundAt utils.Date `json:"expectedRefundAt" swaggertype:"string" format:"date"`
	RefundedAt       *time.Time `json:"refundedAt"`

	OrderNumber   string `json:"orderNumber"`
	Link          string `json:"link"`
	PaymentMethod string `json:"paymentMethod"`
	Note          string `json:"note"`

	CategoryIDs []uuid.UUID `json:"categoryIds"`
	TagIDs      []uuid.UUID `json:"tagIds"`
}

// Normalize applies defaults (currency, status) before validation/persistence.
func (in *PurchaseInput) Normalize() {
	if in.Currency == "" {
		in.Currency = "EUR"
	}
	if in.Status == "" {
		in.Status = StatusOrdered
	}
}

// IsValid checks the create payload.
func (in PurchaseInput) IsValid() (bool, error) {
	if in.PurchasedAt.IsZero() {
		return false, ErrPurchasedAtInvalid
	}
	if len(in.Currency) != 3 {
		return false, ErrCurrencyInvalid
	}
	if !IsValidStatus(in.Status) {
		return false, ErrStatusInvalid
	}
	if in.PriceCents < 0 || in.RetailPriceCents < 0 || in.CashbackCents < 0 || in.RefundedCents < 0 {
		return false, ErrAmountNegative
	}
	return true, nil
}

// PurchasePatch is the partial-update payload. Every field is an Optional: an
// omitted field is left untouched, an explicit null clears the column (for the
// nullable ones), and a value updates it. See utils.Optional for the semantics.
type PurchasePatch struct {
	Label      utils.Optional[string]     `json:"label" swaggertype:"string"`
	BrandID    utils.Optional[*uuid.UUID] `json:"brandId" swaggertype:"string" format:"uuid"`
	PlatformID utils.Optional[*uuid.UUID] `json:"platformId" swaggertype:"string" format:"uuid"`
	BrokerID   utils.Optional[*uuid.UUID] `json:"brokerId" swaggertype:"string" format:"uuid"`
	Currency   utils.Optional[string]     `json:"currency" swaggertype:"string"`

	PriceCents       utils.Optional[int64] `json:"priceCents" swaggertype:"integer"`
	RetailPriceCents utils.Optional[int64] `json:"retailPriceCents" swaggertype:"integer"`
	CashbackCents    utils.Optional[int64] `json:"cashbackCents" swaggertype:"integer"`
	RefundedCents    utils.Optional[int64] `json:"refundedCents" swaggertype:"integer"`

	Status           utils.Optional[string]     `json:"status" swaggertype:"string"`
	PurchasedAt      utils.Optional[utils.Date] `json:"purchasedAt" swaggertype:"string" format:"date"`
	ExpectedRefundAt utils.Optional[utils.Date] `json:"expectedRefundAt" swaggertype:"string" format:"date"`
	RefundedAt       utils.Optional[*time.Time] `json:"refundedAt" swaggertype:"string" format:"date-time"`

	OrderNumber   utils.Optional[string] `json:"orderNumber" swaggertype:"string"`
	Link          utils.Optional[string] `json:"link" swaggertype:"string"`
	PaymentMethod utils.Optional[string] `json:"paymentMethod" swaggertype:"string"`
	Note          utils.Optional[string] `json:"note" swaggertype:"string"`

	CategoryIDs utils.Optional[[]uuid.UUID] `json:"categoryIds" swaggertype:"array,string"`
	TagIDs      utils.Optional[[]uuid.UUID] `json:"tagIds" swaggertype:"array,string"`
}

// IsValid validates the subset of fields provided in a patch. Note that status
// and currency are NOT NULL columns, so an explicit null (which decodes to the
// empty string) is rejected here rather than clearing them.
func (p PurchasePatch) IsValid() (bool, error) {
	if p.Status.Present && !IsValidStatus(p.Status.Value) {
		return false, ErrStatusInvalid
	}
	if p.Currency.Present && len(p.Currency.Value) != 3 {
		return false, ErrCurrencyInvalid
	}
	for _, v := range []utils.Optional[int64]{p.PriceCents, p.RetailPriceCents, p.CashbackCents, p.RefundedCents} {
		if v.Present && v.Value < 0 {
			return false, ErrAmountNegative
		}
	}
	return true, nil
}

// Stats aggregates the financial totals over a filtered set of purchases.
type Stats struct {
	Count              int64 `json:"count"`
	TotalSpentCents    int64 `json:"totalSpentCents"`
	TotalRetailCents   int64 `json:"totalRetailCents"`
	TotalCashbackCents int64 `json:"totalCashbackCents"`
	TotalRefundedCents int64 `json:"totalRefundedCents"`
	NetCostCents       int64 `json:"netCostCents"`
	MarginCents        int64 `json:"marginCents"`
}

// ListResult is a page of purchases together with the total match count.
type ListResult struct {
	Items  []PurchaseWithRelations `json:"items"`
	Total  int64                   `json:"total"`
	Limit  uint64                  `json:"limit"`
	Offset uint64                  `json:"offset"`
}
