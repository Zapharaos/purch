package purchases

import (
	"os"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

// setupDB migrates the test database (PURCH_TEST_DB_DSN) and returns a repository.
// It SKIPs without a DSN so `go test ./...` stays hermetic.
func setupDB(t *testing.T) (*sqlx.DB, Repository) {
	t.Helper()
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PURCH_TEST_DB_DSN not set; skipping purchases DB integration tests")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db, NewPostgresRepository(db)
}

func newTestUser(t *testing.T, db *sqlx.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := db.Exec(`INSERT INTO users (id, email, password, first_name, last_name, updated_at)
		VALUES ($1, $2, 'x', 'P', 'Test', now())`, id, "purchases-"+id.String()+"@example.test"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM users WHERE id = $1`, id) })
	return id
}

func amount(v int64) *int64 { return &v }

// Editing a purchase's items (as the purchase form does) must neither drop its
// shipping/discount lines nor recreate the kept items.
func TestPatchItemsKeepsAdjustments(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)
	one := 1

	id, err := repo.Create(user, PurchaseInput{
		Label: "Order", Currency: "EUR", Status: StatusPaid, CashbackStatus: CashbackNone,
		PurchasedAt: utils.NewDate(2026, 10, 2),
		Items: []PurchaseItemInput{
			{Label: "CPU", Quantity: 1, UnitPriceCents: 30000},
			{Label: "RAM", Quantity: 1, UnitPriceCents: 10000},
		},
		Adjustments: []PurchaseAdjustmentInput{
			{Type: AdjustmentShipping, AmountCents: amount(990)},
			{Type: AdjustmentDiscount, AmountCents: amount(1000), ItemIndex: &one},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	get := func() PurchaseWithRelations {
		t.Helper()
		p, found, err := repo.Get(user, id)
		if err != nil || !found {
			t.Fatalf("get: found=%v err=%v", found, err)
		}
		return p
	}
	p := get()
	if p.PriceCents != 39990 || len(p.Adjustments) != 2 {
		t.Fatalf("created: price=%d adjustments=%d", p.PriceCents, len(p.Adjustments))
	}
	cpu, ram := p.Items[0].ID, p.Items[1].ID

	// Items sent with their ids, no adjustments: everything is kept, price follows.
	if err := repo.Patch(user, id, PurchasePatch{Items: utils.Optional[[]PurchaseItemInput]{Present: true, Value: []PurchaseItemInput{
		{ID: &cpu, Label: "CPU", Quantity: 1, UnitPriceCents: 29000},
		{ID: &ram, Label: "RAM", Quantity: 1, UnitPriceCents: 10000},
	}}}); err != nil {
		t.Fatal(err)
	}
	p = get()
	if p.PriceCents != 38990 || len(p.Adjustments) != 2 || p.Items[0].ID != cpu || p.Items[1].ID != ram {
		t.Fatalf("after edit: price=%d adjustments=%d items=%+v", p.PriceCents, len(p.Adjustments), p.Items)
	}

	// Removing the RAM drops its own discount, keeps the order shipping.
	if err := repo.Patch(user, id, PurchasePatch{Items: utils.Optional[[]PurchaseItemInput]{Present: true, Value: []PurchaseItemInput{
		{ID: &cpu, Label: "CPU", Quantity: 1, UnitPriceCents: 29000},
	}}}); err != nil {
		t.Fatal(err)
	}
	p = get()
	if p.PriceCents != 29990 || len(p.Adjustments) != 1 || p.Adjustments[0].Type != AdjustmentShipping {
		t.Fatalf("after removal: price=%d adjustments=%+v", p.PriceCents, p.Adjustments)
	}

	// An explicit empty list still clears the adjustments.
	if err := repo.Patch(user, id, PurchasePatch{
		Items:       utils.Optional[[]PurchaseItemInput]{Present: true, Value: []PurchaseItemInput{{ID: &cpu, Label: "CPU", Quantity: 1, UnitPriceCents: 29000}}},
		Adjustments: utils.Optional[[]PurchaseAdjustmentInput]{Present: true, Value: []PurchaseAdjustmentInput{}},
	}); err != nil {
		t.Fatal(err)
	}
	p = get()
	if p.PriceCents != 29000 || len(p.Adjustments) != 0 {
		t.Fatalf("after clear: price=%d adjustments=%d", p.PriceCents, len(p.Adjustments))
	}
}
