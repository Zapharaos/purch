package purchases

import (
	"errors"
	"math"
	"sort"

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
	ErrSharePercentInvalid  = errors.New("subscription-share-percent-invalid")
	ErrRemindDaysInvalid    = errors.New("subscription-remind-days-invalid")
	ErrPlanLabelTooLong     = errors.New("subscription-plan-label-too-long")
	// ErrSubscriptionInactive: the action requires an active subscription.
	ErrSubscriptionInactive = errors.New("inactive")
	// ErrSubscriptionNotPaused: resume requires a paused subscription.
	ErrSubscriptionNotPaused = errors.New("subscription-not-paused")
	ErrVersionNotFound       = errors.New("subscription-version-not-found")
	ErrVersionLast           = errors.New("subscription-version-last")
	ErrVersionDateTaken      = errors.New("subscription-version-date-taken")
	ErrVersionDateRequired   = errors.New("subscription-version-effective-from-required")
	ErrVersionBeforeStart    = errors.New("subscription-version-before-start")
	ErrSuggestionPurchases   = errors.New("subscription-suggestion-purchases-invalid")
)

// Subscription lifecycle statuses (mirrors the DB CHECK).
const (
	SubStatusActive    = "active"
	SubStatusPaused    = "paused"
	SubStatusCancelled = "cancelled"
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
	CategoryID       *uuid.UUID `json:"categoryId,omitempty" db:"category_id"`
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
	StartAt          utils.Date `json:"startAt" db:"start_at" swaggertype:"string" format:"date"`
	Status           string     `json:"status" db:"status" enums:"active,paused,cancelled"`
	PausedAt         utils.Date `json:"pausedAt" db:"paused_at" swaggertype:"string" format:"date"`
	CancelledAt      utils.Date `json:"cancelledAt" db:"cancelled_at" swaggertype:"string" format:"date"`
	CancelReason     string     `json:"cancelReason" db:"cancel_reason"`
	TrialEndAt       utils.Date `json:"trialEndAt" db:"trial_end_at" swaggertype:"string" format:"date"`
	RemindDaysBefore int        `json:"remindDaysBefore" db:"remind_days_before"`
	SharePercent     int        `json:"sharePercent" db:"share_percent"`
	// PaymentSplits is the default payment breakdown applied to each generated
	// occurrence (amounts in the subscription currency, 0 = remaining amount).
	PaymentSplits PaymentSplits `json:"paymentSplits" db:"payment_splits"`
	dbutils.ModelTimes
	Tags           []Reference       `json:"tags" db:"-"`
	PaymentMethods []SharedReference `json:"paymentMethods" db:"-"`
	// Versions are the price/plan versions, sorted by effectiveFrom ascending.
	Versions           []SubscriptionVersion `json:"versions" db:"-"`
	CurrentPlanLabel   string                `json:"currentPlanLabel" db:"-"`
	PriceChangePercent float64               `json:"priceChangePercent" db:"-"`
	// Base-currency estimate for a foreign-currency subscription: AmountCents
	// converted at today's FX rate (FxRateDate). Unset when the subscription is
	// already in the user's base currency, FX is off, or no rate is available.
	BaseCurrency            string     `json:"baseCurrency,omitempty" db:"-"`
	AmountBaseEstimateCents *int64     `json:"amountBaseEstimateCents,omitempty" db:"-"`
	FxRateDate              utils.Date `json:"fxRateDate" db:"-" swaggertype:"string" format:"date"`
	fxRate                  float64    // today's currency->base rate (0 = no conversion)
}

// SubscriptionInput is the create/update payload.
type SubscriptionInput struct {
	Label            string      `json:"label"`
	BrandID          *uuid.UUID  `json:"brandId"`
	PlatformID       *uuid.UUID  `json:"platformId"`
	BrokerID         *uuid.UUID  `json:"brokerId"`
	CategoryID       *uuid.UUID  `json:"categoryId"`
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
	TagIDs           []uuid.UUID `json:"tagIds"`
	PaymentMethodIDs []uuid.UUID `json:"paymentMethodIds"`
	StartAt          utils.Date  `json:"startAt" swaggertype:"string" format:"date"`
	TrialEndAt       utils.Date  `json:"trialEndAt" swaggertype:"string" format:"date"`
	// RemindDaysBefore: days before each occurrence to remind (0 = off, default 3).
	RemindDaysBefore *int `json:"remindDaysBefore"`
	// SharePercent: the user's share of the cost, 1..100 (default 100).
	SharePercent int    `json:"sharePercent"`
	PlanLabel    string `json:"planLabel"`
	// PaymentSplits: default payment breakdown of each generated occurrence
	// (replaced on update; empty = none).
	PaymentSplits PaymentSplits `json:"paymentSplits"`
	// GeneratePast (create only): generate every occurrence from startAt to today.
	GeneratePast bool `json:"generatePast"`
	// Versions (create only): the later price/plan changes, each effective
	// strictly after startAt. The base fields above describe the first version.
	Versions []SubscriptionVersionInput `json:"versions"`
}

// Normalize applies defaults before validation/persistence.
func (in *SubscriptionInput) Normalize() {
	if in.Currency == "" {
		in.Currency = "EUR"
	}
	if in.IntervalCount == 0 {
		in.IntervalCount = 1
	}
	for i := range in.Versions {
		if in.Versions[i].IntervalUnit == "" {
			in.Versions[i].IntervalUnit = in.IntervalUnit
		}
		if in.Versions[i].IntervalCount == 0 {
			in.Versions[i].IntervalCount = in.IntervalCount
		}
	}
	today := Today()
	if in.StartAt.IsZero() {
		if !in.NextOccurrenceAt.IsZero() {
			in.StartAt = in.NextOccurrenceAt
		} else {
			in.StartAt = today
		}
	}
	if in.NextOccurrenceAt.IsZero() && IsValidIntervalUnit(in.IntervalUnit) && in.IntervalCount > 0 {
		in.NextOccurrenceAt = NextScheduleOnOrAfter(in.StartAt, in.versions(), today)
	}
	if in.Active == nil {
		active := true
		in.Active = &active
	}
	if in.RemindDaysBefore == nil {
		d := 3
		in.RemindDaysBefore = &d
	}
	if in.SharePercent == 0 {
		in.SharePercent = 100
	}
}

// versions returns the versions described by the input: the first one (effective
// from startAt) then the later changes, sorted by effectiveFrom ascending.
func (in SubscriptionInput) versions() []SubscriptionVersion {
	vs := []SubscriptionVersion{in.firstVersion()}
	for _, v := range in.Versions {
		vs = append(vs, v.toVersion(uuid.Nil))
	}
	sort.SliceStable(vs[1:], func(i, j int) bool {
		return vs[1+i].EffectiveFrom.Before(vs[1+j].EffectiveFrom.Time)
	})
	return vs
}

// firstVersion is the initial version created along with the subscription.
func (in SubscriptionInput) firstVersion() SubscriptionVersion {
	return SubscriptionVersion{
		EffectiveFrom:    in.StartAt,
		PlanLabel:        in.PlanLabel,
		AmountCents:      in.AmountCents,
		RetailPriceCents: in.RetailPriceCents,
		CashbackCents:    in.CashbackCents,
		IntervalUnit:     in.IntervalUnit,
		IntervalCount:    in.IntervalCount,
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
	if err := in.PaymentSplits.Validate(); err != nil {
		return false, err
	}
	if in.SharePercent < 1 || in.SharePercent > 100 {
		return false, ErrSharePercentInvalid
	}
	if in.RemindDaysBefore != nil && *in.RemindDaysBefore < 0 {
		return false, ErrRemindDaysInvalid
	}
	if len(in.PlanLabel) > 120 {
		return false, ErrPlanLabelTooLong
	}
	seen := map[string]bool{}
	for _, v := range in.Versions {
		if ok, err := v.IsValid(); !ok {
			return false, err
		}
		if !in.StartAt.IsZero() && dateNotAfter(v.EffectiveFrom, in.StartAt) {
			return false, ErrVersionBeforeStart
		}
		key := v.EffectiveFrom.Format("2006-01-02")
		if seen[key] {
			return false, ErrVersionDateTaken
		}
		seen[key] = true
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

// MonthlyCostCents normalizes one charge of a (unit, count) recurrence to an
// average monthly cost, e.g. 120 € yearly → 10 €.
func MonthlyCostCents(amountCents int64, unit string, count int) int64 {
	return int64(math.Round(float64(amountCents) * monthlyFactor(unit, count)))
}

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
func (s Subscription) toPurchaseInput(o Occurrence) PurchaseInput {
	occ := o.Date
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
		CategoryID:       s.CategoryID,
		Currency:         s.Currency,
		PriceCents:       o.AmountCents,
		RetailPriceCents: o.RetailPriceCents,
		CashbackCents:    o.CashbackCents,
		PurchasedAt:      occ,
		Link:             s.Link,
		Note:             s.Note,
		TagIDs:           tagIDs,
		PaymentMethodIDs: pmIDs,
		SubscriptionID:   &subID,

		SubscriptionOccurrence: occ,
	}
	// A subscription charge has no delivery workflow: once its date is reached it
	// is simply paid; only charges generated ahead of time stay "ordered".
	if dateNotAfter(occ, Today()) {
		in.Status = StatusPaid
	}
	in.Normalize()
	return in
}
