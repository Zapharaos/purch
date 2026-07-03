package roles

import (
	"context"

	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

const table = "roles"

var fields = []string{"id", "name", "is_added_by_default"}

// PostgresRepository is a repository containing the user roles data based on a PSQL database and
// implementing the repository interface
type PostgresRepository struct {
	conn *sqlx.DB
}

// NewPostgresRepository returns a new instance of PostgresRepository
func NewPostgresRepository(dbClient *sqlx.DB) Repository {
	r := PostgresRepository{
		conn: dbClient,
	}
	var ifm Repository = &r
	return ifm
}

// Get search and returns a Role from the repository by its id
func (r *PostgresRepository) Get(roleUUID uuid.UUID) (Role, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(fields...).
		From(table).
		Where("id = ?", roleUUID).
		Query()
	if err != nil {
		return Role{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[Role](rows)
}

// GetByName search and returns a Role from the repository by its id
func (r *PostgresRepository) GetByName(name string) (Role, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(fields...).
		From(table).
		Where("name = ?", name).
		Query()
	if err != nil {
		return Role{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[Role](rows)
}

// Create creates a new Role in the repository
func (r *PostgresRepository) Create(role Role) (uuid.UUID, error) {
	newUUID := uuid.New()
	_, err := dbutils.NewStatement(r.conn).
		Insert(table).
		Columns(fields...).
		Values(newUUID, role.Name, role.IsAddedByDefault).
		Exec()
	if err != nil {
		return uuid.UUID{}, err
	}
	return newUUID, nil

}

// Update updates a Role in the repository
func (r *PostgresRepository) Update(role Role) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(table).
		Set("name", role.Name).
		Set("is_added_by_default", role.IsAddedByDefault).
		Where("id = ?", role.Id).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// Delete deletes a Role in the repository
func (r *PostgresRepository) Delete(uuid uuid.UUID) error {
	result, err := dbutils.NewStatement(r.conn).
		Delete(table).
		Where("id = ?", uuid).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// GetAll returns all Roles in the repository
func (r *PostgresRepository) GetAll() ([]Role, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(fields...).
		From(table).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Role](rows)
}

// GetDefaultRoles returns the roles flagged as added-by-default, used to
// provision newly created accounts (e.g. JIT SSO sign-up).
func (r *PostgresRepository) GetDefaultRoles() ([]Role, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(fields...).
		From(table).
		Where("is_added_by_default = ?", true).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Role](rows)
}

// GetRolesByUserId returns all the roles of a user in the repository
func (r *PostgresRepository) GetRolesByUserId(userUUID uuid.UUID) ([]Role, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(fields...).
		From(table).
		InnerJoin("user_roles on roles.id = user_roles.role_id").
		Where("user_roles.user_id = ?", userUUID).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Role](rows)
}

// SetRolePermissions sets the permissions of a role in the repository
func (r *PostgresRepository) SetRolePermissions(roleUUID uuid.UUID, permissionUUIDs []uuid.UUID) error {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	result, err := dbutils.NewTransactionStatement(tx).Delete("role_permissions").Where("role_id = ?", roleUUID).Exec()
	if err != nil {
		tx.Rollback()
		return err
	}

	// If no permissions are provided, we can commit and return
	if len(permissionUUIDs) == 0 {
		tx.Commit()
		return nil
	}

	stmt := dbutils.NewTransactionStatement(tx).Insert("role_permissions").Columns("role_id", "permission_id")
	for _, permissionUUID := range permissionUUIDs {
		stmt = stmt.Values(roleUUID, permissionUUID)
	}
	result, err = stmt.Exec()
	if err != nil {
		tx.Rollback()
		return err
	}
	if err := dbutils.CheckRowAffected(result, int64(len(permissionUUIDs))); err != nil {
		tx.Rollback()
		return err
	}
	tx.Commit()
	return nil
}

// GetCount returns the number of roles in the repository
func (r *PostgresRepository) GetCount() (int64, error) {
	return dbutils.CountFromTable(dbutils.NewStatement(r.conn), table)
}
