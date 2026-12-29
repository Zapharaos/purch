package mcp

import (
	"errors"

	"github.com/Zapharaos/purch-backend/internal/attachmentsvc"
	"github.com/Zapharaos/purch-backend/internal/notebooks"
	"github.com/Zapharaos/purch-backend/internal/payments"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/wishlists"
	"go.uber.org/zap"
)

// errInternal is the generic, non-leaking message surfaced to the MCP client
// when an unexpected internal error occurs — symmetric to how render.Error masks
// internals on the HTTP side.
var errInternal = errors.New("internal error")

// agentErrors are the refusals of a repository or service that the agent can act on.
var agentErrors = []error{
	attachmentsvc.ErrStorageUnavailable,
	purchases.ErrNotFound,
	purchases.ErrAttachmentNotFound,
	purchases.ErrPriceWithItems,
	purchases.ErrDeadlineBeforePurchase,
	purchases.ErrAdjustmentItemIndex,
	purchases.ErrQuantityExceeded,
	purchases.ErrRefundItemInvalid,
	purchases.ErrResaleItemInvalid,
	purchases.ErrReferenceNotOwned,
	purchases.ErrReferenceNotFound,
	purchases.ErrReferenceNameRequired,
	purchases.ErrReferenceKindInvalid,
	purchases.ErrSharedReferenceNameRequired,
	purchases.ErrSharedReferenceNotFound,
	purchases.ErrSubscriptionNotFound,
	purchases.ErrSubscriptionInactive,
	purchases.ErrSubscriptionNotPaused,
	purchases.ErrPaymentSplitsInvalid,
	purchases.ErrVersionNotFound,
	purchases.ErrVersionLast,
	purchases.ErrVersionDateTaken,
	purchases.ErrVersionBeforeStart,
	payments.ErrPurchaseNotFound,
	payments.ErrReimbursementNotFound,
	payments.ErrItemInvalid,
	notebooks.ErrNotFound,
	notebooks.ErrSectionNotFound,
	notebooks.ErrSectionNameTaken,
	notebooks.ErrEntryNotFound,
	notebooks.ErrPurchaseNotFound,
	notebooks.ErrItemInvalid,
	notebooks.ErrEntryConflict,
	notebooks.ErrStatusInvalid,
	notebooks.ErrSubscriptionNotFound,
	notebooks.ErrTargetInvalid,
	wishlists.ErrNotFound,
	wishlists.ErrItemNotFound,
	wishlists.ErrSectionNotFound,
	wishlists.ErrAlreadyPurchased,
}

// toolErr returns one of the agentErrors as-is, so that the agent can correct itself.
// Any other error is logged server-side (so MCP failures stay observable, like the HTTP
// layer's render.Error) and replaced by a generic one that never leaks DB/internal
// details. op is a short context label identifying the operation, e.g. "purchase_list".
func toolErr(err error, op string) error {
	for _, known := range agentErrors {
		if errors.Is(err, known) {
			return known
		}
	}
	zap.L().Error("mcp: tool failed", zap.String("op", op), zap.Error(err))
	return errInternal
}
