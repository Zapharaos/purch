package purchases

import "github.com/google/uuid"

// Quantity rule for refunds and resales scoped to one article:
//   - the AMOUNT is what the user entered (never prorated by quantity);
//   - Quantity says how many units of the article the event covers;
//   - an event without Quantity covers every unit still held at that point
//     (whole remaining), events being taken in date order.
// A resale covering several articles has no quantity: it covers each of them
// whole. A refund / resale on the whole order does not consume units.

// unitEvent is a refund or a resale consuming units of one article.
type unitEvent struct {
	itemID   uuid.UUID
	quantity *int
	resale   bool
}

// FillItemUnits sets the refunded / resold / remaining units of each article.
func FillItemUnits(p *PurchaseWithRelations) {
	var events []unitEvent
	// Refunds and resales are already sorted by date; refunds first then resales
	// is a good enough order for the "whole remaining" fallback.
	for _, rf := range p.Refunds {
		if rf.ItemID != nil {
			events = append(events, unitEvent{itemID: *rf.ItemID, quantity: rf.Quantity})
		}
	}
	for _, rs := range p.Resales {
		if len(rs.ItemIDs) == 1 {
			events = append(events, unitEvent{itemID: rs.ItemIDs[0], quantity: rs.Quantity, resale: true})
		} else {
			for _, id := range rs.ItemIDs {
				events = append(events, unitEvent{itemID: id, resale: true})
			}
		}
	}
	index := make(map[uuid.UUID]int, len(p.Items))
	for i := range p.Items {
		it := &p.Items[i]
		it.RefundedQuantity, it.ResoldQuantity = 0, 0
		it.RemainingQuantity = max(it.Quantity, 0)
		index[it.ID] = i
	}
	for _, ev := range events {
		i, ok := index[ev.itemID]
		if !ok {
			continue
		}
		it := &p.Items[i]
		n := it.RemainingQuantity
		if ev.quantity != nil && *ev.quantity < n {
			n = *ev.quantity
		}
		if ev.resale {
			it.ResoldQuantity += n
		} else {
			it.RefundedQuantity += n
		}
		it.RemainingQuantity -= n
	}
}

// ExplicitUnits sums the explicit quantities of an article's refunds and
// single-article resales, leaving out one event (the one being written).
func ExplicitUnits(refunds []PurchaseRefund, resales []PurchaseResale, itemID, skip uuid.UUID) int {
	n := 0
	for _, rf := range refunds {
		if rf.ID != skip && rf.ItemID != nil && *rf.ItemID == itemID && rf.Quantity != nil {
			n += *rf.Quantity
		}
	}
	for _, rs := range resales {
		if rs.ID != skip && len(rs.ItemIDs) == 1 && rs.ItemIDs[0] == itemID && rs.Quantity != nil {
			n += *rs.Quantity
		}
	}
	return n
}
