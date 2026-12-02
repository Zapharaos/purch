package notebooks

import (
	"os"
	"testing"

	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

// TestNotebookImage sets, reads and clears the cover image of a notebook.
func TestNotebookImage(t *testing.T) {
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PURCH_TEST_DB_DSN not set")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	if _, err := db.Exec(`INSERT INTO users (id, email, password, first_name, last_name, updated_at)
		VALUES ($1, $2, 'x', 'Nb', 'Img', now())`, userID, "nbimg-"+userID.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM users WHERE id = $1`, userID) })
	repo := NewPostgresRepository(db)
	id, err := repo.Create(userID, Input{Name: "PC", Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if prev, err := repo.SetImage(userID, id, "notebook-images/x.png", "image/png"); err != nil || prev != "" {
		t.Fatalf("set: %q %v", prev, err)
	}
	nb, _, err := repo.Get(userID, id)
	if err != nil || !nb.HasImage || nb.ImageMimeType != "image/png" {
		t.Fatalf("get = %+v, %v", nb, err)
	}
	if prev, err := repo.SetImage(userID, id, "", ""); err != nil || prev != "notebook-images/x.png" {
		t.Fatalf("clear: %q %v", prev, err)
	}
	if list, err := repo.List(userID); err != nil || len(list) != 1 || list[0].HasImage {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := repo.SetImage(uuid.New(), id, "k", "image/png"); err != ErrNotFound {
		t.Fatalf("other user: %v", err)
	}
}
