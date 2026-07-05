package purchases

import (
	"errors"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// Recurrence intervals for subscriptions (mirrors the DB CHECK).
const (
	IntervalDay   = "day"
	IntervalWeek  = "week"
	IntervalMonth = "month"
	IntervalYear  = "year"
)

var validIntervalUnits = map[string]struct{}{
	IntervalDay: {}, IntervalWeek: {}, IntervalMonth: {}, IntervalYear: {},
}

// IsValidIntervalUnit reports whether u is a known recurrence unit.
func IsValidIntervalUnit(u string) bool {
	_, ok := validIntervalUnits[u]
	return ok
}

var (
	ErrSubscriptionNotFound = errors.New("subscription-not-found")
	ErrIntervalUnitInvalid  = errors.New("subscription-interval-unit-invalid")
	ErrIntervalCountInvalid = errors.New("subscription-interval-count-invalid")
)

// Subscription is a recurring purchase template. A background job generates a
// purchase for each occurrence that comes due and advances NextOccurrenceAt.
type Subscription struct {
	ID               uuid.UUID  `json:"id" db:"id"`
	UserID           uuid.UUID  `json:"userId" db:"user_id"`
	Label            string     `json:"label" db:"label"`
	BrandID          *uuid.UUID `json:"brandId,omitempty" db:"brand_id"`
	PlatformID       *uuid.UUID `json:"platformId,omitempty" db:"platform_id"`
	BrokerID         *uuid.UUID `json:"brokerId,omitempty" db:"broker_id"`
	Currency         string     `json:"currency" db:"currency"`
	AmountCents      int64      `json:"amountCents" db:"amount_cents"`
	RetailPriceCents int64      `json:"retailPriceCents" db:"retail_price_cents"`
	CashbackCents    int64      `json:"cashbackCents" db:"cashback_cents"`
	IntervalUnit     string     `json:"intervalUnit" db:"interval_unit"`
	IntervalCount    int        `json:"intervalCount" db:"interval_count"`
	NextOccurrenceAt utils.Date `json:"nextOccurrenceAt" db:"next_occurrence_at" swaggertype:"string" format:"date"`
	EndAt            utils.Date `json:"endAt" db:"end_at" swaggertype:"string" format:"date"`
	Active           bool       `json:"active" db:"active"`
	Link             string     `json:"link" db:"link"`
	Note             string     `json:"note" db:"note"`
	LastGeneratedAt  utils.Date `json:"lastGeneratedAt" db:"last_generated_at" swaggertype:"string" format:"date"`
	dbutils.ModelTimes
	Categories     []Reference       `json:"categories" db:"-"`
	Tags           []Reference       `json:"tags" db:"-"`
	PaymentMethods []SharedReference `json:"paymentMethods" db:"-"`
}

// SubscriptionInput is the create/update payload.
type SubscriptionInput struct {
	Label            string      `json:"label"`
	BrandID          *uuid.UUID  `json:"brandId"`
	PlatformID       *uuid.UUID  `json:"platformId"`
	BrokerID         *uuid.UUID  `json:"brokerId"`
	Currency         string      `json:"currency"`
	AmountCents      int64       `json:"amountCents"`
	RetailPriceCents int64       `json:"retailPriceCents"`
	CashbackCents    int64       `json:"cashbackCents"`
	IntervalUnit     string      `json:"intervalUnit"`
	IntervalCount    int         `json:"intervalCount"`
	NextOccurrenceAt utils.Date  `json:"nextOccurrenceAt" swaggertype:"string" format:"date"`
	EndAt            utils.Date  `json:"endAt" swaggertype:"string" format:"date"`
	Active           *bool       `json:"active"`
	Link             string      `json:"link"`
	Note             string      `json:"note"`
	CategoryIDs      []uuid.UUID `json:"categoryIds"`
	TagIDs           []uuid.UUID `json:"tagIds"`
	PaymentMethodIDs []uuid.UUID `json:"paymentMethodIds"`
}

// Normalize applies defaults before validation/persistence.
func (in *SubscriptionInput) Normalize() {
	if in.Currency == "" {
		in.Currency = "EUR"
	}
	if in.IntervalCount == 0 {
		in.IntervalCount = 1
	}
	if in.NextOccurrenceAt.IsZero() {
		now := utils.GetNowTZ()
		in.NextOccurrenceAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}
	if in.Active == nil {
		active := true
		in.Active = &active
	}
}

// IsValid checks a subscription payload.
func (in SubscriptionInput) IsValid() (bool, error) {
	if len(in.Currency) != 3 {
		return false, ErrCurrencyInvalid
	}
	if !IsValidIntervalUnit(in.IntervalUnit) {
		return false, ErrIntervalUnitInvalid
	}
	if in.IntervalCount <= 0 {
		return false, ErrIntervalCountInvalid
	}
	if in.AmountCents < 0 || in.RetailPriceCents < 0 || in.CashbackCents < 0 {
		return false, ErrAmountNegative
	}
	return true, nil
}

// SubscriptionCommitmentCurrency is the monthly-normalized recurring commitment of
// a user's active subscriptions for one currency. All figures are projected: each
// subscription's amount is scaled by how often it recurs within an average month.
type SubscriptionCommitmentCurrency struct {
	Currency             string `json:"currency"`
	Count                int64  `json:"count"`
	MonthlyAmountCents   int64  `json:"monthlyAmountCents"`
	MonthlyCashbackCents int64  `json:"monthlyCashbackCents"`
	MonthlyNetCents      int64  `json:"monthlyNetCents"` // amount − cashback
	YearlyNetCents       int64  `json:"yearlyNetCents"`  // monthlyNet × 12
}

// SubscriptionCommitment is the recurring engagement summary, split by currency.
type SubscriptionCommitment struct {
	ByCurrency []SubscriptionCommitmentCurrency `json:"byCurrency"`
}

// daysPerMonth is the average calendar month length (365.2425 / 12), used to
// normalize day/week recurrences to a monthly figure.
const daysPerMonth = 30.436875

// monthlyFactor returns how many occurrences of the (unit, count) recurrence fall
// within an average month, e.g. weekly → ~4.35, quarterly (month×3) → 0.333.
func monthlyFactor(unit string, count int) float64 {
	if count <= 0 {
		count = 1
	}
	var perMonth float64
	switch unit {
	case IntervalDay:
		perMonth = daysPerMonth
	case IntervalWeek:
		perMonth = daysPerMonth / 7
	case IntervalMonth:
		perMonth = 1
	case IntervalYear:
		perMonth = 1.0 / 12
	}
	return perMonth / float64(count)
}

// advanceDate returns d shifted by count units.
func advanceDate(d utils.Date, unit string, count int) utils.Date {
	t := d.Time
	switch unit {
	case IntervalDay:
		t = t.AddDate(0, 0, count)
	case IntervalWeek:
		t = t.AddDate(0, 0, 7*count)
	case IntervalMonth:
		t = t.AddDate(0, count, 0)
	case IntervalYear:
		t = t.AddDate(count, 0, 0)
	}
	return utils.Date{Time: t}
}

// dateNotAfter reports whether a's calendar date is <= b's, comparing by
// year/month/day (timezone-agnostic).
func dateNotAfter(a, b utils.Date) bool {
	ay, am, ad := a.Time.Date()
	by, bm, bd := b.Time.Date()
	if ay != by {
		return ay < by
	}
	if am != bm {
		return am < bm
	}
	return ad <= bd
}

// toPurchaseInput builds the purchase to generate for the given occurrence date.
// The fixed amount becomes a single-item purchase (via the PriceCents shorthand).
func (s Subscription) toPurchaseInput(occ utils.Date) PurchaseInput {
	catIDs := make([]uuid.UUID, len(s.Categories))
	for i, c := range s.Categories {
		catIDs[i] = c.ID
	}
	tagIDs := make([]uuid.UUID, len(s.Tags))
	for i, t := range s.Tags {
		tagIDs[i] = t.ID
	}
	pmIDs := make([]uuid.UUID, len(s.PaymentMethods))
	for i, pm := range s.PaymentMethods {
		pmIDs[i] = pm.ID
	}
	subID := s.ID
	in := PurchaseInput{
		Label:            s.Label,
		BrandID:          s.BrandID,
		PlatformID:       s.PlatformID,
		BrokerID:         s.BrokerID,
		Currency:         s.Currency,
		PriceCents:       s.AmountCents,
		RetailPriceCents: s.RetailPriceCents,
		CashbackCents:    s.CashbackCents,
		PurchasedAt:      occ,
		Link:             s.Link,
		Note:             s.Note,
		CategoryIDs:      catIDs,
		TagIDs:           tagIDs,
		PaymentMethodIDs: pmIDs,
		SubscriptionID:   &subID,
	}
	in.Normalize()
	return in
}
