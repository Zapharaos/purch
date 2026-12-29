package app

import (
	spit "github.com/Zapharaos/go-spit"
	"go.uber.org/zap"
)

// spitZapLogger adapts the go-spit Logger interface to the global zap logger so
// that file-export logs flow through the application's structured logging.
type spitZapLogger struct{}

// spitFields converts go-spit structured fields to zap fields.
func spitFields(fields []spit.Field) []zap.Field {
	zapFields := make([]zap.Field, 0, len(fields))
	for _, f := range fields {
		zapFields = append(zapFields, zap.Any(f.Key, f.Value))
	}
	return zapFields
}

func (spitZapLogger) Debug(msg string, fields ...spit.Field) {
	zap.L().Debug(msg, spitFields(fields)...)
}

func (spitZapLogger) Info(msg string, fields ...spit.Field) {
	zap.L().Info(msg, spitFields(fields)...)
}

func (spitZapLogger) Warn(msg string, fields ...spit.Field) {
	zap.L().Warn(msg, spitFields(fields)...)
}

func (spitZapLogger) Error(msg string, fields ...spit.Field) {
	zap.L().Error(msg, spitFields(fields)...)
}

// initSpitLogger routes go-spit's internal logging through the global zap logger.
func initSpitLogger() {
	spit.SetLogger(spitZapLogger{})
}
