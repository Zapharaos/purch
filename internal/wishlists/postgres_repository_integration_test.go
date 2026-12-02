package wishlists

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

// setup migrates the test database (PURCH_TEST_DB_DSN) and installs the
// repositories and a temp-dir storage. It SKIPs without a DSN so `go test ./...`
// stays hermetic.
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
	t.Cleanup(purchases.ReplaceGlobals(purchases.NewPostgresRepository(db)))
	t.Cleanup(storage.ReplaceGlobals(storage.NewLocalStorage(t.TempDir())))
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

func publicList(t *testing.T, repo Repository, user uuid.UUID, name string) (uuid.UUID, string) {
	t.Helper()
	in := Input{Name: name, Visibility: VisibilityPublic}
	in.Normalize()
	id, err := repo.Create(user, in)
	must(t, err)
	w, _, err := repo.Get(user, id)
	must(t, err)
	return id, *w.ShareToken
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	must(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestOwnershipIsolation(t *testing.T) {
	db, repo := setup(t)
	alice, bob := newUser(t, db), newUser(t, db)

	id, err := repo.Create(alice, Input{Name: "Noël", Visibility: VisibilityPrivate, Currency: "EUR"})
	must(t, err)
	if _, found, err := repo.Get(bob, id); err != nil || found {
		t.Fatalf("bob sees alice's wishlist: found=%v err=%v", found, err)
	}
	wantErr(t, repo.Update(bob, id, Input{Name: "x", Visibility: VisibilityPublic, Currency: "EUR"}), ErrNotFound)
	_, err = repo.Delete(bob, id)
	wantErr(t, err, ErrNotFound)
	_, err = repo.CreateItem(bob, id, item("Vélo"))
	wantErr(t, err, ErrNotFound)
	_, err = repo.CreateSection(bob, id, SectionInput{Title: "x"})
	wantErr(t, err, ErrNotFound)
	_, err = repo.SetImage(bob, ImageTarget{Kind: ImageCover, WishlistID: id}, ImageRef{Key: "k", Mime: "image/png"})
	wantErr(t, err, ErrNotFound)
}

func TestVisibilityAndShareToken(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db)

	id, token := publicList(t, repo, alice, "Anniversaire")
	pub, found, err := repo.GetPublic(token)
	must(t, err)
	if !found || pub.Name != "Anniversaire" || pub.OwnerName != "Alice M." {
		t.Fatalf("unexpected public view: %+v found=%v", pub, found)
	}

	priv := Input{Name: "Anniversaire", Visibility: VisibilityPrivate}
	priv.Normalize()
	must(t, repo.Update(alice, id, priv))
	if _, found, _ := repo.GetPublic(token); found {
		t.Fatal("private wishlist reachable by link")
	}
	pubIn := Input{Name: "Anniversaire", Visibility: VisibilityPublic}
	pubIn.Normalize()
	must(t, repo.Update(alice, id, pubIn))
	if _, found, _ := repo.GetPublic(token); !found {
		t.Fatal("re-published wishlist should reuse its link")
	}
	must(t, repo.RegenerateToken(alice, id))
	if _, found, _ := repo.GetPublic(token); found {
		t.Fatal("old link still works after regeneration")
	}
}

func TestSectionsTagsAndItems(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db)
	id, token := publicList(t, repo, alice, "Maison")
	other, _ := publicList(t, repo, alice, "Autre")

	sec, err := repo.CreateSection(alice, id, SectionInput{Title: "Cuisine"})
	must(t, err)
	foreignSec, err := repo.CreateSection(alice, other, SectionInput{Title: "Ailleurs"})
	must(t, err)

	in := item("Poêle")
	in.SectionID = &sec
	in.Tags = []string{" Cuisine ", "cuisine", "Inox"}
	in.Normalize()
	itemID, err := repo.CreateItem(alice, id, in)
	must(t, err)

	bad := item("x")
	bad.SectionID = &foreignSec
	_, err = repo.CreateItem(alice, id, bad)
	wantErr(t, err, ErrSectionNotFound)

	detail, _, err := LoadDetail(alice, id)
	must(t, err)
	if len(detail.Items) != 1 || detail.Items[0].SectionID == nil || *detail.Items[0].SectionID != sec {
		t.Fatalf("item section: %+v", detail.Items)
	}
	if got := detail.Items[0].Tags; len(got) != 2 || got[0] != "cuisine" || got[1] != "inox" {
		t.Fatalf("tags: %v", got)
	}
	if len(detail.Tags) != 2 || len(detail.Sections) != 1 {
		t.Fatalf("detail: %+v", detail)
	}

	// Deleting the section keeps the item, without section.
	_, err = repo.DeleteSection(alice, id, sec)
	must(t, err)
	it, _, err := repo.GetItem(alice, id, itemID)
	must(t, err)
	if it.SectionID != nil {
		t.Fatal("item still in deleted section")
	}
	pub, _, _ := repo.GetPublic(token)
	if len(pub.Sections) != 0 || len(pub.Tags) != 2 {
		t.Fatalf("public: %+v", pub)
	}
}

func TestImages(t *testing.T) {
	db, repo := setup(t)
	alice, bob := newUser(t, db), newUser(t, db)
	id, token := publicList(t, repo, alice, "Photos")
	itemID, err := repo.CreateItem(alice, id, item("Lampe"))
	must(t, err)

	cover := ImageTarget{Kind: ImageCover, WishlistID: id}
	must(t, UploadImage(alice, cover, bytes.NewReader(pngBytes(t))))
	wantErr(t, UploadImage(alice, cover, bytes.NewReader([]byte("<svg/>"))), ErrImageType)
	_, _, err = OpenImage(bob, cover)
	wantErr(t, err, ErrNotFound)

	ref, rc, err := OpenPublicImage(token, ImageCover, uuid.Nil)
	must(t, err)
	_ = rc.Close()
	if ref.Mime != "image/png" {
		t.Fatalf("mime: %q", ref.Mime)
	}

	// Preview images are adopted from the user's own temp area only.
	previewID, err := StorePreviewImage(alice, bytes.NewReader(pngBytes(t)))
	must(t, err)
	wantErr(t, AdoptPreviewImage(bob, id, itemID, previewID), ErrPreviewImage)
	wantErr(t, AdoptPreviewImage(alice, id, itemID, "../../etc/passwd"), ErrPreviewImage)
	must(t, AdoptPreviewImage(alice, id, itemID, previewID))
	it, _, _ := repo.GetItem(alice, id, itemID)
	if !it.HasImage {
		t.Fatal("preview image not adopted")
	}

	// Private wishlist: no public images.
	priv := Input{Name: "Photos", Visibility: VisibilityPrivate}
	priv.Normalize()
	must(t, repo.Update(alice, id, priv))
	_, _, err = OpenPublicImage(token, ImageItem, itemID)
	wantErr(t, err, ErrImageNotFound)

	keys, err := repo.Delete(alice, id)
	must(t, err)
	if len(keys) != 2 {
		t.Fatalf("blob keys on delete: %v", keys)
	}
}

func TestContributions(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db)
	id, token := publicList(t, repo, alice, "Cadeaux")

	glasses := item("Verres")
	glasses.Quantity = 6
	glassesID, err := repo.CreateItem(alice, id, glasses)
	must(t, err)
	gift := item("Vélo")
	gift.GroupGift = true
	gift.Normalize()
	giftID, err := repo.CreateItem(alice, id, gift)
	must(t, err)

	release, err := repo.Reserve(token, glassesID, ReserveInput{Name: "Tonton", Quantity: 4})
	must(t, err)
	_, err = repo.Reserve(token, glassesID, ReserveInput{Quantity: 3})
	wantErr(t, err, ErrNotEnoughLeft)

	// Concurrent reservations never over-book.
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := repo.Reserve(token, glassesID, ReserveInput{Quantity: 1}); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 2 {
		t.Fatalf("concurrent reservations: %d succeeded, want 2", ok)
	}
	_, err = repo.Reserve(token, glassesID, ReserveInput{Quantity: 1})
	wantErr(t, err, ErrAlreadyReserved)

	for range 3 {
		_, err := repo.Reserve(token, giftID, ReserveInput{Name: "Ami", Quantity: 5, Message: "Joyeux anniversaire"})
		must(t, err)
	}

	pub, _, _ := repo.GetPublic(token)
	for _, it := range pub.Items {
		switch it.ID {
		case glassesID:
			if it.ReservedQty != 6 || !it.Full {
				t.Fatalf("glasses: %+v", it)
			}
			if len(it.ReservedBy) != 0 {
				t.Fatalf("names leaked in surprise mode: %v", it.ReservedBy)
			}
		case giftID:
			if it.Contributors != 3 || it.Full {
				t.Fatalf("group gift: %+v", it)
			}
		}
	}

	// Surprise mode on (default): the owner sees nothing.
	detail, _, _ := LoadDetail(alice, id)
	for _, it := range detail.Items {
		if len(it.Contributions) != 0 {
			t.Fatal("contributions leaked in surprise mode")
		}
	}
	show := Input{Name: "Cadeaux", Visibility: VisibilityPublic, ShowReservations: true}
	show.Normalize()
	must(t, repo.Update(alice, id, show))
	detail, _, _ = LoadDetail(alice, id)
	total := 0
	for _, it := range detail.Items {
		total += len(it.Contributions)
	}
	if total != 6 {
		t.Fatalf("contributions shown: %d, want 6", total)
	}
	// Surprise mode off: visitors see who reserved (named reservations only).
	pub, _, _ = repo.GetPublic(token)
	for _, it := range pub.Items {
		if it.ID == glassesID && (len(it.ReservedBy) != 1 || it.ReservedBy[0] != "Tonton") {
			t.Fatalf("glasses reserved by: %v", it.ReservedBy)
		}
	}

	wantErr(t, repo.Release(token, glassesID, "wrong"), ErrNotReserved)
	must(t, repo.Release(token, glassesID, release))

	// An ended wishlist freezes reservations.
	ended := Input{Name: "Cadeaux", Visibility: VisibilityPublic,
		EventDate: utils.Date{Time: time.Now().AddDate(0, 0, -(EndedGraceDays + 2))}}
	ended.Normalize()
	must(t, repo.Update(alice, id, ended))
	_, err = repo.Reserve(token, glassesID, ReserveInput{Quantity: 1})
	wantErr(t, err, ErrWishlistEnded)
}

func TestPurchaseLink(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db)
	id, _ := publicList(t, repo, alice, "Achats")
	in := item("Casque")
	price := int64(15000)
	in.PriceCents = &price
	in.Link = "https://example.com/casque"
	itemID, err := repo.CreateItem(alice, id, in)
	must(t, err)

	purchaseID, err := PurchaseItem(alice, id, itemID)
	must(t, err)
	p, found, err := purchases.R().Get(alice, purchaseID)
	must(t, err)
	if !found || p.Label != "Casque" || p.PriceCents != 15000 {
		t.Fatalf("purchase: %+v", p.Purchase)
	}
	_, err = PurchaseItem(alice, id, itemID)
	wantErr(t, err, ErrAlreadyPurchased)

	copied, err := ItemFromPurchase(alice, id, FromPurchaseInput{PurchaseID: purchaseID})
	must(t, err)
	it, _, _ := repo.GetItem(alice, id, copied)
	if it.Label != "Casque" || it.PriceCents == nil || *it.PriceCents != 15000 {
		t.Fatalf("copied item: %+v", it)
	}
	_, err = ItemFromPurchase(newUser(t, db), id, FromPurchaseInput{PurchaseID: purchaseID})
	wantErr(t, err, ErrPurchaseNotFound)
}

func TestReorder(t *testing.T) {
	db, repo := setup(t)
	alice := newUser(t, db)
	id, _ := publicList(t, repo, alice, "Ordre")
	a, _ := repo.CreateItem(alice, id, item("A"))
	b, _ := repo.CreateItem(alice, id, item("B"))
	wantErr(t, repo.ReorderItems(alice, id, []uuid.UUID{a}), ErrItemOrder)
	wantErr(t, repo.ReorderItems(alice, id, []uuid.UUID{a, a}), ErrItemOrder)
	must(t, repo.ReorderItems(alice, id, []uuid.UUID{b, a}))
	items, err := repo.ListItems(alice, id)
	must(t, err)
	if items[0].ID != b {
		t.Fatal("order not applied")
	}
	s1, _ := repo.CreateSection(alice, id, SectionInput{Title: "1"})
	s2, _ := repo.CreateSection(alice, id, SectionInput{Title: "2"})
	must(t, repo.ReorderSections(alice, id, []uuid.UUID{s2, s1}))
	secs, _ := repo.ListSections(alice, id)
	if secs[0].ID != s2 {
		t.Fatal("section order not applied")
	}
}
