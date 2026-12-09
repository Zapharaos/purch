package notebooks

import (
	"math"
	"sort"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// Amounts is what an entry (or a group of entries) cost, in one currency.
//   - Retail    = retail (list) price of what was bought
//   - FinalCost = price − cashback − refunded (what was really paid)
//   - NetCost   = FinalCost − resale proceeds (what the project still costs once
//     parts were resold)
type Amounts struct {
	Currency            string `json:"currency"`
	RetailCents         int64  `json:"retailCents"`
	PriceCents          int64  `json:"priceCents"`
	CashbackCents       int64  `json:"cashbackCents"`
	RefundedCents       int64  `json:"refundedCents"`
	ResaleProceedsCents int64  `json:"resaleProceedsCents"`
	FinalCostCents      int64  `json:"finalCostCents"`
	NetCostCents        int64  `json:"netCostCents"`
}

func (a *Amounts) finalize() {
	a.FinalCostCents = a.PriceCents - a.CashbackCents - a.RefundedCents
	a.NetCostCents = a.FinalCostCents - a.ResaleProceedsCents
}

func (a *Amounts) add(b Amounts) {
	a.RetailCents += b.RetailCents
	a.PriceCents += b.PriceCents
	a.CashbackCents += b.CashbackCents
	a.RefundedCents += b.RefundedCents
	a.ResaleProceedsCents += b.ResaleProceedsCents
	a.finalize()
}

// Totals aggregates entries. Amounts of different currencies are never summed
// together (ByCurrency); Base sums the frozen base-currency projection and is only
// set when every entry has one, in the same base currency.
type Totals struct {
	EntryCount  int       `json:"entryCount"`
	ByCurrency  []Amounts `json:"byCurrency"`
	Base        *Amounts  `json:"base,omitempty"`
	BaseMissing int       `json:"baseMissing"`
}

// totalsBuilder accumulates entry amounts into Totals.
type totalsBuilder struct {
	count       int
	byCurrency  map[string]*Amounts
	base        *Amounts
	baseMissing int
}

func newTotalsBuilder() *totalsBuilder {
	return &totalsBuilder{byCurrency: map[string]*Amounts{}}
}

func (b *totalsBuilder) add(a Amounts, base *Amounts) {
	b.count++
	cur, ok := b.byCurrency[a.Currency]
	if !ok {
		cur = &Amounts{Currency: a.Currency}
		b.byCurrency[a.Currency] = cur
	}
	cur.add(a)
	switch {
	case base == nil:
		b.baseMissing++
	case b.base == nil:
		cp := Amounts{Currency: base.Currency}
		cp.add(*base)
		b.base = &cp
	case b.base.Currency != base.Currency:
		b.baseMissing++
	default:
		b.base.add(*base)
	}
}

// addGain adds money earned on an entry left out of the totals (a cashback kept
// after a full refund) without counting the entry itself.
func (b *totalsBuilder) addGain(a Amounts, base *Amounts) {
	cur, ok := b.byCurrency[a.Currency]
	if !ok {
		cur = &Amounts{Currency: a.Currency}
		b.byCurrency[a.Currency] = cur
	}
	cur.add(a)
	if base != nil && b.base != nil && b.base.Currency == base.Currency {
		b.base.add(*base)
	}
}

// keptGain returns what an entry still earns once it no longer costs anything:
// a negative final cost (refunded in full, cashback kept) as a cashback-only
// amount. nil when there is nothing kept.
func keptGain(a *Amounts) *Amounts {
	if a == nil || a.FinalCostCents >= 0 {
		return nil
	}
	g := Amounts{Currency: a.Currency, CashbackCents: -a.FinalCostCents}
	g.finalize()
	return &g
}

func (b *totalsBuilder) build() Totals {
	t := Totals{EntryCount: b.count, ByCurrency: make([]Amounts, 0, len(b.byCurrency)), BaseMissing: b.baseMissing}
	for _, a := range b.byCurrency {
		t.ByCurrency = append(t.ByCurrency, *a)
	}
	sort.Slice(t.ByCurrency, func(i, j int) bool { return t.ByCurrency[i].Currency < t.ByCurrency[j].Currency })
	if b.baseMissing == 0 && b.base != nil {
		t.Base = b.base
	}
	return t
}

// spentIn returns the final cost of the totals in the given currency, when it can
// be computed without mixing currencies: from the base projection when it targets
// that currency, or from a single-currency total. ok=false otherwise.
func (t Totals) spentIn(currency string) (int64, bool) {
	if t.EntryCount == 0 {
		return 0, true
	}
	if t.Base != nil && t.Base.Currency == currency {
		return t.Base.FinalCostCents, true
	}
	if len(t.ByCurrency) == 1 && t.ByCurrency[0].Currency == currency {
		return t.ByCurrency[0].FinalCostCents, true
	}
	return 0, false
}

// EntryAmounts computes what an entry stands for in its purchase's currency.
//
// A whole-purchase entry takes the purchase's amounts. An item entry takes the
// item's subtotal plus its own adjustments, plus a share of the purchase-level
// adjustments (shipping, discount…) allocated on the item subtotals. Purchase-level
// cashback, refunds and resales are allocated on the items' share of the price;
// refunds and resales scoped to the item count in full. Allocations use the
// largest remainder, so the items of a purchase always add up to it exactly.
//
// found=false when the item does not belong to the purchase (any more).
func EntryAmounts(p purchases.PurchaseWithRelations, itemID *uuid.UUID) (Amounts, bool) {
	if itemID == nil {
		a := Amounts{
			Currency:            p.Currency,
			RetailCents:         p.RetailPriceCents,
			PriceCents:          p.PriceCents,
			CashbackCents:       p.CashbackCents,
			RefundedCents:       p.RefundedCents,
			ResaleProceedsCents: p.ResaleProceedsCents,
		}
		a.finalize()
		return a, true
	}
	for i, a := range itemBreakdown(p) {
		if p.Items[i].ID == *itemID {
			return a, true
		}
	}
	return Amounts{Currency: p.Currency}, false
}

// itemBreakdown splits a purchase into its items (same order as p.Items).
func itemBreakdown(p purchases.PurchaseWithRelations) []Amounts {
	n := len(p.Items)
	out := make([]Amounts, n)
	if n == 0 {
		return out
	}
	index := make(map[uuid.UUID]int, n)
	subtotals := make([]int64, n)
	var itemsSubtotal int64
	for i, it := range p.Items {
		index[it.ID] = i
		subtotals[i] = int64(it.Quantity) * it.UnitPriceCents
		itemsSubtotal += subtotals[i]
	}

	prices := make([]int64, n)
	copy(prices, subtotals)
	for _, adj := range p.Adjustments {
		if adj.ItemID == nil {
			continue
		}
		if i, ok := index[*adj.ItemID]; ok {
			prices[i] += signedAdjustment(adj, subtotals[i])
		}
	}
	var itemLevel int64
	for _, v := range prices {
		itemLevel += v
	}
	// Whatever the items do not explain (purchase-level adjustments) is spread on
	// the item subtotals.
	for i, v := range allocate(p.PriceCents-itemLevel, subtotals) {
		prices[i] += v
	}

	// Items with their own cashback keep it (the purchase cashback is then their
	// sum); otherwise the purchase cashback is spread on the items' prices.
	cashback := make([]int64, n)
	ownCashback := false
	for i, it := range p.Items {
		if it.CashbackCents != nil {
			cashback[i] = *it.CashbackCents
			ownCashback = true
		}
	}
	if !ownCashback {
		cashback = allocate(p.CashbackCents, prices)
	}

	refunds := make([]int64, n)
	var refundShared int64
	for _, rf := range p.Refunds {
		if rf.ItemID != nil {
			if i, ok := index[*rf.ItemID]; ok {
				refunds[i] += rf.AmountCents
				continue
			}
		}
		refundShared += rf.AmountCents
	}
	for i, v := range allocate(refundShared, prices) {
		refunds[i] += v
	}

	resales := make([]int64, n)
	var resaleShared int64
	for _, rs := range p.Resales {
		net := rs.AmountCents - rs.CommissionCents - rs.FeesCents
		// A sale of several items is allocated on those items' share of the
		// price; ids no longer in the purchase are ignored, and a sale with no
		// item left counts against the whole purchase.
		covered := make([]int, 0, len(rs.ItemIDs))
		for _, id := range rs.ItemIDs {
			if i, ok := index[id]; ok {
				covered = append(covered, i)
			}
		}
		if len(covered) == 0 {
			resaleShared += net
			continue
		}
		weights := make([]int64, len(covered))
		for k, i := range covered {
			weights[k] = prices[i]
		}
		for k, v := range allocate(net, weights) {
			resales[covered[k]] += v
		}
	}
	for i, v := range allocate(resaleShared, prices) {
		resales[i] += v
	}

	for i := range out {
		out[i] = Amounts{
			Currency:            p.Currency,
			RetailCents:         int64(p.Items[i].Quantity) * p.Items[i].RetailUnitPriceCents,
			PriceCents:          prices[i],
			CashbackCents:       cashback[i],
			RefundedCents:       refunds[i],
			ResaleProceedsCents: resales[i],
		}
		out[i].finalize()
	}
	return out
}

// allocate splits total proportionally to weights with the largest remainder
// method: the parts always sum to total. Equal split when the weights sum to 0.
func allocate(total int64, weights []int64) []int64 {
	n := len(weights)
	out := make([]int64, n)
	if n == 0 || total == 0 {
		return out
	}
	var sum int64
	for _, w := range weights {
		sum += w
	}
	if sum == 0 {
		weights = make([]int64, n)
		for i := range weights {
			weights[i] = 1
		}
		sum = int64(n)
	}
	type rem struct {
		i    int
		frac float64
	}
	rems := make([]rem, n)
	var given int64
	for i, w := range weights {
		exact := float64(total) * float64(w) / float64(sum)
		out[i] = int64(math.Trunc(exact))
		given += out[i]
		rems[i] = rem{i, math.Abs(exact - float64(out[i]))}
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].frac > rems[b].frac })
	step := int64(1)
	if total < 0 {
		step = -1
	}
	for k := 0; given != total; k++ {
		out[rems[k%n].i] += step
		given += step
	}
	return out
}

// BaseEntryAmounts projects entry amounts into the purchase's base currency, using
// the purchase's frozen base/original ratio of each amount. nil when an amount
// that matters has no projection.
func BaseEntryAmounts(p purchases.PurchaseWithRelations, entry Amounts, base BaseAmounts) *Amounts {
	if base.BaseCurrency == "" {
		return nil
	}
	out := Amounts{Currency: base.BaseCurrency}
	var ok bool
	if out.PriceCents, ok = convert(entry.PriceCents, p.PriceCents, base.PriceBaseCents); !ok {
		return nil
	}
	// Retail is informative: older purchases may lack its projection, then the
	// price rate stands in.
	if out.RetailCents, ok = convert(entry.RetailCents, p.RetailPriceCents, base.RetailBaseCents); !ok {
		out.RetailCents, _ = convert(entry.RetailCents, p.PriceCents, base.PriceBaseCents)
	}
	if out.CashbackCents, ok = convert(entry.CashbackCents, p.CashbackCents, base.CashbackBaseCents); !ok {
		return nil
	}
	if out.RefundedCents, ok = convert(entry.RefundedCents, p.RefundedCents, base.RefundedBaseCents); !ok {
		return nil
	}
	if out.ResaleProceedsCents, ok = convert(entry.ResaleProceedsCents, p.ResaleProceedsCents, base.ResaleBaseCents); !ok {
		return nil
	}
	out.finalize()
	return &out
}

// convert scales value by baseTotal/total. A zero value needs no rate.
func convert(value, total int64, baseTotal *int64) (int64, bool) {
	if value == 0 {
		return 0, true
	}
	if baseTotal == nil || total == 0 {
		return 0, false
	}
	return prorate(*baseTotal, value, total), true
}

// prorate returns round(v × num / den), 0 when den is 0.
func prorate(v, num, den int64) int64 {
	if den == 0 {
		return 0
	}
	return int64(math.Round(float64(v) * float64(num) / float64(den)))
}

// signedAdjustment resolves an adjustment against its base, signed by its effect
// on the price (mirrors purchases.computeTotals).
func signedAdjustment(a purchases.PurchaseAdjustment, base int64) int64 {
	var v int64
	switch {
	case a.AmountCents != nil:
		v = *a.AmountCents
	case a.Percent != nil:
		v = int64(math.Round(float64(base) * *a.Percent / 100))
	}
	switch a.Type {
	case purchases.AdjustmentShipping:
		return v
	case purchases.AdjustmentTax:
		if a.TaxIncluded {
			return 0
		}
		return v
	case purchases.AdjustmentDiscount, purchases.AdjustmentGiftCard:
		return -v
	}
	return 0
}

// EntryResale is a sale event relevant to an entry. Shared marks a sale of the
// whole purchase seen from an item entry (the entry's amounts hold its share).
type EntryResale struct {
	SoldAt           utils.Date `json:"soldAt" swaggertype:"string" format:"date"`
	Buyer            string     `json:"buyer"`
	AmountCents      int64      `json:"amountCents"`
	NetProceedsCents int64      `json:"netProceedsCents"`
	Shared           bool       `json:"shared"`
}

// EntryDetail is an entry with what it designates and what it cost.
type EntryDetail struct {
	Entry
	// Label is the item label for an item entry, the purchase label otherwise.
	Label          string        `json:"label"`
	PurchaseLabel  string        `json:"purchaseLabel"`
	PurchasedAt    utils.Date    `json:"purchasedAt" swaggertype:"string" format:"date"`
	PurchaseStatus string        `json:"purchaseStatus"`
	BrandID        *uuid.UUID    `json:"brandId,omitempty"`
	PlatformID     *uuid.UUID    `json:"platformId,omitempty"`
	Link           string        `json:"link"`
	Quantity       int           `json:"quantity"`
	Amounts        Amounts       `json:"amounts"`
	BaseAmounts    *Amounts      `json:"baseAmounts,omitempty"`
	Resales        []EntryResale `json:"resales"`
	// UnitPriceCents / RetailUnitPriceCents are set on an item entry.
	UnitPriceCents       int64 `json:"unitPriceCents"`
	RetailUnitPriceCents int64 `json:"retailUnitPriceCents"`
	// RemainingQuantity / UnitNetCostCents (item entries): units still held and
	// the net cost per unit held.
	RemainingQuantity int   `json:"remainingQuantity,omitempty"`
	UnitNetCostCents  int64 `json:"unitNetCostCents,omitempty"`
	// Items lists the articles of a whole-purchase entry, with their share of
	// its amounts (they add up to the entry's amounts).
	Items []EntryItem `json:"items"`
	// ImageID is the entry's picture (an attachment of its purchase): the item's
	// own for an item entry, else the purchase's.
	ImageID *uuid.UUID `json:"imageId,omitempty"`
	// Subscription is set on a subscription entry: its amounts sum the purchases
	// it generated (minus those filed directly in the notebook).
	Subscription *EntrySubscription `json:"subscription,omitempty"`
}

// EntryItem is one article of a purchase filed whole in a notebook.
type EntryItem struct {
	ID                   uuid.UUID `json:"id"`
	Label                string    `json:"label"`
	Quantity             int       `json:"quantity"`
	UnitPriceCents       int64     `json:"unitPriceCents"`
	RetailUnitPriceCents int64     `json:"retailUnitPriceCents"`
	Link                 string    `json:"link"`
	Status               string    `json:"status"`
	Amounts              Amounts   `json:"amounts"`
	BaseAmounts          *Amounts  `json:"baseAmounts,omitempty"`
	// ImageID is the item's picture (an attachment of its purchase).
	ImageID *uuid.UUID `json:"imageId,omitempty"`
	// RemainingQuantity: units still held (quantity − refunded − resold units).
	RemainingQuantity int `json:"remainingQuantity"`
	// UnitNetCostCents: net cost of the article per unit still held (0 when none is left).
	UnitNetCostCents int64 `json:"unitNetCostCents"`
}

// unitNetCost spreads an article's net cost over the units still held.
func unitNetCost(a Amounts, remaining int) int64 {
	if remaining <= 0 {
		return 0
	}
	return a.NetCostCents / int64(remaining)
}

// EntrySubscription describes the subscription behind a subscription entry.
type EntrySubscription struct {
	Status           string     `json:"status" enums:"active,paused,cancelled"`
	Currency         string     `json:"currency"`
	AmountCents      int64      `json:"amountCents"`
	IntervalUnit     string     `json:"intervalUnit"`
	IntervalCount    int        `json:"intervalCount"`
	NextOccurrenceAt utils.Date `json:"nextOccurrenceAt" swaggertype:"string" format:"date"`
	StartAt          utils.Date `json:"startAt" swaggertype:"string" format:"date"`
	CancelledAt      utils.Date `json:"cancelledAt" swaggertype:"string" format:"date"`
	// OccurrenceCount is how many generated purchases the entry's amounts sum.
	OccurrenceCount int `json:"occurrenceCount"`
	// MonthlyCents is the current charge normalized to a month (0 unless active).
	MonthlyCents int64 `json:"monthlyCents"`
}

// Recurring is the running cost of a notebook's active subscriptions in use,
// in one currency.
type Recurring struct {
	Currency     string `json:"currency"`
	MonthlyCents int64  `json:"monthlyCents"`
	YearlyCents  int64  `json:"yearlyCents"`
	Count        int    `json:"count"`
}

// SectionDetail is a section with the totals of its entries.
type SectionDetail struct {
	Section
	Totals Totals `json:"totals"`
}

// Detail is a notebook with its sections, entries and totals.
type Detail struct {
	Notebook
	Sections []SectionDetail `json:"sections"`
	Entries  []EntryDetail   `json:"entries"`
	// Unsectioned totals the entries filed under no section.
	Unsectioned Totals `json:"unsectioned"`
	Totals      Totals `json:"totals"`
	// Current totals the parts still in use (status in_use): the current build.
	Current Totals `json:"current"`
	// Recurring is the running cost of the active subscriptions in use, per currency.
	Recurring []Recurring `json:"recurring"`
	// BudgetSpentCents is the final cost in the notebook currency, when it can be
	// computed without mixing currencies; BudgetRemainingCents is budget − spent.
	BudgetSpentCents     *int64 `json:"budgetSpentCents,omitempty"`
	BudgetRemainingCents *int64 `json:"budgetRemainingCents,omitempty"`
}

// Summary is a notebook card: its totals without the entry list.
type Summary struct {
	Notebook
	SectionCount         int         `json:"sectionCount"`
	PurchaseCount        int         `json:"purchaseCount"`
	SubscriptionCount    int         `json:"subscriptionCount"`
	Totals               Totals      `json:"totals"`
	Current              Totals      `json:"current"`
	Recurring            []Recurring `json:"recurring"`
	BudgetSpentCents     *int64      `json:"budgetSpentCents,omitempty"`
	BudgetRemainingCents *int64      `json:"budgetRemainingCents,omitempty"`
}

// BuildDetail assembles a notebook detail. byPurchase holds the (non-deleted)
// purchases of the entries and the purchases generated by their subscriptions;
// subs holds those subscriptions. Entries whose target is gone are skipped.
func BuildDetail(nb Notebook, sections []Section, entries []Entry,
	byPurchase map[uuid.UUID]purchases.PurchaseWithRelations, base map[uuid.UUID]BaseAmounts,
	subs map[uuid.UUID]purchases.Subscription) Detail {

	d := Detail{Notebook: nb, Sections: make([]SectionDetail, 0, len(sections)), Entries: []EntryDetail{}}
	total := newTotalsBuilder()
	current := newTotalsBuilder()
	unsectioned := newTotalsBuilder()
	bySection := make(map[uuid.UUID]*totalsBuilder, len(sections))
	for _, s := range sections {
		bySection[s.ID] = newTotalsBuilder()
	}

	// Purchases filed directly count on their own, never again through their
	// subscription's entry.
	filedDirectly := map[uuid.UUID]bool{}
	for _, e := range entries {
		if e.PurchaseID != nil {
			filedDirectly[*e.PurchaseID] = true
		}
	}
	recurring := map[string]*Recurring{}
	var recurringOrder []string

	for _, e := range entries {
		var ed EntryDetail
		if e.SubscriptionID != nil {
			sub, ok := subs[*e.SubscriptionID]
			if !ok {
				continue
			}
			ed = subscriptionEntry(e, sub, byPurchase, base, filedDirectly)
			if inUse(e) && ed.Subscription.MonthlyCents > 0 {
				r, ok := recurring[sub.Currency]
				if !ok {
					r = &Recurring{Currency: sub.Currency}
					recurring[sub.Currency] = r
					recurringOrder = append(recurringOrder, sub.Currency)
				}
				r.MonthlyCents += ed.Subscription.MonthlyCents
				r.YearlyCents += ed.Subscription.MonthlyCents * 12
				r.Count++
			}
		} else {
			var ok bool
			if ed, ok = purchaseEntry(e, byPurchase, base); !ok {
				continue
			}
		}
		d.Entries = append(d.Entries, ed)
		if ed.Subscription != nil && ed.Subscription.OccurrenceCount == 0 {
			// Nothing charged yet: no amounts, and no missing base projection.
			continue
		}

		if excludedFromTotals(e, ed) {
			// Refunded / returned / cancelled: listed, but costs nothing any more.
			// A cashback kept on top of a full refund is still money earned.
			if g := keptGain(&ed.Amounts); g != nil {
				gb := keptGain(ed.BaseAmounts)
				total.addGain(*g, gb)
				if b, ok := bySection[derefSection(e.SectionID)]; ok && e.SectionID != nil {
					b.addGain(*g, gb)
				} else {
					unsectioned.addGain(*g, gb)
				}
			}
			continue
		}
		total.add(ed.Amounts, ed.BaseAmounts)
		if inUse(e) {
			current.add(ed.Amounts, ed.BaseAmounts)
		}
		if e.SectionID != nil {
			if b, ok := bySection[*e.SectionID]; ok {
				b.add(ed.Amounts, ed.BaseAmounts)
				continue
			}
		}
		unsectioned.add(ed.Amounts, ed.BaseAmounts)
	}

	sort.SliceStable(d.Entries, func(i, j int) bool {
		a, b := d.Entries[i], d.Entries[j]
		if !a.PurchasedAt.Time.Equal(b.PurchasedAt.Time) {
			return a.PurchasedAt.Time.After(b.PurchasedAt.Time)
		}
		return a.Position < b.Position
	})
	for _, s := range sections {
		d.Sections = append(d.Sections, SectionDetail{Section: s, Totals: bySection[s.ID].build()})
	}
	d.Totals = total.build()
	d.Current = current.build()
	d.Unsectioned = unsectioned.build()
	d.Recurring = make([]Recurring, 0, len(recurringOrder))
	for _, c := range recurringOrder {
		d.Recurring = append(d.Recurring, *recurring[c])
	}
	d.BudgetSpentCents, d.BudgetRemainingCents = budget(nb, d.Totals)
	return d
}

// excludedFromTotals reports whether an entry is left out of every total: the
// entry was returned or refunded, or its purchase was refunded or cancelled.
func excludedFromTotals(e Entry, ed EntryDetail) bool {
	// Refunded in full (a return), whatever the statuses say.
	if ed.Amounts.PriceCents > 0 && ed.Amounts.RefundedCents >= ed.Amounts.PriceCents {
		return true
	}
	switch e.Status {
	case StatusRefunded, StatusReturned:
		return true
	}
	switch ed.PurchaseStatus {
	case purchases.StatusRefunded, purchases.StatusCancelled:
		return true
	}
	return false
}

func derefSection(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

// inUse reports whether an entry belongs to the current build.
func inUse(e Entry) bool { return e.Status == "" || e.Status == StatusInUse }

// purchaseEntry details a purchase entry (whole or one item). ok=false when the
// purchase or the item is gone.
func purchaseEntry(e Entry, byPurchase map[uuid.UUID]purchases.PurchaseWithRelations,
	base map[uuid.UUID]BaseAmounts) (EntryDetail, bool) {
	if e.PurchaseID == nil {
		return EntryDetail{}, false
	}
	p, ok := byPurchase[*e.PurchaseID]
	if !ok {
		return EntryDetail{}, false
	}
	amounts, ok := EntryAmounts(p, e.ItemID)
	if !ok {
		return EntryDetail{}, false
	}
	ed := EntryDetail{
		Entry:          e,
		Label:          p.Label,
		PurchaseLabel:  p.Label,
		PurchasedAt:    p.PurchasedAt,
		PurchaseStatus: p.Status,
		BrandID:        p.BrandID,
		PlatformID:     p.PlatformID,
		Link:           p.Link,
		Quantity:       1,
		Amounts:        amounts,
		BaseAmounts:    BaseEntryAmounts(p, amounts, base[p.ID]),
		Resales:        entryResales(p, e.ItemID),
		Items:          []EntryItem{},
	}
	if e.ItemID != nil {
		for _, it := range p.Items {
			if it.ID == *e.ItemID {
				if it.Label != "" {
					ed.Label = it.Label
				}
				if it.Link != "" {
					ed.Link = it.Link
				}
				ed.Quantity = it.Quantity
				ed.RemainingQuantity = it.RemainingQuantity
				ed.UnitNetCostCents = unitNetCost(amounts, it.RemainingQuantity)
				ed.UnitPriceCents = it.UnitPriceCents
				ed.RetailUnitPriceCents = it.RetailUnitPriceCents
			}
		}
	} else {
		ed.Items = entryItems(p, base[p.ID])
	}
	return ed, true
}

// entryItems lists a purchase's articles with their share of its amounts.
func entryItems(p purchases.PurchaseWithRelations, base BaseAmounts) []EntryItem {
	out := make([]EntryItem, 0, len(p.Items))
	for i, a := range itemBreakdown(p) {
		it := p.Items[i]
		out = append(out, EntryItem{
			ID: it.ID, Label: it.Label, Quantity: it.Quantity,
			UnitPriceCents: it.UnitPriceCents, RetailUnitPriceCents: it.RetailUnitPriceCents,
			Link: it.Link, Status: it.Status,
			Amounts: a, BaseAmounts: BaseEntryAmounts(p, a, base),
			RemainingQuantity: it.RemainingQuantity, UnitNetCostCents: unitNetCost(a, it.RemainingQuantity),
		})
	}
	return out
}

// subscriptionEntry details a subscription entry: its amounts sum the purchases
// the subscription generated, except those filed directly in the notebook. The
// base projection is only set when every occurrence has one, in one currency.
func subscriptionEntry(e Entry, sub purchases.Subscription, byPurchase map[uuid.UUID]purchases.PurchaseWithRelations,
	base map[uuid.UUID]BaseAmounts, filedDirectly map[uuid.UUID]bool) EntryDetail {

	ed := EntryDetail{
		Entry:       e,
		Label:       sub.Label,
		PurchasedAt: sub.StartAt,
		BrandID:     sub.BrandID,
		PlatformID:  sub.PlatformID,
		Link:        sub.Link,
		Resales:     []EntryResale{},
		Items:       []EntryItem{},
		Subscription: &EntrySubscription{
			Status:           sub.Status,
			Currency:         sub.Currency,
			AmountCents:      sub.AmountCents,
			IntervalUnit:     sub.IntervalUnit,
			IntervalCount:    sub.IntervalCount,
			NextOccurrenceAt: sub.NextOccurrenceAt,
			StartAt:          sub.StartAt,
			CancelledAt:      sub.CancelledAt,
		},
	}
	if sub.Status == "" || sub.Status == purchases.SubStatusActive {
		ed.Subscription.MonthlyCents = purchases.MonthlyCostCents(sub.AmountCents, sub.IntervalUnit, sub.IntervalCount)
	}

	// A single subscription line (IncludeCharges false) counts no charge: only
	// its running monthly cost, in the notebook's recurring total.
	var occ []purchases.PurchaseWithRelations
	for id, p := range byPurchase {
		if e.IncludeCharges && p.SubscriptionID != nil && *p.SubscriptionID == sub.ID && !filedDirectly[id] {
			occ = append(occ, p)
		}
	}
	sort.Slice(occ, func(i, j int) bool { return occ[i].PurchasedAt.Time.Before(occ[j].PurchasedAt.Time) })

	b := newTotalsBuilder()
	for _, p := range occ {
		if p.Status == purchases.StatusRefunded || p.Status == purchases.StatusCancelled {
			continue
		}
		a, _ := EntryAmounts(p, nil)
		b.add(a, BaseEntryAmounts(p, a, base[p.ID]))
		ed.PurchasedAt = p.PurchasedAt
	}
	t := b.build()
	ed.Amounts = Amounts{Currency: sub.Currency}
	if len(t.ByCurrency) == 1 {
		ed.Amounts = t.ByCurrency[0]
	}
	ed.BaseAmounts = t.Base
	ed.Amounts.finalize()
	ed.Quantity = len(occ)
	ed.Subscription.OccurrenceCount = len(occ)
	return ed
}

// entryResales lists the sales relevant to an entry: every sale of the purchase
// for a whole entry; the item's own sales plus the whole-purchase ones (Shared)
// for an item entry.
func entryResales(p purchases.PurchaseWithRelations, itemID *uuid.UUID) []EntryResale {
	out := []EntryResale{}
	for _, rs := range p.Resales {
		r := EntryResale{
			SoldAt: rs.SoldAt, Buyer: rs.Buyer, AmountCents: rs.AmountCents,
			NetProceedsCents: rs.AmountCents - rs.CommissionCents - rs.FeesCents,
		}
		switch {
		case itemID == nil:
		case len(rs.ItemIDs) == 0:
			r.Shared = true
		case !containsUUID(rs.ItemIDs, *itemID):
			continue
		default:
			// A sale covering other items too: the entry holds its share.
			r.Shared = len(rs.ItemIDs) > 1
		}
		out = append(out, r)
	}
	return out
}

// BuildSummary reduces a detail to a notebook card.
func BuildSummary(d Detail) Summary {
	purchasesSeen := map[uuid.UUID]struct{}{}
	subscriptions := 0
	for _, e := range d.Entries {
		if e.PurchaseID != nil {
			purchasesSeen[*e.PurchaseID] = struct{}{}
		} else {
			subscriptions++
		}
	}
	return Summary{
		Notebook:             d.Notebook,
		SectionCount:         len(d.Sections),
		PurchaseCount:        len(purchasesSeen),
		SubscriptionCount:    subscriptions,
		Totals:               d.Totals,
		Current:              d.Current,
		Recurring:            d.Recurring,
		BudgetSpentCents:     d.BudgetSpentCents,
		BudgetRemainingCents: d.BudgetRemainingCents,
	}
}

func budget(nb Notebook, t Totals) (spent, remaining *int64) {
	s, ok := t.spentIn(nb.Currency)
	if !ok {
		return nil, nil
	}
	spent = &s
	if nb.BudgetCents != nil {
		r := *nb.BudgetCents - s
		remaining = &r
	}
	return spent, remaining
}

func containsUUID(ids []uuid.UUID, id uuid.UUID) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}
