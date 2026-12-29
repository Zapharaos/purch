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

// --- inputs / outputs --------------------------------------------------------

type purchaseIDInput struct {
	ID string `json:"id" jsonschema:"The purchase id (UUID)"`
}

type purchaseOutput struct {
	Purchase purchaseDTO `json:"purchase"`
}

type purchaseListInput struct {
	Statuses         []string `json:"statuses,omitempty" jsonschema:"Filter by one or more workflow statuses (see purchase_vocabulary)"`
	CashbackStatuses []string `json:"cashbackStatuses,omitempty" jsonschema:"Filter by one or more cashback statuses: none, expected, waiting, paid, rejected"`
	Brand            string   `json:"brand,omitempty" jsonschema:"Filter by brand name (exact, case-insensitive)"`
	Platform         string   `json:"platform,omitempty" jsonschema:"Filter by platform name"`
	Broker           string   `json:"broker,omitempty" jsonschema:"Filter by broker name"`
	Categories       []string `json:"categories,omitempty" jsonschema:"Match purchases having ANY of these category names"`
	Tags             []string `json:"tags,omitempty" jsonschema:"Match purchases having ANY of these tag names"`
	Notebooks        []string `json:"notebooks,omitempty" jsonschema:"Match purchases filed (whole or by item) in ANY of these notebooks, by name or id"`
	DateFrom         string   `json:"dateFrom,omitempty" jsonschema:"Earliest purchase date, YYYY-MM-DD"`
	DateTo           string   `json:"dateTo,omitempty" jsonschema:"Latest purchase date, YYYY-MM-DD"`
	MinPriceCents    *int64   `json:"minPriceCents,omitempty" jsonschema:"Minimum price paid, in cents"`
	MaxPriceCents    *int64   `json:"maxPriceCents,omitempty" jsonschema:"Maximum price paid, in cents"`
	Refunded         *bool    `json:"refunded,omitempty" jsonschema:"true = only refunded (refunded > 0); false = only not refunded"`
	Query            string   `json:"query,omitempty" jsonschema:"Free-text search across label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag), item labels, and the extracted text content of attached documents (e.g. invoice PDFs)"`
	SortBy           string   `json:"sortBy,omitempty" jsonschema:"Sort field: purchasedAt, createdAt, priceCents, cashbackCents or status (default purchasedAt)"`
	SortDir          string   `json:"sortDir,omitempty" jsonschema:"Sort direction: asc or desc (default desc)"`
	Limit            uint64   `json:"limit,omitempty" jsonschema:"Page size, default 25, max 200"`
	Offset           uint64   `json:"offset,omitempty" jsonschema:"Number of items to skip for pagination"`
}

type purchaseStatsInput struct {
	purchaseListInput
	GroupBy string `json:"groupBy,omitempty" jsonschema:"Also return the totals per group: month, category, brand, platform, broker or cashbackStatus"`
}

type purchaseStatsOutput struct {
	purchases.Stats
	Groups []purchases.BreakdownBucket `json:"groups,omitempty"`
}

type purchaseListOutput struct {
	Items  []purchaseDTO `json:"items"`
	Total  int64         `json:"total"`
	Limit  uint64        `json:"limit"`
	Offset uint64        `json:"offset"`
}

type purchaseCreateInput struct {
	Label            string   `json:"label,omitempty" jsonschema:"Short human label for the purchase"`
	Brand            string   `json:"brand,omitempty" jsonschema:"Brand name; created automatically if it does not exist"`
	Platform         string   `json:"platform,omitempty" jsonschema:"Platform/store name; created if new"`
	Broker           string   `json:"broker,omitempty" jsonschema:"Cashback broker/intermediary name; created if new"`
	Category         string   `json:"category,omitempty" jsonschema:"Single category / collection name; created if new"`
	Tags             []string `json:"tags,omitempty" jsonschema:"Tag names; created if new"`
	Currency         string   `json:"currency,omitempty" jsonschema:"ISO 4217 currency, 3 letters (default EUR)"`
	PriceCents       int64    `json:"priceCents,omitempty" jsonschema:"Amount paid, in cents (e.g. 1999 = 19.99)"`
	RetailPriceCents int64    `json:"retailPriceCents,omitempty" jsonschema:"Reference retail price, in cents"`
	CashbackCents    int64    `json:"cashbackCents,omitempty" jsonschema:"Expected cashback, in cents"`
	RefundedCents    int64    `json:"refundedCents,omitempty" jsonschema:"Amount already refunded, in cents"`
	Status           string   `json:"status,omitempty" jsonschema:"Workflow status (default ordered); see purchase_vocabulary"`
	CashbackStatus   string   `json:"cashbackStatus,omitempty" jsonschema:"Cashback status (default none): none, expected, waiting, paid, rejected"`
	PurchasedAt      string   `json:"purchasedAt" jsonschema:"Purchase date, YYYY-MM-DD (required)"`
	ExpectedRefundAt string   `json:"expectedRefundAt,omitempty" jsonschema:"Expected refund date, YYYY-MM-DD"`
	ReturnDeadline   string   `json:"returnDeadline,omitempty" jsonschema:"Last day the item can be returned, YYYY-MM-DD (e.g. purchase date + 14 days)"`
	WarrantyUntil    string   `json:"warrantyUntil,omitempty" jsonschema:"Last day of warranty coverage, YYYY-MM-DD (e.g. purchase date + 2 years)"`
	OrderNumber      string   `json:"orderNumber,omitempty" jsonschema:"Order/reference number at the platform"`
	Link             string   `json:"link,omitempty" jsonschema:"URL to the order/product"`
	PaymentMethods   []string `json:"paymentMethods,omitempty" jsonschema:"Shared payment method names (a purchase can have several); created in the global catalog if new"`
	Note             string   `json:"note,omitempty" jsonschema:"Free-form note"`
	// Breakdown. When items is omitted, priceCents/retailPriceCents create a single item.
	Items       []itemInput       `json:"items,omitempty" jsonschema:"Line items (quantity × unit price). Omit to use priceCents as a single-item shorthand"`
	Adjustments []adjustmentInput `json:"adjustments,omitempty" jsonschema:"Shipping/tax/discount/gift_card lines; the total is recomputed from items + adjustments"`
}

type purchasePatchInput struct {
	ID               string    `json:"id" jsonschema:"The purchase id (UUID) to update"`
	Label            *string   `json:"label,omitempty"`
	Brand            *string   `json:"brand,omitempty" jsonschema:"Set brand by name (created if new); empty string clears it"`
	Platform         *string   `json:"platform,omitempty" jsonschema:"Set platform by name; empty string clears it"`
	Broker           *string   `json:"broker,omitempty" jsonschema:"Set broker by name; empty string clears it"`
	Category         *string   `json:"category,omitempty" jsonschema:"Set the category / collection by name (created if new); empty string clears it"`
	Tags             *[]string `json:"tags,omitempty" jsonschema:"Replace the tag set with these names; empty array clears all"`
	Currency         *string   `json:"currency,omitempty"`
	CashbackCents    *int64    `json:"cashbackCents,omitempty" jsonschema:"Expected cashback, in cents"`
	Status           *string   `json:"status,omitempty" jsonschema:"New workflow status; see purchase_vocabulary"`
	CashbackStatus   *string   `json:"cashbackStatus,omitempty" jsonschema:"New cashback status: none, expected, waiting, paid, rejected"`
	PurchasedAt      *string   `json:"purchasedAt,omitempty" jsonschema:"Purchase date, YYYY-MM-DD"`
	ExpectedRefundAt *string   `json:"expectedRefundAt,omitempty" jsonschema:"Expected refund date YYYY-MM-DD; empty string clears"`
	ReturnDeadline   *string   `json:"returnDeadline,omitempty" jsonschema:"Return deadline YYYY-MM-DD; empty string clears"`
	WarrantyUntil    *string   `json:"warrantyUntil,omitempty" jsonschema:"Warranty end YYYY-MM-DD; empty string clears"`
	OrderNumber      *string   `json:"orderNumber,omitempty"`
	Link             *string   `json:"link,omitempty"`
	PaymentMethods   *[]string `json:"paymentMethods,omitempty" jsonschema:"Replace the payment method set with these shared names; empty array clears all"`
	Note             *string   `json:"note,omitempty"`
	// Prices are computed from the breakdown, so they are not patchable directly.
	// Replace the whole breakdown: adjustments reference items in the same payload,
	// so items must be sent (non-empty) whenever adjustments is sent.
	Items       *[]itemInput       `json:"items,omitempty" jsonschema:"Replace all line items"`
	Adjustments *[]adjustmentInput `json:"adjustments,omitempty" jsonschema:"Replace all adjustments (requires items in the same call)"`
}

// itemInput / adjustmentInput are the MCP payloads for a purchase's breakdown.
type itemInput struct {
	ID                   string `json:"id,omitempty" jsonschema:"purchase_patch only: id of an existing item to update in place, which keeps its notebook links, refunds and resales. Omit for a new item; existing items left out are removed"`
	Label                string `json:"label,omitempty" jsonschema:"Article label"`
	Quantity             int    `json:"quantity,omitempty" jsonschema:"Quantity (default 1, must be > 0)"`
	UnitPriceCents       int64  `json:"unitPriceCents,omitempty" jsonschema:"Unit price paid, in cents"`
	RetailUnitPriceCents int64  `json:"retailUnitPriceCents,omitempty" jsonschema:"Reference retail unit price, in cents"`
}

type adjustmentInput struct {
	Type        string   `json:"type" jsonschema:"One of: shipping, tax, discount, gift_card"`
	Label       string   `json:"label,omitempty" jsonschema:"Optional label (promo code, carrier, …)"`
	AmountCents *int64   `json:"amountCents,omitempty" jsonschema:"Fixed amount in cents; set this OR percent, not both"`
	Percent     *float64 `json:"percent,omitempty" jsonschema:"Percentage 0-100 of the scope subtotal; set this OR amountCents"`
	TaxIncluded bool     `json:"taxIncluded,omitempty" jsonschema:"For tax lines only. When true the tax is already included in the prices (informational; no effect on the total); when false it is added to the total"`
	ItemIndex   *int     `json:"itemIndex,omitempty" jsonschema:"0-based index into items[] this applies to; omit for whole-purchase scope"`
}

func toItemInputs(items []itemInput) []purchases.PurchaseItemInput {
	out := make([]purchases.PurchaseItemInput, len(items))
	for i, it := range items {
		q := it.Quantity
		if q == 0 {
			q = 1
		}
		out[i] = purchases.PurchaseItemInput{
			Label: it.Label, Quantity: q,
			UnitPriceCents: it.UnitPriceCents, RetailUnitPriceCents: it.RetailUnitPriceCents,
		}
		// An unknown or malformed id simply creates a new item.
		if id, err := uuid.Parse(it.ID); err == nil {
			out[i].ID = &id
		}
	}
	return out
}

func toAdjustmentInputs(adj []adjustmentInput) []purchases.PurchaseAdjustmentInput {
	out := make([]purchases.PurchaseAdjustmentInput, len(adj))
	for i, a := range adj {
		out[i] = purchases.PurchaseAdjustmentInput{
			Type: a.Type, Label: a.Label, AmountCents: a.AmountCents,
			Percent: a.Percent, TaxIncluded: a.TaxIncluded, ItemIndex: a.ItemIndex,
		}
	}
	return out
}

type deleteOutput struct {
	Deleted bool `json:"deleted"`
}

type vocabularyOutput struct {
	Statuses         []string `json:"statuses"`
	CashbackStatuses []string `json:"cashbackStatuses"`
	ReferenceKinds   []string `json:"referenceKinds"`
	AttachmentTypes  []string `json:"attachmentTypes"`
	AdjustmentTypes  []string `json:"adjustmentTypes"`
	IntervalUnits    []string `json:"intervalUnits"`
	SortFields       []string `json:"sortFields"`
	Notes            string   `json:"notes"`
}

// --- handlers ----------------------------------------------------------------

func toolPurchaseList(ctx context.Context, _ *mcpsdk.CallToolRequest, in purchaseListInput) (*mcpsdk.CallToolResult, purchaseListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, purchaseListOutput{}, errUnauthenticated
	}

	filter, matchable, err := in.toFilter(user.ID)
	if err != nil {
		return nil, purchaseListOutput{}, err
	}
	filter.Normalize()
	if !matchable {
		return nil, purchaseListOutput{Items: []purchaseDTO{}, Total: 0, Limit: filter.Limit, Offset: filter.Offset}, nil
	}

	items, total, err := purchases.R().List(user.ID, filter)
	if err != nil {
		return nil, purchaseListOutput{}, toolErr(err, "purchase_list")
	}
	names, err := loadSingleRefNames(user.ID)
	if err != nil {
		return nil, purchaseListOutput{}, err
	}

	dtos := make([]purchaseDTO, 0, len(items))
	for _, p := range items {
		dtos = append(dtos, toPurchaseDTO(p, names))
	}
	return nil, purchaseListOutput{Items: dtos, Total: total, Limit: filter.Limit, Offset: filter.Offset}, nil
}

func toolPurchaseGet(ctx context.Context, _ *mcpsdk.CallToolRequest, in purchaseIDInput) (*mcpsdk.CallToolResult, purchaseOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, purchaseOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, purchaseOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}

	p, found, err := purchases.R().Get(user.ID, id)
	if err != nil {
		return nil, purchaseOutput{}, toolErr(err, "purchase_get")
	}
	if !found {
		return nil, purchaseOutput{}, errors.New("purchase not found")
	}
	names, err := loadSingleRefNames(user.ID)
	if err != nil {
		return nil, purchaseOutput{}, err
	}
	return nil, purchaseOutput{Purchase: toPurchaseDTO(p, names)}, nil
}

func toolPurchaseCreate(ctx context.Context, _ *mcpsdk.CallToolRequest, in purchaseCreateInput) (*mcpsdk.CallToolResult, purchaseOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, purchaseOutput{}, errUnauthenticated
	}

	input := purchases.PurchaseInput{
		Label:            in.Label,
		Currency:         in.Currency,
		PriceCents:       in.PriceCents,
		RetailPriceCents: in.RetailPriceCents,
		CashbackCents:    in.CashbackCents,
		RefundedCents:    in.RefundedCents,
		Status:           in.Status,
		CashbackStatus:   in.CashbackStatus,
		OrderNumber:      in.OrderNumber,
		Link:             in.Link,
		Note:             in.Note,
		Items:            toItemInputs(in.Items),
		Adjustments:      toAdjustmentInputs(in.Adjustments),
	}

	var err error
	if input.PurchasedAt, err = parseDate(in.PurchasedAt); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.ExpectedRefundAt, err = parseDate(in.ExpectedRefundAt); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.ReturnDeadline, err = parseDate(in.ReturnDeadline); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.WarrantyUntil, err = parseDate(in.WarrantyUntil); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.BrandID, err = resolveCreateShared(purchases.KindBrand, in.Brand); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.PlatformID, err = resolveCreateShared(purchases.KindPlatform, in.Platform); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.BrokerID, err = resolveCreateShared(purchases.KindBroker, in.Broker); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.CategoryID, err = resolveCreate(user.ID, purchases.KindCategory, in.Category); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.TagIDs, err = resolveCreateMany(user.ID, purchases.KindTag, in.Tags); err != nil {
		return nil, purchaseOutput{}, err
	}
	if input.PaymentMethodIDs, err = resolveCreateManyShared(purchases.KindPaymentMethod, in.PaymentMethods); err != nil {
		return nil, purchaseOutput{}, err
	}

	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		return nil, purchaseOutput{}, err
	}

	id, err := purchases.R().Create(user.ID, input)
	if err != nil {
		return nil, purchaseOutput{}, toolErr(err, "purchase_create")
	}
	return getPurchaseOutput(user.ID, id)
}

func toolPurchasePatch(ctx context.Context, _ *mcpsdk.CallToolRequest, in purchasePatchInput) (*mcpsdk.CallToolResult, purchaseOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, purchaseOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, purchaseOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}

	var patch purchases.PurchasePatch
	if in.Label != nil {
		patch.Label = utils.Optional[string]{Present: true, Value: *in.Label}
	}
	if err := patchSharedRef(purchases.KindBrand, in.Brand, &patch.BrandID); err != nil {
		return nil, purchaseOutput{}, err
	}
	if err := patchSharedRef(purchases.KindPlatform, in.Platform, &patch.PlatformID); err != nil {
		return nil, purchaseOutput{}, err
	}
	if err := patchSharedRef(purchases.KindBroker, in.Broker, &patch.BrokerID); err != nil {
		return nil, purchaseOutput{}, err
	}
	if err := patchRef(user.ID, purchases.KindCategory, in.Category, &patch.CategoryID); err != nil {
		return nil, purchaseOutput{}, err
	}
	if in.Tags != nil {
		ids, err := resolveCreateMany(user.ID, purchases.KindTag, *in.Tags)
		if err != nil {
			return nil, purchaseOutput{}, err
		}
		patch.TagIDs = utils.Optional[[]uuid.UUID]{Present: true, Value: ids}
	}
	if in.PaymentMethods != nil {
		ids, err := resolveCreateManyShared(purchases.KindPaymentMethod, *in.PaymentMethods)
		if err != nil {
			return nil, purchaseOutput{}, err
		}
		patch.PaymentMethodIDs = utils.Optional[[]uuid.UUID]{Present: true, Value: ids}
	}
	if in.Currency != nil {
		patch.Currency = utils.Optional[string]{Present: true, Value: *in.Currency}
	}
	patchInt64(in.CashbackCents, &patch.CashbackCents)
	if in.Items != nil {
		patch.Items = utils.Optional[[]purchases.PurchaseItemInput]{Present: true, Value: toItemInputs(*in.Items)}
	}
	if in.Adjustments != nil {
		patch.Adjustments = utils.Optional[[]purchases.PurchaseAdjustmentInput]{Present: true, Value: toAdjustmentInputs(*in.Adjustments)}
	}
	if in.Status != nil {
		patch.Status = utils.Optional[string]{Present: true, Value: *in.Status}
	}
	if in.CashbackStatus != nil {
		patch.CashbackStatus = utils.Optional[string]{Present: true, Value: *in.CashbackStatus}
	}
	if in.PurchasedAt != nil {
		d, err := parseDate(*in.PurchasedAt)
		if err != nil {
			return nil, purchaseOutput{}, err
		}
		patch.PurchasedAt = utils.Optional[utils.Date]{Present: true, Value: d}
	}
	if in.ExpectedRefundAt != nil {
		d, err := parseDate(*in.ExpectedRefundAt)
		if err != nil {
			return nil, purchaseOutput{}, err
		}
		patch.ExpectedRefundAt = utils.Optional[utils.Date]{Present: true, Value: d}
	}
	for _, f := range []struct {
		in  *string
		dst *utils.Optional[utils.Date]
	}{{in.ReturnDeadline, &patch.ReturnDeadline}, {in.WarrantyUntil, &patch.WarrantyUntil}} {
		if f.in == nil {
			continue
		}
		d, err := parseDate(*f.in)
		if err != nil {
			return nil, purchaseOutput{}, err
		}
		*f.dst = utils.Optional[utils.Date]{Present: true, Value: d}
	}
	patchString(in.OrderNumber, &patch.OrderNumber)
	patchString(in.Link, &patch.Link)
	patchString(in.Note, &patch.Note)

	if ok, err := patch.IsValid(); !ok {
		return nil, purchaseOutput{}, err
	}
	if err := purchases.R().Patch(user.ID, id, patch); err != nil {
		if errors.Is(err, purchases.ErrNotFound) {
			return nil, purchaseOutput{}, errors.New("purchase not found")
		}
		return nil, purchaseOutput{}, toolErr(err, "purchase_patch")
	}
	return getPurchaseOutput(user.ID, id)
}

func toolPurchaseDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in purchaseIDInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	if err := purchases.R().Delete(user.ID, id); err != nil {
		if errors.Is(err, purchases.ErrNotFound) {
			return nil, deleteOutput{}, errors.New("purchase not found")
		}
		return nil, deleteOutput{}, toolErr(err, "purchase_delete")
	}
	return nil, deleteOutput{Deleted: true}, nil
}

func toolPurchaseStats(ctx context.Context, _ *mcpsdk.CallToolRequest, in purchaseStatsInput) (*mcpsdk.CallToolResult, purchaseStatsOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, purchaseStatsOutput{}, errUnauthenticated
	}
	dimensions := []purchases.BreakdownDimension{
		purchases.BreakdownByMonth, purchases.BreakdownByCategory, purchases.BreakdownByBrand,
		purchases.BreakdownByPlatform, purchases.BreakdownByBroker, purchases.BreakdownByCashbackStatus,
	}
	dimension := purchases.BreakdownDimension(in.GroupBy)
	if in.GroupBy != "" && !slices.Contains(dimensions, dimension) {
		return nil, purchaseStatsOutput{}, fmt.Errorf("invalid groupBy %q, accepted: %v", in.GroupBy, dimensions)
	}
	filter, matchable, err := in.toFilter(user.ID)
	if err != nil {
		return nil, purchaseStatsOutput{}, err
	}
	if !matchable {
		return nil, purchaseStatsOutput{}, nil
	}
	stats, err := purchases.R().Stats(user.ID, filter)
	if err != nil {
		return nil, purchaseStatsOutput{}, toolErr(err, "purchase_stats")
	}
	out := purchaseStatsOutput{Stats: stats}
	if in.GroupBy != "" {
		breakdown, err := purchases.R().Breakdown(user.ID, filter, dimension)
		if err != nil {
			return nil, purchaseStatsOutput{}, toolErr(err, "purchase_stats")
		}
		out.Groups = breakdown.Buckets
	}
	return nil, out, nil
}

func toolPurchaseVocabulary(_ context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, vocabularyOutput, error) {
	return nil, vocabularyOutput{
		Statuses: []string{
			purchases.StatusOrdered, purchases.StatusPaid, purchases.StatusReceived,
			purchases.StatusCashbackRequested, purchases.StatusRefunded, purchases.StatusClosed,
			purchases.StatusCancelled, purchases.StatusDisputed,
		},
		CashbackStatuses: []string{
			purchases.CashbackNone, purchases.CashbackExpected, purchases.CashbackWaiting,
			purchases.CashbackPaid, purchases.CashbackRejected,
		},
		ReferenceKinds: []string{
			purchases.KindBrand, purchases.KindPlatform, purchases.KindBroker,
			purchases.KindPaymentMethod, purchases.KindCategory, purchases.KindTag,
		},
		AttachmentTypes: []string{
			purchases.AttachmentInvoice, purchases.AttachmentPaymentProof,
			purchases.AttachmentCashbackProof, purchases.AttachmentOther,
		},
		AdjustmentTypes: []string{
			purchases.AdjustmentShipping, purchases.AdjustmentTax,
			purchases.AdjustmentDiscount, purchases.AdjustmentGiftCard,
		},
		IntervalUnits: []string{
			purchases.IntervalDay, purchases.IntervalWeek,
			purchases.IntervalMonth, purchases.IntervalYear,
		},
		SortFields: []string{"purchasedAt", "createdAt", "priceCents", "cashbackCents", "status"},
		Notes:      "All monetary amounts are integer cents. Dates are YYYY-MM-DD. References (brand/platform/broker/category/tag) are passed by name and auto-created. The purchase_list `query` is a broad free-text search: it matches the label, order number, note, link, payment method, reference names, item labels, and the extracted text of attached documents (invoices, receipts) — so you can find a purchase by its brand, or by content that only appears inside its files. Structured filters (status, dates, price range, refunded, reference ids) remain separate from `query`. Refunds are recorded via refund_add (possibly partial, optionally per item); refundedCents is their sum and is not patchable directly.",
	}, nil
}

// --- helpers -----------------------------------------------------------------

// getPurchaseOutput loads a purchase and maps it to the tool output shape.
func getPurchaseOutput(userID, id uuid.UUID) (*mcpsdk.CallToolResult, purchaseOutput, error) {
	p, found, err := purchases.R().Get(userID, id)
	if err != nil {
		return nil, purchaseOutput{}, toolErr(err, "purchase_get")
	}
	if !found {
		return nil, purchaseOutput{}, errors.New("purchase not found")
	}
	names, err := loadSingleRefNames(userID)
	if err != nil {
		return nil, purchaseOutput{}, err
	}
	return nil, purchaseOutput{Purchase: toPurchaseDTO(p, names)}, nil
}

// toFilter converts the tool input into a repository ListFilter. The bool result
// is false when a name-based reference filter matches nothing that exists, in
// which case the caller should short-circuit to an empty result.
func (in purchaseListInput) toFilter(userID uuid.UUID) (purchases.ListFilter, bool, error) {
	f := purchases.ListFilter{
		Statuses:         in.Statuses,
		CashbackStatuses: in.CashbackStatuses,
		Search:           in.Query,
		MinPrice:         in.MinPriceCents,
		MaxPrice:         in.MaxPriceCents,
		Refunded:         in.Refunded,
		SortBy:           in.SortBy,
		SortDir:          in.SortDir,
		Limit:            in.Limit,
		Offset:           in.Offset,
	}

	if in.DateFrom != "" {
		d, err := parseDate(in.DateFrom)
		if err != nil {
			return f, false, err
		}
		f.DateFrom = &d
	}
	if in.DateTo != "" {
		d, err := parseDate(in.DateTo)
		if err != nil {
			return f, false, err
		}
		f.DateTo = &d
	}

	singles := []struct {
		name string
		kind string
		dst  **uuid.UUID
	}{
		{in.Brand, purchases.KindBrand, &f.BrandID},
		{in.Platform, purchases.KindPlatform, &f.PlatformID},
		{in.Broker, purchases.KindBroker, &f.BrokerID},
	}
	for _, s := range singles {
		if s.name == "" {
			continue
		}
		id, found, err := resolveExistingSharedRef(s.kind, s.name)
		if err != nil {
			return f, false, err
		}
		if !found {
			return f, false, nil
		}
		idCopy := id
		*s.dst = &idCopy
	}

	if len(in.Categories) > 0 {
		ids, err := resolveExistingRefs(userID, purchases.KindCategory, in.Categories)
		if err != nil {
			return f, false, err
		}
		if len(ids) == 0 {
			return f, false, nil
		}
		f.CategoryIDs = ids
	}
	if len(in.Tags) > 0 {
		ids, err := resolveExistingRefs(userID, purchases.KindTag, in.Tags)
		if err != nil {
			return f, false, err
		}
		if len(ids) == 0 {
			return f, false, nil
		}
		f.TagIDs = ids
	}
	if len(in.Notebooks) > 0 {
		ids, err := resolveExistingNotebooks(userID, in.Notebooks)
		if err != nil {
			return f, false, err
		}
		if len(ids) == 0 {
			return f, false, nil
		}
		f.NotebookIDs = ids
	}

	return f, true, nil
}

// resolveCreate resolves (creating if needed) a single reference by name, or nil
// when the name is empty.
func resolveCreate(userID uuid.UUID, kind, name string) (*uuid.UUID, error) {
	if strings.TrimSpace(name) == "" {
		return nil, nil
	}
	id, err := purchases.R().ResolveReference(userID, kind, name)
	if err != nil {
		return nil, toolErr(err, "resolve_reference")
	}
	return &id, nil
}

// resolveCreateMany resolves (creating if needed) a set of references by name.
func resolveCreateMany(userID uuid.UUID, kind string, names []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(names))
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			continue
		}
		id, err := purchases.R().ResolveReference(userID, kind, n)
		if err != nil {
			return nil, toolErr(err, "resolve_reference")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// resolveExistingRefs maps a set of names to the ids that actually exist
// (case-insensitive), skipping unknown names. Used for filters.
func resolveExistingRefs(userID uuid.UUID, kind string, names []string) ([]uuid.UUID, error) {
	refs, err := purchases.R().ListReferences(userID, kind)
	if err != nil {
		return nil, toolErr(err, "list_references")
	}
	byName := make(map[string]uuid.UUID, len(refs))
	for _, ref := range refs {
		byName[strings.ToLower(ref.Name)] = ref.ID
	}
	ids := make([]uuid.UUID, 0, len(names))
	for _, n := range names {
		if id, ok := byName[strings.ToLower(strings.TrimSpace(n))]; ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// patchRef fills a single-valued reference patch field: nil pointer = untouched,
// empty string = clear, non-empty = resolve (create if needed) and set.
func patchRef(userID uuid.UUID, kind string, name *string, dst *utils.Optional[*uuid.UUID]) error {
	if name == nil {
		return nil
	}
	opt := utils.Optional[*uuid.UUID]{Present: true}
	if strings.TrimSpace(*name) != "" {
		id, err := purchases.R().ResolveReference(userID, kind, *name)
		if err != nil {
			return toolErr(err, "resolve_reference")
		}
		opt.Value = &id
	}
	*dst = opt
	return nil
}

func patchInt64(src *int64, dst *utils.Optional[int64]) {
	if src != nil {
		*dst = utils.Optional[int64]{Present: true, Value: *src}
	}
}

// resolveCreateShared resolves (creating if needed) a single shared reference by
// name in the global catalog, or nil when the name is empty. Used for the
// single-valued brand/platform/broker.
func resolveCreateShared(kind, name string) (*uuid.UUID, error) {
	if strings.TrimSpace(name) == "" {
		return nil, nil
	}
	id, err := purchases.R().ResolveSharedReference(kind, name)
	if err != nil {
		return nil, toolErr(err, "resolve_shared_reference")
	}
	return &id, nil
}

// resolveCreateManyShared resolves (creating if needed) a set of shared references
// by name in the global catalog. Used for the many-to-many payment methods.
func resolveCreateManyShared(kind string, names []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(names))
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			continue
		}
		id, err := purchases.R().ResolveSharedReference(kind, n)
		if err != nil {
			return nil, toolErr(err, "resolve_shared_reference")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// patchSharedRef fills a single-valued shared reference patch field: nil pointer =
// untouched, empty string = clear, non-empty = resolve (create if needed) and set.
func patchSharedRef(kind string, name *string, dst *utils.Optional[*uuid.UUID]) error {
	if name == nil {
		return nil
	}
	opt := utils.Optional[*uuid.UUID]{Present: true}
	if strings.TrimSpace(*name) != "" {
		id, err := purchases.R().ResolveSharedReference(kind, *name)
		if err != nil {
			return toolErr(err, "resolve_shared_reference")
		}
		opt.Value = &id
	}
	*dst = opt
	return nil
}

func patchString(src *string, dst *utils.Optional[string]) {
	if src != nil {
		*dst = utils.Optional[string]{Present: true, Value: *src}
	}
}
