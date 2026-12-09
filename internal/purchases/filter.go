package purchases

import (
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

// Default and maximum page sizes for the list endpoint.
const (
	DefaultLimit = 25
	MaxLimit     = 200
	// MaxExportRows caps how many rows a single export may return, guarding
	// against unbounded memory use on very large filtered sets. An export that
	// hits this cap is silently truncated to the first MaxExportRows rows.
	MaxExportRows = 50000
)

// sortableColumns whitelists the columns a client may sort by, guarding against
// SQL injection through the sort parameter.
var sortableColumns = map[string]string{
	"purchasedAt":   "purchased_at",
	"createdAt":     "created_at",
	"priceCents":    "price_cents",
	"cashbackCents": "cashback_cents",
	"status":        "status",
	// NULLs sort last in ascending order (Postgres default), so purchases without a
	// deadline trail the ones that have one.
	"returnDeadline": "return_deadline",
	"warrantyUntil":  "warranty_until",
}

// ListFilter holds every supported filter, sort and pagination option for the
// purchases list. All zero-value fields are treated as "no filter".
type ListFilter struct {
	Statuses         []string
	CashbackStatuses []string
	CategoryIDs      []uuid.UUID
	TagIDs           []uuid.UUID
	// NotebookIDs keeps purchases linked (whole or through one of their items) to
	// any of these notebooks.
	NotebookIDs      []uuid.UUID
	BrandID          *uuid.UUID
	PlatformID       *uuid.UUID
	BrokerID         *uuid.UUID
	PaymentMethodIDs []uuid.UUID
	DateFrom         *utils.Date
	DateTo           *utils.Date
	MinPrice         *int64
	MaxPrice         *int64
	Refunded         *bool // true: refunded_cents > 0, false: refunded_cents = 0
	// RefundOverdueAsOf keeps purchases whose expected refund date is before this
	// day while the purchase is not settled yet (not refunded, closed or cancelled).
	// The caller supplies "today" so the configured timezone is honoured.
	RefundOverdueAsOf *utils.Date
	// After-sales deadline windows (inclusive bounds, each optional). A bound on a
	// deadline excludes purchases without that deadline.
	ReturnDeadlineFrom *utils.Date
	ReturnDeadlineTo   *utils.Date
	WarrantyUntilFrom  *utils.Date
	WarrantyUntilTo    *utils.Date
	Search             string
	// ExcludeSubscriptions drops purchases generated from a subscription (no
	// delivery workflow: they never belong to the "awaiting delivery" list).
	ExcludeSubscriptions bool
	// Kind keeps only standard purchases (KindStandard) or the ones generated
	// by a subscription (KindSubscription). "" = both.
	Kind string
	// PaymentAccountIDs keeps purchases with a payment on one of these accounts
	// (a bank also matches the cards attached to it).
	PaymentAccountIDs []uuid.UUID
	// PaymentChannels keeps purchases with a payment made this way (card,
	// direct_debit, transfer, wallet, cash, other).
	PaymentChannels []string
	// Currencies keeps purchases in one of these currencies (ISO codes).
	Currencies []string
	// HasDocument: true keeps purchases with at least one document (any
	// attachment but pictures), false the ones without.
	HasDocument *bool
	// HasResale: true keeps purchases with at least one resale, false without.
	HasResale *bool
	// HasDebt: true keeps purchases someone still owes money on (a reimbursement
	// not received yet), false the ones without any pending reimbursement.
	HasDebt *bool

	Limit   uint64
	Offset  uint64
	SortBy  string // API field name (see sortableColumns)
	SortDir string // "asc" or "desc"
}

// Normalize clamps pagination and resolves sort defaults.
func (f *ListFilter) Normalize() {
	if f.Limit == 0 {
		f.Limit = DefaultLimit
	}
	if f.Limit > MaxLimit {
		f.Limit = MaxLimit
	}
	if _, ok := sortableColumns[f.SortBy]; !ok {
		f.SortBy = "purchasedAt"
	}
	if strings.ToLower(f.SortDir) != "asc" {
		f.SortDir = "desc"
	}
}

// orderBy returns the safe "column dir" ORDER BY clause.
func (f ListFilter) orderBy() string {
	col := sortableColumns[f.SortBy]
	if col == "" {
		col = "purchased_at"
	}
	return col + " " + f.SortDir
}

// conditions builds the WHERE conditions shared by list, count and stats. The
// purchase table is assumed to be the primary (unaliased) table.
func (f ListFilter) conditions(userID uuid.UUID) sq.And {
	conds := sq.And{
		sq.Eq{"user_id": userID},
		sq.Eq{"deleted_at": nil},
	}

	if len(f.Statuses) > 0 {
		conds = append(conds, sq.Eq{"status": f.Statuses})
	}
	if len(f.CashbackStatuses) > 0 {
		conds = append(conds, sq.Eq{"cashback_status": f.CashbackStatuses})
	}
	if f.BrandID != nil {
		conds = append(conds, sq.Eq{"brand_id": *f.BrandID})
	}
	if f.PlatformID != nil {
		conds = append(conds, sq.Eq{"platform_id": *f.PlatformID})
	}
	if f.BrokerID != nil {
		conds = append(conds, sq.Eq{"broker_id": *f.BrokerID})
	}
	if f.DateFrom != nil && !f.DateFrom.IsZero() {
		conds = append(conds, sq.GtOrEq{"purchased_at": *f.DateFrom})
	}
	if f.DateTo != nil && !f.DateTo.IsZero() {
		conds = append(conds, sq.LtOrEq{"purchased_at": *f.DateTo})
	}
	if f.MinPrice != nil {
		conds = append(conds, sq.GtOrEq{"price_cents": *f.MinPrice})
	}
	if f.MaxPrice != nil {
		conds = append(conds, sq.LtOrEq{"price_cents": *f.MaxPrice})
	}
	if f.ExcludeSubscriptions {
		conds = append(conds, sq.Eq{"subscription_id": nil})
	}
	if f.Refunded != nil {
		if *f.Refunded {
			conds = append(conds, sq.Gt{"refunded_cents": 0})
		} else {
			conds = append(conds, sq.Eq{"refunded_cents": 0})
		}
	}
	if f.RefundOverdueAsOf != nil && !f.RefundOverdueAsOf.IsZero() {
		conds = append(conds,
			sq.NotEq{"expected_refund_at": nil},
			sq.Lt{"expected_refund_at": *f.RefundOverdueAsOf},
			sq.NotEq{"status": SettledStatuses},
		)
	}
	conds = appendDateRange(conds, "return_deadline", f.ReturnDeadlineFrom, f.ReturnDeadlineTo)
	conds = appendDateRange(conds, "warranty_until", f.WarrantyUntilFrom, f.WarrantyUntilTo)
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + s + "%"
		conds = append(conds, sq.Or{
			sq.ILike{"label": like},
			sq.ILike{"order_number": like},
			sq.ILike{"note": like},
			sq.ILike{"link": like},
			itemLabelSubquery(userID, s),
			refNameSubquery(userID, s),
			sharedRefNameSubquery(s),
			docTextSubquery(userID, s),
		})
	}
	if len(f.CategoryIDs) > 0 {
		conds = append(conds, sq.Eq{"category_id": f.CategoryIDs})
	}
	if len(f.TagIDs) > 0 {
		conds = append(conds, linkSubquery("purchase_tag_links", f.TagIDs))
	}
	if len(f.PaymentMethodIDs) > 0 {
		// The purchase-level methods, or the method of one of its payments.
		conds = append(conds, sq.Or{
			linkSubquery("purchase_payment_method_links", f.PaymentMethodIDs),
			idInSubquery(paymentTable, "method_id", f.PaymentMethodIDs),
		})
	}
	switch f.Kind {
	case KindStandard:
		conds = append(conds, sq.Eq{"subscription_id": nil})
	case KindSubscription:
		conds = append(conds, sq.NotEq{"subscription_id": nil})
	}
	if len(f.PaymentAccountIDs) > 0 {
		conds = append(conds, paymentAccountSubquery(f.PaymentAccountIDs))
	}
	if len(f.PaymentChannels) > 0 {
		conds = append(conds, sq.Expr("id IN (SELECT purchase_id FROM "+paymentTable+" WHERE channel = ANY(?))",
			pq.Array(f.PaymentChannels)))
	}
	if len(f.Currencies) > 0 {
		conds = append(conds, sq.Eq{"currency": f.Currencies})
	}
	conds = appendExists(conds, f.HasDocument,
		"SELECT 1 FROM "+attachmentTable+" a WHERE a.purchase_id = "+table+".id AND a.type <> 'image'")
	conds = appendExists(conds, f.HasResale,
		"SELECT 1 FROM "+resaleTable+" rs WHERE rs.purchase_id = "+table+".id")
	conds = appendExists(conds, f.HasDebt,
		"SELECT 1 FROM "+reimbursementTable+" rb WHERE rb.purchase_id = "+table+".id AND rb.received_at IS NULL")
	if len(f.NotebookIDs) > 0 {
		conds = append(conds, notebookSubquery(f.NotebookIDs))
	}

	return conds
}

// Purchase kinds for ListFilter.Kind.
const (
	KindStandard     = "standard"
	KindSubscription = "subscription"
)

// Payment channels accepted by ListFilter.PaymentChannels (purchase_payments.channel).
var PaymentChannels = map[string]struct{}{
	"card": {}, "direct_debit": {}, "transfer": {}, "wallet": {}, "cash": {}, "other": {},
}

// Tables of the payment details (owned by the payments package).
const (
	paymentTable        = "purchase_payments"
	paymentAccountTable = "payment_accounts"
	reimbursementTable  = "purchase_reimbursements"
)

// appendExists adds "EXISTS (sub)" when want is true, "NOT EXISTS (sub)" when
// false, nothing when nil. sub is an internal constant, never user input.
func appendExists(conds sq.And, want *bool, sub string) sq.And {
	if want == nil {
		return conds
	}
	if *want {
		return append(conds, sq.Expr("EXISTS ("+sub+")"))
	}
	return append(conds, sq.Expr("NOT EXISTS ("+sub+")"))
}

// paymentAccountSubquery matches purchases paid (at least partly) with one of the
// accounts, a bank matching the cards attached to it too.
func paymentAccountSubquery(ids []uuid.UUID) sq.Sqlizer {
	arr := pq.Array(uuidStrings(ids))
	return sq.Expr("id IN (SELECT pp.purchase_id FROM "+paymentTable+" pp JOIN "+paymentAccountTable+
		" pa ON pa.id = pp.account_id WHERE pa.id = ANY(?::uuid[]) OR pa.parent_id = ANY(?::uuid[]))", arr, arr)
}

// itemLabelSubquery matches purchases having an item whose label contains the
// query (substring, case-insensitive). Mirrors the reference/document subqueries.
func itemLabelSubquery(userID uuid.UUID, q string) sq.Sqlizer {
	return sq.Expr(
		"id IN (SELECT purchase_id FROM "+itemTable+" WHERE user_id = ? AND label ILIKE ?)",
		userID, "%"+q+"%",
	)
}

// refNameSubquery matches purchases linked to a user-scoped reference (category or
// tag) whose name contains the query. A single correlated EXISTS scans the (small)
// set of name-matching references and checks whether any is linked to the current
// purchase. Correlates on the unaliased primary table (see conditions).
func refNameSubquery(userID uuid.UUID, q string) sq.Sqlizer {
	like := "%" + q + "%"
	return sq.Expr(
		"EXISTS (SELECT 1 FROM "+refTable+" r WHERE r.user_id = ? AND r.name ILIKE ? AND ("+
			"r.id = "+table+".category_id"+
			" OR r.id IN (SELECT reference_id FROM "+tagLinkTable+" WHERE purchase_id = "+table+".id)))",
		userID, like,
	)
}

// sharedRefNameSubquery matches purchases that reference — in any role (brand,
// platform, broker or payment method) — a shared reference whose name contains the
// query. brand/platform/broker are single-valued FKs; payment methods are linked
// many-to-many. Correlates on the unaliased primary table (see conditions).
func sharedRefNameSubquery(q string) sq.Sqlizer {
	like := "%" + q + "%"
	return sq.Expr(
		"EXISTS (SELECT 1 FROM "+sharedRefTable+" s WHERE s.name ILIKE ? AND ("+
			"s.id = "+table+".brand_id OR s.id = "+table+".platform_id OR s.id = "+table+".broker_id"+
			" OR s.id IN (SELECT reference_id FROM "+paymentMethodLinkTable+" WHERE purchase_id = "+table+".id)))",
		like,
	)
}

// docTextSubquery matches purchases having an attachment whose extracted text
// satisfies the full-text query. Mirrors linkSubquery. The user_id predicate is
// redundant with the outer purchase scoping but lets the planner use the index.
func docTextSubquery(userID uuid.UUID, q string) sq.Sqlizer {
	return sq.Expr(
		"id IN (SELECT purchase_id FROM "+attachmentTable+
			" WHERE user_id = ? AND to_tsvector('simple', coalesce(extracted_text, '')) "+
			"@@ websearch_to_tsquery('simple', ?))",
		userID, q,
	)
}

// linkSubquery builds an "id IN (SELECT purchase_id FROM <table> WHERE reference_id
// IN (…))" condition matching purchases linked to any of the given reference ids.
// table is an internal constant, never user input.
func linkSubquery(table string, ids []uuid.UUID) sq.Sqlizer {
	return idInSubquery(table, "reference_id", ids)
}

// idInSubquery builds "id IN (SELECT purchase_id FROM <table> WHERE <column> IN
// (…))". table and column are internal constants, never user input.
func idInSubquery(table, column string, ids []uuid.UUID) sq.Sqlizer {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return sq.Expr("id IN (SELECT purchase_id FROM "+table+" WHERE "+column+" IN ("+placeholders+"))", args...)
}

// notebookSubquery matches purchases filed in one of the notebooks: directly
// (whole or through an item) or as an occurrence of a filed subscription.
func notebookSubquery(ids []uuid.UUID) sq.Sqlizer {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]interface{}, 0, 2*len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	for _, id := range ids {
		args = append(args, id)
	}
	return sq.Expr("(id IN (SELECT purchase_id FROM "+notebookEntryTable+" WHERE notebook_id IN ("+placeholders+"))"+
		" OR subscription_id IN (SELECT subscription_id FROM "+notebookEntryTable+" WHERE include_charges AND notebook_id IN ("+placeholders+")))", args...)
}

// appendDateRange adds inclusive bounds on a nullable date column; any bound also
// excludes rows where the column is NULL.
func appendDateRange(conds sq.And, column string, from, to *utils.Date) sq.And {
	if from != nil && !from.IsZero() {
		conds = append(conds, sq.GtOrEq{column: *from})
	}
	if to != nil && !to.IsZero() {
		conds = append(conds, sq.LtOrEq{column: *to})
	}
	return conds
}

// excludedFromTotals are the statuses of purchases that cost nothing any more
// (refunded or cancelled): they are left out of aggregates (stats, breakdowns)
// unless the filter asks for them explicitly.
var excludedFromTotals = []string{StatusRefunded, StatusCancelled}

// aggregateConditions are the list conditions plus, when no status is filtered,
// the exclusion of refunded / cancelled purchases.
func (f ListFilter) aggregateConditions(userID uuid.UUID) sq.And {
	conds := f.conditions(userID)
	if len(f.Statuses) == 0 {
		conds = append(conds, sq.NotEq{"status": excludedFromTotals})
	}
	return conds
}
