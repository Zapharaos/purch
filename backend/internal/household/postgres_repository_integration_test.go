package household

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

// setup migrates the test database (PURCH_TEST_DB_DSN) and returns a repository.
// It SKIPs without a DSN so the default `go test ./...` stays hermetic.
func setup(t *testing.T) (*sqlx.DB, Repository) {
	t.Helper()
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PURCH_TEST_DB_DSN not set; skipping household DB integration tests")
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

func newUser(t *testing.T, db *sqlx.DB, first string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := db.Exec(`INSERT INTO users (id, email, password, first_name, last_name, updated_at)
		VALUES ($1, $2, 'x', $3, 'Test', now())`, id, "household-"+id.String()+"@example.test", first); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM users WHERE id = $1`, id) })
	return id
}

func newPurchase(t *testing.T, db *sqlx.DB, owner uuid.UUID, label string, cents int64) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := db.Exec(`INSERT INTO purchases (id, user_id, label, currency, price_cents, status, purchased_at, updated_at, created_at)
		VALUES ($1, $2, $3, 'EUR', $4, 'paid', CURRENT_DATE, now(), now())`, id, owner, label, cents); err != nil {
		t.Fatalf("insert purchase: %v", err)
	}
	return id
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestHouseholdLifecycle(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db, "Alice")
	bob := newUser(t, db, "Bob")
	stranger := newUser(t, db, "Eve")

	hid, err := repo.Create(alice, "Maison")
	must(t, err)
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM households WHERE id = $1`, hid) })

	// Only privileged members invite; a pending invitation blocks a duplicate.
	if _, err := repo.CreateInvitation(hid, bob, stranger, time.Now().Add(time.Hour)); !errors.Is(err, ErrNotMember) {
		t.Fatalf("non-member invite: got %v", err)
	}
	inv, err := repo.CreateInvitation(hid, alice, bob, time.Now().Add(time.Hour))
	must(t, err)
	if _, err := repo.CreateInvitation(hid, alice, bob, time.Now().Add(time.Hour)); !errors.Is(err, ErrInvitationAlreadyPending) {
		t.Fatalf("duplicate invite: got %v", err)
	}
	mine, err := repo.ListMyInvitations(bob)
	must(t, err)
	if len(mine) != 1 || mine[0].HouseholdName != "Maison" || mine[0].InvitedByName != "Alice Test" {
		t.Fatalf("bob invitations: %+v", mine)
	}
	if _, err := repo.AcceptInvitation(inv, stranger); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("accept by someone else: got %v", err)
	}
	got, err := repo.AcceptInvitation(inv, bob)
	must(t, err)
	if got != hid {
		t.Fatalf("accepted household %s, want %s", got, hid)
	}
	if _, err := repo.AcceptInvitation(inv, bob); !errors.Is(err, ErrInvitationUsed) {
		t.Fatalf("second accept: got %v", err)
	}

	// New purchases are auto-shared (trigger) unless the member opted out.
	shared := newPurchase(t, db, bob, "Lave-linge", 49900)
	must(t, repo.SetShareNewPurchases(hid, bob, false))
	private := newPurchase(t, db, bob, "Cadeau surprise", 8000)

	if owner, ok, err := repo.SharedPurchaseOwner(alice, hid, shared); err != nil || !ok || owner != bob {
		t.Fatalf("alice sees bob's shared purchase: owner=%s ok=%v err=%v", owner, ok, err)
	}
	if _, ok, _ := repo.SharedPurchaseOwner(alice, hid, private); ok {
		t.Fatal("opted-out purchase must not be shared")
	}
	if _, ok, _ := repo.SharedPurchaseOwner(stranger, hid, shared); ok {
		t.Fatal("a non-member must not see household purchases")
	}

	// Explicit sharing: owner only, households the owner belongs to only.
	if err := repo.SetPurchaseHouseholds(alice, private, []uuid.UUID{hid}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("share someone else's purchase: got %v", err)
	}
	other, err := repo.Create(stranger, "Ailleurs")
	must(t, err)
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM households WHERE id = $1`, other) })
	if err := repo.SetPurchaseHouseholds(bob, private, []uuid.UUID{other}); !errors.Is(err, ErrNotMember) {
		t.Fatalf("share with a foreign household: got %v", err)
	}
	must(t, repo.SetPurchaseHouseholds(bob, private, []uuid.UUID{hid}))

	page, err := repo.ListPurchases(hid, PurchaseFilter{})
	must(t, err)
	if page.Total != 2 || page.Items[0].OwnerName != "Bob Test" {
		t.Fatalf("feed: %+v", page)
	}
	page, err = repo.ListPurchases(hid, PurchaseFilter{Query: "linge"})
	must(t, err)
	if page.Total != 1 || page.Items[0].ID != shared {
		t.Fatalf("search: %+v", page)
	}
	sum, err := repo.Summary(hid, nil, nil)
	must(t, err)
	if len(sum.Members) != 1 || sum.Members[0].PriceCents != 57900 || sum.Members[0].Count != 2 {
		t.Fatalf("summary: %+v", sum)
	}

	// Soft-deleted purchases disappear from the feed.
	_, err = db.Exec(`UPDATE purchases SET deleted_at = now() WHERE id = $1`, private)
	must(t, err)
	page, err = repo.ListPurchases(hid, PurchaseFilter{})
	must(t, err)
	if page.Total != 1 {
		t.Fatalf("feed after soft delete: %d", page.Total)
	}

	// The owner cannot leave while members remain and nobody else can manage.
	if err := repo.Leave(hid, alice); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("owner leaving: got %v", err)
	}
	if err := repo.RemoveMember(hid, bob, alice); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member removing owner: got %v", err)
	}

	// Leaving drops the member's shares with the household.
	must(t, repo.Leave(hid, bob))
	var n int
	must(t, db.QueryRow(`SELECT COUNT(*) FROM purchase_household_shares WHERE household_id = $1`, hid).Scan(&n))
	if n != 0 {
		t.Fatalf("shares left after leaving: %d", n)
	}
	// The last member leaving deletes the household.
	must(t, repo.Leave(hid, alice))
	if _, found, err := repo.Get(alice, hid); err != nil || found {
		t.Fatalf("household should be gone: found=%v err=%v", found, err)
	}
}
