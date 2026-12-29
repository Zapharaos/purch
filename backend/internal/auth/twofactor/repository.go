package twofactor

import (
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

// Config is the TOTP configuration of a user, pending while EnabledAt is nil.
type Config struct {
	UserID       uuid.UUID  `db:"user_id"`
	Secret       []byte     `db:"secret"` // encrypted
	LastUsedStep int64      `db:"last_used_step"`
	EnabledAt    *time.Time `db:"enabled_at"`
}

// Repository persists the two-factor configuration and the recovery codes.
type Repository interface {
	Get(userID uuid.UUID) (Config, bool, error)
	// SavePending stores (or replaces) a pending secret. It returns ErrAlreadyEnabled
	// rather than overwriting an enabled configuration.
	SavePending(userID uuid.UUID, secret []byte) error
	// Enable confirms the pending configuration holding secret and stores its recovery codes.
	Enable(userID uuid.UUID, secret []byte, step int64, codeHashes []string) error
	// ConsumeStep records the time step of an accepted code. It returns false when that
	// step (or a later one) was already used.
	ConsumeStep(userID uuid.UUID, step int64) (bool, error)
	// ConsumeRecoveryCode marks an unused code as used, false when there is none.
	ConsumeRecoveryCode(userID uuid.UUID, hash string) (bool, error)
	ReplaceRecoveryCodes(userID uuid.UUID, hashes []string) error
	CountRecoveryCodes(userID uuid.UUID) (int, error)
	// Delete disables two-factor authentication and removes the recovery codes.
	Delete(userID uuid.UUID) error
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

func (r *PostgresRepository) Get(userID uuid.UUID) (Config, bool, error) {
	var c Config
	err := r.conn.Get(&c, `SELECT user_id, secret, last_used_step, enabled_at FROM user_two_factor WHERE user_id = $1`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return Config{}, false, nil
	}
	return c, err == nil, err
}

func (r *PostgresRepository) SavePending(userID uuid.UUID, secret []byte) error {
	saved, err := affectedOne(r.conn.Exec(`
		INSERT INTO user_two_factor (user_id, secret) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET secret = EXCLUDED.secret, last_used_step = 0, created_at = NOW()
		WHERE user_two_factor.enabled_at IS NULL`, userID, secret))
	if err == nil && !saved {
		return ErrAlreadyEnabled
	}
	return err
}

func (r *PostgresRepository) Enable(userID uuid.UUID, secret []byte, step int64, codeHashes []string) error {
	return r.inTx(func(tx *sqlx.Tx) error {
		// Matching the secret: another setup may have replaced the one the code was checked against.
		enabled, err := affectedOne(tx.Exec(`
			UPDATE user_two_factor SET enabled_at = NOW(), last_used_step = $3
			WHERE user_id = $1 AND secret = $2 AND enabled_at IS NULL`, userID, secret, step))
		if err != nil {
			return err
		}
		if !enabled {
			return ErrNotEnabled
		}
		return replaceRecoveryCodes(tx, userID, codeHashes)
	})
}

func (r *PostgresRepository) ConsumeStep(userID uuid.UUID, step int64) (bool, error) {
	return affectedOne(r.conn.Exec(`
		UPDATE user_two_factor SET last_used_step = $2
		WHERE user_id = $1 AND enabled_at IS NOT NULL AND last_used_step < $2`, userID, step))
}

func (r *PostgresRepository) ConsumeRecoveryCode(userID uuid.UUID, hash string) (bool, error) {
	return affectedOne(r.conn.Exec(`
		UPDATE user_recovery_codes SET used_at = NOW()
		WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL`, userID, hash))
}

func (r *PostgresRepository) ReplaceRecoveryCodes(userID uuid.UUID, hashes []string) error {
	return r.inTx(func(tx *sqlx.Tx) error { return replaceRecoveryCodes(tx, userID, hashes) })
}

func (r *PostgresRepository) CountRecoveryCodes(userID uuid.UUID) (int, error) {
	var count int
	err := r.conn.Get(&count, `SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = $1 AND used_at IS NULL`, userID)
	return count, err
}

func (r *PostgresRepository) Delete(userID uuid.UUID) error {
	return r.inTx(func(tx *sqlx.Tx) error {
		if _, err := tx.Exec(`DELETE FROM user_recovery_codes WHERE user_id = $1`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM user_two_factor WHERE user_id = $1`, userID)
		return err
	})
}

func replaceRecoveryCodes(tx *sqlx.Tx, userID uuid.UUID, hashes []string) error {
	if _, err := tx.Exec(`DELETE FROM user_recovery_codes WHERE user_id = $1`, userID); err != nil {
		return err
	}
	for _, hash := range hashes {
		if _, err := tx.Exec(`INSERT INTO user_recovery_codes (user_id, code_hash) VALUES ($1, $2)`, userID, hash); err != nil {
			return err
		}
	}
	return nil
}

func affectedOne(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (r *PostgresRepository) inTx(fn func(tx *sqlx.Tx) error) error {
	tx, err := r.conn.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
