package purchases

import (
	"math"
	"sort"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// SubscriptionSuggestion is a detected recurring purchase pattern not yet linked to
// a subscription.
type SubscriptionSuggestion struct {
	Key            string      `json:"key"`
	BrandID        *uuid.UUID  `json:"brandId,omitempty"`
	Label          string      `json:"label"`
	Currency       string      `json:"currency"`
	AvgAmountCents int64       `json:"avgAmountCents"`
	IntervalUnit   string      `json:"intervalUnit"`
	IntervalCount  int         `json:"intervalCount"`
	PurchaseIDs    []uuid.UUID `json:"purchaseIds"`
	FirstDate      utils.Date  `json:"firstDate" swaggertype:"string" format:"date"`
	LastDate       utils.Date  `json:"lastDate" swaggertype:"string" format:"date"`
}

// ConvertSuggestionInput converts detected purchases into a subscription.
type ConvertSuggestionInput struct {
	PurchaseIDs []uuid.UUID `json:"purchaseIds"`
	SubscriptionInput
}

// suggestionCandidate is an unlinked purchase considered by the detector.
type suggestionCandidate struct {
	ID          uuid.UUID  `db:"id"`
	BrandID     *uuid.UUID `db:"brand_id"`
	Label       string     `db:"label"`
	Currency    string     `db:"currency"`
	AmountCents int64      `db:"price_cents"`
	Date        utils.Date `db:"purchased_at"`
}

const (
	suggestionMinPurchases = 3
	suggestionAmountTol    = 0.15
	suggestionGapTol       = 0.20
)

var suggestionPeriods = []struct {
	unit string
	days float64
}{
	{IntervalWeek, 7},
	{IntervalMonth, daysPerMonth},
	{IntervalYear, 365.2425},
}

// detectSuggestions groups purchases by brand (else normalized label) and currency
// and keeps groups of >= 3 purchases with amounts within ±15% of their mean and
// gaps all within ±20% of a week, a month or a year.
func detectSuggestions(cands []suggestionCandidate) []SubscriptionSuggestion {
	groups := map[string][]suggestionCandidate{}
	for _, c := range cands {
		var key string
		if c.BrandID != nil {
			key = "brand:" + c.BrandID.String() + ":" + c.Currency
		} else {
			l := strings.ToLower(strings.TrimSpace(c.Label))
			if l == "" {
				continue
			}
			key = "label:" + l + ":" + c.Currency
		}
		groups[key] = append(groups[key], c)
	}

	out := []SubscriptionSuggestion{}
	for key, g := range groups {
		if len(g) < suggestionMinPurchases {
			continue
		}
		sort.SliceStable(g, func(i, j int) bool { return g[i].Date.Time.Before(g[j].Date.Time) })

		var sum int64
		for _, c := range g {
			sum += c.AmountCents
		}
		avg := float64(sum) / float64(len(g))
		if avg <= 0 {
			continue
		}
		okAmounts := true
		for _, c := range g {
			if math.Abs(float64(c.AmountCents)-avg) > avg*suggestionAmountTol {
				okAmounts = false
				break
			}
		}
		if !okAmounts {
			continue
		}

		unit := ""
		for _, p := range suggestionPeriods {
			all := true
			for i := 1; i < len(g); i++ {
				gap := g[i].Date.Time.Sub(g[i-1].Date.Time).Hours() / 24
				if math.Abs(gap-p.days) > p.days*suggestionGapTol {
					all = false
					break
				}
			}
			if all {
				unit = p.unit
				break
			}
		}
		if unit == "" {
			continue
		}

		ids := make([]uuid.UUID, len(g))
		for i, c := range g {
			ids[i] = c.ID
		}
		last := g[len(g)-1]
		out = append(out, SubscriptionSuggestion{
			Key:            key,
			BrandID:        last.BrandID,
			Label:          last.Label,
			Currency:       last.Currency,
			AvgAmountCents: int64(math.Round(avg)),
			IntervalUnit:   unit,
			IntervalCount:  1,
			PurchaseIDs:    ids,
			FirstDate:      g[0].Date,
			LastDate:       last.Date,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastDate.Time.Equal(out[j].LastDate.Time) {
			return out[i].LastDate.Time.After(out[j].LastDate.Time)
		}
		return out[i].Key < out[j].Key
	})
	return out
}
