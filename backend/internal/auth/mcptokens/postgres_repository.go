package mcptokens

import (
	sq "github.com/Masterminds/squirrel"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

const table = "mcp_tokens"

var fields = []string{"id", "user_id", "name", "read_only", "token_hash", "created_at", "expires_at", "last_used_at", "revoked_at"}

// PostgresRepository implements Repository against a PostgreSQL database.
type PostgresRepository struct {
	conn *sqlx.DB
}

// NewPostgresRepository returns a new instance of PostgresRepository.
func NewPostgresRepository(dbClient *sqlx.DB) Repository {
	return &PostgresRepository{conn: dbClient}
}

// Create inserts a new token row.
func (r *PostgresRepository) Create(token MCPToken) error {
	if token.CreatedAt.IsZero() {
		token.CreatedAt = utils.GetNowTZ()
	}
	_, err := dbutils.NewStatement(r.conn).
		Insert(table).
		Columns("id", "user_id", "name", "read_only", "token_hash", "created_at", "expires_at").
		Values(token.ID, token.UserID, token.Name, token.ReadOnly, token.TokenHash, token.CreatedAt, token.ExpiresAt).
		Exec()
	return err
}

// GetByHash returns the token matching the given hash.
func (r *PostgresRepository) GetByHash(hash string) (MCPToken, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(fields...).
		From(table).
		Where(sq.Eq{"token_hash": hash}).
		Query()
	if err != nil {
		return MCPToken{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[MCPToken](rows)
}

// ListByUser returns a user's tokens, newest first.
func (r *PostgresRepository) ListByUser(userID uuid.UUID) ([]MCPToken, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(fields...).
		From(table).
		Where(sq.Eq{"user_id": userID}).
		OrderBy("created_at desc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[MCPToken](rows)
}

// Revoke marks a token revoked (scoped to the owner).
func (r *PostgresRepository) Revoke(userID, id uuid.UUID) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(table).
		Set("revoked_at", utils.GetNowTZ()).
		Where(sq.Eq{"id": id, "user_id": userID, "revoked_at": nil}).
		Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrTokenNotFound
	}
	return nil
}

// RevokeAll revokes every active token of a user.
func (r *PostgresRepository) RevokeAll(userID uuid.UUID) error {
	_, err := r.conn.Exec(`UPDATE `+table+` SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`, userID)
	return err
}

// TouchLastUsed updates last_used_at to now.
func (r *PostgresRepository) TouchLastUsed(id uuid.UUID) error {
	_, err := r.conn.Exec(`UPDATE `+table+` SET last_used_at = NOW() WHERE id = $1`, id)
	return err
}
