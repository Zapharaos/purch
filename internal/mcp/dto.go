package mcp

import (
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// The DTOs below are the stable, agent-facing shapes returned by the tools. They
// deliberately use plain types (string ids/dates, integer cents) rather than the
// internal domain structs, so the generated JSON schemas are predictable and do
// not leak custom-marshaling types (uuid.UUID, utils.Date).

type referenceDTO struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

type purchaseDTO struct {
	ID       string   `json:"id"`
	Label    string   `json:"label,omitempty"`
	Brand    string   `json:"brand,omitempty"`
	Platform string   `json:"platform,omitempty"`
	Broker   string   `json:"broker,omitempty"`
	Category string   `json:"category,omitempty"`
	Tags     []string `json:"tags"`
	// Notebooks names the notebooks the purchase (or one of its items) is filed in.
	Notebooks []string `json:"notebooks"`
	Currency  string   `json:"currency"`

	PriceCents          int64 `json:"priceCents"`
	RetailPriceCents    int64 `json:"retailPriceCents"`
	CashbackCents       int64 `json:"cashbackCents"`
	RefundedCents       int64 `json:"refundedCents"`
	ResaleProceedsCents int64 `json:"resaleProceedsCents"`
	FinalCostCents      int64 `json:"finalCostCents"`
	MarginCents         int64 `json:"marginCents"`
	RealizedMarginCents int64 `json:"realizedMarginCents"`

	CashbackRate float64 `json:"cashbackRate"`
	ROI          float64 `json:"roi"`
	RealizedROI  float64 `json:"realizedRoi"`

	Status           string `json:"status"`
	CashbackStatus   string `json:"cashbackStatus"`
	PurchasedAt      string `json:"purchasedAt,omitempty"`
	ExpectedRefundAt string `json:"expectedRefundAt,omitempty"`
	RefundedAt       string `json:"refundedAt,omitempty"`
	ReturnDeadline   string `json:"returnDeadline,omitempty"`
	WarrantyUntil    string `json:"warrantyUntil,omitempty"`

	OrderNumber    string   `json:"orderNumber,omitempty"`
	Link           string   `json:"link,omitempty"`
	PaymentMethods []string `json:"paymentMethods"`
	Note           string   `json:"note,omitempty"`

	Items       []purchaseItemDTO       `json:"items"`
	Adjustments []purchaseAdjustmentDTO `json:"adjustments"`
	Refunds     []purchaseRefundDTO     `json:"refunds"`
	Resales     []purchaseResaleDTO     `json:"resales"`

	SubscriptionID string `json:"subscriptionId,omitempty"`

	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type purchaseRefundDTO struct {
	ID          string `json:"id"`
	ItemID      string `json:"itemId,omitempty"`
	Quantity    *int   `json:"quantity,omitempty"`
	AmountCents int64  `json:"amountCents"`
	RefundedAt  string `json:"refundedAt,omitempty"`
	Note        string `json:"note,omitempty"`
}

type purchaseResaleDTO struct {
	ID               string   `json:"id"`
	ItemIDs          []string `json:"itemIds"`
	Quantity         *int     `json:"quantity,omitempty"`
	AmountCents      int64    `json:"amountCents"`
	CommissionCents  int64    `json:"commissionCents"`
	FeesCents        int64    `json:"feesCents"`
	NetProceedsCents int64    `json:"netProceedsCents"`
	SoldAt           string   `json:"soldAt,omitempty"`
	Buyer            string   `json:"buyer,omitempty"`
	Note             string   `json:"note,omitempty"`
}

type purchaseItemDTO struct {
	ID                   string `json:"id"`
	Label                string `json:"label,omitempty"`
	Quantity             int    `json:"quantity"`
	UnitPriceCents       int64  `json:"unitPriceCents"`
	RetailUnitPriceCents int64  `json:"retailUnitPriceCents"`
	// Units still held once refunds and resales scoped to the item are counted.
	RemainingQuantity int `json:"remainingQuantity"`
}

type purchaseAdjustmentDTO struct {
	ID          string   `json:"id"`
	ItemID      string   `json:"itemId,omitempty"`
	Type        string   `json:"type"`
	Label       string   `json:"label,omitempty"`
	AmountCents *int64   `json:"amountCents,omitempty"`
	Percent     *float64 `json:"percent,omitempty"`
	TaxIncluded bool     `json:"taxIncluded"`
}

type attachmentDTO struct {
	ID         string `json:"id"`
	PurchaseID string `json:"purchaseId"`
	Type       string `json:"type"`
	FileName   string `json:"fileName"`
	MimeType   string `json:"mimeType,omitempty"`
	SizeBytes  int64  `json:"sizeBytes"`
	CreatedAt  string `json:"createdAt"`
}

// --- mappers -----------------------------------------------------------------

func toReferenceDTO(ref purchases.Reference) referenceDTO {
	return referenceDTO{ID: ref.ID.String(), Kind: ref.Kind, Name: ref.Name, Color: ref.Color}
}

func toReferenceDTOs(refs []purchases.Reference) []referenceDTO {
	out := make([]referenceDTO, 0, len(refs))
	for _, ref := range refs {
		out = append(out, toReferenceDTO(ref))
	}
	return out
}

// toSharedReferenceDTO maps a shared reference (no owner, no color) to the stable
// agent-facing shape.
func toSharedReferenceDTO(ref purchases.SharedReference) referenceDTO {
	return referenceDTO{ID: ref.ID.String(), Kind: ref.Kind, Name: ref.Name}
}

func toSharedReferenceDTOs(refs []purchases.SharedReference) []referenceDTO {
	out := make([]referenceDTO, 0, len(refs))
	for _, ref := range refs {
		out = append(out, toSharedReferenceDTO(ref))
	}
	return out
}

func toAttachmentDTO(a purchases.Attachment) attachmentDTO {
	return attachmentDTO{
		ID:         a.ID.String(),
		PurchaseID: a.PurchaseID.String(),
		Type:       a.Type,
		FileName:   a.FileName,
		MimeType:   a.MimeType,
		SizeBytes:  a.SizeBytes,
		CreatedAt:  fmtTime(a.CreatedAt),
	}
}

// toPurchaseDTO maps a purchase with its relations. names resolves the single-
// valued reference ids (brand/platform/broker/category) to display names.
func toPurchaseDTO(p purchases.PurchaseWithRelations, names map[uuid.UUID]string) purchaseDTO {
	tags := make([]string, 0, len(p.Tags))
	for _, t := range p.Tags {
		tags = append(tags, t.Name)
	}
	notebookNames := make([]string, 0, len(p.Notebooks))
	for _, nb := range p.Notebooks {
		notebookNames = append(notebookNames, nb.Name)
	}
	paymentMethods := make([]string, 0, len(p.PaymentMethods))
	for _, pm := range p.PaymentMethods {
		paymentMethods = append(paymentMethods, pm.Name)
	}
	items := make([]purchaseItemDTO, 0, len(p.Items))
	for _, it := range p.Items {
		items = append(items, purchaseItemDTO{
			ID: it.ID.String(), Label: it.Label, Quantity: it.Quantity,
			UnitPriceCents: it.UnitPriceCents, RetailUnitPriceCents: it.RetailUnitPriceCents, RemainingQuantity: it.RemainingQuantity,
		})
	}
	adjustments := make([]purchaseAdjustmentDTO, 0, len(p.Adjustments))
	for _, a := range p.Adjustments {
		d := purchaseAdjustmentDTO{
			ID: a.ID.String(), Type: a.Type, Label: a.Label,
			AmountCents: a.AmountCents, Percent: a.Percent, TaxIncluded: a.TaxIncluded,
		}
		if a.ItemID != nil {
			d.ItemID = a.ItemID.String()
		}
		adjustments = append(adjustments, d)
	}
	refunds := make([]purchaseRefundDTO, 0, len(p.Refunds))
	for _, rf := range p.Refunds {
		d := purchaseRefundDTO{
			ID: rf.ID.String(), AmountCents: rf.AmountCents,
			RefundedAt: fmtDate(rf.RefundedAt), Note: rf.Note,
		}
		if rf.ItemID != nil {
			d.ItemID = rf.ItemID.String()
		}
		refunds = append(refunds, d)
	}
	resales := make([]purchaseResaleDTO, 0, len(p.Resales))
	for _, rs := range p.Resales {
		d := purchaseResaleDTO{
			ID: rs.ID.String(), AmountCents: rs.AmountCents,
			CommissionCents: rs.CommissionCents, FeesCents: rs.FeesCents,
			NetProceedsCents: rs.NetProceedsCents, SoldAt: fmtDate(rs.SoldAt), Buyer: rs.Buyer, Note: rs.Note,
			ItemIDs: uuidStrings(rs.ItemIDs),
		}
		resales = append(resales, d)
	}
	return purchaseDTO{
		ID:                  p.ID.String(),
		Label:               p.Label,
		Brand:               refName(names, p.BrandID),
		Platform:            refName(names, p.PlatformID),
		Broker:              refName(names, p.BrokerID),
		Category:            refName(names, p.CategoryID),
		Tags:                tags,
		Notebooks:           notebookNames,
		Currency:            p.Currency,
		PriceCents:          p.PriceCents,
		RetailPriceCents:    p.RetailPriceCents,
		CashbackCents:       p.CashbackCents,
		RefundedCents:       p.RefundedCents,
		ResaleProceedsCents: p.ResaleProceedsCents,
		FinalCostCents:      p.FinalCostCents,
		MarginCents:         p.MarginCents,
		RealizedMarginCents: p.RealizedMarginCents,
		CashbackRate:        p.CashbackRate,
		ROI:                 p.ROI,
		RealizedROI:         p.RealizedROI,
		Status:              p.Status,
		CashbackStatus:      p.CashbackStatus,
		PurchasedAt:         fmtDate(p.PurchasedAt),
		ExpectedRefundAt:    fmtDate(p.ExpectedRefundAt),
		RefundedAt:          fmtTimePtr(p.RefundedAt),
		ReturnDeadline:      fmtDate(p.ReturnDeadline),
		WarrantyUntil:       fmtDate(p.WarrantyUntil),
		OrderNumber:         p.OrderNumber,
		Link:                p.Link,
		PaymentMethods:      paymentMethods,
		Note:                p.Note,
		Items:               items,
		Adjustments:         adjustments,
		Refunds:             refunds,
		Resales:             resales,
		SubscriptionID:      subscriptionIDString(p.SubscriptionID),
		CreatedAt:           fmtTime(p.CreatedAt),
		UpdatedAt:           fmtTime(p.UpdatedAt),
	}
}

// subscriptionIDString renders an optional subscription id (empty when nil).
func subscriptionIDString(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// loadSingleRefNames builds an id→name map for the single-valued reference ids
// displayed on returned purchases/subscriptions: the shared brand/platform/broker
// catalog plus the user's own categories (private, user-scoped).
func loadSingleRefNames(userID uuid.UUID) (map[uuid.UUID]string, error) {
	names := make(map[uuid.UUID]string)
	for _, kind := range []string{purchases.KindBrand, purchases.KindPlatform, purchases.KindBroker} {
		refs, err := purchases.R().ListSharedReferences(kind)
		if err != nil {
			return nil, toolErr(err, "load_ref_names")
		}
		for _, ref := range refs {
			names[ref.ID] = ref.Name
		}
	}
	cats, err := purchases.R().ListReferences(userID, purchases.KindCategory)
	if err != nil {
		return nil, toolErr(err, "load_ref_names")
	}
	for _, ref := range cats {
		names[ref.ID] = ref.Name
	}
	return names, nil
}

// resolveExistingSharedRef finds an existing shared reference id by name
// (case-insensitive) WITHOUT creating it — used for filters, where a missing name
// means "no match".
func resolveExistingSharedRef(kind, name string) (uuid.UUID, bool, error) {
	refs, err := purchases.R().ListSharedReferences(kind)
	if err != nil {
		return uuid.Nil, false, toolErr(err, "resolve_shared_ref")
	}
	for _, ref := range refs {
		if strings.EqualFold(ref.Name, name) {
			return ref.ID, true, nil
		}
	}
	return uuid.Nil, false, nil
}

// --- formatting helpers ------------------------------------------------------

func fmtDate(d utils.Date) string {
	if d.IsZero() {
		return ""
	}
	return d.Time.Format(utils.DateLayout)
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func fmtTimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return fmtTime(*t)
}

func refName(names map[uuid.UUID]string, id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return names[*id]
}

// parseDate parses "YYYY-MM-DD" (empty → zero Date) reusing utils.Date semantics.
func parseDate(s string) (utils.Date, error) {
	var d utils.Date
	s = strings.TrimSpace(s)
	if s == "" {
		return d, nil
	}
	if err := d.UnmarshalJSON([]byte(`"` + s + `"`)); err != nil {
		return d, err
	}
	return d, nil
}

// uuidStrings formats ids as strings (always a non-nil slice).
func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}
