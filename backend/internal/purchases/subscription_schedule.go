package purchases

import (
	"math"
	"sort"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// maxScheduleSteps bounds every schedule walk (guards against runaway loops).
const maxScheduleSteps = 10000

// maxPastOccurrences caps how many occurrences generatePast / preview produce.
const maxPastOccurrences = 1000

// SubscriptionVersion is one price/plan period of a subscription: it applies to
// every occurrence on or after EffectiveFrom until the next version.
type SubscriptionVersion struct {
	ID               uuid.UUID  `json:"id" db:"id"`
	SubscriptionID   uuid.UUID  `json:"-" db:"subscription_id"`
	EffectiveFrom    utils.Date `json:"effectiveFrom" db:"effective_from" swaggertype:"string" format:"date"`
	PlanLabel        string     `json:"planLabel" db:"plan_label"`
	AmountCents      int64      `json:"amountCents" db:"amount_cents"`
	RetailPriceCents int64      `json:"retailPriceCents" db:"retail_price_cents"`
	CashbackCents    int64      `json:"cashbackCents" db:"cashback_cents"`
	IntervalUnit     string     `json:"intervalUnit" db:"interval_unit"`
	IntervalCount    int        `json:"intervalCount" db:"interval_count"`
	Note             string     `json:"note" db:"note"`
	// ReplacesRenewal: this version's date replaces the renewal scheduled just
	// before it (the renewal moved) instead of coming in addition to it.
	ReplacesRenewal bool `json:"replacesRenewal" db:"replaces_renewal"`
	dbutils.ModelTimes
	// AmountBaseEstimateCents is AmountCents in the user's base currency at today's
	// rate (foreign-currency subscriptions only).
	AmountBaseEstimateCents *int64 `json:"amountBaseEstimateCents,omitempty" db:"-"`
}

// SubscriptionVersionInput is the create/update payload of a version.
type SubscriptionVersionInput struct {
	EffectiveFrom    utils.Date `json:"effectiveFrom" swaggertype:"string" format:"date"`
	PlanLabel        string     `json:"planLabel"`
	AmountCents      int64      `json:"amountCents"`
	RetailPriceCents int64      `json:"retailPriceCents"`
	CashbackCents    int64      `json:"cashbackCents"`
	IntervalUnit     string     `json:"intervalUnit"`
	IntervalCount    int        `json:"intervalCount"`
	Note             string     `json:"note"`
	// ReplacesRenewal: the date replaces the renewal scheduled just before it.
	ReplacesRenewal bool `json:"replacesRenewal"`
	// Apply: also recompute the generated (unlocked) purchases with an occurrence
	// on or after effectiveFrom.
	Apply bool `json:"apply"`
}

// Normalize applies defaults.
func (in *SubscriptionVersionInput) Normalize() {
	if in.IntervalCount == 0 {
		in.IntervalCount = 1
	}
}

// IsValid checks a version payload.
func (in SubscriptionVersionInput) IsValid() (bool, error) {
	if in.EffectiveFrom.IsZero() {
		return false, ErrVersionDateRequired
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
	if len(in.PlanLabel) > 120 {
		return false, ErrPlanLabelTooLong
	}
	return true, nil
}

func (in SubscriptionVersionInput) toVersion(id uuid.UUID) SubscriptionVersion {
	return SubscriptionVersion{
		ID:               id,
		EffectiveFrom:    in.EffectiveFrom,
		PlanLabel:        in.PlanLabel,
		AmountCents:      in.AmountCents,
		RetailPriceCents: in.RetailPriceCents,
		CashbackCents:    in.CashbackCents,
		IntervalUnit:     in.IntervalUnit,
		IntervalCount:    in.IntervalCount,
		Note:             in.Note,
		ReplacesRenewal:  in.ReplacesRenewal,
	}
}

// SubscriptionVersionPreviewInput is a proposed version change: a new version
// (no id), an edit (id set) or a deletion (deleteId set).
type SubscriptionVersionPreviewInput struct {
	SubscriptionVersionInput
	ID       *uuid.UUID `json:"id"`
	DeleteID *uuid.UUID `json:"deleteId"`
}

// Reconcile actions of an AffectedPurchase.
const (
	AffectedActionCreate = "create" // missing past occurrence: a purchase is generated
	AffectedActionUpdate = "update" // purchase re-dated and/or amount changed
	AffectedActionDelete = "delete" // occurrence no longer exists: purchase deleted
)

// AffectedPurchase is a generated purchase (or a missing occurrence) that a version
// change alters: amount and/or date. Locked purchases are reported but never touched.
type AffectedPurchase struct {
	// PurchaseID is the zero uuid for a "create" row.
	PurchaseID uuid.UUID `json:"purchaseId"`
	// Date is the old occurrence (newDate for a "create" row).
	Date           utils.Date `json:"date" swaggertype:"string" format:"date"`
	OldDate        utils.Date `json:"oldDate" swaggertype:"string" format:"date" extensions:"x-nullable"`
	NewDate        utils.Date `json:"newDate" swaggertype:"string" format:"date" extensions:"x-nullable"`
	OldAmountCents int64      `json:"oldAmountCents"`
	NewAmountCents int64      `json:"newAmountCents"`
	Locked         bool       `json:"locked"`
	Action         string     `json:"action" enums:"create,update,delete"`
	// new retail price / cashback (internal, used when applying)
	newRetailCents   int64
	newCashbackCents int64
}

// SubscriptionVersionPreview is the impact of a proposed version change.
type SubscriptionVersionPreview struct {
	Affected   []AffectedPurchase `json:"affected"`
	Count      int                `json:"count"`
	DeltaCents int64              `json:"deltaCents"` // sum(new-old) over unlocked purchases
}

// Occurrence is one scheduled charge.
type Occurrence struct {
	Date             utils.Date `json:"date" swaggertype:"string" format:"date"`
	AmountCents      int64      `json:"amountCents"`
	RetailPriceCents int64      `json:"-"`
	CashbackCents    int64      `json:"-"`
}

// SubscriptionPreview is what generatePast would create.
type SubscriptionPreview struct {
	Occurrences []Occurrence `json:"occurrences"`
	Count       int          `json:"count"`
	TotalCents  int64        `json:"totalCents"`
	Currency    string       `json:"currency"`
}

// GenerateResult is returned by the manual "generate next" action.
type GenerateResult struct {
	Generated   int         `json:"generated"`
	PurchaseIDs []uuid.UUID `json:"purchaseIds"`
}

// Today returns the current calendar day (server timezone) as a Date.
func Today() utils.Date {
	now := utils.GetNowTZ()
	return utils.NewDate(now.Year(), now.Month(), now.Day())
}

func dayOf(d utils.Date) utils.Date {
	y, m, dd := d.Time.Date()
	return utils.NewDate(y, m, dd)
}

func sameDay(a, b utils.Date) bool {
	return dateNotAfter(a, b) && dateNotAfter(b, a)
}

// sortVersions sorts versions by effective date ascending (in place).
func sortVersions(vs []SubscriptionVersion) {
	sort.SliceStable(vs, func(i, j int) bool {
		return !dateNotAfter(vs[j].EffectiveFrom, vs[i].EffectiveFrom)
	})
}

// scheduleStart is where the occurrence walk begins: the subscription start, or the
// first version's effective date when that is earlier. versions must be sorted.
func scheduleStart(start utils.Date, versions []SubscriptionVersion) utils.Date {
	if len(versions) > 0 && !versions[0].EffectiveFrom.IsZero() && (start.IsZero() || !dateNotAfter(start, versions[0].EffectiveFrom)) {
		return dayOf(versions[0].EffectiveFrom)
	}
	return start
}

// VersionAt returns the version in force at d: the latest with effectiveFrom <= d,
// else the earliest one. versions must be sorted ascending and non-empty.
func VersionAt(versions []SubscriptionVersion, d utils.Date) SubscriptionVersion {
	v := versions[0]
	for _, c := range versions {
		if dateNotAfter(c.EffectiveFrom, d) {
			v = c
		} else {
			break
		}
	}
	return v
}

// occurrenceAt builds the occurrence at d (0 cents while in trial).
func occurrenceAt(versions []SubscriptionVersion, trialEnd utils.Date, d utils.Date) Occurrence {
	v := VersionAt(versions, d)
	o := Occurrence{Date: d, AmountCents: v.AmountCents, RetailPriceCents: v.RetailPriceCents, CashbackCents: v.CashbackCents}
	if !trialEnd.IsZero() && !dateNotAfter(trialEnd, d) { // d < trialEnd
		o.AmountCents, o.CashbackCents = 0, 0
	}
	return o
}

// nextAfter returns the occurrence following d: d advanced by the interval of the
// version in force at d, unless a later version takes effect in (d, next] (or in
// the following period when it replaces that renewal, see ReplacesRenewal). Each
// version (except the first, which follows start_at) is an anchor: its effective
// date is itself an occurrence and the walk restarts from it with its interval, so
// occurrences of the previous version on/after that date are dropped.
func nextAfter(versions []SubscriptionVersion, d utils.Date) utils.Date {
	v := VersionAt(versions, d)
	count := v.IntervalCount
	if count <= 0 {
		count = 1
	}
	next := advanceDate(d, v.IntervalUnit, count)
	after := advanceDate(next, v.IntervalUnit, count)
	for i := 1; i < len(versions); i++ {
		ef := dayOf(versions[i].EffectiveFrom)
		if dateNotAfter(ef, d) {
			continue
		}
		if dateNotAfter(ef, next) { // d < ef <= next
			return ef
		}
		// A version that replaces the renewal skips the one scheduled just before
		// it: yearly from 28/11/2024, a version on 01/12/2025 renews on 01/12/2025
		// instead of 28/11/2025 then 01/12/2025.
		if versions[i].ReplacesRenewal && ef.Before(after.Time) { // next < ef < next + interval
			return ef
		}
	}
	return next
}

// ScheduleOccurrences walks the schedule from start and returns every occurrence in
// [from, until] (and <= endAt when set), at most limit items.
func ScheduleOccurrences(start utils.Date, versions []SubscriptionVersion, trialEnd, endAt, from, until utils.Date, limit int) []Occurrence {
	out := []Occurrence{}
	if len(versions) == 0 || start.IsZero() {
		return out
	}
	d := start
	for i := 0; i < maxScheduleSteps && len(out) < limit && dateNotAfter(d, until); i++ {
		if !endAt.IsZero() && !dateNotAfter(d, endAt) {
			break
		}
		if from.IsZero() || dateNotAfter(from, d) {
			out = append(out, occurrenceAt(versions, trialEnd, d))
		}
		d = nextAfter(versions, d)
	}
	return out
}

// NextScheduleOnOrAfter returns the first schedule date >= d.
func NextScheduleOnOrAfter(start utils.Date, versions []SubscriptionVersion, d utils.Date) utils.Date {
	cur := start
	for i := 0; i < maxScheduleSteps && !dateNotAfter(d, cur); i++ {
		cur = nextAfter(versions, cur)
	}
	return cur
}

// PreviewSubscription computes the occurrences generatePast would create for in.
func PreviewSubscription(in SubscriptionInput, today utils.Date) SubscriptionPreview {
	occ := ScheduleOccurrences(in.StartAt, in.versions(), in.TrialEndAt, in.EndAt, utils.Date{}, today, maxPastOccurrences)
	p := SubscriptionPreview{Occurrences: occ, Count: len(occ), Currency: in.Currency}
	for _, o := range occ {
		p.TotalCents += o.AmountCents
	}
	return p
}

// fillDerived sets CurrentPlanLabel / PriceChangePercent from the versions.
func (s *Subscription) fillDerived(today utils.Date) {
	if len(s.Versions) == 0 {
		return
	}
	cur := VersionAt(s.Versions, today)
	s.CurrentPlanLabel = cur.PlanLabel
	s.PriceChangePercent = priceChangePercent(s.Versions[0].AmountCents, cur.AmountCents)
}

func priceChangePercent(first, current int64) float64 {
	if first == 0 {
		return 0
	}
	return math.Round(float64(current-first)/float64(first)*10000) / 100
}

// Pause moves an active subscription to paused at date.
func (s *Subscription) Pause(date utils.Date) error {
	if s.Status != SubStatusActive {
		return ErrSubscriptionInactive
	}
	s.Status = SubStatusPaused
	s.Active = false
	s.PausedAt = date
	return nil
}

// Resume re-activates a paused subscription: the next occurrence becomes the first
// schedule date >= date (skipped occurrences are not generated).
func (s *Subscription) Resume(date utils.Date) error {
	if s.Status != SubStatusPaused {
		return ErrSubscriptionNotPaused
	}
	s.Status = SubStatusActive
	s.Active = true
	s.PausedAt = utils.Date{}
	if len(s.Versions) > 0 {
		s.NextOccurrenceAt = NextScheduleOnOrAfter(s.StartAt, s.Versions, date)
	}
	return nil
}

// Cancel ends a subscription (no further generation).
func (s *Subscription) Cancel(date utils.Date, reason string) error {
	if s.Status == SubStatusCancelled {
		return ErrSubscriptionInactive
	}
	s.Status = SubStatusCancelled
	s.Active = false
	s.CancelledAt = date
	s.CancelReason = reason
	return nil
}

// generatedPurchase is a purchase generated from a subscription (recompute input).
type generatedPurchase struct {
	ID          uuid.UUID  `db:"id"`
	Occurrence  utils.Date `db:"subscription_occurrence"`
	AmountCents int64      `db:"price_cents"`
	Locked      bool       `db:"subscription_locked"`
}

// scheduleCtx is the schedule context of a subscription needed to reconcile.
type scheduleCtx struct {
	Start    utils.Date
	TrialEnd utils.Date
	EndAt    utils.Date
	Today    utils.Date
}

// computeAffected reconciles the generated purchases with occurrence >= from with
// the schedule produced by versions. Unlocked purchases sitting on a valid new
// occurrence keep their date (amount updated if needed); the others are mapped in
// order onto the free new occurrences (re-dated), extras are deleted, and free past
// occurrences (<= today) left over are created. Locked purchases are reported when
// their amount or date no longer matches, but are never changed (and occupy their
// date if it is still an occurrence).
func computeAffected(gens []generatedPurchase, versions []SubscriptionVersion, sc scheduleCtx, from utils.Date) SubscriptionVersionPreview {
	p := SubscriptionVersionPreview{Affected: []AffectedPurchase{}}
	if len(versions) == 0 || sc.Start.IsZero() {
		return p
	}
	inRange := func(x utils.Date) bool { return from.IsZero() || dateNotAfter(from, x) }

	var unlocked, locked []generatedPurchase
	until := sc.Today
	for _, g := range gens {
		if g.Occurrence.IsZero() || !inRange(g.Occurrence) {
			continue
		}
		if g.Locked {
			locked = append(locked, g)
		} else {
			unlocked = append(unlocked, g)
		}
		if !dateNotAfter(g.Occurrence, until) {
			until = g.Occurrence
		}
	}
	occs := ScheduleOccurrences(sc.Start, versions, sc.TrialEnd, sc.EndAt, from, until, maxScheduleSteps)
	key := func(x utils.Date) string { return dayOf(x).Time.Format(utils.DateLayout) }
	occByDay := map[string]Occurrence{}
	for _, o := range occs {
		occByDay[key(o.Date)] = o
	}

	taken := map[string]bool{}
	for _, g := range locked {
		o, ok := occByDay[key(g.Occurrence)]
		if ok {
			taken[key(g.Occurrence)] = true
			if o.AmountCents == g.AmountCents {
				continue
			}
			p.Affected = append(p.Affected, AffectedPurchase{
				PurchaseID: g.ID, Date: g.Occurrence, OldDate: g.Occurrence, NewDate: g.Occurrence,
				OldAmountCents: g.AmountCents, NewAmountCents: o.AmountCents, Locked: true, Action: AffectedActionUpdate,
			})
			continue
		}
		// Off-schedule locked purchase: reported, kept as is.
		p.Affected = append(p.Affected, AffectedPurchase{
			PurchaseID: g.ID, Date: g.Occurrence, OldDate: g.Occurrence, NewDate: g.Occurrence,
			OldAmountCents: g.AmountCents, NewAmountCents: g.AmountCents, Locked: true, Action: AffectedActionUpdate,
		})
	}

	// Unlocked purchases already on a valid (free) occurrence stay there.
	var pending []generatedPurchase
	rows := []AffectedPurchase{}
	for _, g := range unlocked {
		k := key(g.Occurrence)
		if o, ok := occByDay[k]; ok && !taken[k] {
			taken[k] = true
			if o.AmountCents != g.AmountCents {
				rows = append(rows, AffectedPurchase{
					PurchaseID: g.ID, Date: g.Occurrence, OldDate: g.Occurrence, NewDate: g.Occurrence,
					OldAmountCents: g.AmountCents, NewAmountCents: o.AmountCents, Action: AffectedActionUpdate,
					newRetailCents: o.RetailPriceCents, newCashbackCents: o.CashbackCents,
				})
			}
			continue
		}
		pending = append(pending, g)
	}
	var free []Occurrence
	for _, o := range occs {
		if !taken[key(o.Date)] {
			free = append(free, o)
		}
	}
	i := 0
	for _, g := range pending {
		if i < len(free) {
			o := free[i]
			i++
			rows = append(rows, AffectedPurchase{
				PurchaseID: g.ID, Date: g.Occurrence, OldDate: g.Occurrence, NewDate: o.Date,
				OldAmountCents: g.AmountCents, NewAmountCents: o.AmountCents, Action: AffectedActionUpdate,
				newRetailCents: o.RetailPriceCents, newCashbackCents: o.CashbackCents,
			})
			continue
		}
		rows = append(rows, AffectedPurchase{
			PurchaseID: g.ID, Date: g.Occurrence, OldDate: g.Occurrence,
			OldAmountCents: g.AmountCents, Action: AffectedActionDelete,
		})
	}
	for ; i < len(free); i++ {
		o := free[i]
		if !dateNotAfter(o.Date, sc.Today) {
			break
		}
		rows = append(rows, AffectedPurchase{
			Date: o.Date, NewDate: o.Date, NewAmountCents: o.AmountCents, Action: AffectedActionCreate,
			newRetailCents: o.RetailPriceCents, newCashbackCents: o.CashbackCents,
		})
	}
	for _, r := range rows {
		p.DeltaCents += r.NewAmountCents - r.OldAmountCents
	}
	p.Affected = append(p.Affected, rows...)
	sort.SliceStable(p.Affected, func(a, b int) bool {
		return !dateNotAfter(p.Affected[b].Date, p.Affected[a].Date)
	})
	p.Count = len(p.Affected)
	return p
}

// applyVersionChange returns the version list after a proposed change, and the
// date from which purchases are affected.
func applyVersionChange(versions []SubscriptionVersion, in SubscriptionVersionPreviewInput) ([]SubscriptionVersion, utils.Date, error) {
	out := make([]SubscriptionVersion, 0, len(versions)+1)
	var from utils.Date
	switch {
	case in.DeleteID != nil:
		found := false
		for _, v := range versions {
			if v.ID == *in.DeleteID {
				found = true
				from = v.EffectiveFrom
				continue
			}
			out = append(out, v)
		}
		if !found {
			return nil, from, ErrVersionNotFound
		}
		if len(out) == 0 {
			return nil, from, ErrVersionLast
		}
	case in.ID != nil:
		found := false
		for _, v := range versions {
			if v.ID == *in.ID {
				found = true
				from = v.EffectiveFrom
				if dateNotAfter(in.EffectiveFrom, from) {
					from = in.EffectiveFrom
				}
				out = append(out, in.toVersion(v.ID))
				continue
			}
			if sameDay(v.EffectiveFrom, in.EffectiveFrom) {
				return nil, from, ErrVersionDateTaken
			}
			out = append(out, v)
		}
		if !found {
			return nil, from, ErrVersionNotFound
		}
	default:
		for _, v := range versions {
			if sameDay(v.EffectiveFrom, in.EffectiveFrom) {
				return nil, from, ErrVersionDateTaken
			}
			out = append(out, v)
		}
		out = append(out, in.toVersion(uuid.New()))
		from = in.EffectiveFrom
	}
	sortVersions(out)
	// Purchases before the first version are governed by it: widen the range.
	if len(out) > 0 && dateNotAfter(from, out[0].EffectiveFrom) {
		from = utils.Date{}
	}
	return out, from, nil
}
