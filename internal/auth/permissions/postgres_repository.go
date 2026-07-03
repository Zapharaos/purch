package permissions

import (
	"errors"

	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

const PGtable = "permissions"

var PGfields = []string{"id", "value", "scope", "description"}
var PGfieldsPrefix = []string{"p.id", "p.value", "p.scope", "p.description"}

// PostgresRepository is a repository containing the user permissions data based on a PSQL database and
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

// Get search and returns a Permission from the repository by its id
func (r *PostgresRepository) Get(permissionUUID uuid.UUID) (Permission, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGfields...).
		From(PGtable).
		Where("id = ?", permissionUUID).
		Query()
	if err != nil {
		return Permission{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[Permission](rows)
}

// Create creates a new Permission in the repository
func (r *PostgresRepository) Create(permission Permission) (uuid.UUID, error) {
	newUUID := uuid.New()
	_, err := dbutils.NewStatement(r.conn).
		Insert(PGtable).
		Columns(PGfields...).
		Values(newUUID, permission.Value, permission.Scope, permission.Description).
		Exec()
	if err != nil {
		return uuid.UUID{}, err
	}
	return newUUID, nil
}

// Update updates a Permission in the repository
func (r *PostgresRepository) Update(permission Permission) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(PGtable).
		Set("value", permission.Value).
		Set("scope", permission.Scope).
		Set("description", permission.Description).
		Where("id = ?", permission.Id).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// Delete deletes a Permission in the repository
func (r *PostgresRepository) Delete(uuid uuid.UUID) error {
	result, err := dbutils.NewStatement(r.conn).
		Delete(PGtable).
		Where("id = ?", uuid).
		Exec()
	if err != nil {
		return err
	}
	return dbutils.CheckRowAffected(result, 1)
}

// GetAll returns all User Permissions in the repository
func (r *PostgresRepository) GetAll() ([]Permission, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGfields...).
		From(PGtable).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Permission](rows)
}

// GetAllByScope returns all Permissions for a given scope
// Actually there are 3 scopes: AllScope, EventsScope and AdminScope
// AllScope are permissions that are not related to any specific scope
// EventsScope are permissions that are related to events
// AdminScope are permissions that are related to the admin
func (r *PostgresRepository) GetAllByScope(scope Scope) ([]Permission, error) {
	builder := dbutils.NewStatement(r.conn).Select(PGfields...).From(PGtable)
	if scope == AllScope {
		builder = builder.Where("scope = ?", scope)
	} else {
		builder = builder.Where(sq.Or{sq.Eq{"scope": AllScope}, sq.Eq{"scope": scope}})
	}

	rows, err := builder.Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Permission](rows)
}

// GetAllByRoleId returns all Permissions for a given Role
func (r *PostgresRepository) GetAllByRoleId(roleUUID uuid.UUID) ([]Permission, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGfields...).
		From(PGtable).
		InnerJoin("role_permissions on permissions.id = role_permissions.permission_id").
		Where("role_permissions.role_id = ?", roleUUID).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Permission](rows)
}

// GetAllByRoleIds returns all Permissions for a given list of Roles
func (r *PostgresRepository) GetAllByRoleIds(roleUUID []uuid.UUID) ([]Permission, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGfields...).
		From(PGtable).
		InnerJoin("role_permissions on permissions.id = role_permissions.permission_id").
		Where(sq.Eq{"role_permissions.event_role_id": roleUUID}).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Permission](rows)
}

// GetAllForUser returns all Permissions for a given User
func (r *PostgresRepository) GetAllForUser(userUUID uuid.UUID) ([]Permission, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGfields...).
		From(PGtable).
		InnerJoin("role_permissions on permissions.id = role_permissions.permission_id").
		InnerJoin("user_roles on role_permissions.user_id = user_roles.user_id").
		Where("user_roles.user_id = ?", userUUID).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Permission](rows)
}

// GetAllByEventRoleId returns all Permissions for a given Role
func (r *PostgresRepository) GetAllByEventRoleId(roleUUID uuid.UUID) ([]Permission, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGfields...).
		From(PGtable).
		InnerJoin("event_role_permissions on permissions.id = event_role_permissions.permission_id").
		Where("event_role_permissions.event_role_id = ?", roleUUID).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Permission](rows)
}

// GetAllByEventRoleIds returns all Permissions for a given list of Roles
func (r *PostgresRepository) GetAllByEventRoleIds(roleUUID []uuid.UUID) ([]Permission, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGfields...).
		From(PGtable).
		InnerJoin("event_role_permissions on permissions.id = event_role_permissions.permission_id").
		Where(sq.Eq{"event_role_permissions.event_role_id": roleUUID}).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Permission](rows)
}

// GetAllForEventUser returns all Permissions for a given User
func (r *PostgresRepository) GetAllForEventUser(userUUID uuid.UUID) ([]Permission, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(PGfields...).
		From(PGtable).
		InnerJoin("event_role_permissions on permissions.id = event_role_permissions.permission_id").
		InnerJoin("event_user_roles on event_role_permissions.user_id = event_user_roles.user_id").
		Where("event_user_roles.user_id = ?", userUUID).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Permission](rows)
}

// ValuesToUuids converts a list of Permission values to a list of Permission uuids
func (r *PostgresRepository) ValuesToUuids(values []string, scope ...Scope) ([]uuid.UUID, error) {
	if len(values) == 0 {
		return []uuid.UUID{}, nil
	}

	builder := dbutils.NewStatement(r.conn).
		Select("id").
		From(PGtable).
		Where(sq.Eq{"value": values})
	if len(scope) > 0 {
		if scope[0] == AllScope {
			builder = builder.Where("scope = ?", scope[0])
		} else {
			builder = builder.Where(sq.Or{sq.Eq{"scope": AllScope}, sq.Eq{"scope": scope[0]}})
		}
	}

	rows, err := builder.Query()
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	permissions, err := dbutils.ScanAllStruct[Permission](rows)
	if err != nil {
		return nil, err
	}
	if len(permissions) != len(values) {
		return nil, errors.New("not all permissions found")
	}
	uuids := make([]uuid.UUID, len(permissions))
	for i, permission := range permissions {
		uuids[i] = permission.Id
	}
	return uuids, nil
}
