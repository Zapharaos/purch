package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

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
	PurchaseID string `json:"purchaseId,omitempty" jsonschema:"The purchase id (UUID) whose debts to list; omit for every debt not repaid yet, all purchases together"`
}

type debtUpdateInput struct {
	PurchaseID  string  `json:"purchaseId" jsonschema:"The purchase id (UUID) the debt is about"`
	DebtID      string  `json:"debtId" jsonschema:"The debt id (UUID) to update"`
	Debtor      *string `json:"debtor,omitempty" jsonschema:"Who owes the money"`
	AmountCents *int64  `json:"amountCents,omitempty" jsonschema:"Amount owed in cents (must be > 0)"`
	ExpectedAt  *string `json:"expectedAt,omitempty" jsonschema:"Expected repayment date, YYYY-MM-DD; empty string removes it"`
	ReceivedAt  *string `json:"receivedAt,omitempty" jsonschema:"Date the money was received, YYYY-MM-DD, which marks the debt as repaid; empty string = pending again"`
	ItemID      *string `json:"itemId,omitempty" jsonschema:"Item id (UUID) the debt is for; empty string = the whole purchase"`
	Quantity    *int    `json:"quantity,omitempty" jsonschema:"Number of units of the item owed (needs an item)"`
	Note        *string `json:"note,omitempty" jsonschema:"New note"`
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
	// Only when listing the debts of every purchase.
	PurchaseID string `json:"purchaseId,omitempty"`
	Purchase   string `json:"purchase,omitempty"`
	Currency   string `json:"currency,omitempty"`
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
	if in.PurchaseID == "" {
		list, err := payments.R().ListPendingReimbursements(user.ID)
		if err != nil {
			return nil, debtListOutput{}, debtErr(err, "debt_list")
		}
		out := make([]debtDTO, 0, len(list))
		for _, rb := range list {
			d := toDebtDTO(rb)
			d.PurchaseID, d.Purchase, d.Currency = rb.PurchaseID.String(), rb.PurchaseLabel, rb.PurchaseCurrency
			out = append(out, d)
		}
		return nil, debtListOutput{Debts: out}, nil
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

func toolDebtUpdate(ctx context.Context, _ *mcpsdk.CallToolRequest, in debtUpdateInput) (*mcpsdk.CallToolResult, debtOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, debtOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, debtOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}
	list, err := payments.R().ListReimbursements(user.ID, purchaseID)
	if err != nil {
		return nil, debtOutput{}, debtErr(err, "debt_update")
	}
	i := slices.IndexFunc(list, func(rb payments.Reimbursement) bool { return rb.ID.String() == strings.ToLower(in.DebtID) })
	if i < 0 {
		return nil, debtOutput{}, errors.New("debt not found")
	}
	rb := list[i]
	body := payments.ReimbursementInput{
		Debtor: rb.Debtor, AmountCents: rb.AmountCents, ExpectedAt: rb.ExpectedAt, ReceivedAt: rb.ReceivedAt,
		Note: rb.Note, ItemID: rb.ItemID, Quantity: rb.Quantity,
	}
	set(&body.Debtor, in.Debtor)
	set(&body.AmountCents, in.AmountCents)
	set(&body.Note, in.Note)
	if err := errors.Join(setDate(&body.ExpectedAt, in.ExpectedAt), setDate(&body.ReceivedAt, in.ReceivedAt), setItem(&body.ItemID, in.ItemID)); err != nil {
		return nil, debtOutput{}, err
	}
	if in.Quantity != nil {
		body.Quantity = in.Quantity
	}
	if body.ItemID == nil {
		body.Quantity = nil
	}
	if err := body.Normalize(); err != nil {
		return nil, debtOutput{}, err
	}
	if rb, err = payments.R().UpdateReimbursement(user.ID, purchaseID, rb.ID, body); err != nil {
		return nil, debtOutput{}, debtErr(err, "debt_update")
	}
	return nil, debtOutput{Debt: toDebtDTO(rb)}, nil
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
