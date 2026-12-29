package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

type resaleAddInput struct {
	PurchaseID      string   `json:"purchaseId" jsonschema:"The purchase id (UUID) to record the resale on"`
	AmountCents     int64    `json:"amountCents" jsonschema:"Gross sale price in cents (>= 0; 0 for an item given away)"`
	CommissionCents int64    `json:"commissionCents,omitempty" jsonschema:"Marketplace commission in cents (>= 0, default 0)"`
	FeesCents       int64    `json:"feesCents,omitempty" jsonschema:"Other fees such as shipping, in cents (>= 0, default 0)"`
	SoldAt          string   `json:"soldAt,omitempty" jsonschema:"Sale date, YYYY-MM-DD (default today)"`
	ItemIDs         []string `json:"itemIds,omitempty" jsonschema:"Optional item ids (UUIDs) this resale covers (several for a bundle); omit for a whole-purchase resale"`
	Buyer           string   `json:"buyer,omitempty" jsonschema:"Who bought or received the item, or the platform it was sold on"`
	Quantity        *int     `json:"quantity,omitempty" jsonschema:"Optional number of units of the item sold (needs itemId with exactly one item; omit = every unit still held). The amount stays the amount entered."`
	Note            string   `json:"note,omitempty" jsonschema:"Optional note"`
}

type resaleUpdateInput struct {
	PurchaseID      string    `json:"purchaseId" jsonschema:"The purchase id (UUID) the resale is recorded on"`
	ResaleID        string    `json:"resaleId" jsonschema:"The resale id (UUID) to update"`
	AmountCents     *int64    `json:"amountCents,omitempty" jsonschema:"Gross sale price in cents (>= 0)"`
	CommissionCents *int64    `json:"commissionCents,omitempty" jsonschema:"Marketplace commission in cents (>= 0)"`
	FeesCents       *int64    `json:"feesCents,omitempty" jsonschema:"Other fees such as shipping, in cents (>= 0)"`
	SoldAt          *string   `json:"soldAt,omitempty" jsonschema:"Sale date, YYYY-MM-DD"`
	ItemIDs         *[]string `json:"itemIds,omitempty" jsonschema:"Replaces the item ids (UUIDs) this resale covers; empty array = the whole purchase"`
	Buyer           *string   `json:"buyer,omitempty" jsonschema:"Who bought or received the item, or the platform it was sold on"`
	Quantity        *int      `json:"quantity,omitempty" jsonschema:"Number of units of the item sold (needs exactly one item)"`
	Note            *string   `json:"note,omitempty" jsonschema:"New note"`
}

type resaleListInput struct {
	PurchaseID string `json:"purchaseId" jsonschema:"The purchase id (UUID) whose resales to list"`
}

type resaleIDInput struct {
	ResaleID string `json:"resaleId" jsonschema:"The resale id (UUID) to delete"`
}

type resaleListOutput struct {
	Resales []purchaseResaleDTO `json:"resales"`
}

type resaleOutput struct {
	Resale purchaseResaleDTO `json:"resale"`
}

func toResaleDTO(rs purchases.PurchaseResale) purchaseResaleDTO {
	d := purchaseResaleDTO{
		ID: rs.ID.String(), AmountCents: rs.AmountCents,
		CommissionCents: rs.CommissionCents, FeesCents: rs.FeesCents,
		NetProceedsCents: rs.AmountCents - rs.CommissionCents - rs.FeesCents,
		SoldAt:           fmtDate(rs.SoldAt), Buyer: rs.Buyer, Note: rs.Note,
		ItemIDs: uuidStrings(rs.ItemIDs), Quantity: rs.Quantity,
	}
	return d
}

func toolResaleAdd(ctx context.Context, _ *mcpsdk.CallToolRequest, in resaleAddInput) (*mcpsdk.CallToolResult, resaleOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, resaleOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, resaleOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}

	resale := purchases.PurchaseResale{
		ID: uuid.New(), PurchaseID: purchaseID, UserID: user.ID,
		AmountCents: in.AmountCents, CommissionCents: in.CommissionCents,
		FeesCents: in.FeesCents, Buyer: in.Buyer, Note: in.Note, Quantity: in.Quantity,
	}
	if ok, err := (purchases.PurchaseResaleInput{
		AmountCents: in.AmountCents, CommissionCents: in.CommissionCents, FeesCents: in.FeesCents, Buyer: in.Buyer,
		Quantity: in.Quantity,
	}).IsValid(); !ok {
		return nil, resaleOutput{}, err
	}
	for _, raw := range in.ItemIDs {
		itemID, err := uuid.Parse(raw)
		if err != nil {
			return nil, resaleOutput{}, fmt.Errorf("invalid itemId %q", raw)
		}
		resale.ItemIDs = append(resale.ItemIDs, itemID)
	}
	if in.SoldAt != "" {
		d, err := parseDate(in.SoldAt)
		if err != nil {
			return nil, resaleOutput{}, err
		}
		resale.SoldAt = d
	} else {
		now := utils.GetNowTZ()
		resale.SoldAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}

	if len(resale.ItemIDs) != 1 {
		resale.Quantity = nil
	}
	if err := purchases.R().CreateResale(resale); err != nil {
		switch {
		case errors.Is(err, purchases.ErrNotFound):
			return nil, resaleOutput{}, errors.New("purchase not found")
		case errors.Is(err, purchases.ErrResaleItemInvalid):
			return nil, resaleOutput{}, errors.New("item does not belong to the purchase")
		case errors.Is(err, purchases.ErrQuantityExceeded):
			return nil, resaleOutput{}, errors.New("refunded + resold units would exceed the item's quantity")
		default:
			return nil, resaleOutput{}, toolErr(err, "resale_add")
		}
	}
	return nil, resaleOutput{Resale: toResaleDTO(resale)}, nil
}

func toolResaleUpdate(ctx context.Context, _ *mcpsdk.CallToolRequest, in resaleUpdateInput) (*mcpsdk.CallToolResult, resaleOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, resaleOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, resaleOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}
	list, err := purchases.R().ListResales(user.ID, purchaseID)
	if err != nil {
		return nil, resaleOutput{}, toolErr(err, "resale_update")
	}
	i := slices.IndexFunc(list, func(rs purchases.PurchaseResale) bool { return rs.ID.String() == strings.ToLower(in.ResaleID) })
	if i < 0 {
		return nil, resaleOutput{}, errors.New("resale not found")
	}
	resale := list[i]
	resale.UserID, resale.PurchaseID = user.ID, purchaseID
	set(&resale.AmountCents, in.AmountCents)
	set(&resale.CommissionCents, in.CommissionCents)
	set(&resale.FeesCents, in.FeesCents)
	set(&resale.Buyer, in.Buyer)
	set(&resale.Note, in.Note)
	if err := setDate(&resale.SoldAt, in.SoldAt); err != nil {
		return nil, resaleOutput{}, err
	}
	if in.ItemIDs != nil {
		resale.ItemIDs = nil
		for _, raw := range *in.ItemIDs {
			itemID, err := uuid.Parse(raw)
			if err != nil {
				return nil, resaleOutput{}, fmt.Errorf("invalid itemId %q", raw)
			}
			resale.ItemIDs = append(resale.ItemIDs, itemID)
		}
	}
	if in.Quantity != nil {
		resale.Quantity = in.Quantity
	}
	if len(resale.ItemIDs) != 1 {
		resale.Quantity = nil
	}
	if ok, err := (purchases.PurchaseResaleInput{
		AmountCents: resale.AmountCents, CommissionCents: resale.CommissionCents, FeesCents: resale.FeesCents,
		Buyer: resale.Buyer, Quantity: resale.Quantity,
	}).IsValid(); !ok {
		return nil, resaleOutput{}, err
	}
	if err := purchases.R().UpdateResale(resale); err != nil {
		return nil, resaleOutput{}, toolErr(err, "resale_update")
	}
	return nil, resaleOutput{Resale: toResaleDTO(resale)}, nil
}

func toolResaleList(ctx context.Context, _ *mcpsdk.CallToolRequest, in resaleListInput) (*mcpsdk.CallToolResult, resaleListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, resaleListOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, resaleListOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}
	list, err := purchases.R().ListResales(user.ID, purchaseID)
	if err != nil {
		return nil, resaleListOutput{}, toolErr(err, "resale_list")
	}
	dtos := make([]purchaseResaleDTO, 0, len(list))
	for _, rs := range list {
		dtos = append(dtos, toResaleDTO(rs))
	}
	return nil, resaleListOutput{Resales: dtos}, nil
}

func toolResaleDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in resaleIDInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	resaleID, err := uuid.Parse(in.ResaleID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid resaleId %q", in.ResaleID)
	}
	if _, err := purchases.R().DeleteResale(user.ID, resaleID); err != nil {
		if errors.Is(err, purchases.ErrResaleNotFound) {
			return nil, deleteOutput{}, errors.New("resale not found")
		}
		return nil, deleteOutput{}, toolErr(err, "resale_delete")
	}
	return nil, deleteOutput{Deleted: true}, nil
}
