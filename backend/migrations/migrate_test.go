package migrations

import (
	"os"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

// Accounts whose emails only differ by the case must stop the migration, untouched.
func TestEmailMigrationRefusesDuplicates(t *testing.T) {
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("set PURCH_TEST_DB_DSN to run DB integration tests")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	file, err := embedMigrations.ReadFile("20261229110000_unique_email_whatever_the_case.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, down, _ := strings.Cut(string(file), "-- +goose Down")

	tx := db.MustBegin()
	defer tx.Rollback() //nolint:errcheck
	tx.MustExec(down)
	tx.MustExec(up)
	tx.MustExec(down)
	tx.MustExec(`INSERT INTO users (id, email, first_name, last_name, password, updated_at, created_at) VALUES
		(gen_random_uuid(), 'Twice@test.local', 'A', 'B', '', NOW(), NOW()), (gen_random_uuid(), 'twice@test.local', 'A', 'B', '', NOW(), NOW())`)
	if _, err := tx.Exec(up); err == nil || !strings.Contains(err.Error(), "only differ by the case") {
		t.Errorf("err=%v", err)
	}
}
