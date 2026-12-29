package utils

import "go.uber.org/zap"

// Safely runs a background job and logs its panic instead of letting it stop the server. It
// reports whether the job ended normally.
func Safely(name string, job func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			zap.L().Error("Recovered from a panic in a background job", zap.String("job", name), zap.Any("panic", r),
				zap.Stack("stack"))
		}
	}()
	job()
	return true
}
