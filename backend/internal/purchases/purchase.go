package purchases

import (
	"errors"
	"math"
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

// SettledStatuses are the statuses after which nothing is expected any more from
// the merchant (no delivery, no refund): used by the overdue-refund filter and
// the reminders.
var SettledStatuses = []string{StatusRefunded, StatusClosed, StatusCancelled}

// AwaitingDeliveryStatuses are the statuses of purchases not received yet.
var AwaitingDeliveryStatuses = []string{StatusOrdered, StatusPaid}

// OpenStatuses are every status except the settled ones (see SettledStatuses).
var OpenStatuses = []string{StatusOrdered, StatusPaid, StatusReceived, StatusCashbackRequested, StatusDisputed}

// WarrantyRelevantStatuses excludes purchases whose item is gone (cancelled or
// refunded): their warranty no longer matters.
var WarrantyRelevantStatuses = []string{StatusOrdered, StatusPaid, StatusReceived, StatusCashbackRequested, StatusClosed, StatusDisputed}

// PendingCashbackStatuses are the cashback statuses still waiting for a payout.
var PendingCashbackStatuses = []string{CashbackExpected, CashbackWaiting}

// IsValidStatus reports whether s is a known purchase status.
func IsValidStatus(s string) bool {
	_, ok := validStatuses[s]
	return ok
}

// Cashback status: the state of the cashback for a purchase, tracked separately
// from the main purchase status (a purchase can be received while its cashback is
// still pending).
const (
	CashbackNone     = "none"     // no cashback on this purchase
	CashbackExpected = "expected" // cashback expected, not yet claimed
	CashbackWaiting  = "waiting"  // claimed, awaiting payment
	CashbackPaid     = "paid"     // cashback received
	CashbackRejected = "rejected" // cashback denied
)

// validCashbackStatuses is the set of accepted cashback statuses (mirrors the DB CHECK).
var validCashbackStatuses = map[string]struct{}{
	CashbackNone:     {},
	CashbackExpected: {},
	CashbackWaiting:  {},
	CashbackPaid:     {},
	CashbackRejected: {},
}

// IsValidCashbackStatus reports whether s is a known cashback status.
func IsValidCashbackStatus(s string) bool {
	_, ok := validCashbackStatuses[s]
	return ok
}

// Adjustment types modify a purchase total: shipping and tax add to it, discount
// and gift card subtract from it. A tax adjustment marked tax_included is purely
// informational and does not affect the total.
const (
	AdjustmentShipping = "shipping"
	AdjustmentTax      = "tax"
	AdjustmentDiscount = "discount"
	AdjustmentGiftCard = "gift_card"
)

// validAdjustmentTypes mirrors the DB CHECK.
var validAdjustmentTypes = map[string]struct{}{
	AdjustmentShipping: {},
	AdjustmentTax:      {},
	AdjustmentDiscount: {},
	AdjustmentGiftCard: {},
}

// IsValidAdjustmentType reports whether t is a known adjustment type.
func IsValidAdjustmentType(t string) bool {
	_, ok := validAdjustmentTypes[t]
	return ok
}

var (
	ErrNotFound               = errors.New("purchase-not-found")
	ErrStatusInvalid          = errors.New("purchase-status-invalid")
	ErrCashbackStatusInvalid  = errors.New("purchase-cashback-status-invalid")
	ErrPurchasedAtInvalid     = errors.New("purchase-purchased-at-required")
	ErrDeadlineBeforePurchase = errors.New("purchase-deadline-before-purchase") // return / warranty end before the purchase date
	ErrCurrencyInvalid        = errors.New("purchase-currency-invalid")
	ErrAmountNegative         = errors.New("purchase-amount-negative")
	ErrReferenceNotOwned      = errors.New("purchase-reference-not-found")

	ErrItemQuantityInvalid   = errors.New("purchase-item-quantity-invalid")
	ErrAdjustmentTypeInvalid = errors.New("purchase-adjustment-type-invalid")
	ErrAdjustmentAmount      = errors.New("purchase-adjustment-amount-or-percent") // exactly one of amount/percent
	ErrAdjustmentPercent     = errors.New("purchase-adjustment-percent-range")     // percent must be in [0,100]
	ErrAdjustmentItemIndex   = errors.New("purchase-adjustment-item-index")        // itemIndex out of range
	ErrPriceWithItems        = errors.New("purchase-price-with-items")             // price shorthand on a purchase with articles

	ErrRefundNotFound      = errors.New("purchase-refund-not-found")
	ErrRefundAmountInvalid = errors.New("purchase-refund-amount-invalid") // amount must be > 0
	ErrRefundItemInvalid   = errors.New("purchase-refund-item-invalid")   // item does not belong to the purchase

	ErrResaleNotFound      = errors.New("purchase-resale-not-found")
	ErrResaleAmountInvalid = errors.New("purchase-resale-amount-invalid") // gross amount must be >= 0 (0 = given away)
	ErrResaleBuyerTooLong  = errors.New("purchase-resale-buyer-too-long") // buyer is 120 characters max
	ErrResaleFeesInvalid   = errors.New("purchase-resale-fees-invalid")   // commission/fees must be >= 0
	ErrResaleItemInvalid   = errors.New("purchase-resale-item-invalid")   // an item does not belong to the purchase
	ErrQuantityInvalid     = errors.New("purchase-quantity-invalid")      // quantity must be >= 1 (or omitted)
	ErrQuantityExceeded    = errors.New("purchase-quantity-exceeded")     // refunded + resold units exceed the article's quantity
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
	// CategoryID is the purchase's single "collection" (a user-scoped category
	// reference). Nil means uncategorized.
	CategoryID *uuid.UUID `json:"categoryId,omitempty" db:"category_id"`
	Currency   string     `json:"currency" db:"currency"`

	PriceCents       int64 `json:"priceCents" db:"price_cents"`
	RetailPriceCents int64 `json:"retailPriceCents" db:"retail_price_cents"`
	CashbackCents    int64 `json:"cashbackCents" db:"cashback_cents"`
	RefundedCents    int64 `json:"refundedCents" db:"refunded_cents"`
	// ResaleProceedsCents is the cached sum of net resale proceeds
	// (Σ amount − commission − fees) over the purchase's resales.
	ResaleProceedsCents int64 `json:"resaleProceedsCents" db:"resale_proceeds_cents"`

	Status           string     `json:"status" db:"status"`
	CashbackStatus   string     `json:"cashbackStatus" db:"cashback_status"`
	PurchasedAt      utils.Date `json:"purchasedAt" db:"purchased_at" swaggertype:"string" format:"date"`
	ExpectedRefundAt utils.Date `json:"expectedRefundAt" db:"expected_refund_at" swaggertype:"string" format:"date"`
	// ReturnDeadline is the last day the item can be sent back (withdrawal period,
	// merchant return policy). WarrantyUntil is the last day it is covered by the
	// warranty. Both optional; reminders fire as they approach.
	ReturnDeadline utils.Date `json:"returnDeadline" db:"return_deadline" swaggertype:"string" format:"date"`
	WarrantyUntil  utils.Date `json:"warrantyUntil" db:"warranty_until" swaggertype:"string" format:"date"`
	RefundedAt     *time.Time `json:"refundedAt,omitempty" db:"refunded_at"`

	OrderNumber string `json:"orderNumber" db:"order_number"`
	Link        string `json:"link" db:"link"`
	Note        string `json:"note" db:"note"`

	// SubscriptionID is set on purchases auto-generated from a subscription.
	SubscriptionID *uuid.UUID `json:"subscriptionId,omitempty" db:"subscription_id"`
	// SubscriptionOccurrence is the schedule date that generated this purchase.
	SubscriptionOccurrence utils.Date `json:"subscriptionOccurrence" db:"subscription_occurrence" swaggertype:"string" format:"date"`
	// SubscriptionLocked is set once the user edits a generated purchase's amounts:
	// version changes never overwrite it afterwards.
	SubscriptionLocked bool `json:"subscriptionLocked" db:"subscription_locked"`

	// Base-currency projection (read-only except PriceBaseCents via Patch).
	// BaseCurrency is the user's analytics currency; PriceBaseCents the price in it,
	// estimated from FxRate on purchasedAt unless PriceBaseManual (entered by the
	// user, e.g. from the bank statement). Nil when FX is off or the rate is missing.
	BaseCurrency            *string  `json:"baseCurrency,omitempty" db:"base_currency"`
	PriceBaseCents          *int64   `json:"priceBaseCents,omitempty" db:"price_base_cents"`
	FxRate                  *float64 `json:"fxRate,omitempty" db:"fx_rate"`
	PriceBaseManual         bool     `json:"priceBaseManual" db:"price_base_manual"`
	CashbackBaseCents       *int64   `json:"cashbackBaseCents,omitempty" db:"cashback_base_cents"`
	RefundedBaseCents       *int64   `json:"refundedBaseCents,omitempty" db:"refunded_base_cents"`
	ResaleProceedsBaseCents *int64   `json:"resaleProceedsBaseCents,omitempty" db:"resale_proceeds_base_cents"`
	// FinalCostBaseCents = price - cashback - refunded, in the base currency
	// (derived; nil when the base price is unknown).
	FinalCostBaseCents *int64 `json:"finalCostBaseCents,omitempty" db:"-"`

	dbutils.ModelTimes

	// Derived, read-only fields (not stored). Populated by fillComputed.
	FinalCostCents int64   `json:"finalCostCents" db:"-"`
	MarginCents    int64   `json:"marginCents" db:"-"`
	CashbackRate   float64 `json:"cashbackRate" db:"-"`
	ROI            float64 `json:"roi" db:"-"`
	// Realized indicators, based on ACTUAL resale proceeds (vs the potential
	// Margin/ROI above, which assume a resale at retail price).
	RealizedMarginCents int64   `json:"realizedMarginCents" db:"-"`
	RealizedROI         float64 `json:"realizedRoi" db:"-"`
	// FullyRefunded: the whole price came back (typically a return). The item is
	// no longer owned, so there is no potential resale at retail: the margin is
	// just what was kept (cashback).
	FullyRefunded bool `json:"fullyRefunded" db:"-"`
}

// fillComputed derives the read-only financial indicators from the stored cents.
//   - FinalCost = price − cashback − refunded (what the purchase really cost)
//   - Margin    = retail − FinalCost (potential gain if resold at retail)
//   - CashbackRate = cashback / price (percentage, 2 decimals)
//   - ROI          = margin / FinalCost (percentage, 2 decimals)
func (p *Purchase) fillComputed() {
	p.FinalCostCents = p.PriceCents - p.CashbackCents - p.RefundedCents
	p.FullyRefunded = p.PriceCents > 0 && p.RefundedCents >= p.PriceCents
	p.MarginCents = p.RetailPriceCents - p.FinalCostCents
	if p.FullyRefunded {
		p.MarginCents = -p.FinalCostCents
	}
	p.CashbackRate = pct(p.CashbackCents, p.PriceCents)
	p.ROI = pct(p.MarginCents, p.FinalCostCents)
	// Realized: what the actual resale(s) yielded against the real cost. Equals the
	// overall net position (proceeds + cashback + refunds − price). Negative while a
	// purchase is unsold or sold below its net cost.
	p.RealizedMarginCents = p.ResaleProceedsCents - p.FinalCostCents
	p.RealizedROI = pct(p.RealizedMarginCents, p.FinalCostCents)
	if p.PriceBaseCents != nil {
		v := *p.PriceBaseCents - derefOr(p.CashbackBaseCents) - derefOr(p.RefundedBaseCents)
		p.FinalCostBaseCents = &v
	}
}

// pct returns num/den as a percentage rounded to 2 decimals. A non-positive base
// (e.g. a final cost below zero once refunded with a cashback kept) has no
// meaningful ratio: 0 is returned.
func pct(num, den int64) float64 {
	if den <= 0 {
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

// PurchaseItem is one article of a purchase (quantity × unit price). The sum of
// all items, adjusted by the purchase's adjustments, yields the cached price.
type PurchaseItem struct {
	ID                   uuid.UUID `json:"id" db:"id"`
	PurchaseID           uuid.UUID `json:"purchaseId" db:"purchase_id"`
	UserID               uuid.UUID `json:"userId" db:"user_id"`
	Label                string    `json:"label" db:"label"`
	Quantity             int       `json:"quantity" db:"quantity"`
	UnitPriceCents       int64     `json:"unitPriceCents" db:"unit_price_cents"`
	RetailUnitPriceCents int64     `json:"retailUnitPriceCents" db:"retail_unit_price_cents"`
	Position             int       `json:"position" db:"position"`
	CreatedAt            time.Time `json:"createdAt" db:"created_at"`
	// Per-item details; nil / "" / zero date means "same as the order".
	BrandID          *uuid.UUID `json:"brandId,omitempty" db:"brand_id"`
	Status           string     `json:"status" db:"status"`
	CashbackCents    *int64     `json:"cashbackCents,omitempty" db:"cashback_cents"`
	CashbackStatus   string     `json:"cashbackStatus" db:"cashback_status"`
	DeliveryDate     utils.Date `json:"deliveryDate" db:"delivery_date" swaggertype:"string" format:"date"`
	ReturnDeadline   utils.Date `json:"returnDeadline" db:"return_deadline" swaggertype:"string" format:"date"`
	WarrantyUntil    utils.Date `json:"warrantyUntil" db:"warranty_until" swaggertype:"string" format:"date"`
	ExpectedRefundAt utils.Date `json:"expectedRefundAt" db:"expected_refund_at" swaggertype:"string" format:"date"`
	Link             string     `json:"link" db:"link"`
	Note             string     `json:"note" db:"note"`

	// Units of the article refunded / resold (derived from the refunds and
	// resales scoped to it; an event without quantity takes every unit still
	// held) and the units still held.
	RefundedQuantity  int `json:"refundedQuantity" db:"-"`
	ResoldQuantity    int `json:"resoldQuantity" db:"-"`
	RemainingQuantity int `json:"remainingQuantity" db:"-"`
}

// PurchaseAdjustment is a shipping fee, tax line, discount or gift card applied
// either to the whole purchase (ItemID nil) or to a single item. Exactly one of
// AmountCents / Percent is set; a percent resolves against its scope's subtotal.
type PurchaseAdjustment struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	PurchaseID  uuid.UUID  `json:"purchaseId" db:"purchase_id"`
	UserID      uuid.UUID  `json:"userId" db:"user_id"`
	ItemID      *uuid.UUID `json:"itemId,omitempty" db:"item_id"`
	Type        string     `json:"type" db:"type"`
	Label       string     `json:"label" db:"label"`
	AmountCents *int64     `json:"amountCents,omitempty" db:"amount_cents"`
	Percent     *float64   `json:"percent,omitempty" db:"percent"`
	TaxIncluded bool       `json:"taxIncluded" db:"tax_included"`
	Position    int        `json:"position" db:"position"`
	CreatedAt   time.Time  `json:"createdAt" db:"created_at"`
}

// computeTotals rebuilds the cached price and retail totals from a purchase's
// items and adjustments. price = items subtotal + shipping + added tax − discounts
// − gift cards; retail = Σ(quantity × retail unit price). Tax lines flagged
// tax_included do not affect the total.
func computeTotals(items []PurchaseItem, adjustments []PurchaseAdjustment) (priceCents, retailCents int64) {
	var itemsSubtotal int64
	subByItem := make(map[uuid.UUID]int64, len(items))
	for _, it := range items {
		sub := int64(it.Quantity) * it.UnitPriceCents
		itemsSubtotal += sub
		retailCents += int64(it.Quantity) * it.RetailUnitPriceCents
		subByItem[it.ID] = sub
	}

	var shipping, taxAdded, discount, giftcard int64
	for _, a := range adjustments {
		base := itemsSubtotal
		if a.ItemID != nil {
			base = subByItem[*a.ItemID]
		}
		val := resolveAdjustment(a, base)
		switch a.Type {
		case AdjustmentShipping:
			shipping += val
		case AdjustmentTax:
			if !a.TaxIncluded {
				taxAdded += val
			}
		case AdjustmentDiscount:
			discount += val
		case AdjustmentGiftCard:
			giftcard += val
		}
	}

	priceCents = itemsSubtotal + shipping + taxAdded - discount - giftcard
	return priceCents, retailCents
}

// resolveAdjustment returns the cents value of an adjustment: its fixed amount, or
// its percent applied to the given base (rounded to the nearest cent).
func resolveAdjustment(a PurchaseAdjustment, base int64) int64 {
	if a.AmountCents != nil {
		return *a.AmountCents
	}
	if a.Percent != nil {
		return int64(math.Round(float64(base) * *a.Percent / 100))
	}
	return 0
}

// PurchaseRefund is a refund event on a purchase — possibly partial and possibly
// scoped to a single item (ItemID) or the whole purchase (ItemID nil). The sum of
// a purchase's refunds is cached in Purchase.RefundedCents.
type PurchaseRefund struct {
	ID         uuid.UUID  `json:"id" db:"id"`
	PurchaseID uuid.UUID  `json:"purchaseId" db:"purchase_id"`
	UserID     uuid.UUID  `json:"userId" db:"user_id"`
	ItemID     *uuid.UUID `json:"itemId,omitempty" db:"item_id"`
	// Quantity is how many units of the item are refunded (nil = the whole item / order).
	Quantity    *int       `json:"quantity,omitempty" db:"quantity"`
	AmountCents int64      `json:"amountCents" db:"amount_cents"`
	RefundedAt  utils.Date `json:"refundedAt" db:"refunded_at" swaggertype:"string" format:"date"`
	Note        string     `json:"note" db:"note"`
	Position    int        `json:"position" db:"position"`
	CreatedAt   time.Time  `json:"createdAt" db:"created_at"`
}

// PurchaseRefundInput is the create / update payload for a refund (sub-resource).
type PurchaseRefundInput struct {
	AmountCents int64      `json:"amountCents"`
	RefundedAt  utils.Date `json:"refundedAt" swaggertype:"string" format:"date"`
	ItemID      *uuid.UUID `json:"itemId"`
	// Quantity: units of the item refunded (nil = whole item / order).
	Quantity *int   `json:"quantity"`
	Note     string `json:"note"`
}

// IsValid checks a refund create / update payload.
func (in PurchaseRefundInput) IsValid() (bool, error) {
	if in.AmountCents <= 0 {
		return false, ErrRefundAmountInvalid
	}
	if !validQuantity(in.Quantity) {
		return false, ErrQuantityInvalid
	}
	return true, nil
}

// MaxQuantity bounds the quantity of a refund / resale (sanity check).
const MaxQuantity = 100000

// validQuantity: nil (whole) or 1..MaxQuantity.
func validQuantity(q *int) bool {
	return q == nil || (*q >= 1 && *q <= MaxQuantity)
}

// PurchaseResale is a sale event on a purchase — scoped to one or several items
// (ItemIDs) or the whole purchase (ItemIDs empty). AmountCents is the gross sale price;
// CommissionCents (marketplace) and FeesCents (shipping/other) are deducted to get
// the net proceeds. The sum of net proceeds is cached in Purchase.ResaleProceedsCents.
type PurchaseResale struct {
	ID         uuid.UUID `json:"id" db:"id"`
	PurchaseID uuid.UUID `json:"purchaseId" db:"purchase_id"`
	UserID     uuid.UUID `json:"userId" db:"user_id"`
	// ItemIDs are the items the sale covers (stored in purchase_resale_items);
	// empty = the whole purchase.
	ItemIDs []uuid.UUID `json:"itemIds" db:"-"`
	// Quantity: units sold (nil = the whole items / order).
	Quantity        *int  `json:"quantity,omitempty" db:"quantity"`
	AmountCents     int64 `json:"amountCents" db:"amount_cents"`
	CommissionCents int64 `json:"commissionCents" db:"commission_cents"`
	FeesCents       int64 `json:"feesCents" db:"fees_cents"`
	// Buyer is who bought (or received) the item, or the platform it was sold on.
	Buyer     string     `json:"buyer" db:"buyer"`
	SoldAt    utils.Date `json:"soldAt" db:"sold_at" swaggertype:"string" format:"date"`
	Note      string     `json:"note" db:"note"`
	Position  int        `json:"position" db:"position"`
	CreatedAt time.Time  `json:"createdAt" db:"created_at"`

	// NetProceedsCents = Amount − Commission − Fees. Derived at read time.
	NetProceedsCents int64 `json:"netProceedsCents" db:"-"`
}

// fillComputed derives the net proceeds of a single resale.
func (rs *PurchaseResale) fillComputed() {
	rs.NetProceedsCents = rs.AmountCents - rs.CommissionCents - rs.FeesCents
}

// PurchaseResaleInput is the create payload for a resale (sub-resource).
type PurchaseResaleInput struct {
	AmountCents     int64      `json:"amountCents"`
	CommissionCents int64      `json:"commissionCents"`
	FeesCents       int64      `json:"feesCents"`
	Buyer           string     `json:"buyer"`
	SoldAt          utils.Date `json:"soldAt" swaggertype:"string" format:"date"`
	// ItemIDs are the items sold (empty = the whole purchase).
	ItemIDs []uuid.UUID `json:"itemIds"`
	// Quantity: units sold (nil = the whole items / order).
	Quantity *int   `json:"quantity"`
	Note     string `json:"note"`
}

// IsValid checks a resale create payload. The gross amount must be positive;
// commission and fees may be zero but never negative. Net proceeds are allowed to
// be negative (sold below the fees), which is a legitimate loss.
func (in PurchaseResaleInput) IsValid() (bool, error) {
	// 0 is allowed: an item given away still leaves the user's possession.
	if in.AmountCents < 0 {
		return false, ErrResaleAmountInvalid
	}
	if len([]rune(in.Buyer)) > 120 {
		return false, ErrResaleBuyerTooLong
	}
	if in.CommissionCents < 0 || in.FeesCents < 0 {
		return false, ErrResaleFeesInvalid
	}
	if !validQuantity(in.Quantity) {
		return false, ErrQuantityInvalid
	}
	return true, nil
}

// PurchaseWithRelations is a Purchase together with its items, adjustments,
// refunds, linked categories/tags and its shared payment methods. It is the shape
// returned by the read endpoints.
type PurchaseWithRelations struct {
	Purchase
	Items          []PurchaseItem       `json:"items"`
	Adjustments    []PurchaseAdjustment `json:"adjustments"`
	Refunds        []PurchaseRefund     `json:"refunds"`
	Resales        []PurchaseResale     `json:"resales"`
	Tags           []Reference          `json:"tags"`
	PaymentMethods []SharedReference    `json:"paymentMethods"`
	// Notebooks names the owner's notebooks this purchase belongs to (whole or
	// through one of its items).
	Notebooks []NotebookRef `json:"notebooks"`
}

// NotebookRef names a notebook a purchase belongs to (badge in the purchase list).
type NotebookRef struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
}

// PurchaseItemInput is one article in a create/patch payload. On patch, ID
// identifies an existing item of the purchase to update in place (keeping the
// links that point at it: notebook entries, item refunds/resales); items without
// a known ID are inserted and existing items missing from the payload are removed.
type PurchaseItemInput struct {
	Label                string `json:"label"`
	Quantity             int    `json:"quantity"`
	UnitPriceCents       int64  `json:"unitPriceCents"`
	RetailUnitPriceCents int64  `json:"retailUnitPriceCents"`

	// ID of an existing item to update in place (keeps its pictures and refunds);
	// nil creates a new item. Items of the purchase absent from the payload are deleted.
	ID *uuid.UUID `json:"id"`

	// Per-item details; nil / "" / omitted date means "same as the order".
	BrandID          *uuid.UUID `json:"brandId"`
	Status           string     `json:"status"`
	CashbackCents    *int64     `json:"cashbackCents"`
	CashbackStatus   string     `json:"cashbackStatus"`
	DeliveryDate     utils.Date `json:"deliveryDate" swaggertype:"string" format:"date"`
	ReturnDeadline   utils.Date `json:"returnDeadline" swaggertype:"string" format:"date"`
	WarrantyUntil    utils.Date `json:"warrantyUntil" swaggertype:"string" format:"date"`
	ExpectedRefundAt utils.Date `json:"expectedRefundAt" swaggertype:"string" format:"date"`
	Link             string     `json:"link"`
	Note             string     `json:"note"`
}

// PurchaseAdjustmentInput is one adjustment line in a create/patch payload. It
// carries exactly one of AmountCents / Percent. ItemIndex, when set, targets the
// item at that position in the payload's Items slice (nil = whole purchase).
type PurchaseAdjustmentInput struct {
	Type        string   `json:"type"`
	Label       string   `json:"label"`
	AmountCents *int64   `json:"amountCents"`
	Percent     *float64 `json:"percent"`
	TaxIncluded bool     `json:"taxIncluded"`
	ItemIndex   *int     `json:"itemIndex"`
}

// PurchaseInput is the create payload. CategoryID (single) / TagIDs reference
// existing user-owned references of the matching kind. Items/Adjustments define the
// price breakdown; if Items is empty, PriceCents / RetailPriceCents are used as a
// shorthand to create a single item.
type PurchaseInput struct {
	Label      string     `json:"label"`
	BrandID    *uuid.UUID `json:"brandId"`
	PlatformID *uuid.UUID `json:"platformId"`
	BrokerID   *uuid.UUID `json:"brokerId"`
	CategoryID *uuid.UUID `json:"categoryId"`
	Currency   string     `json:"currency"`

	// Shorthand for a single-item purchase; ignored when Items is non-empty.
	PriceCents       int64 `json:"priceCents"`
	RetailPriceCents int64 `json:"retailPriceCents"`

	CashbackCents int64 `json:"cashbackCents"`
	RefundedCents int64 `json:"refundedCents"`

	Status           string     `json:"status"`
	CashbackStatus   string     `json:"cashbackStatus"`
	PurchasedAt      utils.Date `json:"purchasedAt" swaggertype:"string" format:"date"`
	ExpectedRefundAt utils.Date `json:"expectedRefundAt" swaggertype:"string" format:"date"`
	ReturnDeadline   utils.Date `json:"returnDeadline" swaggertype:"string" format:"date"`
	WarrantyUntil    utils.Date `json:"warrantyUntil" swaggertype:"string" format:"date"`
	RefundedAt       *time.Time `json:"refundedAt"`

	OrderNumber string `json:"orderNumber"`
	Link        string `json:"link"`
	Note        string `json:"note"`

	Items       []PurchaseItemInput       `json:"items"`
	Adjustments []PurchaseAdjustmentInput `json:"adjustments"`

	TagIDs           []uuid.UUID `json:"tagIds"`
	PaymentMethodIDs []uuid.UUID `json:"paymentMethodIds"`

	// SubscriptionID is set by the subscription generator; not part of the public
	// create payload.
	SubscriptionID *uuid.UUID `json:"-"`
	// SubscriptionOccurrence is the schedule date that generated the purchase.
	SubscriptionOccurrence utils.Date `json:"-"`
}

// effectiveItems returns the effective items for persistence, applying the
// single-item shorthand when Items is empty.
func (in PurchaseInput) effectiveItems() []PurchaseItemInput {
	if len(in.Items) > 0 {
		return in.Items
	}
	return []PurchaseItemInput{{
		Label:                in.Label,
		Quantity:             1,
		UnitPriceCents:       in.PriceCents,
		RetailUnitPriceCents: in.RetailPriceCents,
	}}
}

// validateBreakdown checks a set of item and adjustment inputs (shared by create
// and patch).
func validateBreakdown(items []PurchaseItemInput, adjustments []PurchaseAdjustmentInput) (bool, error) {
	for _, it := range items {
		if it.Quantity <= 0 {
			return false, ErrItemQuantityInvalid
		}
		if it.UnitPriceCents < 0 || it.RetailUnitPriceCents < 0 {
			return false, ErrAmountNegative
		}
		if it.CashbackCents != nil && *it.CashbackCents < 0 {
			return false, ErrAmountNegative
		}
		if it.Status != "" && !IsValidStatus(it.Status) {
			return false, ErrStatusInvalid
		}
		if it.CashbackStatus != "" && !IsValidCashbackStatus(it.CashbackStatus) {
			return false, ErrCashbackStatusInvalid
		}
	}
	for _, a := range adjustments {
		if !IsValidAdjustmentType(a.Type) {
			return false, ErrAdjustmentTypeInvalid
		}
		// Exactly one of amount / percent.
		if (a.AmountCents == nil) == (a.Percent == nil) {
			return false, ErrAdjustmentAmount
		}
		if a.AmountCents != nil && *a.AmountCents < 0 {
			return false, ErrAmountNegative
		}
		if a.Percent != nil && (*a.Percent < 0 || *a.Percent > 100) {
			return false, ErrAdjustmentPercent
		}
		if a.ItemIndex != nil && (*a.ItemIndex < 0 || *a.ItemIndex >= len(items)) {
			return false, ErrAdjustmentItemIndex
		}
	}
	return true, nil
}

// Normalize applies defaults (currency, status) before validation/persistence.
func (in *PurchaseInput) Normalize() {
	if in.Currency == "" {
		in.Currency = "EUR"
	}
	if in.Status == "" {
		in.Status = StatusOrdered
	}
	if in.CashbackStatus == "" {
		in.CashbackStatus = CashbackNone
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
	if !IsValidCashbackStatus(in.CashbackStatus) {
		return false, ErrCashbackStatusInvalid
	}
	if in.PriceCents < 0 || in.RetailPriceCents < 0 || in.CashbackCents < 0 || in.RefundedCents < 0 {
		return false, ErrAmountNegative
	}
	for _, d := range []utils.Date{in.ReturnDeadline, in.WarrantyUntil} {
		if !d.IsZero() && d.Before(in.PurchasedAt.Time) {
			return false, ErrDeadlineBeforePurchase
		}
	}
	// Validate the effective breakdown (explicit items, or the shorthand item).
	return validateBreakdown(in.effectiveItems(), in.Adjustments)
}

// PurchasePatch is the partial-update payload. Every field is an Optional: an
// omitted field is left untouched, an explicit null clears the column (for the
// nullable ones), and a value updates it. See utils.Optional for the semantics.
type PurchasePatch struct {
	Label      utils.Optional[string]     `json:"label" swaggertype:"string"`
	BrandID    utils.Optional[*uuid.UUID] `json:"brandId" swaggertype:"string" format:"uuid"`
	PlatformID utils.Optional[*uuid.UUID] `json:"platformId" swaggertype:"string" format:"uuid"`
	BrokerID   utils.Optional[*uuid.UUID] `json:"brokerId" swaggertype:"string" format:"uuid"`
	CategoryID utils.Optional[*uuid.UUID] `json:"categoryId" swaggertype:"string" format:"uuid"`
	Currency   utils.Optional[string]     `json:"currency" swaggertype:"string"`

	// Prices are computed from the items/adjustments breakdown, and refunded is
	// the sum of the refunds sub-resource. PriceCents / RetailPriceCents are a
	// shorthand for a purchase without articles: they reprice its single implicit
	// item (rejected when the purchase has several items and Items is omitted).
	PriceCents       utils.Optional[int64] `json:"priceCents" swaggertype:"integer"`
	RetailPriceCents utils.Optional[int64] `json:"retailPriceCents" swaggertype:"integer"`
	CashbackCents    utils.Optional[int64] `json:"cashbackCents" swaggertype:"integer"`

	Status           utils.Optional[string]     `json:"status" swaggertype:"string"`
	CashbackStatus   utils.Optional[string]     `json:"cashbackStatus" swaggertype:"string"`
	PurchasedAt      utils.Optional[utils.Date] `json:"purchasedAt" swaggertype:"string" format:"date"`
	ExpectedRefundAt utils.Optional[utils.Date] `json:"expectedRefundAt" swaggertype:"string" format:"date"`
	ReturnDeadline   utils.Optional[utils.Date] `json:"returnDeadline" swaggertype:"string" format:"date"`
	WarrantyUntil    utils.Optional[utils.Date] `json:"warrantyUntil" swaggertype:"string" format:"date"`
	RefundedAt       utils.Optional[*time.Time] `json:"refundedAt" swaggertype:"string" format:"date-time"`

	OrderNumber utils.Optional[string] `json:"orderNumber" swaggertype:"string"`
	Link        utils.Optional[string] `json:"link" swaggertype:"string"`
	Note        utils.Optional[string] `json:"note" swaggertype:"string"`

	// PriceBaseCents sets the actual price in the user's base currency (manual,
	// never overwritten by FX re-projection); an explicit null reverts to the estimate.
	PriceBaseCents utils.Optional[*int64] `json:"priceBaseCents" swaggertype:"integer"`

	// Items replace the purchase's items (an item sent with its id is updated in
	// place). Adjustments, when present, replace all adjustments; their ItemIndex
	// references Items in the same payload. Without Items (or with []), only
	// order-level adjustments are allowed, on a purchase without articles.
	// Omitted while Items is sent, the existing adjustments are kept (those of
	// removed items go with them); send [] to clear them.
	Items       utils.Optional[[]PurchaseItemInput]       `json:"items" swaggertype:"array,object"`
	Adjustments utils.Optional[[]PurchaseAdjustmentInput] `json:"adjustments" swaggertype:"array,object"`

	TagIDs           utils.Optional[[]uuid.UUID] `json:"tagIds" swaggertype:"array,string"`
	PaymentMethodIDs utils.Optional[[]uuid.UUID] `json:"paymentMethodIds" swaggertype:"array,string"`
}

// IsValid validates the subset of fields provided in a patch. Note that status
// and currency are NOT NULL columns, so an explicit null (which decodes to the
// empty string) is rejected here rather than clearing them.
func (p PurchasePatch) IsValid() (bool, error) {
	if p.Status.Present && !IsValidStatus(p.Status.Value) {
		return false, ErrStatusInvalid
	}
	if p.CashbackStatus.Present && !IsValidCashbackStatus(p.CashbackStatus.Value) {
		return false, ErrCashbackStatusInvalid
	}
	if p.Currency.Present && len(p.Currency.Value) != 3 {
		return false, ErrCurrencyInvalid
	}
	if p.CashbackCents.Present && p.CashbackCents.Value < 0 {
		return false, ErrAmountNegative
	}
	if p.PriceBaseCents.Present && p.PriceBaseCents.Value != nil && *p.PriceBaseCents.Value < 0 {
		return false, ErrAmountNegative
	}
	if (p.PriceCents.Present && p.PriceCents.Value < 0) || (p.RetailPriceCents.Present && p.RetailPriceCents.Value < 0) {
		return false, ErrAmountNegative
	}
	// The price shorthand only applies to the implicit item.
	if p.Items.Present && len(p.Items.Value) > 0 && (p.PriceCents.Present || p.RetailPriceCents.Present) {
		return false, ErrPriceWithItems
	}
	// Adjustments reference items by index in the same payload: without items,
	// only order-level lines (no ItemIndex) are valid.
	var items []PurchaseItemInput
	if p.Items.Present {
		items = p.Items.Value
	}
	var adj []PurchaseAdjustmentInput
	if p.Adjustments.Present {
		adj = p.Adjustments.Value
	}
	return validateBreakdown(items, adj)
}

// CurrencyStats aggregates the financial totals for the purchases of a single
// currency. Amounts of different currencies must never be summed together.
type CurrencyStats struct {
	Currency           string `json:"currency"`
	Count              int64  `json:"count"`
	TotalSpentCents    int64  `json:"totalSpentCents"`
	TotalRetailCents   int64  `json:"totalRetailCents"`
	TotalCashbackCents int64  `json:"totalCashbackCents"`
	TotalRefundedCents int64  `json:"totalRefundedCents"`
	// TotalResaleProceedsCents is the summed net resale proceeds of the group.
	TotalResaleProceedsCents int64 `json:"totalResaleProceedsCents"`
	NetCostCents             int64 `json:"netCostCents"`
	MarginCents              int64 `json:"marginCents"`
	// RealizedMarginCents is the actual margin from resales: totalResaleProceeds −
	// netCost (vs MarginCents which is potential, based on retail price).
	RealizedMarginCents int64 `json:"realizedMarginCents"`
	// CashbackRate is the effective aggregate cashback rate for the group:
	// totalCashback / totalSpent as a percentage (2 decimals). Weighted by amount,
	// not an average of per-purchase rates.
	CashbackRate float64 `json:"cashbackRate"`
	// SavingsCents is the discount obtained versus the retail price, summed over the
	// purchases that have one: Σ(retail − price) where retail > 0.
	SavingsCents int64 `json:"savingsCents"`
	// AverageCents is the average basket: totalSpent / count (0 when empty).
	AverageCents int64 `json:"averageCents"`
}

// finalize derives NetCost, Margin, RealizedMargin and the effective CashbackRate
// from the summed totals. Called once per group after all rows are accumulated.
func (c *CurrencyStats) finalize() {
	c.NetCostCents = c.TotalSpentCents - c.TotalCashbackCents - c.TotalRefundedCents
	c.MarginCents = c.TotalRetailCents - c.NetCostCents
	c.RealizedMarginCents = c.TotalResaleProceedsCents - c.NetCostCents
	c.CashbackRate = pct(c.TotalCashbackCents, c.TotalSpentCents)
	c.AverageCents = average(c.TotalSpentCents, c.Count)
}

// average is total / count rounded to the nearest cent, 0 when count is 0.
func average(total, count int64) int64 {
	if count <= 0 {
		return 0
	}
	if total < 0 {
		return -average(-total, count)
	}
	return (total + count/2) / count
}

// BaseStats is the unified total expressed in a single base currency, obtained by
// summing each purchase's frozen base projection (converted at the FX rate of its own
// event date). Unlike CurrencyStats, amounts of different original currencies ARE
// combined here — that is the whole point of the base projection. ConvertedCount /
// MissingCount report how many matched purchases could (not) be projected; missing
// ones are excluded from the totals rather than counted at a wrong rate.
type BaseStats struct {
	Currency                 string  `json:"currency"` // base currency code
	ConvertedCount           int64   `json:"convertedCount"`
	MissingCount             int64   `json:"missingCount"`
	TotalSpentCents          int64   `json:"totalSpentCents"`
	TotalRetailCents         int64   `json:"totalRetailCents"`
	TotalCashbackCents       int64   `json:"totalCashbackCents"`
	TotalRefundedCents       int64   `json:"totalRefundedCents"`
	TotalResaleProceedsCents int64   `json:"totalResaleProceedsCents"`
	NetCostCents             int64   `json:"netCostCents"`
	MarginCents              int64   `json:"marginCents"`
	RealizedMarginCents      int64   `json:"realizedMarginCents"`
	CashbackRate             float64 `json:"cashbackRate"`
	// SavingsCents is the discount obtained versus the retail price, summed over the
	// purchases that have one: Σ(retail − price) where retail > 0.
	SavingsCents int64 `json:"savingsCents"`
	// AverageCents is the average basket: totalSpent / count (0 when empty).
	AverageCents int64 `json:"averageCents"`
}

// baseContribution is one scanned row's contribution to a BaseStats accumulator. The
// base amounts are already in the base currency, so they are additive across the
// per-currency rows the aggregation query returns.
type baseContribution struct {
	spent, retail, cashback, refunded, resale int64
	savings                                   int64
	converted, missing                        int64
}

// add folds one scanned contribution into the running base totals.
func (s *BaseStats) add(bc baseContribution) {
	s.ConvertedCount += bc.converted
	s.MissingCount += bc.missing
	s.TotalSpentCents += bc.spent
	s.TotalRetailCents += bc.retail
	s.TotalCashbackCents += bc.cashback
	s.TotalRefundedCents += bc.refunded
	s.TotalResaleProceedsCents += bc.resale
	s.SavingsCents += bc.savings
}

// finalize derives NetCost/Margin/RealizedMargin/CashbackRate once accumulation is done.
func (s *BaseStats) finalize() {
	s.NetCostCents = s.TotalSpentCents - s.TotalCashbackCents - s.TotalRefundedCents
	s.MarginCents = s.TotalRetailCents - s.NetCostCents
	s.RealizedMarginCents = s.TotalResaleProceedsCents - s.NetCostCents
	s.CashbackRate = pct(s.TotalCashbackCents, s.TotalSpentCents)
	s.AverageCents = average(s.TotalSpentCents, s.ConvertedCount)
}

// Stats aggregates the financial totals over a filtered set of purchases, grouped
// by currency. Count is the overall number of matched purchases (currency-agnostic);
// per-original-currency totals live in ByCurrency. When FX conversion is enabled,
// Base carries the unified total in BaseCurrency (see BaseStats).
type Stats struct {
	Count        int64           `json:"count"`
	ByCurrency   []CurrencyStats `json:"byCurrency"`
	BaseCurrency string          `json:"baseCurrency,omitempty"`
	Base         *BaseStats      `json:"base,omitempty"`
}

// BreakdownDimension names an axis along which purchase stats can be grouped.
// Every dimension is single-valued per purchase, so a purchase contributes to
// exactly one bucket: totals never double-count.
type BreakdownDimension string

const (
	BreakdownByMonth          BreakdownDimension = "month"
	BreakdownByBroker         BreakdownDimension = "broker"
	BreakdownByBrand          BreakdownDimension = "brand"
	BreakdownByPlatform       BreakdownDimension = "platform"
	BreakdownByCategory       BreakdownDimension = "category"
	BreakdownByCashbackStatus BreakdownDimension = "cashbackStatus"
)

// ErrBreakdownDimensionInvalid is returned when an unknown dimension is requested.
var ErrBreakdownDimensionInvalid = errors.New("purchase-breakdown-dimension-invalid")

// BreakdownBucket is one group of a breakdown (a month, a broker, a status…),
// carrying the same per-currency financial totals as the global Stats endpoint.
// Currencies are never summed together, so each bucket holds a per-currency list.
type BreakdownBucket struct {
	// Key identifies the bucket: a "YYYY-MM" month, a shared-reference UUID, or a
	// status value. Empty when the grouping column is NULL (e.g. no broker set).
	Key string `json:"key"`
	// Label is the human-readable name for reference-based dimensions (broker,
	// brand, platform), resolved from shared_references. Empty otherwise.
	Label      string          `json:"label,omitempty"`
	Count      int64           `json:"count"`
	ByCurrency []CurrencyStats `json:"byCurrency"`
	// Base is the bucket's unified total in the base currency (nil when FX is off).
	Base *BaseStats `json:"base,omitempty"`
}

// Breakdown is the result of grouping the filtered purchases along one dimension.
type Breakdown struct {
	Dimension string            `json:"dimension"`
	Buckets   []BreakdownBucket `json:"buckets"`
}

// ConcentrationSlice is one entry of a Pareto/concentration view: a reference (or
// the aggregated "others" bucket) with its share of the currency's total spend.
type ConcentrationSlice struct {
	Key             string  `json:"key"`              // shared-reference id, or "" for the aggregated remainder
	Label           string  `json:"label,omitempty"`  // reference name (empty for the remainder)
	Others          bool    `json:"others,omitempty"` // true for the aggregated remainder beyond the top-N
	Count           int64   `json:"count"`
	TotalSpentCents int64   `json:"totalSpentCents"`
	Share           float64 `json:"share"` // % of the currency total spend (2 decimals)
}

// ConcentrationCurrency holds the ranked slices for a single currency.
type ConcentrationCurrency struct {
	Currency        string               `json:"currency"`
	TotalSpentCents int64                `json:"totalSpentCents"`
	Slices          []ConcentrationSlice `json:"slices"` // top-N sorted desc, then an "others" remainder
}

// Concentration is a Pareto view: for each currency, the top-N references by spend
// plus an aggregated remainder, revealing how concentrated spending is.
type Concentration struct {
	Dimension  string                  `json:"dimension"`
	TopN       int                     `json:"topN"`
	ByCurrency []ConcentrationCurrency `json:"byCurrency"`
	// Base ranks every purchase by its base-currency amount (FX enabled only).
	Base *ConcentrationCurrency `json:"base,omitempty"`
}

// ListResult is a page of purchases together with the total match count.
type ListResult struct {
	Items  []PurchaseWithRelations `json:"items"`
	Total  int64                   `json:"total"`
	Limit  uint64                  `json:"limit"`
	Offset uint64                  `json:"offset"`
}

// derefOr returns *v, or 0 when nil.
func derefOr(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
