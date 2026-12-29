package app

import (
	"os"
	"slices"
	"testing"

	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

func TestCleanUpAppliesTheRetention(t *testing.T) {
	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("set PURCH_TEST_DB_DSN to run janitor DB integration tests")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatal(err)
	}

	mark := uuid.NewString() // tells these rows from the ones of the other tests
	event := func(age, expiry string) {
		db.MustExec(`INSERT INTO auth_events (email_hash, event_type, ip_raw, ip_hash, user_agent, occurred_at, expires_at)
			VALUES ($1, 'logout', '203.0.113.9', 'hash', $2::text, NOW() - $2::text::interval, NOW() + $3::interval)`, mark, age, expiry)
	}
	event("6 days", "359 days")
	event("8 days", "357 days")
	event("366 days", "-1 day")
	session := func(age, expiry string) {
		db.MustExec(`INSERT INTO user_sessions (jti, ip_raw, ip_hash, user_agent, created_at, expires_at)
			VALUES (gen_random_uuid(), '203.0.113.9', $1, $2::text, NOW() - $2::text::interval, NOW() + $3::interval)`, mark, age, expiry)
	}
	session("6 days", "1 day")
	session("8 days", "-1 day")
	session("40 days", "-31 days")

	cleanUp(db)

	for table, query := range map[string]string{
		"auth_events":   `SELECT user_agent || ' ' || (ip_raw IS NOT NULL) || ' ' || (ip_hash IS NOT NULL) FROM auth_events WHERE email_hash = $1 ORDER BY 1`,
		"user_sessions": `SELECT user_agent || ' ' || (ip_raw IS NOT NULL) || ' ' || (ip_hash IS NOT NULL) FROM user_sessions WHERE ip_hash = $1 ORDER BY 1`,
	} {
		var got []string
		if err := db.Select(&got, query, mark); err != nil {
			t.Fatal(err)
		}
		// Age, plain IP kept, hash kept.
		if want := []string{"6 days true true", "8 days false true"}; !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", table, got, want)
		}
	}
}
