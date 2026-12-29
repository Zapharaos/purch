package users

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

const PGTable = "users"

// passwordCost is the bcrypt cost of the passwords.
var passwordCost = 12

func init() {
	// The tests hash many passwords, and -race makes each one take seconds.
	if testing.Testing() {
		passwordCost = bcrypt.MinCost
		noPasswordHash = strings.Replace(noPasswordHash, "$12$", "$04$", 1)
	}
}

var PGFields = []string{"id", "email", "first_name", "last_name", "locked_until", "updated_at", "created_at", "base_currency", "avatar_key", "avatar_mime", "blocked_at"}

// PostgresRepository is a repository containing the user users data based on a PSQL database and
// implementing the repository interface
type PostgresRepository struct {
	conn *sqlx.DB
}

// NewPostgresRepository returns a new instance of PostgresRepository
func NewPostgresRepository(dbClient *sqlx.DB) Repository {
	return &PostgresRepository{
		conn: dbClient,
	}
}

// Get search and returns a User from the repository by its id
func (r *PostgresRepository) Get(userUUID uuid.UUID) (User, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGFields...).
		From(PGTable).
		Where("id = ?", userUUID).
		Query()
	if err != nil {
		return User{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirst(rows, r.Scan)
}

// GetByEmail searches and returns a User from the repository by its email
func (r *PostgresRepository) GetByEmail(email string) (User, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGFields...).
		From(PGTable).
		Where("lower(email) = lower(?)", email).
		Query()
	if err != nil {
		return User{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirst(rows, r.Scan)
}

// Create creates a new User in the repository.
func (r *PostgresRepository) Create(user UserFormRegister) (uuid.UUID, error) {
	newUUID := uuid.New()
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(user.Password), passwordCost)
	if err != nil {
		return uuid.UUID{}, err
	}
	now := utils.GetNowTZ()

	_, err = dbutils.NewStatement(r.conn).
		Insert(PGTable).
		Columns("id", "email", "first_name", "last_name", "updated_at", "created_at", "password").
		Values(newUUID, user.Email, user.FirstName, user.LastName, now, now, hashedPassword).
		Exec()
	if err != nil {
		return uuid.UUID{}, err
	}

	return newUUID, nil
}

// qualifiedPGFields returns the PGFields prefixed with the users table name, for
// use in queries that JOIN another table also having an "id"/"email" column.
func qualifiedPGFields() string {
	cols := make([]string, len(PGFields))
	for i, f := range PGFields {
		cols[i] = PGTable + "." + f
	}
	return strings.Join(cols, ", ")
}

// GetUserByIdentity returns the user linked to the given external OIDC identity.
func (r *PostgresRepository) GetUserByIdentity(provider, subject string) (User, bool, error) {
	rows, err := r.conn.DB.Query(
		`SELECT `+qualifiedPGFields()+`
		 FROM `+PGTable+`
		 INNER JOIN auth_identities ai ON ai.user_id = users.id
		 WHERE ai.provider = $1 AND ai.subject = $2`,
		provider, subject,
	)
	if err != nil {
		return User{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirst(rows, r.Scan)
}

// LinkIdentity attaches an external OIDC identity to an existing user, and removes the password
// with dropPassword: the user can then only log in with SSO. It is a no-op if the identity is
// already linked.
func (r *PostgresRepository) LinkIdentity(userID uuid.UUID, provider, subject, email string, dropPassword bool) error {
	_, err := r.conn.Exec(
		`WITH linked AS (
		   INSERT INTO auth_identities (user_id, provider, subject, email)
		   VALUES ($1, $2, $3, $4)
		   ON CONFLICT (provider, subject) DO NOTHING
		   RETURNING user_id)
		 UPDATE users SET password = NULL, updated_at = $5 WHERE $6 AND id IN (SELECT user_id FROM linked)`,
		userID, provider, subject, email, utils.GetNowTZ(), dropPassword,
	)
	return err
}

// CreateSSOUser creates a password-less user from an OIDC identity and links the
// identity in a single transaction. Role assignment is left to the caller.
func (r *PostgresRepository) CreateSSOUser(u User, provider, subject string) (uuid.UUID, error) {
	newUUID := uuid.New()
	now := utils.GetNowTZ()

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return uuid.UUID{}, err
	}
	defer tx.Rollback() //nolint:errcheck

	if _, err = dbutils.NewTransactionStatement(tx).
		Insert(PGTable).
		Columns("id", "email", "first_name", "last_name", "updated_at", "created_at").
		Values(newUUID, u.Email, u.FirstName, u.LastName, now, now).
		Exec(); err != nil {
		return uuid.UUID{}, err
	}

	if _, err = tx.Exec(
		`INSERT INTO auth_identities (user_id, provider, subject, email)
		 VALUES ($1, $2, $3, $4)`,
		newUUID, provider, subject, u.Email,
	); err != nil {
		return uuid.UUID{}, err
	}

	if err = tx.Commit(); err != nil {
		return uuid.UUID{}, err
	}
	return newUUID, nil
}

// Exists checks if a User exists in the repository
func (r *PostgresRepository) Exists(email string) (bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select("id").
		From(PGTable).
		Where("lower(email) = lower(?)", email).
		Query()
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), nil
}

// Update updates a User in the repository
func (r *PostgresRepository) Update(user User) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(PGTable).
		Set("email", user.Email).
		Set("first_name", user.FirstName).
		Set("last_name", user.LastName).
		Set("updated_at", utils.GetNowTZ()).
		Where("id = ?", user.ID).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// UpdateSelf updates only the personal information fields of a User in the repository.
func (r *PostgresRepository) UpdateSelf(userUUID uuid.UUID, updateData UserUpdateSelf) error {
	updateData.Normalize()
	result, err := dbutils.NewStatement(r.conn).
		Update(PGTable).
		Set("first_name", updateData.FirstName).
		Set("last_name", updateData.LastName).
		Set("base_currency", updateData.BaseCurrency).
		Set("updated_at", utils.GetNowTZ()).
		Where("id = ?", userUUID).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// UpdateEmail changes the email of a user, ErrEmailAlreadyExists when another account has it.
func (r *PostgresRepository) UpdateEmail(userID uuid.UUID, email string) error {
	result, err := r.conn.Exec(`UPDATE users SET email = $2, updated_at = NOW() WHERE id = $1`, userID, email)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" { // unique_violation
		return ErrEmailAlreadyExists
	}
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// UpdateWithPassword updates a UserWithPassword in the repository
func (r *PostgresRepository) UpdateWithPassword(user UserFormPasswords) error {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(user.Password), passwordCost)
	if err != nil {
		return err
	}
	result, err := dbutils.NewStatement(r.conn).
		Update(PGTable).
		Set("password", hashedPassword).
		Set("updated_at", utils.GetNowTZ()).
		Where("id = ?", user.UserID).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// GetAll returns all Users in the repository
func (r *PostgresRepository) GetAll() ([]User, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGFields...).
		From(PGTable).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAll(rows, r.Scan)
}

// SetUserRoles sets the roles of a user in the repository
func (r *PostgresRepository) SetUserRoles(userUUID uuid.UUID, roleUUIDs []uuid.UUID) error {
	return r.keepSuperAdmin(func(tx *sqlx.Tx) error {
		if _, err := tx.Exec(`DELETE FROM user_roles WHERE user_id = $1`, userUUID); err != nil || len(roleUUIDs) == 0 {
			return err
		}
		stmt := dbutils.NewTransactionStatement(tx.Tx).Insert("user_roles").Columns("user_id", "role_id")
		for _, roleUUID := range roleUUIDs {
			stmt = stmt.Values(userUUID, roleUUID)
		}
		result, err := stmt.Exec()
		if err != nil {
			return err
		}
		return dbutils.CheckRowAffected(result, int64(len(roleUUIDs)))
	})
}

// keepSuperAdmin runs a change in a transaction, and cancels it with ErrLastSuperAdmin when no
// super_admin could log in anymore.
func (r *PostgresRepository) keepSuperAdmin(change func(tx *sqlx.Tx) error) error {
	tx, err := r.conn.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := lockSuperAdmins(tx); err != nil {
		return err
	}
	var before, after bool
	const exists = `SELECT EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id JOIN users u ON u.id = ur.user_id
		WHERE r.name = $1 AND u.blocked_at IS NULL)`
	if err := tx.Get(&before, exists, roles.SuperAdmin); err != nil {
		return err
	}
	if err := change(tx); err != nil {
		return err
	}
	if err := tx.Get(&after, exists, roles.SuperAdmin); err != nil {
		return err
	}
	if before && !after {
		return ErrLastSuperAdmin
	}
	return tx.Commit()
}

// lockSuperAdmins allows one removal at a time, or two super administrators could each count on
// the other.
func lockSuperAdmins(tx *sqlx.Tx) error {
	_, err := tx.Exec(`SELECT 1 FROM roles WHERE name = $1 FOR UPDATE`, roles.SuperAdmin)
	return err
}

// SyncUserRoles gives a user the granted roles and removes the other managed ones, by name. The
// last super_admin keeps the role: nobody could administer the instance anymore. One who loses it
// also loses the password, which only super administrators keep next to SSO.
func (r *PostgresRepository) SyncUserRoles(userID uuid.UUID, managed, granted []string) error {
	tx, err := r.conn.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := lockSuperAdmins(tx); err != nil {
		return err
	}
	var removed []string
	if err := tx.Select(&removed, `
		DELETE FROM user_roles ur USING roles r
		WHERE ur.role_id = r.id AND ur.user_id = $1 AND r.name = ANY($2) AND NOT COALESCE(r.name = ANY($3), FALSE) -- NULL when nothing is granted
		  AND (r.name <> $4 OR EXISTS (SELECT 1 FROM user_roles o JOIN users u ON u.id = o.user_id
		                             WHERE o.role_id = r.id AND o.user_id <> $1 AND u.blocked_at IS NULL))
		RETURNING r.name`,
		userID, pq.Array(managed), pq.Array(granted), roles.SuperAdmin); err != nil {
		return err
	}
	if slices.Contains(removed, roles.SuperAdmin) {
		if _, err := tx.Exec(`UPDATE users SET password = NULL, updated_at = $1 WHERE id = $2`, utils.GetNowTZ(), userID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`
		INSERT INTO user_roles (user_id, role_id) SELECT $1, id FROM roles WHERE name = ANY($2)
		ON CONFLICT DO NOTHING`, userID, pq.Array(granted)); err != nil {
		return err
	}
	return tx.Commit()
}

// noPasswordHash is compared when there is no password to check, so that the time of the answer
// does not tell whether the account exists. Same cost as the real ones.
var noPasswordHash = "$2a$12$gbJqFGKjvpoqMQ/2A5KlV.Wg5spxF.R2JdHYQKtUs4Gl7Nv3pqYlm"

// Authenticate returns a User from the repository by its email and password
func (r *PostgresRepository) Authenticate(email string, password Password) (User, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(append(PGFields, "password")...).
		From(PGTable).
		Where("lower(email) = lower(?)", email).
		Query()

	if err != nil {
		return User{}, false, err
	}
	defer rows.Close()
	var user User
	var currentPass sql.NullString // NULL for an account that only logs in with SSO

	if rows.Next() {
		err = rows.Scan(&user.ID, &user.Email, &user.FirstName, &user.LastName, &user.LockedUntil, &user.UpdatedAt, &user.CreatedAt, &user.BaseCurrency, &user.AvatarKey, &user.AvatarMime, &user.BlockedAt, &currentPass)

		if err != nil {
			zap.L().Error("couldn't Scan the retrieved data", zap.Error(err))
			return User{}, false, err
		}
		user.HasAvatar = user.AvatarKey != nil && *user.AvatarKey != ""

		// Check soft lock before doing expensive bcrypt comparison.
		if user.LockedUntil != nil && user.LockedUntil.After(time.Now()) {
			return user, false, ErrAccountLocked
		}
	}

	hash := noPasswordHash
	if currentPass.Valid {
		hash = currentPass.String
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err == nil && currentPass.Valid {
		return user, true, nil
	}

	return user, false, ErrInvalidCredentials
}

// GetUsersByRoleID returns all the users of a role in the repository
func (r *PostgresRepository) GetUsersByRoleID(roleUUID uuid.UUID) ([]User, error) {
	// join users table to get user information
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGFields...).
		From(PGTable).
		InnerJoin("user_roles on users.id = user_roles.user_id").
		Where("user_roles.role_id = ?", roleUUID).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAll(rows, r.Scan)
}

// AddUsersRole adds a role to a list of users in the repository
func (r *PostgresRepository) AddUsersRole(userUUIDs []uuid.UUID, roleUUID uuid.UUID) error {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	stmt := dbutils.NewTransactionStatement(tx).Insert("user_roles").Columns("user_id", "role_id")
	for _, userUUID := range userUUIDs {
		stmt = stmt.Values(userUUID, roleUUID)
	}
	result, err := stmt.Exec()
	if err != nil {
		utils.PrintTransactionError(tx.Rollback())
		return err
	}
	if err = dbutils.CheckRowAffected(result, int64(len(userUUIDs))); err != nil {
		utils.PrintTransactionError(tx.Rollback())
		return err
	}

	return tx.Commit()
}

// RemoveUsersRole removes a role from a list of users in the repository
func (r *PostgresRepository) RemoveUsersRole(userUUIDs []uuid.UUID, roleUUID uuid.UUID) error {
	return r.keepSuperAdmin(func(tx *sqlx.Tx) error {
		result, err := dbutils.NewTransactionStatement(tx.Tx).
			Delete("user_roles").
			Where(sq.Eq{
				"role_id": roleUUID,
				"user_id": userUUIDs,
			}).
			Exec()
		if err != nil {
			return err
		}
		return dbutils.CheckRowAffected(result, int64(len(userUUIDs)))
	})
}

// Search searches and returns a list of Users from the repository by a query
func (r *PostgresRepository) Search(query string, limit uint64) ([]User, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGFields...).
		From(PGTable).
		Where(sq.Or{sq.ILike{"email": "%" + query + "%"}, sq.ILike{"first_name": "%" + query + "%"}, sq.ILike{"last_name": "%" + query + "%"}}).
		Limit(limit).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAll(rows, r.Scan)
}

// GetCount returns the number of users in the repository
func (r *PostgresRepository) GetCount() (int64, error) {
	return dbutils.CountFromTable(dbutils.NewStatement(r.conn), PGTable)
}

func (r *PostgresRepository) UpdateLastActivity(userID uuid.UUID) error {
	_, err := r.conn.Exec(`
		UPDATE users SET last_activity_at = NOW()
		WHERE id = $1 AND (last_activity_at IS NULL OR last_activity_at < NOW() - INTERVAL '1 hour')`,
		userID,
	)
	return err
}

// Scan scans the current row of the given rows and returns a User
func (r *PostgresRepository) Scan(rows *sql.Rows) (User, error) {
	user := User{}
	err := rows.Scan(&user.ID, &user.Email, &user.FirstName, &user.LastName, &user.LockedUntil, &user.UpdatedAt, &user.CreatedAt, &user.BaseCurrency, &user.AvatarKey, &user.AvatarMime, &user.BlockedAt)
	if err != nil {
		return User{}, errors.New("couldn't Scan the retrieved data: " + err.Error())
	}
	user.HasAvatar = user.AvatarKey != nil && *user.AvatarKey != ""
	return user, nil
}

// SetAvatar stores (or replaces) the user's profile-picture storage key and MIME type.
func (r *PostgresRepository) SetAvatar(userID uuid.UUID, key, mime string) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(PGTable).
		Set("avatar_key", key).
		Set("avatar_mime", mime).
		Set("updated_at", utils.GetNowTZ()).
		Where("id = ?", userID).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// ClearAvatar removes the user's profile-picture reference (blob cleanup is the
// caller's responsibility). Idempotent: clearing an already-empty avatar is fine.
func (r *PostgresRepository) ClearAvatar(userID uuid.UUID) error {
	_, err := r.conn.Exec(
		`UPDATE users SET avatar_key = NULL, avatar_mime = NULL, updated_at = $1 WHERE id = $2`,
		utils.GetNowTZ(), userID,
	)
	return err
}

// Delete removes the user row. Related rows (user_roles, user_sessions, …) are
// removed by ON DELETE CASCADE / SET NULL constraints.
func (r *PostgresRepository) Delete(userID uuid.UUID) error {
	return r.keepSuperAdmin(func(tx *sqlx.Tx) error {
		_, err := tx.Exec(`DELETE FROM users WHERE id = $1`, userID)
		return err
	})
}

// SetBlocked blocks an account, or gives its access back.
func (r *PostgresRepository) SetBlocked(userID uuid.UUID, blocked bool) error {
	return r.keepSuperAdmin(func(tx *sqlx.Tx) error {
		_, err := tx.Exec(`UPDATE users SET blocked_at = CASE WHEN $2 THEN COALESCE(blocked_at, NOW()) END WHERE id = $1`, userID, blocked)
		return err
	})
}

// SetSoftLock temporarily locks the account until the given time.
func (r *PostgresRepository) SetSoftLock(userID uuid.UUID, until time.Time) error {
	_, err := r.conn.Exec(`UPDATE users SET locked_until = $1 WHERE id = $2`, until, userID)
	return err
}

// SwapLastLoginCountry stores the country of the current login and returns the previous one.
func (r *PostgresRepository) SwapLastLoginCountry(userID uuid.UUID, country string) (previous string, err error) {
	err = r.conn.Get(&previous, `
		UPDATE users u SET last_login_country = $2
		FROM (SELECT id, last_login_country FROM users WHERE id = $1 FOR UPDATE) old
		WHERE u.id = old.id
		RETURNING COALESCE(old.last_login_country, '')`, userID, country)
	return previous, err
}

func (r *PostgresRepository) CreateUserSession(session UserSession) error {
	_, err := r.conn.Exec(`
		INSERT INTO user_sessions (jti, user_id, ip_raw, ip_hash, country_code, user_agent, created_at, last_seen_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW(), NOW(), $7)`,
		session.JTI, session.UserID, session.IPRaw, session.IPHash,
		session.CountryCode, session.UserAgent, session.ExpiresAt,
	)
	return err
}

func (r *PostgresRepository) ListActiveUserSessions(userID uuid.UUID) ([]UserSession, error) {
	rows, err := r.conn.DB.Query(`
		SELECT jti, user_id, ip_raw, ip_hash, country_code, user_agent,
		       created_at, last_seen_at, revoked_at, expires_at
		FROM user_sessions
		WHERE user_id = $1 AND expires_at > NOW() AND revoked_at IS NULL
		ORDER BY last_seen_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []UserSession
	for rows.Next() {
		var s UserSession
		if err := rows.Scan(
			&s.JTI, &s.UserID, &s.IPRaw, &s.IPHash, &s.CountryCode, &s.UserAgent,
			&s.CreatedAt, &s.LastSeenAt, &s.RevokedAt, &s.ExpiresAt,
		); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *PostgresRepository) TouchUserSession(jti uuid.UUID) error {
	_, err := r.conn.Exec(
		`UPDATE user_sessions SET last_seen_at = NOW() WHERE jti = $1 AND revoked_at IS NULL`,
		jti,
	)
	return err
}

func (r *PostgresRepository) IsSessionRevoked(jti uuid.UUID) (bool, error) {
	var revoked bool
	err := r.conn.Get(&revoked,
		`SELECT EXISTS(SELECT 1 FROM user_sessions WHERE jti = $1 AND revoked_at IS NOT NULL)`, jti)
	return revoked, err
}

func (r *PostgresRepository) RevokeUserSession(jti, userID uuid.UUID) (time.Time, error) {
	var expiresAt time.Time
	err := r.conn.QueryRow(`
		UPDATE user_sessions SET revoked_at = NOW()
		WHERE jti = $1 AND user_id = $2 AND revoked_at IS NULL
		RETURNING expires_at`, jti, userID,
	).Scan(&expiresAt)
	return expiresAt, err
}

// RevokeAllUserSessions revokes every active (non-expired, non-revoked) session
// for userID and returns the revoked entries so the caller can evict them from
// the key-value store.
func (r *PostgresRepository) RevokeAllUserSessions(userID uuid.UUID) ([]UserSession, error) {
	rows, err := r.conn.DB.Query(`
		UPDATE user_sessions SET revoked_at = NOW()
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > NOW()
		RETURNING jti, expires_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []UserSession
	for rows.Next() {
		var s UserSession
		if err := rows.Scan(&s.JTI, &s.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// IsSSO reports whether the user has at least one row in auth_identities.
func (r *PostgresRepository) IsSSO(userID uuid.UUID) (bool, error) {
	var exists bool
	err := r.conn.QueryRow(
		`SELECT EXISTS(SELECT 1 FROM auth_identities WHERE user_id = $1)`, userID,
	).Scan(&exists)
	return exists, err
}

// SetPassword replaces the stored password hash for a user (admin operation).
func (r *PostgresRepository) SetPassword(userID uuid.UUID, password Password) error {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		return err
	}
	result, err := dbutils.NewStatement(r.conn).
		Update(PGTable).
		Set("password", string(hashedPassword)).
		Set("updated_at", utils.GetNowTZ()).
		Where("id = ?", userID).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}
