package utils

import (
	"database/sql"
	"errors"

	"github.com/lib/pq"
	"go.uber.org/zap"
)

// RollbackIfNeededAndPrintError rolls back the transaction if it is not nil and logs the error
func RollbackIfNeededAndPrintError(tx *sql.Tx, needed bool, err error) {
	if needed && tx != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			zap.L().Error("Rollback error", zap.Error(rbErr))
		}

		if err != nil {
			zap.L().Error("Transaction error", zap.Error(err))
		}
	}
}

// PrintTransactionError logs the error if it is not nil
func PrintTransactionError(err error) {
	if err != nil {
		zap.L().Error("Transaction error", zap.Error(err))
	}
}

// UniqueViolation checks if the error is of code 23505
func UniqueViolation(err error) *pq.Error {
	var pqerr *pq.Error
	if errors.As(err, &pqerr) &&
		pqerr.Code == "23505" {
		return pqerr
	}
	return nil
}

// ForeignKeyViolation checks if the error is of code 23503
func ForeignKeyViolation(err error) *pq.Error {
	var pqerr *pq.Error
	if errors.As(err, &pqerr) &&
		pqerr.Code == "23503" {
		return pqerr
	}
	return nil
}
