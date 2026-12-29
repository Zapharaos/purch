package mcp

import (
	"context"
	"errors"
	"fmt"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

type refundAddInput struct {
	PurchaseID  string `json:"purchaseId" jsonschema:"The purchase id (UUID) to record the refund on"`
	AmountCents int64  `json:"amountCents" jsonschema:"Refunded amount in cents (must be > 0)"`
	RefundedAt  string `json:"refundedAt,omitempty" jsonschema:"Refund date, YYYY-MM-DD (default today)"`
	ItemID      string `json:"itemId,omitempty" jsonschema:"Optional item id (UUID) this refund applies to; omit for a whole-purchase refund"`
	Quantity    *int   `json:"quantity,omitempty" jsonschema:"Optional number of units of the item refunded (needs itemId; omit = every unit still held). The amount stays the amount entered."`
	Note        string `json:"note,omitempty" jsonschema:"Optional note / reason"`
}

type refundListInput struct {
	PurchaseID string `json:"purchaseId" jsonschema:"The purchase id (UUID) whose refunds to list"`
}

type refundIDInput struct {
	RefundID string `json:"refundId" jsonschema:"The refund id (UUID) to delete"`
}

type refundListOutput struct {
	Refunds []purchaseRefundDTO `json:"refunds"`
}

type refundOutput struct {
	Refund purchaseRefundDTO `json:"refund"`
}

func toRefundDTO(rf purchases.PurchaseRefund) purchaseRefundDTO {
	d := purchaseRefundDTO{
		ID: rf.ID.String(), AmountCents: rf.AmountCents,
		RefundedAt: fmtDate(rf.RefundedAt), Note: rf.Note, Quantity: rf.Quantity,
	}
	if rf.ItemID != nil {
		d.ItemID = rf.ItemID.String()
	}
	return d
}

func toolRefundAdd(ctx context.Context, _ *mcpsdk.CallToolRequest, in refundAddInput) (*mcpsdk.CallToolResult, refundOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, refundOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, refundOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}

	refund := purchases.PurchaseRefund{
		ID: uuid.New(), PurchaseID: purchaseID, UserID: user.ID,
		AmountCents: in.AmountCents, Note: in.Note, Quantity: in.Quantity,
	}
	if ok, err := (purchases.PurchaseRefundInput{AmountCents: in.AmountCents, Quantity: in.Quantity}).IsValid(); !ok {
		return nil, refundOutput{}, err
	}
	if in.ItemID != "" {
		itemID, err := uuid.Parse(in.ItemID)
		if err != nil {
			return nil, refundOutput{}, fmt.Errorf("invalid itemId %q", in.ItemID)
		}
		refund.ItemID = &itemID
	}
	if in.RefundedAt != "" {
		d, err := parseDate(in.RefundedAt)
		if err != nil {
			return nil, refundOutput{}, err
		}
		refund.RefundedAt = d
	} else {
		now := utils.GetNowTZ()
		refund.RefundedAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}

	if refund.ItemID == nil {
		refund.Quantity = nil
	}
	if err := purchases.R().CreateRefund(refund); err != nil {
		switch {
		case errors.Is(err, purchases.ErrNotFound):
			return nil, refundOutput{}, errors.New("purchase not found")
		case errors.Is(err, purchases.ErrRefundItemInvalid):
			return nil, refundOutput{}, errors.New("item does not belong to the purchase")
		case errors.Is(err, purchases.ErrQuantityExceeded):
			return nil, refundOutput{}, errors.New("refunded + resold units would exceed the item's quantity")
		default:
			return nil, refundOutput{}, toolErr(err, "refund_add")
		}
	}
	return nil, refundOutput{Refund: toRefundDTO(refund)}, nil
}

func toolRefundList(ctx context.Context, _ *mcpsdk.CallToolRequest, in refundListInput) (*mcpsdk.CallToolResult, refundListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, refundListOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, refundListOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}
	list, err := purchases.R().ListRefunds(user.ID, purchaseID)
	if err != nil {
		return nil, refundListOutput{}, toolErr(err, "refund_list")
	}
	dtos := make([]purchaseRefundDTO, 0, len(list))
	for _, rf := range list {
		dtos = append(dtos, toRefundDTO(rf))
	}
	return nil, refundListOutput{Refunds: dtos}, nil
}

func toolRefundDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in refundIDInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	refundID, err := uuid.Parse(in.RefundID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid refundId %q", in.RefundID)
	}
	if _, err := purchases.R().DeleteRefund(user.ID, refundID); err != nil {
		if errors.Is(err, purchases.ErrRefundNotFound) {
			return nil, deleteOutput{}, errors.New("refund not found")
		}
		return nil, deleteOutput{}, toolErr(err, "refund_delete")
	}
	return nil, deleteOutput{Deleted: true}, nil
}
