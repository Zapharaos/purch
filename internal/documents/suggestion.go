package documents

import (
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/invoiceai"
	"github.com/Zapharaos/purch-backend/internal/purchases"
)

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// toCents converts a decimal amount to integer cents (nil stays nil).
func toCents(v *float64) *int64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	c := int64(math.Round(*v * 100))
	return &c
}

// validDate keeps a real calendar date in YYYY-MM-DD form, else "".
func validDate(s *string) string {
	if s == nil || !isoDate.MatchString(strings.TrimSpace(*s)) {
		return ""
	}
	d := strings.TrimSpace(*s)
	if _, err := time.Parse("2006-01-02", d); err != nil {
		return ""
	}
	return d
}

func clean(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// statusByDocument is the purchase status implied by the kind of document.
var statusByDocument = map[string]string{
	"order_confirmation": purchases.StatusOrdered,
	"invoice":            purchases.StatusPaid,
	"shipping_notice":    purchases.StatusPaid,
	"receipt":            purchases.StatusReceived, // a till receipt: bought and taken home
}

// ToSuggestion turns what the model read into a purchase-form prefill. It only
// keeps values the form can use as is: well-formed dates and currency codes,
// positive amounts, and item lines when they add up to the charged total (taking
// itemized shipping and discount into account) — otherwise the lines go into the
// note and the total is used alone, so the saved price is always what was paid.
func ToSuggestion(x invoiceai.Extraction) Suggestion {
	s := Suggestion{
		DocumentType:   x.DocumentType,
		Label:          strings.TrimSpace(x.Label),
		Platform:       clean(x.Merchant),
		Brand:          clean(x.Brand),
		OrderNumber:    clean(x.OrderNumber),
		PurchasedAt:    validDate(x.PurchaseDate),
		PaymentMethod:  clean(x.PaymentMethod),
		ReturnDeadline: validDate(x.ReturnDeadline),
		WarrantyUntil:  validDate(x.WarrantyUntil),
		Link:           clean(x.ProductURL),
		Status:         statusByDocument[x.DocumentType],
		PriceCents:     toCents(x.Total),
		ShippingCents:  toCents(x.Shipping),
		DiscountCents:  toCents(x.Discount),
	}
	if cur := strings.ToUpper(clean(x.Currency)); len(cur) == 3 {
		s.Currency = cur
	}
	if !strings.HasPrefix(strings.ToLower(s.Link), "http://") && !strings.HasPrefix(strings.ToLower(s.Link), "https://") {
		s.Link = ""
	}
	for _, p := range []**int64{&s.PriceCents, &s.ShippingCents, &s.DiscountCents} {
		if *p != nil && **p < 0 {
			*p = nil
		}
	}

	var notes []string
	if n := clean(x.Notes); n != "" {
		notes = append(notes, n)
	}
	if d := validDate(x.ExpectedDeliveryDate); d != "" {
		notes = append(notes, "Livraison : "+d)
	}

	items, sum, complete := make([]SuggestedItem, 0, len(x.Items)), int64(0), len(x.Items) > 0
	var lines []string
	for _, it := range x.Items {
		label := strings.TrimSpace(it.Label)
		if label == "" {
			continue
		}
		qty := it.Quantity
		if qty < 1 {
			qty = 1
		}
		unit := toCents(it.UnitPrice)
		if unit == nil || *unit < 0 {
			complete = false
			lines = append(lines, label)
		} else {
			sum += int64(qty) * *unit
			lines = append(lines, label)
		}
		items = append(items, SuggestedItem{Label: label, Quantity: qty, UnitPriceCents: unit})
	}
	expected := sum
	if s.ShippingCents != nil {
		expected += *s.ShippingCents
	}
	if s.DiscountCents != nil {
		expected -= *s.DiscountCents
	}
	// Lines are kept only when they explain the charged total to the cent and
	// nothing else adjusts the price (the form has no shipping/discount fields).
	if complete && s.PriceCents != nil && expected == *s.PriceCents && s.ShippingCents == nil && s.DiscountCents == nil && len(items) > 1 {
		s.Items = items
	} else if len(items) > 1 {
		notes = append(notes, "Articles : "+strings.Join(lines, ", "))
	}
	if s.PriceCents == nil && complete && len(items) > 0 {
		v := expected
		s.PriceCents = &v
	}
	if s.Label == "" && len(items) > 0 {
		s.Label = items[0].Label
	}
	s.Note = strings.Join(notes, "\n")
	return s
}
