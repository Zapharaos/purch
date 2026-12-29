package dbutils

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Masterminds/squirrel"
	sq "github.com/Masterminds/squirrel"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"
)

var ErrNoRowDeleted = errors.New("no row deleted (or multiple row deleted) instead of 1 row")

type ModelTimes struct {
	UpdatedAt time.Time `json:"updatedAt" db:"updated_at"`
	CreatedAt time.Time `json:"createdAt" db:"created_at"`
}

// Equal checks if two ModelTimes are equal
func (m ModelTimes) Equal(m2 ModelTimes) bool {
	return m.UpdatedAt.Equal(m2.UpdatedAt) && m.CreatedAt.Equal(m2.CreatedAt)
}

// NewModelTimes returns a new instance of ModelTimes
func NewModelTimes() ModelTimes {
	return ModelTimes{
		UpdatedAt: utils.GetNowTZ(),
		CreatedAt: utils.GetNowTZ(),
	}
}

// CheckRowAffected checks if the number of rows affected by a query is the expected number
func CheckRowAffected(result sql.Result, nbRows int64) error {
	i, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if i != nbRows {
		return ErrNoRowDeleted
	}
	return nil
}

// CountFromTable counts the number of rows in a table
func CountFromTable(stmt squirrel.StatementBuilderType, table string) (int64, error) {
	rows, err := stmt.
		Select("count(*)").
		From(table).
		Query()
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if rows.Next() {
		var count int64
		err = rows.Scan(&count)
		if err != nil {
			return 0, err
		}
		return count, nil
	}
	return 0, errors.New("couldn't scan the retrieved data")
}

// NewStatement returns a new instance of sq.StatementBuilderType
func NewStatement(conn *sqlx.DB) sq.StatementBuilderType {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).RunWith(conn)
}

// NewTransactionStatement returns a new StatementBuilder with the given transaction
func NewTransactionStatement(tx *sql.Tx) sq.StatementBuilderType {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).RunWith(tx)
}

// NewTxStmtIfAvailable returns a sq.StatementBuilderType based on whether a transaction is available or not
// If tx is nil, it returns a new StatementBuilder with the given connection
// If tx is not nil, it returns a new TransactionStatement with the given transaction
// This is useful to avoid having to check if tx is nil everywhere in the code
func NewTxStmtIfAvailable(tx *sql.Tx, conn *sqlx.DB) sq.StatementBuilderType {
	if tx != nil {
		return NewTransactionStatement(tx)
	}
	return NewStatement(conn)
}

// NewTxOptStmtIfAvailable returns a sq.StatementBuilderType based on whether a transaction is available or not
// If txOpt is empty or the first element is nil, it returns a new StatementBuilder with the given connection
// If txOpt is not empty and the first element is not nil, it returns a new TransactionStatement with the given transaction
// This is useful to avoid having to check if tx is nil everywhere in the code
func NewTxOptStmtIfAvailable(conn *sqlx.DB, txOpt ...*sql.Tx) sq.StatementBuilderType {
	if len(txOpt) > 0 && txOpt[0] != nil {
		return NewTransactionStatement(txOpt[0])
	}
	return NewStatement(conn)
}

// ScanFirst scans the first row of a sql.Rows and returns the result
func ScanFirst[T any](rows *sql.Rows, scan func(rows *sql.Rows) (T, error)) (T, bool, error) {
	if rows.Next() {
		obj, err := scan(rows)
		return obj, err == nil, err
	}
	var a T
	return a, false, nil
}

// ScanAll scans all the rows of the given rows and returns a slice of DataSource
func ScanAll[T any](rows *sql.Rows, scan func(rows *sql.Rows) (T, error)) ([]T, error) {
	objs := make([]T, 0)
	for rows.Next() {
		obj, err := scan(rows)
		if err != nil {
			zap.L().Warn("scan error", zap.Error(err))
			return []T{}, err
		}
		objs = append(objs, obj)
	}
	return objs, nil
}

// ScanFirstStruct scans the first row of a sql.Rows and returns the result
func ScanFirstStruct[T any](rows *sql.Rows) (T, bool, error) {
	var results []T
	err := sqlx.StructScan(rows, &results)
	if err != nil {
		var a T
		return a, false, err
	}

	if len(results) == 0 {
		var a T
		return a, false, nil
	}

	return results[0], true, nil
}

// ScanAllStruct scans all the rows of the given rows and returns a slice of DataSource
func ScanAllStruct[T any](rows *sql.Rows) ([]T, error) {
	var results []T
	err := sqlx.StructScan(rows, &results)
	if err != nil {
		return []T{}, err
	}
	if results == nil {
		results = make([]T, 0)
	}
	return results, nil
}

// ScanFirstStructX scans the first row of a sqlx.Rows into T.
// Unlike ScanFirstStruct, this supports nested structs with db prefix tags.
func ScanFirstStructX[T any](rows *sqlx.Rows) (T, bool, error) {
	var zero T
	if !rows.Next() {
		return zero, false, rows.Err()
	}
	var result T
	if err := rows.StructScan(&result); err != nil {
		return zero, false, err
	}
	return result, true, nil
}

// ScanAllStructX scans all rows of a sqlx.Rows into a slice of T.
// Unlike ScanAllStruct, this supports nested structs with db prefix tags.
func ScanAllStructX[T any](rows *sqlx.Rows) ([]T, error) {
	results := make([]T, 0)
	for rows.Next() {
		var result T
		if err := rows.StructScan(&result); err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, rows.Err()
}
