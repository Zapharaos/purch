package mcp

import (
	"context"
	"errors"
	"fmt"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Zapharaos/purch-backend/internal/payments"
	"github.com/google/uuid"
)

// Debts: money a person owes the user for a purchase ("on me doit"), distinct
// from merchant refunds. Optionally for one item and a number of its units
// (informational: debts do not enter the purchase's cost).

type debtAddInput struct {
	PurchaseID  string `json:"purchaseId" jsonschema:"The purchase id (UUID) the debt is about"`
	Debtor      string `json:"debtor" jsonschema:"Who owes the money"`
	AmountCents int64  `json:"amountCents" jsonschema:"Amount owed in cents (must be > 0)"`
	ExpectedAt  string `json:"expectedAt,omitempty" jsonschema:"Expected repayment date, YYYY-MM-DD"`
	ReceivedAt  string `json:"receivedAt,omitempty" jsonschema:"Date the money was received, YYYY-MM-DD (omit while pending)"`
	ItemID      string `json:"itemId,omitempty" jsonschema:"Optional item id (UUID) the debt is for"`
	Quantity    *int   `json:"quantity,omitempty" jsonschema:"Optional number of units of the item owed (needs itemId)"`
	Note        string `json:"note,omitempty" jsonschema:"Optional note"`
}

type debtListInput struct {
	PurchaseID string `json:"purchaseId" jsonschema:"The purchase id (UUID) whose debts to list"`
}

type debtDeleteInput struct {
	PurchaseID string `json:"purchaseId" jsonschema:"The purchase id (UUID)"`
	DebtID     string `json:"debtId" jsonschema:"The debt id (UUID) to delete"`
}

type debtDTO struct {
	ID          string `json:"id"`
	Debtor      string `json:"debtor"`
	AmountCents int64  `json:"amountCents"`
	ExpectedAt  string `json:"expectedAt,omitempty"`
	ReceivedAt  string `json:"receivedAt,omitempty"`
	ItemID      string `json:"itemId,omitempty"`
	Quantity    *int   `json:"quantity,omitempty"`
	Note        string `json:"note,omitempty"`
}

type debtOutput struct {
	Debt debtDTO `json:"debt"`
}

type debtListOutput struct {
	Debts []debtDTO `json:"debts"`
}

func toDebtDTO(rb payments.Reimbursement) debtDTO {
	d := debtDTO{
		ID: rb.ID.String(), Debtor: rb.Debtor, AmountCents: rb.AmountCents,
		ExpectedAt: fmtDate(rb.ExpectedAt), ReceivedAt: fmtDate(rb.ReceivedAt),
		Quantity: rb.Quantity, Note: rb.Note,
	}
	if rb.ItemID != nil {
		d.ItemID = rb.ItemID.String()
	}
	return d
}

func debtErr(err error, op string) error {
	switch {
	case errors.Is(err, payments.ErrPurchaseNotFound):
		return errors.New("purchase not found")
	case errors.Is(err, payments.ErrReimbursementNotFound):
		return errors.New("debt not found")
	case errors.Is(err, payments.ErrItemInvalid):
		return errors.New("item does not belong to the purchase")
	case errors.Is(err, payments.ErrDebtorRequired), errors.Is(err, payments.ErrAmountInvalid), errors.Is(err, payments.ErrQuantityInvalid):
		return err
	}
	return toolErr(err, op)
}

func toolDebtAdd(ctx context.Context, _ *mcpsdk.CallToolRequest, in debtAddInput) (*mcpsdk.CallToolResult, debtOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, debtOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, debtOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}
	body := payments.ReimbursementInput{Debtor: in.Debtor, AmountCents: in.AmountCents, Note: in.Note, Quantity: in.Quantity}
	if in.ItemID != "" {
		id, err := uuid.Parse(in.ItemID)
		if err != nil {
			return nil, debtOutput{}, fmt.Errorf("invalid itemId %q", in.ItemID)
		}
		body.ItemID = &id
	} else {
		body.Quantity = nil
	}
	if in.ExpectedAt != "" {
		if body.ExpectedAt, err = parseDate(in.ExpectedAt); err != nil {
			return nil, debtOutput{}, err
		}
	}
	if in.ReceivedAt != "" {
		if body.ReceivedAt, err = parseDate(in.ReceivedAt); err != nil {
			return nil, debtOutput{}, err
		}
	}
	if err := body.Normalize(); err != nil {
		return nil, debtOutput{}, err
	}
	rb, err := payments.R().CreateReimbursement(user.ID, purchaseID, body)
	if err != nil {
		return nil, debtOutput{}, debtErr(err, "debt_add")
	}
	return nil, debtOutput{Debt: toDebtDTO(rb)}, nil
}

func toolDebtList(ctx context.Context, _ *mcpsdk.CallToolRequest, in debtListInput) (*mcpsdk.CallToolResult, debtListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, debtListOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, debtListOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}
	list, err := payments.R().ListReimbursements(user.ID, purchaseID)
	if err != nil {
		return nil, debtListOutput{}, debtErr(err, "debt_list")
	}
	out := make([]debtDTO, 0, len(list))
	for _, rb := range list {
		out = append(out, toDebtDTO(rb))
	}
	return nil, debtListOutput{Debts: out}, nil
}

func toolDebtDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in debtDeleteInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.DebtID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid debtId %q", in.DebtID)
	}
	if err := payments.R().DeleteReimbursement(user.ID, id); err != nil {
		return nil, deleteOutput{}, debtErr(err, "debt_delete")
	}
	return nil, deleteOutput{Deleted: true}, nil
}
