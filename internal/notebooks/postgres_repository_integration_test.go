package notebooks

import (
	"errors"
	"os"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	_ "github.com/lib/pq"
)

// setup migrates the test database (PURCH_TEST_DB_DSN) and installs the notebook
// and purchase repositories. It SKIPs without a DSN so `go test ./...` stays
// hermetic.
func setup(t *testing.T) (*sqlx.DB, Repository, purchases.Repository) {
	t.Helper()
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PURCH_TEST_DB_DSN not set; skipping notebook DB integration tests")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repo := NewPostgresRepository(db)
	prepo := purchases.NewPostgresRepository(db)
	t.Cleanup(ReplaceGlobals(repo))
	t.Cleanup(purchases.ReplaceGlobals(prepo))
	return db, repo, prepo
}

func newUser(t *testing.T, db *sqlx.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := db.Exec(`INSERT INTO users (id, email, password, first_name, last_name, updated_at)
		VALUES ($1, $2, 'x', 'Nb', 'Test', now())`, id, "notebook-"+id.String()+"@example.test"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM users WHERE id = $1`, id) })
	return id
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

// newOrder creates a purchase with two items (CPU 300, RAM 100) and returns the
// purchase with its relations.
func newOrder(t *testing.T, prepo purchases.Repository, userID uuid.UUID) purchases.PurchaseWithRelations {
	t.Helper()
	id, err := prepo.Create(userID, purchases.PurchaseInput{
		Label: "PC parts", Currency: "EUR", Status: purchases.StatusPaid, CashbackStatus: purchases.CashbackNone,
		PurchasedAt: utils.NewDate(2026, 3, 1),
		Items: []purchases.PurchaseItemInput{
			{Label: "CPU", Quantity: 1, UnitPriceCents: 30000},
			{Label: "RAM", Quantity: 1, UnitPriceCents: 10000},
		},
	})
	must(t, err)
	p, found, err := prepo.Get(userID, id)
	must(t, err)
	if !found || len(p.Items) != 2 {
		t.Fatalf("order not created: %+v", p)
	}
	return p
}

func TestNotebookLifecycle(t *testing.T) {
	db, repo, prepo := setup(t)
	alice, bob := newUser(t, db), newUser(t, db)

	in := Input{Name: "Mon PC", Currency: "EUR"}
	id, err := repo.Create(alice, in)
	must(t, err)

	// Bob cannot see nor touch Alice's notebook.
	if _, found, _ := repo.Get(bob, id); found {
		t.Fatal("bob sees alice's notebook")
	}
	wantErr(t, repo.Update(bob, id, in), ErrNotFound)
	_, err = repo.CreateSection(bob, id, SectionInput{Name: "CPU"})
	wantErr(t, err, ErrNotFound)

	// Sections: unique names (case-insensitive) within the notebook.
	cpu, err := repo.CreateSection(alice, id, SectionInput{Name: "CPU"})
	must(t, err)
	ram, err := repo.CreateSection(alice, id, SectionInput{Name: "RAM"})
	must(t, err)
	_, err = repo.CreateSection(alice, id, SectionInput{Name: "cpu"})
	wantErr(t, err, ErrSectionNameTaken)
	must(t, repo.ReorderSections(alice, id, []uuid.UUID{ram, cpu}))
	wantErr(t, repo.ReorderSections(alice, id, []uuid.UUID{ram}), ErrSectionOrder)
	sections, err := repo.ListSections(alice, id)
	must(t, err)
	if len(sections) != 2 || sections[0].ID != ram {
		t.Fatalf("sections not reordered: %+v", sections)
	}

	order := newOrder(t, prepo, alice)
	cpuItem, ramItem := order.Items[0].ID, order.Items[1].ID

	// Bob cannot file Alice's purchase in his own notebook.
	bobNb, err := repo.Create(bob, in)
	must(t, err)
	_, err = repo.AddEntries(bob, bobNb, EntryInput{PurchaseID: order.ID})
	wantErr(t, err, ErrPurchaseNotFound)

	// File the items separately, then refuse the whole purchase (double count).
	_, err = repo.AddEntries(alice, id, EntryInput{PurchaseID: order.ID, ItemIDs: []uuid.UUID{cpuItem}, SectionID: &cpu})
	must(t, err)
	_, err = repo.AddEntries(alice, id, EntryInput{PurchaseID: order.ID, ItemIDs: []uuid.UUID{ramItem}, SectionID: &ram})
	must(t, err)
	_, err = repo.AddEntries(alice, id, EntryInput{PurchaseID: order.ID})
	wantErr(t, err, ErrEntryConflict)
	_, err = repo.AddEntries(alice, id, EntryInput{PurchaseID: order.ID, ItemIDs: []uuid.UUID{cpuItem}})
	wantErr(t, err, ErrEntryConflict)
	_, err = repo.AddEntries(alice, id, EntryInput{PurchaseID: order.ID, ItemIDs: []uuid.UUID{uuid.New()}})
	wantErr(t, err, ErrItemInvalid)
	// A section of another notebook is refused.
	otherSec, err := repo.CreateSection(bob, bobNb, SectionInput{Name: "X"})
	must(t, err)
	_, err = repo.AddEntries(alice, id, EntryInput{PurchaseID: newOrder(t, prepo, alice).ID, SectionID: &otherSec})
	wantErr(t, err, ErrSectionNotFound)

	// The purchase stays in the global list and is found by the notebook filter.
	list, _, err := prepo.List(alice, purchases.ListFilter{NotebookIDs: []uuid.UUID{id}})
	must(t, err)
	if len(list) != 1 || list[0].ID != order.ID || len(list[0].Notebooks) != 1 || list[0].Notebooks[0].Name != "Mon PC" {
		t.Fatalf("notebook filter/badges: %+v", list)
	}

	// Editing the purchase with item ids keeps the item links.
	must(t, prepo.Patch(alice, order.ID, purchases.PurchasePatch{Items: utils.Optional[[]purchases.PurchaseItemInput]{
		Present: true,
		Value: []purchases.PurchaseItemInput{
			{ID: &cpuItem, Label: "CPU (boxed)", Quantity: 1, UnitPriceCents: 29000},
			{ID: &ramItem, Label: "RAM", Quantity: 1, UnitPriceCents: 10000},
		},
	}}))
	detail, found, err := LoadDetail(alice, id)
	must(t, err)
	if !found || len(detail.Entries) != 2 {
		t.Fatalf("entries lost on edit: %+v", detail.Entries)
	}
	if detail.Totals.ByCurrency[0].PriceCents != 39000 {
		t.Fatalf("total = %d, want 39000", detail.Totals.ByCurrency[0].PriceCents)
	}

	// Removing an item from the purchase drops its entry only.
	must(t, prepo.Patch(alice, order.ID, purchases.PurchasePatch{Items: utils.Optional[[]purchases.PurchaseItemInput]{
		Present: true,
		Value:   []purchases.PurchaseItemInput{{ID: &cpuItem, Label: "CPU", Quantity: 1, UnitPriceCents: 29000}},
	}}))
	entries, err := repo.ListEntries(alice, []uuid.UUID{id})
	must(t, err)
	if len(entries) != 1 || entries[0].ItemID == nil || *entries[0].ItemID != cpuItem {
		t.Fatalf("after item removal: %+v", entries)
	}

	// Move the entry out of its section, then delete the section.
	var noSection *uuid.UUID
	must(t, repo.UpdateEntry(alice, id, entries[0].ID, EntryPatch{
		SectionID: utils.Optional[*uuid.UUID]{Present: true, Value: noSection},
		Note:      utils.Optional[string]{Present: true, Value: "boxed"},
	}))
	must(t, repo.UpdateEntry(alice, id, entries[0].ID, EntryPatch{SectionID: utils.Optional[*uuid.UUID]{Present: true, Value: &cpu}}))
	must(t, repo.DeleteSection(alice, id, cpu))
	entries, err = repo.ListEntries(alice, []uuid.UUID{id})
	must(t, err)
	if entries[0].SectionID != nil || entries[0].Note != "boxed" {
		t.Fatalf("entry after section delete: %+v", entries[0])
	}

	// Status: in_use by default, then retired; only in-use parts count as current.
	if entries[0].Status != StatusInUse {
		t.Fatalf("default status = %q", entries[0].Status)
	}
	// The return statuses pass the DB constraint.
	for _, st := range []string{StatusReturned, StatusRefunded} {
		must(t, repo.UpdateEntry(alice, id, entries[0].ID, EntryPatch{Status: utils.Optional[string]{Present: true, Value: st}}))
	}
	must(t, repo.UpdateEntry(alice, id, entries[0].ID, EntryPatch{Status: utils.Optional[string]{Present: true, Value: StatusSold}}))
	must(t, prepo.CreateResale(purchases.PurchaseResale{
		PurchaseID: order.ID, UserID: alice, ItemIDs: []uuid.UUID{cpuItem}, AmountCents: 0, Buyer: "Cécile",
		SoldAt: utils.NewDate(2026, 11, 1),
	}))
	detail, _, err = LoadDetail(alice, id)
	must(t, err)
	if detail.Current.EntryCount != 0 || detail.Totals.EntryCount != 1 || detail.Entries[0].Status != StatusSold {
		t.Fatalf("after status change: current=%+v totals=%+v", detail.Current, detail.Totals)
	}
	if len(detail.Entries[0].Resales) != 1 || detail.Entries[0].Resales[0].Buyer != "Cécile" {
		t.Fatalf("entry resales: %+v", detail.Entries[0].Resales)
	}

	where, err := repo.PurchaseEntries(alice, order.ID)
	must(t, err)
	if len(where) != 1 || where[0].NotebookName != "Mon PC" {
		t.Fatalf("purchase entries: %+v", where)
	}
	if where, _ := repo.PurchaseEntries(bob, order.ID); len(where) != 0 {
		t.Fatalf("bob sees alice's entries: %+v", where)
	}

	// Archive, summaries, delete.
	in.Archived = true
	must(t, repo.Update(alice, id, in))
	summaries, err := LoadSummaries(alice)
	must(t, err)
	if len(summaries) != 1 || summaries[0].ArchivedAt == nil || summaries[0].PurchaseCount != 1 {
		t.Fatalf("summaries: %+v", summaries)
	}
	must(t, repo.DeleteEntry(alice, id, entries[0].ID))
	wantErr(t, repo.DeleteEntry(alice, id, entries[0].ID), ErrEntryNotFound)
	must(t, repo.Delete(alice, id))
	wantErr(t, repo.Delete(alice, id), ErrNotFound)
	if _, found, _ := prepo.Get(alice, order.ID); !found {
		t.Fatal("deleting the notebook removed the purchase")
	}
}

func TestNotebookSubscriptionEntries(t *testing.T) {
	db, repo, prepo := setup(t)
	alice, bob := newUser(t, db), newUser(t, db)

	nb, err := repo.Create(alice, Input{Name: "NAS", Currency: "EUR"})
	must(t, err)
	subID := uuid.New()
	_, err = db.Exec(`INSERT INTO purchase_subscriptions
		(id, user_id, label, currency, amount_cents, interval_unit, interval_count, next_occurrence_at, start_at, status, updated_at)
		VALUES ($1, $2, 'Cloud backup', 'EUR', 1200, 'year', 1, '2027-01-10', '2025-01-10', 'active', now())`, subID, alice)
	must(t, err)

	// Two charges generated by the subscription, one unrelated purchase.
	charge1, charge2, other := newOrder(t, prepo, alice), newOrder(t, prepo, alice), newOrder(t, prepo, alice)
	_, err = db.Exec(`UPDATE purchases SET subscription_id = $1 WHERE id = ANY($2::uuid[])`,
		subID, pq.Array([]string{charge1.ID.String(), charge2.ID.String()}))
	must(t, err)

	// Bob cannot file Alice's subscription.
	bobNb, err := repo.Create(bob, Input{Name: "Bob", Currency: "EUR"})
	must(t, err)
	_, err = repo.AddEntries(bob, bobNb, EntryInput{SubscriptionID: &subID})
	wantErr(t, err, ErrSubscriptionNotFound)

	subEntryIDs, err := repo.AddEntries(alice, nb, EntryInput{SubscriptionID: &subID, IncludeCharges: true})
	must(t, err)
	_, err = repo.AddEntries(alice, nb, EntryInput{SubscriptionID: &subID})
	wantErr(t, err, ErrEntryConflict)
	// A purchase entry next to it still works (whole-purchase uniqueness ignores
	// subscription entries).
	_, err = repo.AddEntries(alice, nb, EntryInput{PurchaseID: other.ID})
	must(t, err)

	// The notebook filter lists the subscription's charges too.
	list, _, err := prepo.ListForExport(alice, purchases.ListFilter{NotebookIDs: []uuid.UUID{nb}})
	must(t, err)
	if len(list) != 3 {
		t.Fatalf("notebook filter returned %d purchases, want 3", len(list))
	}

	detail, found, err := LoadDetail(alice, nb)
	must(t, err)
	if !found || len(detail.Entries) != 2 {
		t.Fatalf("detail entries: %+v", detail.Entries)
	}
	var subEntry *EntryDetail
	for i := range detail.Entries {
		if detail.Entries[i].Subscription != nil {
			subEntry = &detail.Entries[i]
		}
	}
	if subEntry == nil || subEntry.Label != "Cloud backup" || subEntry.Subscription.OccurrenceCount != 2 ||
		subEntry.Amounts.PriceCents != charge1.PriceCents+charge2.PriceCents {
		t.Fatalf("subscription entry: %+v", subEntry)
	}
	if len(detail.Recurring) != 1 || detail.Recurring[0].MonthlyCents != 100 {
		t.Fatalf("recurring: %+v", detail.Recurring)
	}

	where, err := repo.SubscriptionEntries(alice, subID)
	must(t, err)
	if len(where) != 1 || where[0].NotebookName != "NAS" {
		t.Fatalf("subscription entries: %+v", where)
	}
	summaries, err := LoadSummaries(alice)
	must(t, err)
	if len(summaries) != 1 || summaries[0].SubscriptionCount != 1 || summaries[0].PurchaseCount != 1 {
		t.Fatalf("summaries: %+v", summaries)
	}

	// As a single subscription line, the charges leave the totals and the
	// notebook filter; the running monthly cost stays.
	must(t, repo.UpdateEntry(alice, nb, subEntryIDs[0], EntryPatch{IncludeCharges: utils.Optional[bool]{Present: true, Value: false}}))
	detail, _, err = LoadDetail(alice, nb)
	must(t, err)
	for _, e := range detail.Entries {
		if e.Subscription != nil && (e.Subscription.OccurrenceCount != 0 || e.Amounts.PriceCents != 0 || e.IncludeCharges) {
			t.Fatalf("single subscription line: %+v", e)
		}
	}
	if len(detail.Recurring) != 1 || detail.Recurring[0].MonthlyCents != 100 {
		t.Fatalf("recurring (single line): %+v", detail.Recurring)
	}
	if len(detail.Totals.ByCurrency) != 1 || detail.Totals.ByCurrency[0].PriceCents != other.PriceCents {
		t.Fatalf("totals (single line): %+v", detail.Totals)
	}
	list, _, err = prepo.ListForExport(alice, purchases.ListFilter{NotebookIDs: []uuid.UUID{nb}})
	must(t, err)
	if len(list) != 1 {
		t.Fatalf("notebook filter (single line) returned %d purchases, want 1", len(list))
	}

	// Deleting the subscription removes its entry.
	_, err = db.Exec(`DELETE FROM purchase_subscriptions WHERE id = $1`, subID)
	must(t, err)
	entries, err := repo.ListEntries(alice, []uuid.UUID{nb})
	must(t, err)
	if len(entries) != 1 {
		t.Fatalf("entries after subscription delete: %+v", entries)
	}
}
