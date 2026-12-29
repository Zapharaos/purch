// Package settings stores the application settings the administrators change at runtime
// (key / JSON value).
package settings

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sync"

	"github.com/jmoiron/sqlx"
)

// Repository is a storage interface for the application settings.
type Repository interface {
	// Get unmarshals the value of key into out and reports whether it exists.
	Get(key string, out any) (bool, error)
	Set(key string, value any) error
}

var (
	_mu   sync.RWMutex
	_repo Repository
)

// R is used to access the global repository singleton.
func R() Repository {
	_mu.RLock()
	defer _mu.RUnlock()
	return _repo
}

// ReplaceGlobals affects a new repository to the global repository singleton.
func ReplaceGlobals(r Repository) func() {
	_mu.Lock()
	defer _mu.Unlock()
	prev := _repo
	_repo = r
	return func() { ReplaceGlobals(prev) }
}

// PostgresRepository implements Repository on Postgres.
type PostgresRepository struct {
	conn *sqlx.DB
}

func NewPostgresRepository(conn *sqlx.DB) *PostgresRepository {
	return &PostgresRepository{conn: conn}
}

func (r *PostgresRepository) Get(key string, out any) (bool, error) {
	var raw []byte
	err := r.conn.Get(&raw, `SELECT value FROM app_settings WHERE key = $1`, key)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, out)
}

func (r *PostgresRepository) Set(key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = r.conn.Exec(`INSERT INTO app_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, key, string(raw))
	return err
}
