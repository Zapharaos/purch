package notebooks

import (
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/google/uuid"
)

// loadPurchases fetches the (non-deleted) purchases filed in the given notebooks,
// with their relations, and their base-currency projection.
func loadPurchases(userID uuid.UUID, notebookIDs []uuid.UUID) (map[uuid.UUID]purchases.PurchaseWithRelations, map[uuid.UUID]BaseAmounts, error) {
	byPurchase := map[uuid.UUID]purchases.PurchaseWithRelations{}
	if len(notebookIDs) == 0 {
		return byPurchase, map[uuid.UUID]BaseAmounts{}, nil
	}
	list, _, err := purchases.R().ListForExport(userID, purchases.ListFilter{NotebookIDs: notebookIDs})
	if err != nil {
		return nil, nil, err
	}
	ids := make([]uuid.UUID, 0, len(list))
	for _, p := range list {
		byPurchase[p.ID] = p
		ids = append(ids, p.ID)
	}
	base, err := R().BaseAmounts(userID, ids)
	if err != nil {
		return nil, nil, err
	}
	return byPurchase, base, nil
}

// loadSubscriptions fetches the subscriptions filed in the given entries.
func loadSubscriptions(userID uuid.UUID, entries []Entry) (map[uuid.UUID]purchases.Subscription, error) {
	out := map[uuid.UUID]purchases.Subscription{}
	for _, e := range entries {
		if e.SubscriptionID == nil {
			continue
		}
		if _, done := out[*e.SubscriptionID]; done {
			continue
		}
		sub, found, err := purchases.R().GetSubscription(userID, *e.SubscriptionID)
		if err != nil {
			return nil, err
		}
		if found {
			out[sub.ID] = sub
		}
	}
	return out, nil
}

// LoadDetail reads one notebook of the user with its sections, entries and totals.
func LoadDetail(userID, id uuid.UUID) (Detail, bool, error) {
	nb, found, err := R().Get(userID, id)
	if err != nil || !found {
		return Detail{}, found, err
	}
	sections, err := R().ListSections(userID, id)
	if err != nil {
		return Detail{}, false, err
	}
	entries, err := R().ListEntries(userID, []uuid.UUID{id})
	if err != nil {
		return Detail{}, false, err
	}
	byPurchase, base, err := loadPurchases(userID, []uuid.UUID{id})
	if err != nil {
		return Detail{}, false, err
	}
	subs, err := loadSubscriptions(userID, entries)
	if err != nil {
		return Detail{}, false, err
	}
	d := BuildDetail(nb, sections, entries, byPurchase, base, subs)
	ids := make([]uuid.UUID, 0, len(byPurchase))
	for pid := range byPurchase {
		ids = append(ids, pid)
	}
	images, err := R().ItemImages(userID, ids)
	if err != nil {
		return Detail{}, false, err
	}
	attachImages(&d, images)
	return d, true, nil
}

// attachImages sets the picture of each entry and of each listed item.
func attachImages(d *Detail, images map[uuid.UUID]uuid.UUID) {
	pick := func(id uuid.UUID) *uuid.UUID {
		if img, ok := images[id]; ok {
			return &img
		}
		return nil
	}
	for i := range d.Entries {
		e := &d.Entries[i]
		if e.ItemID != nil {
			e.ImageID = pick(*e.ItemID)
		}
		// Whole entries show the purchase's picture; an item without its own
		// picture falls back to it too.
		if e.ImageID == nil && e.PurchaseID != nil {
			e.ImageID = pick(*e.PurchaseID)
		}
		for j := range e.Items {
			e.Items[j].ImageID = pick(e.Items[j].ID)
		}
	}
}

// LoadSummaries reads every notebook of the user as a card with its totals.
func LoadSummaries(userID uuid.UUID) ([]Summary, error) {
	list, err := R().List(userID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for i, nb := range list {
		ids[i] = nb.ID
	}
	entries, err := R().ListEntries(userID, ids)
	if err != nil {
		return nil, err
	}
	byPurchase, base, err := loadPurchases(userID, ids)
	if err != nil {
		return nil, err
	}
	subs, err := loadSubscriptions(userID, entries)
	if err != nil {
		return nil, err
	}
	entriesBy := map[uuid.UUID][]Entry{}
	for _, e := range entries {
		entriesBy[e.NotebookID] = append(entriesBy[e.NotebookID], e)
	}
	out := make([]Summary, 0, len(list))
	for _, nb := range list {
		sections, err := R().ListSections(userID, nb.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, BuildSummary(BuildDetail(nb, sections, entriesBy[nb.ID], byPurchase, base, subs)))
	}
	return out, nil
}
