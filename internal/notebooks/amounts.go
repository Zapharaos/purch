package notebooks

import (
	"math"
	"sort"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// Amounts is what an entry (or a group of entries) cost, in one currency.
//   - FinalCost = price − cashback − refunded (what was really paid)
//   - NetCost   = FinalCost − resale proceeds (what the project still costs once
//     parts were resold)
type Amounts struct {
	Currency            string `json:"currency"`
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

	cashback := allocate(p.CashbackCents, prices)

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
		if rs.ItemID != nil {
			if i, ok := index[*rs.ItemID]; ok {
				resales[i] += net
				continue
			}
		}
		resaleShared += net
	}
	for i, v := range allocate(resaleShared, prices) {
		resales[i] += v
	}

	for i := range out {
		out[i] = Amounts{
			Currency:            p.Currency,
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
	// BudgetSpentCents is the final cost in the notebook currency, when it can be
	// computed without mixing currencies; BudgetRemainingCents is budget − spent.
	BudgetSpentCents     *int64 `json:"budgetSpentCents,omitempty"`
	BudgetRemainingCents *int64 `json:"budgetRemainingCents,omitempty"`
}

// Summary is a notebook card: its totals without the entry list.
type Summary struct {
	Notebook
	SectionCount         int    `json:"sectionCount"`
	PurchaseCount        int    `json:"purchaseCount"`
	Totals               Totals `json:"totals"`
	Current              Totals `json:"current"`
	BudgetSpentCents     *int64 `json:"budgetSpentCents,omitempty"`
	BudgetRemainingCents *int64 `json:"budgetRemainingCents,omitempty"`
}

// BuildDetail assembles a notebook detail. byPurchase holds the (non-deleted)
// purchases of the entries; entries whose purchase or item is gone are skipped.
func BuildDetail(nb Notebook, sections []Section, entries []Entry,
	byPurchase map[uuid.UUID]purchases.PurchaseWithRelations, base map[uuid.UUID]BaseAmounts) Detail {

	d := Detail{Notebook: nb, Sections: make([]SectionDetail, 0, len(sections)), Entries: []EntryDetail{}}
	total := newTotalsBuilder()
	current := newTotalsBuilder()
	unsectioned := newTotalsBuilder()
	bySection := make(map[uuid.UUID]*totalsBuilder, len(sections))
	for _, s := range sections {
		bySection[s.ID] = newTotalsBuilder()
	}

	for _, e := range entries {
		p, ok := byPurchase[e.PurchaseID]
		if !ok {
			continue
		}
		amounts, ok := EntryAmounts(p, e.ItemID)
		if !ok {
			continue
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
		}
		if e.ItemID != nil {
			for _, it := range p.Items {
				if it.ID == *e.ItemID {
					if it.Label != "" {
						ed.Label = it.Label
					}
					ed.Quantity = it.Quantity
				}
			}
		}
		d.Entries = append(d.Entries, ed)

		total.add(ed.Amounts, ed.BaseAmounts)
		if e.Status == "" || e.Status == StatusInUse {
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
	d.BudgetSpentCents, d.BudgetRemainingCents = budget(nb, d.Totals)
	return d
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
		case rs.ItemID == nil:
			r.Shared = true
		case *rs.ItemID != *itemID:
			continue
		}
		out = append(out, r)
	}
	return out
}

// BuildSummary reduces a detail to a notebook card.
func BuildSummary(d Detail) Summary {
	purchasesSeen := map[uuid.UUID]struct{}{}
	for _, e := range d.Entries {
		purchasesSeen[e.PurchaseID] = struct{}{}
	}
	return Summary{
		Notebook:             d.Notebook,
		SectionCount:         len(d.Sections),
		PurchaseCount:        len(purchasesSeen),
		Totals:               d.Totals,
		Current:              d.Current,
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
