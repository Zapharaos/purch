package mcp

import (
	"errors"

	"go.uber.org/zap"
)

// errInternal is the generic, non-leaking message surfaced to the MCP client
// when an unexpected internal error occurs — symmetric to how render.Error masks
// internals on the HTTP side. Domain/validation errors (invalid input, not found)
// are returned as-is so the agent can self-correct; only unexpected failures are
// funneled through here.
var errInternal = errors.New("internal error")

// toolErr logs an unexpected internal error server-side (so MCP failures stay
// observable, like the HTTP layer's render.Error) and returns a generic error
// that never leaks DB/internal details to the calling agent. op is a short
// context label identifying the failing operation, e.g. "purchase_list".
func toolErr(err error, op string) error {
	zap.L().Error("mcp: tool failed", zap.String("op", op), zap.Error(err))
	return errInternal
}
