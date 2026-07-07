package fx

import (
	"database/sql"
	"errors"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/jmoiron/sqlx"
)

const rateTable = "exchange_rates"

// PostgresRepository implements Repository against PostgreSQL.
type PostgresRepository struct {
	conn *sqlx.DB
}

// NewPostgresRepository returns a new exchange-rate cache repository.
func NewPostgresRepository(conn *sqlx.DB) Repository {
	return &PostgresRepository{conn: conn}
}

// Get returns the cached rate for the exact (date, from, to) triplet.
func (r *PostgresRepository) Get(date utils.Date, from, to string) (float64, bool, error) {
	var rate float64
	err := r.conn.QueryRow(
		`SELECT rate FROM `+rateTable+` WHERE rate_date=$1 AND from_currency=$2 AND to_currency=$3`,
		date, from, to,
	).Scan(&rate)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return rate, true, nil
}

// Upsert stores (or refreshes) the rate for (date, from, to). The rate is stored
// under the requested date even when the provider returned a prior working day, so
// repeat lookups for that exact date hit the cache.
func (r *PostgresRepository) Upsert(date utils.Date, from, to string, rate float64, source string) error {
	_, err := r.conn.Exec(
		`INSERT INTO `+rateTable+` (rate_date, from_currency, to_currency, rate, source)
		 VALUES ($1,$2,$3,$4,$5)
		 ON CONFLICT (rate_date, from_currency, to_currency)
		 DO UPDATE SET rate = EXCLUDED.rate, source = EXCLUDED.source, created_at = NOW()`,
		date, from, to, rate, source,
	)
	return err
}
