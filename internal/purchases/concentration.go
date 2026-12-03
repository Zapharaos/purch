package purchases

import "sort"

// concentrationEntry is one reference's spend within a single currency.
type concentrationEntry struct {
	key, label   string
	count, spent int64
}

// ConcentrationFromBreakdown turns a reference-keyed Breakdown into a Pareto view:
// per currency (and, when buckets carry base totals, in the base currency) the
// top-N references by spend plus an aggregated "others" remainder. topN <= 0
// defaults to 5. Pure function: no database access.
func ConcentrationFromBreakdown(b Breakdown, topN int) Concentration {
	if topN <= 0 {
		topN = 5
	}
	perCur := map[string][]concentrationEntry{}
	var base []concentrationEntry
	baseCurrency := ""
	for _, bk := range b.Buckets {
		for _, cs := range bk.ByCurrency {
			perCur[cs.Currency] = append(perCur[cs.Currency],
				concentrationEntry{bk.Key, bk.Label, cs.Count, cs.TotalSpentCents})
		}
		if bk.Base != nil {
			baseCurrency = bk.Base.Currency
			base = append(base, concentrationEntry{bk.Key, bk.Label, bk.Base.ConvertedCount, bk.Base.TotalSpentCents})
		}
	}

	currencies := make([]string, 0, len(perCur))
	for cur := range perCur {
		currencies = append(currencies, cur)
	}
	sort.Strings(currencies)

	result := Concentration{Dimension: b.Dimension, TopN: topN, ByCurrency: []ConcentrationCurrency{}}
	for _, cur := range currencies {
		result.ByCurrency = append(result.ByCurrency, rankConcentration(cur, perCur[cur], topN))
	}
	if baseCurrency != "" {
		cc := rankConcentration(baseCurrency, base, topN)
		result.Base = &cc
	}
	return result
}

// rankConcentration sorts items by spend (desc), keeps the top-N as slices and
// folds the rest into a single "others" slice.
func rankConcentration(currency string, items []concentrationEntry, topN int) ConcentrationCurrency {
	sort.SliceStable(items, func(i, j int) bool { return items[i].spent > items[j].spent })
	var total int64
	for _, it := range items {
		total += it.spent
	}
	cc := ConcentrationCurrency{Currency: currency, TotalSpentCents: total, Slices: []ConcentrationSlice{}}
	var othersSpent, othersCount int64
	for i, it := range items {
		if i < topN {
			cc.Slices = append(cc.Slices, ConcentrationSlice{
				Key: it.key, Label: it.label, Count: it.count,
				TotalSpentCents: it.spent, Share: pct(it.spent, total),
			})
			continue
		}
		othersSpent += it.spent
		othersCount += it.count
	}
	if othersCount > 0 {
		cc.Slices = append(cc.Slices, ConcentrationSlice{
			Others: true, Count: othersCount,
			TotalSpentCents: othersSpent, Share: pct(othersSpent, total),
		})
	}
	return cc
}
