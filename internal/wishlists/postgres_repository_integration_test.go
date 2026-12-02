package wishlists

import (
	"errors"
	"os"
	"testing"

	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

// setup migrates the test database (PURCH_TEST_DB_DSN) and installs the
// repository. It SKIPs without a DSN so `go test ./...` stays hermetic.
func setup(t *testing.T) (*sqlx.DB, Repository) {
	t.Helper()
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PURCH_TEST_DB_DSN not set; skipping wishlist DB integration tests")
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
	t.Cleanup(ReplaceGlobals(repo))
	return db, repo
}

func newUser(t *testing.T, db *sqlx.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := db.Exec(`INSERT INTO users (id, email, password, first_name, last_name, updated_at)
		VALUES ($1, $2, 'x', 'Alice', 'Martin', now())`, id, "wishlist-"+id.String()+"@example.test"); err != nil {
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

func item(label string) ItemInput {
	in := ItemInput{Label: label}
	in.Normalize()
	return in
}

func TestOwnershipIsolation(t *testing.T) {
	db, repo := setup(t)
	alice, bob := newUser(t, db), newUser(t, db)

	id, err := repo.Create(alice, Input{Name: "Noël", Visibility: VisibilityPrivate})
	must(t, err)
	if _, found, err := repo.Get(bob, id); err != nil || found {
		t.Fatalf("bob sees alice's wishlist: found=%v err=%v", found, err)
	}
	wantErr(t, repo.Update(bob, id, Input{Name: "x", Visibility: VisibilityPublic}), ErrNotFound)
	wantErr(t, repo.Delete(bob, id), ErrNotFound)
	_, err = repo.CreateItem(bob, id, item("Vélo"))
	wantErr(t, err, ErrNotFound)
	_, err = repo.ListItems(bob, id)
	wantErr(t, err, ErrNotFound)
}

func TestVisibilityAndShareToken(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db)

	id, err := repo.Create(alice, Input{Name: "Anniversaire", Visibility: VisibilityPrivate})
	must(t, err)
	w, _, err := repo.Get(alice, id)
	must(t, err)
	if w.ShareToken != nil {
		t.Fatal("a private wishlist has no token until published")
	}

	must(t, repo.Update(alice, id, Input{Name: "Anniversaire", Visibility: VisibilityPublic}))
	w, _, _ = repo.Get(alice, id)
	if w.ShareToken == nil {
		t.Fatal("publishing must mint a token")
	}
	token := *w.ShareToken
	pub, found, err := repo.GetPublic(token)
	must(t, err)
	if !found || pub.Name != "Anniversaire" || pub.OwnerName != "Alice M." {
		t.Fatalf("unexpected public view: %+v found=%v", pub, found)
	}

	// Back to private: the link is dead, but the token is kept.
	must(t, repo.Update(alice, id, Input{Name: "Anniversaire", Visibility: VisibilityPrivate}))
	if _, found, _ := repo.GetPublic(token); found {
		t.Fatal("private wishlist reachable by link")
	}
	must(t, repo.Update(alice, id, Input{Name: "Anniversaire", Visibility: VisibilityPublic}))
	if _, found, _ := repo.GetPublic(token); !found {
		t.Fatal("re-published wishlist should reuse its link")
	}

	// Regenerating invalidates the old link.
	must(t, repo.RegenerateToken(alice, id))
	if _, found, _ := repo.GetPublic(token); found {
		t.Fatal("old link still works after regeneration")
	}
	if _, found, _ := repo.GetPublic("unknown"); found {
		t.Fatal("unknown token resolved")
	}
}

func TestReservations(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db)

	id, err := repo.Create(alice, Input{Name: "Cadeaux", Visibility: VisibilityPublic})
	must(t, err)
	w, _, _ := repo.Get(alice, id)
	token := *w.ShareToken
	itemID, err := repo.CreateItem(alice, id, item("Livre"))
	must(t, err)

	release, err := repo.Reserve(token, itemID, "Tonton")
	must(t, err)
	_, err = repo.Reserve(token, itemID, "Tata")
	wantErr(t, err, ErrAlreadyReserved)

	pub, _, _ := repo.GetPublic(token)
	if len(pub.Items) != 1 || !pub.Items[0].Reserved {
		t.Fatalf("visitor should see the item reserved: %+v", pub.Items)
	}

	// The owner view carries no reservation data at all.
	detail, _, err := LoadDetail(alice, id)
	must(t, err)
	if len(detail.Items) != 1 {
		t.Fatalf("owner items: %+v", detail.Items)
	}

	wantErr(t, repo.Release(token, itemID, "wrong"), ErrNotReserved)
	must(t, repo.Release(token, itemID, release))
	pub, _, _ = repo.GetPublic(token)
	if pub.Items[0].Reserved {
		t.Fatal("reservation not released")
	}

	// A purchased item cannot be reserved; a private list cannot be reached.
	in := item("Livre")
	in.Purchased = true
	must(t, repo.UpdateItem(alice, id, itemID, in))
	_, err = repo.Reserve(token, itemID, "")
	wantErr(t, err, ErrItemNotReservable)
	must(t, repo.Update(alice, id, Input{Name: "Cadeaux", Visibility: VisibilityPrivate}))
	_, err = repo.Reserve(token, itemID, "")
	wantErr(t, err, ErrItemNotFound)
}

func TestReorderItems(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db)
	id, err := repo.Create(alice, Input{Name: "Ordre", Visibility: VisibilityPrivate})
	must(t, err)
	a, _ := repo.CreateItem(alice, id, item("A"))
	b, _ := repo.CreateItem(alice, id, item("B"))

	wantErr(t, repo.ReorderItems(alice, id, []uuid.UUID{a}), ErrItemOrder)
	wantErr(t, repo.ReorderItems(alice, id, []uuid.UUID{a, a}), ErrItemOrder)
	must(t, repo.ReorderItems(alice, id, []uuid.UUID{b, a}))
	items, err := repo.ListItems(alice, id)
	must(t, err)
	if items[0].ID != b || items[1].ID != a {
		t.Fatal("order not applied")
	}
}
