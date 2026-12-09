package purchases

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"go.uber.org/zap"
)

const (
	table                  = "purchases"
	refTable               = "purchase_references"
	sharedRefTable         = "shared_references"
	tagLinkTable           = "purchase_tag_links"
	paymentMethodLinkTable = "purchase_payment_method_links"
	attachmentTable        = "purchase_attachments"
	itemTable              = "purchase_items"
	adjustmentTable        = "purchase_adjustments"
	refundTable            = "purchase_refunds"
	resaleTable            = "purchase_resales"
	resaleItemTable        = "purchase_resale_items"
	notebookTable          = "notebooks"
	notebookEntryTable     = "notebook_entries"
)

var attachmentFields = []string{
	"id", "purchase_id", "user_id", "type", "file_name", "storage_key",
	"mime_type", "size_bytes", "created_at", "item_id", "label",
}

var itemFields = []string{
	"id", "purchase_id", "user_id", "label", "quantity",
	"unit_price_cents", "retail_unit_price_cents", "position", "created_at",
	"brand_id", "status", "cashback_cents", "cashback_status", "delivery_date",
	"return_deadline", "warranty_until", "expected_refund_at", "link", "note",
}

var adjustmentFields = []string{
	"id", "purchase_id", "user_id", "item_id", "type", "label",
	"amount_cents", "percent", "tax_included", "position", "created_at",
}

var refundFields = []string{
	"id", "purchase_id", "user_id", "item_id", "quantity", "amount_cents",
	"refunded_at", "note", "position", "created_at",
}

var resaleFields = []string{
	"id", "purchase_id", "user_id", "quantity", "amount_cents", "commission_cents",
	"fees_cents", "sold_at", "buyer", "note", "position", "created_at",
}

// purchaseFields lists every persisted column, in the order used for both SELECT
// and INSERT. Derived columns (deleted_at) and computed fields are excluded.
var purchaseFields = []string{
	"id", "user_id", "label", "brand_id", "platform_id", "broker_id", "category_id", "currency",
	"price_cents", "retail_price_cents", "cashback_cents", "refunded_cents", "resale_proceeds_cents",
	"status", "cashback_status", "purchased_at", "expected_refund_at", "refunded_at",
	"return_deadline", "warranty_until",
	"order_number", "link", "note", "subscription_id", "subscription_occurrence", "subscription_locked", "updated_at", "created_at",
}

// purchaseReadFields extends purchaseFields with the (read-only) base-currency
// projection columns, maintained by the FX snapshot rather than by Create/Patch.
var purchaseReadFields = append(append([]string{}, purchaseFields...),
	"base_currency", "price_base_cents", "fx_rate", "price_base_manual",
	"cashback_base_cents", "refunded_base_cents", "resale_proceeds_base_cents")

var refFields = []string{"id", "user_id", "kind", "name", "color", "updated_at", "created_at"}

// sharedRefInsertFields are the columns written when a shared reference is created;
// the logo/locked columns take their DB defaults. sharedRefFields is the (wider)
// SELECT list used when reading a reference back.
var sharedRefInsertFields = []string{"id", "kind", "name", "updated_at", "created_at"}

var sharedRefFields = []string{
	"id", "kind", "name", "logo_storage_key", "logo_mime_type", "logo_size_bytes",
	"locked", "updated_at", "created_at",
}

// refLink is the scan target used when loading category/tag links joined with
// their reference rows.
type refLink struct {
	PurchaseID uuid.UUID `db:"purchase_id"`
	Reference
}

// sharedRefLink is the scan target used when loading payment-method links joined
// with their shared reference rows.
type sharedRefLink struct {
	ParentID uuid.UUID `db:"parent_id"`
	SharedReference
}

// PostgresRepository implements Repository against a PostgreSQL database.
type PostgresRepository struct {
	conn *sqlx.DB
}

// NewPostgresRepository returns a new instance of PostgresRepository.
func NewPostgresRepository(dbClient *sqlx.DB) Repository {
	return &PostgresRepository{conn: dbClient}
}

// --- Purchases ---------------------------------------------------------------

// Create inserts a purchase and its category/tag links in a single transaction.
func (r *PostgresRepository) Create(userID uuid.UUID, input PurchaseInput) (uuid.UUID, error) {
	id := uuid.New()
	now := utils.GetNowTZ()

	// Resolve the purchase's FX rate (currency -> user base) at purchased_at BEFORE
	// opening the tx, since resolution may hit the network. The purchase's own amounts
	// and the create-time shorthand refund share this purchased_at rate. When FX is off
	// we leave conv zero-valued so base columns stay NULL (picked up by a later backfill).
	var conv fxConversion
	if fxEnabled() {
		conv = resolveConversion(input.PurchasedAt, input.Currency, r.baseCurrencyFor(userID))
	}

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := assertSharedRefsExist(tx, input.BrandID, input.PlatformID, input.BrokerID); err != nil {
		return uuid.Nil, err
	}
	if err := assertUserRefExists(tx, userID, input.CategoryID, KindCategory); err != nil {
		return uuid.Nil, err
	}

	if _, err := dbutils.NewTransactionStatement(tx).
		Insert(table).
		Columns(purchaseFields...).
		Values(id, userID, input.Label, input.BrandID, input.PlatformID, input.BrokerID, input.CategoryID,
			input.Currency, input.PriceCents, input.RetailPriceCents, input.CashbackCents, input.RefundedCents, int64(0),
			input.Status, input.CashbackStatus, input.PurchasedAt, input.ExpectedRefundAt, input.RefundedAt,
			input.ReturnDeadline, input.WarrantyUntil,
			input.OrderNumber, input.Link, input.Note, input.SubscriptionID, input.SubscriptionOccurrence, false, now, now).
		Exec(); err != nil {
		return uuid.Nil, err
	}

	itemIDs, err := setItems(tx, id, userID, input.effectiveItems())
	if err != nil {
		return uuid.Nil, err
	}
	if err := setAdjustments(tx, id, userID, input.Adjustments, itemIDs); err != nil {
		return uuid.Nil, err
	}
	if err := recomputeCachedTotals(tx, id); err != nil {
		return uuid.Nil, err
	}

	// Freeze the base-currency projection of the purchase's own amounts (must run
	// after recomputeCachedTotals, which sets the final price/retail cents). Skipped
	// entirely when FX is off, leaving base columns NULL for a later backfill.
	if fxEnabled() {
		if err := applyPurchaseFXSnapshot(tx, id, conv); err != nil {
			return uuid.Nil, err
		}
	}

	// Shorthand: a positive RefundedCents on create becomes a single purchase-level
	// refund, keeping refunded_cents == SUM(purchase_refunds). It shares the purchase's
	// purchased_at FX rate.
	if input.RefundedCents > 0 {
		if _, err := tx.Exec(
			`INSERT INTO `+refundTable+` (id, purchase_id, user_id, amount_cents, refunded_at, amount_base_cents, fx_rate)
			 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			uuid.New(), id, userID, input.RefundedCents, input.PurchasedAt,
			conv.centsNullable(input.RefundedCents), conv.rateNullable(),
		); err != nil {
			return uuid.Nil, err
		}
		if err := recomputeRefundedTotal(tx, id); err != nil {
			return uuid.Nil, err
		}
	}

	if err := setLinks(tx, tagLinkTable, "purchase_id", id, userID, input.TagIDs, KindTag); err != nil {
		return uuid.Nil, err
	}
	if err := setSharedLinks(tx, paymentMethodLinkTable, "purchase_id", id, input.PaymentMethodIDs, KindPaymentMethod); err != nil {
		return uuid.Nil, err
	}

	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// Get returns a single non-deleted purchase owned by the user, with its relations.
func (r *PostgresRepository) Get(userID, id uuid.UUID) (PurchaseWithRelations, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(purchaseReadFields...).
		From(table).
		Where(sq.Eq{"id": id, "user_id": userID, "deleted_at": nil}).
		Query()
	if err != nil {
		return PurchaseWithRelations{}, false, err
	}
	defer rows.Close()

	p, found, err := dbutils.ScanFirstStruct[Purchase](rows)
	if err != nil || !found {
		return PurchaseWithRelations{}, found, err
	}

	wrapped, err := r.attachRelations([]Purchase{p})
	if err != nil {
		return PurchaseWithRelations{}, false, err
	}
	return wrapped[0], true, nil
}

// List returns a filtered, sorted, paginated page of purchases and the total
// number of matches (ignoring pagination).
func (r *PostgresRepository) List(userID uuid.UUID, filter ListFilter) ([]PurchaseWithRelations, int64, error) {
	filter.Normalize()
	conds := filter.conditions(userID)

	var total int64
	countRows, err := dbutils.NewStatement(r.conn).
		Select("count(*)").
		From(table).
		Where(conds).
		Query()
	if err != nil {
		return nil, 0, err
	}
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			countRows.Close()
			return nil, 0, err
		}
	}
	countRows.Close()

	rows, err := dbutils.NewStatement(r.conn).
		Select(purchaseReadFields...).
		From(table).
		Where(conds).
		OrderBy(filter.orderBy()).
		Limit(filter.Limit).
		Offset(filter.Offset).
		Query()
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	list, err := dbutils.ScanAllStruct[Purchase](rows)
	if err != nil {
		return nil, 0, err
	}

	wrapped, err := r.attachRelations(list)
	if err != nil {
		return nil, 0, err
	}
	return wrapped, total, nil
}

// ListForExport returns every purchase matching the filter (pagination ignored,
// capped at MaxExportRows) plus an id→name map for the single-valued references
// (brand/platform/broker/category). See the Repository interface for details.
func (r *PostgresRepository) ListForExport(userID uuid.UUID, filter ListFilter) ([]PurchaseWithRelations, map[uuid.UUID]string, error) {
	filter.Normalize() // resolves sort defaults; the clamped Limit is unused here.
	conds := filter.conditions(userID)

	rows, err := dbutils.NewStatement(r.conn).
		Select(purchaseReadFields...).
		From(table).
		Where(conds).
		OrderBy(filter.orderBy()).
		Limit(MaxExportRows).
		Query()
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	list, err := dbutils.ScanAllStruct[Purchase](rows)
	if err != nil {
		return nil, nil, err
	}

	wrapped, err := r.attachRelations(list)
	if err != nil {
		return nil, nil, err
	}

	names, err := r.referenceNames(userID, list)
	if err != nil {
		return nil, nil, err
	}
	return wrapped, names, nil
}

// referenceNames resolves the single-valued reference ids appearing on the given
// purchases into an id→name map: brand/platform/broker from the global shared
// catalog, category from the user's private references. Multi-valued relations
// (tags, payment methods) are already resolved by attachRelations.
func (r *PostgresRepository) referenceNames(userID uuid.UUID, list []Purchase) (map[uuid.UUID]string, error) {
	names := make(map[uuid.UUID]string)
	seen := make(map[uuid.UUID]struct{})
	var sharedIDs, categoryIDs []uuid.UUID
	collect := func(id *uuid.UUID, dst *[]uuid.UUID) {
		if id == nil {
			return
		}
		if _, ok := seen[*id]; ok {
			return
		}
		seen[*id] = struct{}{}
		*dst = append(*dst, *id)
	}
	for i := range list {
		collect(list[i].BrandID, &sharedIDs)
		collect(list[i].PlatformID, &sharedIDs)
		collect(list[i].BrokerID, &sharedIDs)
		collect(list[i].CategoryID, &categoryIDs)
	}

	if len(sharedIDs) > 0 {
		rows, err := dbutils.NewStatement(r.conn).
			Select("id", "name").
			From(sharedRefTable).
			Where(sq.Eq{"id": sharedIDs}).
			Query()
		if err != nil {
			return nil, err
		}
		if err := scanNamesInto(rows, names); err != nil {
			return nil, err
		}
	}

	if len(categoryIDs) > 0 {
		rows, err := dbutils.NewStatement(r.conn).
			Select("id", "name").
			From(refTable).
			Where(sq.Eq{"id": categoryIDs, "user_id": userID}).
			Query()
		if err != nil {
			return nil, err
		}
		if err := scanNamesInto(rows, names); err != nil {
			return nil, err
		}
	}

	return names, nil
}

// scanNamesInto scans (id, name) rows into dst, closing rows when done.
func scanNamesInto(rows *sql.Rows, dst map[uuid.UUID]string) error {
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		dst[id] = name
	}
	return rows.Err()
}

// Patch applies a partial update (and optional link replacement) in a transaction.
func (r *PostgresRepository) Patch(userID, id uuid.UUID, patch PurchasePatch) error {
	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	// Only verify existence for shared references being set to a concrete id;
	// clearing (explicit null) or omitting them needs no check.
	if err := assertSharedRefsExist(tx,
		optRefArg(patch.BrandID), optRefArg(patch.PlatformID), optRefArg(patch.BrokerID)); err != nil {
		return err
	}
	if patch.CategoryID.Present {
		if err := assertUserRefExists(tx, userID, patch.CategoryID.Value, KindCategory); err != nil {
			return err
		}
	}

	ub := dbutils.NewTransactionStatement(tx).
		Update(table).
		Where(sq.Eq{"id": id, "user_id": userID, "deleted_at": nil})

	if patch.Label.Present {
		ub = ub.Set("label", patch.Label.Value)
	}
	// Value is a *uuid.UUID: a nil pointer maps to SQL NULL, clearing the ref.
	if patch.BrandID.Present {
		ub = ub.Set("brand_id", patch.BrandID.Value)
	}
	if patch.PlatformID.Present {
		ub = ub.Set("platform_id", patch.PlatformID.Value)
	}
	if patch.BrokerID.Present {
		ub = ub.Set("broker_id", patch.BrokerID.Value)
	}
	if patch.CategoryID.Present {
		ub = ub.Set("category_id", patch.CategoryID.Value)
	}
	if patch.Currency.Present {
		ub = ub.Set("currency", patch.Currency.Value)
	}
	if patch.CashbackCents.Present {
		ub = ub.Set("cashback_cents", patch.CashbackCents.Value)
	}
	if patch.Status.Present {
		ub = ub.Set("status", patch.Status.Value)
	}
	if patch.CashbackStatus.Present {
		ub = ub.Set("cashback_status", patch.CashbackStatus.Value)
	}
	if patch.PurchasedAt.Present {
		ub = ub.Set("purchased_at", patch.PurchasedAt.Value)
	}
	if patch.ExpectedRefundAt.Present {
		ub = ub.Set("expected_refund_at", patch.ExpectedRefundAt.Value)
	}
	if patch.RefundedAt.Present {
		ub = ub.Set("refunded_at", patch.RefundedAt.Value)
	}
	if patch.ReturnDeadline.Present {
		ub = ub.Set("return_deadline", patch.ReturnDeadline.Value)
	}
	if patch.WarrantyUntil.Present {
		ub = ub.Set("warranty_until", patch.WarrantyUntil.Value)
	}
	if patch.OrderNumber.Present {
		ub = ub.Set("order_number", patch.OrderNumber.Value)
	}
	if patch.Link.Present {
		ub = ub.Set("link", patch.Link.Value)
	}
	if patch.Note.Present {
		ub = ub.Set("note", patch.Note.Value)
	}
	// A base-currency price entered by the user becomes the "actual" value; null
	// reverts to the FX estimate (re-projected after commit).
	if patch.PriceBaseCents.Present {
		if patch.PriceBaseCents.Value != nil {
			ub = ub.Set("price_base_cents", *patch.PriceBaseCents.Value).Set("price_base_manual", true)
		} else {
			ub = ub.Set("price_base_manual", false)
		}
	}

	// Convenience: moving to "refunded" without an explicit timestamp stamps now.
	if patch.Status.Present && patch.Status.Value == StatusRefunded && !patch.RefundedAt.Present {
		ub = ub.Set("refunded_at", utils.GetNowTZ())
	}

	// Always bump updated_at; this also guarantees the UPDATE has a SET clause
	// even when only links change, so RowsAffected reflects existence.
	ub = ub.Set("updated_at", utils.GetNowTZ())

	// A manual edit of a subscription-generated purchase's amounts or date locks it so a
	// later price/version change never overwrites the user's figures.
	if patch.Items.Present || patch.PurchasedAt.Present {
		ub = ub.Set("subscription_locked", sq.Expr("subscription_locked OR subscription_id IS NOT NULL"))
	}

	result, err := ub.Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}

	// Items are replaced (kept items updated in place, see setItems). Adjustments
	// are replaced only when sent (validation guarantees they come with items):
	// omitted, the existing shipping/tax/discount lines are kept — except those
	// of removed items, which cascade with them. Then the cached price/retail
	// totals are recomputed.
	shorthand := patch.PriceCents.Present || patch.RetailPriceCents.Present
	if patch.Items.Present || patch.Adjustments.Present || shorthand {
		var itemIDs []uuid.UUID
		if patch.Items.Present && len(patch.Items.Value) > 0 {
			if itemIDs, err = setItems(tx, id, userID, patch.Items.Value); err != nil {
				return err
			}
		} else if patch.Items.Present || shorthand {
			if itemIDs, err = setImplicitItem(tx, id, userID, patch); err != nil {
				return err
			}
		} else if err = requireImplicit(tx, id); err != nil {
			// Order-level adjustments alone would drop item-scoped lines.
			return err
		}
		if patch.Adjustments.Present {
			if err := setAdjustments(tx, id, userID, patch.Adjustments.Value, itemIDs); err != nil {
				return err
			}
		}
		if err := recomputeCachedTotals(tx, id); err != nil {
			return err
		}
	} else if patch.CashbackCents.Present {
		// Per-item cashbacks, when there are any, still define the total.
		if err := syncItemCashback(tx, id); err != nil {
			return err
		}
	}

	if patch.TagIDs.Present {
		if err := setLinks(tx, tagLinkTable, "purchase_id", id, userID, patch.TagIDs.Value, KindTag); err != nil {
			return err
		}
	}
	if patch.PaymentMethodIDs.Present {
		if err := setSharedLinks(tx, paymentMethodLinkTable, "purchase_id", id, patch.PaymentMethodIDs.Value, KindPaymentMethod); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	// Re-freeze the base-currency projection when an FX-relevant field changed:
	// currency or purchased_at move every rate, cashback changes the cashback base,
	// and a new item breakdown changes price/retail. Refunds/resales are re-projected
	// too (their currency basis follows the purchase). Best-effort: the write is
	// already committed, so a projection failure is logged, not surfaced.
	if patch.PriceBaseCents.Present || (fxEnabled() && (patch.Currency.Present || patch.PurchasedAt.Present ||
		patch.CashbackCents.Present || patch.Items.Present)) {
		if err := r.reprojectPurchase(id); err != nil {
			zap.L().Warn("fx: failed to re-project purchase after patch",
				zap.String("purchase_id", id.String()), zap.Error(err))
		}
	}
	return nil
}

// Delete soft-deletes a purchase by setting deleted_at.
func (r *PostgresRepository) Delete(userID, id uuid.UUID) error {
	now := utils.GetNowTZ()
	result, err := dbutils.NewStatement(r.conn).
		Update(table).
		Set("deleted_at", now).
		Set("updated_at", now).
		Where(sq.Eq{"id": id, "user_id": userID, "deleted_at": nil}).
		Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// baseSumCols are the base-currency aggregate columns appended (in this order) after
// the per-currency sums in Stats/Breakdown/AmountHistogram. They sum the frozen base
// projections (NULL-safe) and count converted vs missing (un-projected) purchases.
var baseSumCols = []string{
	"COALESCE(SUM(price_base_cents), 0)",
	"COALESCE(SUM(CASE WHEN " + fullyRefundedSQL + " THEN 0 ELSE retail_base_cents END), 0)",
	"COALESCE(SUM(cashback_base_cents), 0)",
	"COALESCE(SUM(refunded_base_cents), 0)",
	"COALESCE(SUM(resale_proceeds_base_cents), 0)",
	"COALESCE(SUM(CASE WHEN retail_base_cents > 0 AND NOT " + fullyRefundedSQL + " THEN retail_base_cents - price_base_cents ELSE 0 END), 0)",
	"COALESCE(SUM(CASE WHEN price_base_cents IS NOT NULL THEN 1 ELSE 0 END), 0)",
	"COALESCE(SUM(CASE WHEN price_base_cents IS NULL THEN 1 ELSE 0 END), 0)",
}

// fullyRefundedSQL matches a purchase whose whole price came back (a return): it
// is no longer owned, so its retail value and discount are left out of the
// potential margin and savings, while its kept cashback still counts (net cost).
// Mirrors Purchase.FullyRefunded.
const fullyRefundedSQL = "(price_cents > 0 AND refunded_cents >= price_cents)"

// baseScanTargets returns the Scan destinations for baseSumCols, filling bc.
func baseScanTargets(bc *baseContribution) []interface{} {
	return []interface{}{
		&bc.spent, &bc.retail, &bc.cashback, &bc.refunded, &bc.resale,
		&bc.savings, &bc.converted, &bc.missing,
	}
}

// aggregateCols returns the SELECT list shared by every aggregate query: the
// optional leading group-key expressions, then currency, count, the per-currency
// sums and baseSumCols. Scan it with the keys' targets + aggregateScanTargets.
func aggregateCols(keys ...string) []string {
	cols := append([]string{}, keys...)
	cols = append(cols,
		"currency",
		"count(*)",
		"COALESCE(SUM(price_cents), 0)",
		"COALESCE(SUM(CASE WHEN "+fullyRefundedSQL+" THEN 0 ELSE retail_price_cents END), 0)",
		"COALESCE(SUM(cashback_cents), 0)",
		"COALESCE(SUM(refunded_cents), 0)",
		"COALESCE(SUM(resale_proceeds_cents), 0)",
		"COALESCE(SUM(CASE WHEN retail_price_cents > 0 AND NOT "+fullyRefundedSQL+" THEN retail_price_cents - price_cents ELSE 0 END), 0)",
	)
	return append(cols, baseSumCols...)
}

// aggregateScanTargets returns the Scan destinations matching aggregateCols
// (without the group keys), filling c and bc.
func aggregateScanTargets(c *CurrencyStats, bc *baseContribution) []interface{} {
	return append([]interface{}{&c.Currency, &c.Count, &c.TotalSpentCents, &c.TotalRetailCents,
		&c.TotalCashbackCents, &c.TotalRefundedCents, &c.TotalResaleProceedsCents, &c.SavingsCents}, baseScanTargets(bc)...)
}

// Stats returns aggregated financial totals over the filtered set.
func (r *PostgresRepository) Stats(userID uuid.UUID, filter ListFilter) (Stats, error) {
	conds := filter.aggregateConditions(userID)
	cols := aggregateCols()
	rows, err := dbutils.NewStatement(r.conn).
		Select(cols...).
		From(table).
		Where(conds).
		GroupBy("currency").
		OrderBy("currency asc").
		Query()
	if err != nil {
		return Stats{}, err
	}
	defer rows.Close()

	withBase := fxEnabled()
	stats := Stats{ByCurrency: []CurrencyStats{}}
	var base BaseStats
	for rows.Next() {
		var c CurrencyStats
		var bc baseContribution
		dest := aggregateScanTargets(&c, &bc)
		if err := rows.Scan(dest...); err != nil {
			return Stats{}, err
		}
		c.finalize()
		stats.Count += c.Count
		stats.ByCurrency = append(stats.ByCurrency, c)
		base.add(bc)
	}
	if err := rows.Err(); err != nil {
		return Stats{}, err
	}
	if withBase {
		base.Currency = r.baseCurrencyFor(userID)
		base.finalize()
		stats.BaseCurrency = base.Currency
		stats.Base = &base
	}
	return stats, nil
}

// breakdownKeyExpr maps a dimension to the SQL expression producing its group key
// (always rendered as text). All expressions reference only columns of the primary
// (unaliased) purchases table, so the shared filter.conditions() apply unchanged.
var breakdownKeyExpr = map[BreakdownDimension]string{
	BreakdownByMonth:          "to_char(date_trunc('month', purchased_at), 'YYYY-MM')",
	BreakdownByBroker:         "broker_id::text",
	BreakdownByBrand:          "brand_id::text",
	BreakdownByPlatform:       "platform_id::text",
	BreakdownByCategory:       "category_id::text",
	BreakdownByCashbackStatus: "cashback_status",
}

// refSource tells how to resolve a reference-keyed dimension's bucket labels:
// which table holds the names, and whether it is user-scoped (private categories)
// or an application-wide catalog (shared brand/platform/broker).
type refSource struct {
	table      string
	userScoped bool
}

// breakdownRefSource marks dimensions whose keys are reference ids, so their
// buckets get a human-readable Label resolved from the matching table.
var breakdownRefSource = map[BreakdownDimension]refSource{
	BreakdownByBroker:   {sharedRefTable, false},
	BreakdownByBrand:    {sharedRefTable, false},
	BreakdownByPlatform: {sharedRefTable, false},
	BreakdownByCategory: {refTable, true},
}

func (r *PostgresRepository) Breakdown(userID uuid.UUID, filter ListFilter, dim BreakdownDimension) (Breakdown, error) {
	keyExpr, ok := breakdownKeyExpr[dim]
	if !ok {
		return Breakdown{}, ErrBreakdownDimensionInvalid
	}

	conds := filter.aggregateConditions(userID)
	cols := aggregateCols(keyExpr + " AS bkey")
	rows, err := dbutils.NewStatement(r.conn).
		Select(cols...).
		From(table).
		Where(conds).
		GroupBy("bkey", "currency").
		OrderBy("bkey asc", "currency asc").
		Query()
	if err != nil {
		return Breakdown{}, err
	}
	defer rows.Close()

	withBase := fxEnabled()
	b := Breakdown{Dimension: string(dim), Buckets: []BreakdownBucket{}}
	idx := map[string]int{} // bucket key -> position in b.Buckets
	for rows.Next() {
		var key sql.NullString
		var c CurrencyStats
		var bc baseContribution
		dest := append([]interface{}{&key}, aggregateScanTargets(&c, &bc)...)
		if err := rows.Scan(dest...); err != nil {
			return Breakdown{}, err
		}
		accumulateBucket(&b, idx, key.String, c, bc, withBase) // "" key when the grouping column is NULL
	}
	if err := rows.Err(); err != nil {
		return Breakdown{}, err
	}
	if withBase {
		finalizeBreakdownBase(&b, r.baseCurrencyFor(userID))
	}
	if dim == BreakdownByMonth {
		fillMissingMonths(&b)
	}

	if src, ok := breakdownRefSource[dim]; ok {
		if err := r.labelBreakdownBuckets(userID, b.Buckets, src); err != nil {
			return Breakdown{}, err
		}
	}
	return b, nil
}

// fillMissingMonths inserts zero buckets for the months without any purchase
// between the first and last month present, so a time series has no gaps. Bucket
// keys are "YYYY-MM" in ascending order; a NULL ("") key is left untouched.
func fillMissingMonths(b *Breakdown) {
	var first, last time.Time
	byKey := map[string]BreakdownBucket{}
	var others []BreakdownBucket
	for _, bk := range b.Buckets {
		t, err := time.Parse("2006-01", bk.Key)
		if err != nil {
			others = append(others, bk)
			continue
		}
		byKey[bk.Key] = bk
		if first.IsZero() || t.Before(first) {
			first = t
		}
		if t.After(last) {
			last = t
		}
	}
	if first.IsZero() {
		return
	}
	filled := make([]BreakdownBucket, 0, len(b.Buckets))
	for t := first; !t.After(last); t = t.AddDate(0, 1, 0) {
		key := t.Format("2006-01")
		if bk, ok := byKey[key]; ok {
			filled = append(filled, bk)
		} else {
			filled = append(filled, BreakdownBucket{Key: key, ByCurrency: []CurrencyStats{}})
		}
	}
	b.Buckets = append(filled, others...)
}

// accumulateBucket appends a scanned per-currency row to the bucket identified by
// key, finalizing its derived fields and creating the bucket (preserving row order)
// on first sight. When withBase is set it also folds the row's base-currency
// contribution into the bucket's unified Base total. Shared by Breakdown and
// AmountHistogram.
func accumulateBucket(b *Breakdown, idx map[string]int, key string, c CurrencyStats, bc baseContribution, withBase bool) {
	c.finalize()
	i, seen := idx[key]
	if !seen {
		i = len(b.Buckets)
		idx[key] = i
		b.Buckets = append(b.Buckets, BreakdownBucket{Key: key, ByCurrency: []CurrencyStats{}})
	}
	b.Buckets[i].ByCurrency = append(b.Buckets[i].ByCurrency, c)
	b.Buckets[i].Count += c.Count
	if withBase {
		if b.Buckets[i].Base == nil {
			b.Buckets[i].Base = &BaseStats{}
		}
		b.Buckets[i].Base.add(bc)
	}
}

// finalizeBreakdownBase stamps the base currency code and finalizes the derived base
// totals of every bucket that accumulated one.
func finalizeBreakdownBase(b *Breakdown, baseCurrency string) {
	for i := range b.Buckets {
		if b.Buckets[i].Base != nil {
			b.Buckets[i].Base.Currency = baseCurrency
			b.Buckets[i].Base.finalize()
		}
	}
}

// amountTiers defines the price histogram buckets (in cents). Each tier matches
// price_cents in [prev.MaxCents, MaxCents); the final tier (MaxCents == 0) is the
// open-ended top bucket. Boundaries are currency-agnostic by design.
var amountTiers = []struct {
	Label    string
	MaxCents int64
}{
	{"0–50", 5000},
	{"50–100", 10000},
	{"100–500", 50000},
	{"500–1000", 100000},
	{"1000+", 0},
}

// amountTierCase builds the SQL CASE mapping price_cents to a tier index (0..n).
func amountTierCase() string {
	var sb strings.Builder
	sb.WriteString("CASE")
	for i, t := range amountTiers {
		if t.MaxCents == 0 {
			continue // open-ended tier falls through to ELSE
		}
		fmt.Fprintf(&sb, " WHEN price_cents < %d THEN %d", t.MaxCents, i)
	}
	fmt.Fprintf(&sb, " ELSE %d END", len(amountTiers)-1)
	return sb.String()
}

// AmountHistogram groups the filtered purchases into fixed price tiers, giving the
// distribution profile of purchase amounts (per currency). Returned as a Breakdown
// with Dimension "amountRange"; bucket keys are the tier labels, in ascending order.
func (r *PostgresRepository) AmountHistogram(userID uuid.UUID, filter ListFilter) (Breakdown, error) {
	conds := filter.aggregateConditions(userID)
	cols := aggregateCols(amountTierCase() + " AS tier")
	rows, err := dbutils.NewStatement(r.conn).
		Select(cols...).
		From(table).
		Where(conds).
		GroupBy("tier", "currency").
		OrderBy("tier asc", "currency asc").
		Query()
	if err != nil {
		return Breakdown{}, err
	}
	defer rows.Close()

	withBase := fxEnabled()
	b := Breakdown{Dimension: "amountRange", Buckets: []BreakdownBucket{}}
	idx := map[string]int{}
	for rows.Next() {
		var tier int
		var c CurrencyStats
		var bc baseContribution
		dest := append([]interface{}{&tier}, aggregateScanTargets(&c, &bc)...)
		if err := rows.Scan(dest...); err != nil {
			return Breakdown{}, err
		}
		label := "?"
		if tier >= 0 && tier < len(amountTiers) {
			label = amountTiers[tier].Label
		}
		accumulateBucket(&b, idx, label, c, bc, withBase)
	}
	if err := rows.Err(); err != nil {
		return Breakdown{}, err
	}
	if withBase {
		finalizeBreakdownBase(&b, r.baseCurrencyFor(userID))
	}
	return b, nil
}

// Concentration returns a per-currency Pareto view of spending along a
// reference-based dimension (broker, brand or category): the top-N references by
// total spend, each with its share of the currency total, plus an aggregated
// "others" remainder. Built on top of Breakdown, so the same filters apply.
func (r *PostgresRepository) Concentration(userID uuid.UUID, filter ListFilter, dim BreakdownDimension, topN int) (Concentration, error) {
	if _, ok := breakdownRefSource[dim]; !ok {
		return Concentration{}, ErrBreakdownDimensionInvalid
	}
	b, err := r.Breakdown(userID, filter, dim)
	if err != nil {
		return Concentration{}, err
	}
	return ConcentrationFromBreakdown(b, topN), nil
}

// labelBreakdownBuckets fills the Label of reference-keyed buckets with the
// reference name, in a single round-trip. For a user-scoped source the lookup is
// constrained to the user's own references. Unknown/NULL keys keep an empty label.
func (r *PostgresRepository) labelBreakdownBuckets(userID uuid.UUID, buckets []BreakdownBucket, src refSource) error {
	ids := make([]uuid.UUID, 0, len(buckets))
	for _, bk := range buckets {
		if bk.Key == "" {
			continue
		}
		if id, err := uuid.Parse(bk.Key); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	where := sq.Eq{"id": ids}
	if src.userScoped {
		where["user_id"] = userID
	}
	rows, err := dbutils.NewStatement(r.conn).
		Select("id::text", "name").
		From(src.table).
		Where(where).
		Query()
	if err != nil {
		return err
	}
	defer rows.Close()

	names := make(map[string]string, len(ids))
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		names[id] = name
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range buckets {
		buckets[i].Label = names[buckets[i].Key]
	}
	return nil
}

// --- Private references (categories, tags) -----------------------------------

func (r *PostgresRepository) CreateReference(userID uuid.UUID, ref Reference) (uuid.UUID, error) {
	id := uuid.New()
	now := utils.GetNowTZ()
	_, err := dbutils.NewStatement(r.conn).
		Insert(refTable).
		Columns(refFields...).
		Values(id, userID, ref.Kind, ref.Name, ref.Color, now, now).
		Exec()
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *PostgresRepository) ListReferences(userID uuid.UUID, kind string) ([]Reference, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(refFields...).
		From(refTable).
		Where(sq.Eq{"user_id": userID, "kind": kind}).
		OrderBy("lower(name) asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Reference](rows)
}

func (r *PostgresRepository) UpdateReference(userID uuid.UUID, ref Reference) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(refTable).
		Set("name", ref.Name).
		Set("color", ref.Color).
		Set("updated_at", utils.GetNowTZ()).
		Where(sq.Eq{"id": ref.ID, "user_id": userID}).
		Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrReferenceNotFound
	}
	return nil
}

func (r *PostgresRepository) DeleteReference(userID, id uuid.UUID) error {
	result, err := dbutils.NewStatement(r.conn).
		Delete(refTable).
		Where(sq.Eq{"id": id, "user_id": userID}).
		Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrReferenceNotFound
	}
	return nil
}

// ResolveReference returns the id of the (user, kind, name) reference, creating
// it if missing. Matching is case-insensitive, consistent with the unique index
// idx_purchase_references_unique on (user_id, kind, lower(name)).
func (r *PostgresRepository) ResolveReference(userID uuid.UUID, kind, name string) (uuid.UUID, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return uuid.Nil, ErrReferenceNameRequired
	}

	// Fast path: already exists.
	id, err := r.selectReferenceID(userID, kind, name)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, err
	}

	// Insert; DO NOTHING guards against a concurrent creator.
	now := utils.GetNowTZ()
	if _, err := r.conn.Exec(
		`INSERT INTO `+refTable+` (id, user_id, kind, name, color, updated_at, created_at)
		 VALUES ($1, $2, $3, $4, '', $5, $5)
		 ON CONFLICT (user_id, kind, lower(name)) DO NOTHING`,
		uuid.New(), userID, kind, name, now,
	); err != nil {
		return uuid.Nil, err
	}

	// Re-select to get the winning id (ours or the concurrent one).
	return r.selectReferenceID(userID, kind, name)
}

// selectReferenceID looks up a reference id by (user, kind, lower(name)).
func (r *PostgresRepository) selectReferenceID(userID uuid.UUID, kind, name string) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.conn.QueryRow(
		`SELECT id FROM `+refTable+` WHERE user_id = $1 AND kind = $2 AND lower(name) = lower($3)`,
		userID, kind, name,
	).Scan(&id)
	return id, err
}

// --- Shared references (brands, platforms, brokers, payment methods) ----------
//
// These form a single application-wide catalog: not user-scoped, uniqueness on
// (kind, lower(name)). Any user may find-or-create (ResolveSharedReference); full
// CRUD is reserved to admins.

func (r *PostgresRepository) ListSharedReferences(kind string) ([]SharedReference, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(sharedRefFields...).
		From(sharedRefTable).
		Where(sq.Eq{"kind": kind}).
		OrderBy("lower(name) asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs, err := dbutils.ScanAllStruct[SharedReference](rows)
	if err != nil {
		return nil, err
	}
	for i := range refs {
		refs[i].fillLogo()
	}
	return refs, nil
}

func (r *PostgresRepository) CreateSharedReference(ref SharedReference) (uuid.UUID, error) {
	id := uuid.New()
	now := utils.GetNowTZ()
	_, err := dbutils.NewStatement(r.conn).
		Insert(sharedRefTable).
		Columns(sharedRefInsertFields...).
		Values(id, ref.Kind, ref.Name, now, now).
		Exec()
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *PostgresRepository) UpdateSharedReference(ref SharedReference) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(sharedRefTable).
		Set("name", ref.Name).
		Set("updated_at", utils.GetNowTZ()).
		Where(sq.Eq{"id": ref.ID}).
		Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrSharedReferenceNotFound
	}
	return nil
}

func (r *PostgresRepository) DeleteSharedReference(id uuid.UUID) error {
	result, err := dbutils.NewStatement(r.conn).
		Delete(sharedRefTable).
		Where(sq.Eq{"id": id}).
		Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrSharedReferenceNotFound
	}
	return nil
}

// ResolveSharedReference returns the id of the (kind, name) shared reference,
// creating it if missing. Matching is case-insensitive, consistent with the
// unique index idx_shared_references_unique on (kind, lower(name)). This is the
// crowd-source entry point: any user contributes to the shared catalog by name.
func (r *PostgresRepository) ResolveSharedReference(kind, name string) (uuid.UUID, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return uuid.Nil, ErrSharedReferenceNameRequired
	}

	// Fast path: already exists.
	id, err := r.selectSharedReferenceID(kind, name)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, err
	}

	// Insert; DO NOTHING guards against a concurrent creator.
	now := utils.GetNowTZ()
	if _, err := r.conn.Exec(
		`INSERT INTO `+sharedRefTable+` (id, kind, name, updated_at, created_at)
		 VALUES ($1, $2, $3, $4, $4)
		 ON CONFLICT (kind, lower(name)) DO NOTHING`,
		uuid.New(), kind, name, now,
	); err != nil {
		return uuid.Nil, err
	}

	// Re-select to get the winning id (ours or the concurrent one).
	return r.selectSharedReferenceID(kind, name)
}

// selectSharedReferenceID looks up a shared reference id by (kind, lower(name)).
func (r *PostgresRepository) selectSharedReferenceID(kind, name string) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.conn.QueryRow(
		`SELECT id FROM `+sharedRefTable+` WHERE kind = $1 AND lower(name) = lower($2)`,
		kind, name,
	).Scan(&id)
	return id, err
}

// GetSharedReference returns a single shared reference by id.
func (r *PostgresRepository) GetSharedReference(id uuid.UUID) (SharedReference, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(sharedRefFields...).
		From(sharedRefTable).
		Where(sq.Eq{"id": id}).
		Query()
	if err != nil {
		return SharedReference{}, false, err
	}
	defer rows.Close()
	ref, found, err := dbutils.ScanFirstStruct[SharedReference](rows)
	if found {
		ref.fillLogo()
	}
	return ref, found, err
}

// SetSharedReferenceLogo records the metadata of an uploaded logo on the reference.
func (r *PostgresRepository) SetSharedReferenceLogo(id uuid.UUID, storageKey, mimeType string, sizeBytes int64) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(sharedRefTable).
		Set("logo_storage_key", storageKey).
		Set("logo_mime_type", mimeType).
		Set("logo_size_bytes", sizeBytes).
		Set("updated_at", utils.GetNowTZ()).
		Where(sq.Eq{"id": id}).
		Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrSharedReferenceNotFound
	}
	return nil
}

// ClearSharedReferenceLogo blanks the logo columns and returns the previous
// storage key so the caller can delete the underlying blob. The FROM subquery
// captures the pre-update snapshot, so RETURNING yields the old key.
func (r *PostgresRepository) ClearSharedReferenceLogo(id uuid.UUID) (string, error) {
	var prevKey string
	err := r.conn.QueryRow(
		`UPDATE `+sharedRefTable+` s
		 SET logo_storage_key='', logo_mime_type='', logo_size_bytes=0, updated_at=$2
		 FROM (SELECT id, logo_storage_key AS old_key FROM `+sharedRefTable+` WHERE id=$1) prev
		 WHERE s.id = prev.id
		 RETURNING prev.old_key`,
		id, utils.GetNowTZ(),
	).Scan(&prevKey)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSharedReferenceNotFound
	}
	return prevKey, err
}

// SetSharedReferenceLocked toggles the admin lock on a reference.
func (r *PostgresRepository) SetSharedReferenceLocked(id uuid.UUID, locked bool) error {
	result, err := dbutils.NewStatement(r.conn).
		Update(sharedRefTable).
		Set("locked", locked).
		Set("updated_at", utils.GetNowTZ()).
		Where(sq.Eq{"id": id}).
		Exec()
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrSharedReferenceNotFound
	}
	return nil
}

// usageCountSQL counts, for a placeholder shared reference id, the purchases and
// subscriptions referencing it in any role (single-valued FK or payment-method
// link). A given id has a single kind, so the OR/UNION terms never double count.
const usageCountSQL = `
	SELECT
	  (SELECT count(*) FROM ` + table + ` WHERE brand_id=$1 OR platform_id=$1 OR broker_id=$1)
	    + (SELECT count(*) FROM ` + paymentMethodLinkTable + ` WHERE reference_id=$1),
	  (SELECT count(*) FROM ` + subscriptionTable + ` WHERE brand_id=$1 OR platform_id=$1 OR broker_id=$1)
	    + (SELECT count(*) FROM ` + subPaymentMethodLinkTable + ` WHERE reference_id=$1)`

// SharedReferenceUsage counts the purchases and subscriptions referencing the ref.
func (r *PostgresRepository) SharedReferenceUsage(id uuid.UUID) (SharedReferenceUsage, error) {
	var u SharedReferenceUsage
	err := r.conn.QueryRow(usageCountSQL, id).Scan(&u.PurchaseCount, &u.SubscriptionCount)
	return u, err
}

// ListSharedReferencesWithUsage lists a kind's shared references, each with its
// usage counts, via correlated subqueries (the catalog is small).
func (r *PostgresRepository) ListSharedReferencesWithUsage(kind string) ([]SharedReferenceWithUsage, error) {
	rows, err := r.conn.Query(
		`SELECT s.id, s.kind, s.name, s.logo_storage_key, s.logo_mime_type, s.logo_size_bytes,
		    s.locked, s.updated_at, s.created_at,
		    (SELECT count(*) FROM `+table+` p WHERE p.brand_id=s.id OR p.platform_id=s.id OR p.broker_id=s.id)
		      + (SELECT count(*) FROM `+paymentMethodLinkTable+` l WHERE l.reference_id=s.id),
		    (SELECT count(*) FROM `+subscriptionTable+` ps WHERE ps.brand_id=s.id OR ps.platform_id=s.id OR ps.broker_id=s.id)
		      + (SELECT count(*) FROM `+subPaymentMethodLinkTable+` sl WHERE sl.reference_id=s.id)
		 FROM `+sharedRefTable+` s
		 WHERE s.kind=$1
		 ORDER BY lower(s.name) asc`,
		kind,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SharedReferenceWithUsage, 0)
	for rows.Next() {
		var row SharedReferenceWithUsage
		if err := rows.Scan(&row.ID, &row.Kind, &row.Name, &row.LogoStorageKey, &row.LogoMimeType,
			&row.LogoSizeBytes, &row.Locked, &row.UpdatedAt, &row.CreatedAt,
			&row.Usage.PurchaseCount, &row.Usage.SubscriptionCount); err != nil {
			return nil, err
		}
		row.fillLogo()
		out = append(out, row)
	}
	return out, rows.Err()
}

// MergeSharedReferences repoints every purchase/subscription reference from source
// onto target (same kind required), then deletes the orphaned source. Idempotent
// on the single-valued columns; link tables use INSERT-then-DELETE to avoid PK
// collisions when a parent already links the target.
func (r *PostgresRepository) MergeSharedReferences(sourceID, targetID uuid.UUID) error {
	if sourceID == targetID {
		return ErrSharedReferenceMergeSame
	}

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	srcKind, err := scanKind(tx, sourceID)
	if err != nil {
		return err
	}
	tgtKind, err := scanKind(tx, targetID)
	if err != nil {
		return err
	}
	if srcKind != tgtKind {
		return ErrSharedReferenceMergeKind
	}

	// Single-valued FKs (brand/platform/broker): only the column matching the kind
	// actually holds source, the others match nothing.
	for _, col := range []string{"brand_id", "platform_id", "broker_id"} {
		if _, err := tx.Exec(`UPDATE `+table+` SET `+col+`=$2 WHERE `+col+`=$1`, sourceID, targetID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE `+subscriptionTable+` SET `+col+`=$2 WHERE `+col+`=$1`, sourceID, targetID); err != nil {
			return err
		}
	}

	// Payment-method links (many-to-many): move links to target, skipping any that
	// already exist, then drop the leftover source links.
	linkMoves := []struct{ table, parentCol string }{
		{paymentMethodLinkTable, "purchase_id"},
		{subPaymentMethodLinkTable, "subscription_id"},
	}
	for _, lm := range linkMoves {
		if _, err := tx.Exec(
			`INSERT INTO `+lm.table+` (`+lm.parentCol+`, reference_id)
			 SELECT `+lm.parentCol+`, $2 FROM `+lm.table+` WHERE reference_id=$1
			 ON CONFLICT DO NOTHING`,
			sourceID, targetID,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM `+lm.table+` WHERE reference_id=$1`, sourceID); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`DELETE FROM `+sharedRefTable+` WHERE id=$1`, sourceID); err != nil {
		return err
	}
	return tx.Commit()
}

// scanKind returns the kind of a shared reference, or ErrSharedReferenceNotFound.
func scanKind(tx *sql.Tx, id uuid.UUID) (string, error) {
	var kind string
	err := tx.QueryRow(`SELECT kind FROM `+sharedRefTable+` WHERE id=$1`, id).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSharedReferenceNotFound
	}
	return kind, err
}

// --- Attachments -------------------------------------------------------------

// CreateAttachment inserts the metadata row only when the parent purchase is
// owned by att.UserID and not soft-deleted (enforced by the INSERT ... SELECT).
func (r *PostgresRepository) CreateAttachment(att Attachment) error {
	result, err := r.conn.Exec(
		`INSERT INTO `+attachmentTable+`
		 (id, purchase_id, user_id, type, file_name, storage_key, mime_type, size_bytes, item_id, label)
		 SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9::uuid, $10
		 WHERE EXISTS (
		     SELECT 1 FROM `+table+`
		     WHERE id = $2 AND user_id = $3 AND deleted_at IS NULL
		 ) AND ($9::uuid IS NULL OR EXISTS (
		     SELECT 1 FROM `+itemTable+` WHERE id = $9::uuid AND purchase_id = $2
		 ))`,
		att.ID, att.PurchaseID, att.UserID, att.Type, att.FileName,
		att.StorageKey, att.MimeType, att.SizeBytes, att.ItemID, att.Label,
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListAttachments returns the attachments of a purchase owned by the user.
func (r *PostgresRepository) ListAttachments(userID, purchaseID uuid.UUID) ([]Attachment, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(attachmentFields...).
		From(attachmentTable).
		Where(sq.Eq{"purchase_id": purchaseID, "user_id": userID}).
		OrderBy("created_at asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Attachment](rows)
}

// GetAttachment returns a single attachment owned by the user.
func (r *PostgresRepository) GetAttachment(userID, id uuid.UUID) (Attachment, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(attachmentFields...).
		From(attachmentTable).
		Where(sq.Eq{"id": id, "user_id": userID}).
		Query()
	if err != nil {
		return Attachment{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[Attachment](rows)
}

// PatchAttachment changes the type and/or label of a document of the user.
func (r *PostgresRepository) PatchAttachment(userID, id uuid.UUID, patch AttachmentPatch) (Attachment, error) {
	if patch.Type != nil || patch.Label != nil {
		res, err := r.conn.Exec(`UPDATE `+attachmentTable+` SET type = COALESCE($3, type), label = COALESCE($4, label)
			WHERE id = $1 AND user_id = $2`, id, userID, patch.Type, patch.Label)
		if err != nil {
			return Attachment{}, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return Attachment{}, ErrAttachmentNotFound
		}
	}
	att, found, err := r.GetAttachment(userID, id)
	if err == nil && !found {
		err = ErrAttachmentNotFound
	}
	return att, err
}

// DeleteAttachment removes the row and returns the deleted record.
func (r *PostgresRepository) DeleteAttachment(userID, id uuid.UUID) (Attachment, error) {
	att, found, err := r.GetAttachment(userID, id)
	if err != nil {
		return Attachment{}, err
	}
	if !found {
		return Attachment{}, ErrAttachmentNotFound
	}
	if _, err := dbutils.NewStatement(r.conn).
		Delete(attachmentTable).
		Where(sq.Eq{"id": id, "user_id": userID}).
		Exec(); err != nil {
		return Attachment{}, err
	}
	return att, nil
}

// SetAttachmentText records the outcome of background text extraction. text and
// errMsg are stored as NULL when empty. Not user-scoped: the extraction worker
// operates by attachment id.
func (r *PostgresRepository) SetAttachmentText(id uuid.UUID, text, status, errMsg string) error {
	_, err := dbutils.NewStatement(r.conn).
		Update(attachmentTable).
		Set("extracted_text", nullString(text)).
		Set("text_status", status).
		Set("text_extracted_at", sq.Expr("NOW()")).
		Set("text_error", nullString(errMsg)).
		Where(sq.Eq{"id": id}).
		Exec()
	return err
}

// ListPendingAttachments returns attachments still awaiting text extraction. Only
// the fields the worker needs are selected (never the large extracted_text blob).
func (r *PostgresRepository) ListPendingAttachments(limit uint64) ([]Attachment, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select("id", "user_id", "storage_key", "mime_type").
		From(attachmentTable).
		Where(sq.Eq{"text_status": "pending"}).
		OrderBy("created_at asc").
		Limit(limit).
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Attachment](rows)
}

// --- Refunds -----------------------------------------------------------------

// CreateRefund records a refund and refreshes the cached refunded_cents, after
// checking the purchase is owned by the user and (when scoped) the item belongs
// to it.
func (r *PostgresRepository) CreateRefund(refund PurchaseRefund) error {
	if refund.ID == uuid.Nil {
		refund.ID = uuid.New()
	}
	if refund.RefundedAt.IsZero() {
		now := utils.GetNowTZ()
		refund.RefundedAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}

	// Resolve the refund's FX rate at its OWN date (refunded_at) before the tx.
	// A best-effort currency read; if the purchase is missing/foreign the tx's
	// ownership check below returns the proper error.
	conv := r.eventConversion(refund.PurchaseID, refund.UserID, refund.RefundedAt)

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	var ownsPurchase bool
	if err := tx.QueryRow(
		`SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1 AND user_id=$2 AND deleted_at IS NULL)`,
		refund.PurchaseID, refund.UserID,
	).Scan(&ownsPurchase); err != nil {
		return err
	}
	if !ownsPurchase {
		return ErrNotFound
	}

	if refund.ItemID != nil {
		var itemInPurchase bool
		if err := tx.QueryRow(
			`SELECT EXISTS(SELECT 1 FROM `+itemTable+` WHERE id=$1 AND purchase_id=$2)`,
			*refund.ItemID, refund.PurchaseID,
		).Scan(&itemInPurchase); err != nil {
			return err
		}
		if !itemInPurchase {
			return ErrRefundItemInvalid
		}
	}
	if refund.ItemID == nil {
		refund.Quantity = nil
	} else if err := checkUnits(tx, *refund.ItemID, refund.ID, refund.Quantity); err != nil {
		return err
	}

	if _, err := tx.Exec(
		`INSERT INTO `+refundTable+` (id, purchase_id, user_id, item_id, amount_cents, refunded_at, note, amount_base_cents, fx_rate, quantity)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		refund.ID, refund.PurchaseID, refund.UserID, refund.ItemID,
		refund.AmountCents, refund.RefundedAt, refund.Note,
		conv.centsNullable(refund.AmountCents), conv.rateNullable(), refund.Quantity,
	); err != nil {
		return err
	}
	if err := recomputeRefundedTotal(tx, refund.PurchaseID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListRefunds returns the refunds of a purchase owned by the user.
func (r *PostgresRepository) ListRefunds(userID, purchaseID uuid.UUID) ([]PurchaseRefund, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(refundFields...).
		From(refundTable).
		Where(sq.Eq{"purchase_id": purchaseID, "user_id": userID}).
		OrderBy("refunded_at asc", "created_at asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[PurchaseRefund](rows)
}

// DeleteRefund removes a refund scoped to the user and refreshes the cached
// refunded_cents. Returns the affected purchase id.
func (r *PostgresRepository) DeleteRefund(userID, refundID uuid.UUID) (uuid.UUID, error) {
	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	var purchaseID uuid.UUID
	err = tx.QueryRow(
		`DELETE FROM `+refundTable+` WHERE id=$1 AND user_id=$2 RETURNING purchase_id`,
		refundID, userID,
	).Scan(&purchaseID)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrRefundNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	if err := recomputeRefundedTotal(tx, purchaseID); err != nil {
		return uuid.Nil, err
	}
	return purchaseID, tx.Commit()
}

// UpdateRefund replaces the editable fields of a refund (amount, date, item,
// quantity, note) owned by the user, re-resolves its FX projection at the new
// date and refreshes the cached refunded_cents. The refund must belong to
// refund.PurchaseID (ErrRefundNotFound otherwise).
func (r *PostgresRepository) UpdateRefund(refund PurchaseRefund) error {
	if refund.RefundedAt.IsZero() {
		now := utils.GetNowTZ()
		refund.RefundedAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}
	conv := r.eventConversion(refund.PurchaseID, refund.UserID, refund.RefundedAt)

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if refund.ItemID != nil {
		if err := checkItemInPurchase(tx, *refund.ItemID, refund.PurchaseID, ErrRefundItemInvalid); err != nil {
			return err
		}
		if err := checkUnits(tx, *refund.ItemID, refund.ID, refund.Quantity); err != nil {
			return err
		}
	} else {
		refund.Quantity = nil
	}
	res, err := tx.Exec(
		`UPDATE `+refundTable+` SET item_id=$4, quantity=$5, amount_cents=$6, refunded_at=$7, note=$8,
			amount_base_cents=$9, fx_rate=$10
		 WHERE id=$1 AND user_id=$2 AND purchase_id=$3`,
		refund.ID, refund.UserID, refund.PurchaseID, refund.ItemID, refund.Quantity,
		refund.AmountCents, refund.RefundedAt, refund.Note,
		conv.centsNullable(refund.AmountCents), conv.rateNullable(),
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrRefundNotFound
	}
	if err := recomputeRefundedTotal(tx, refund.PurchaseID); err != nil {
		return err
	}
	return tx.Commit()
}

// checkUnits rejects a quantity that, added to the explicit quantities of the
// article's other refunds and single-article resales, exceeds its quantity.
func checkUnits(tx *sql.Tx, itemID, skipEvent uuid.UUID, quantity *int) error {
	if quantity == nil {
		return nil
	}
	var itemQty, others int
	if err := tx.QueryRow(`SELECT quantity FROM `+itemTable+` WHERE id=$1`, itemID).Scan(&itemQty); err != nil {
		return err
	}
	if err := tx.QueryRow(`SELECT
			(SELECT COALESCE(SUM(quantity), 0) FROM `+refundTable+` WHERE item_id=$1 AND id<>$2 AND quantity IS NOT NULL) +
			(SELECT COALESCE(SUM(rs.quantity), 0) FROM `+resaleTable+` rs JOIN `+resaleItemTable+` ri ON ri.resale_id = rs.id
				WHERE ri.item_id=$1 AND rs.id<>$2 AND rs.quantity IS NOT NULL
				AND (SELECT COUNT(*) FROM `+resaleItemTable+` x WHERE x.resale_id = rs.id) = 1)`,
		itemID, skipEvent).Scan(&others); err != nil {
		return err
	}
	if others+*quantity > itemQty {
		return ErrQuantityExceeded
	}
	return nil
}

// checkItemInPurchase returns invalid unless the item belongs to the purchase.
func checkItemInPurchase(tx *sql.Tx, itemID, purchaseID uuid.UUID, invalid error) error {
	var ok bool
	if err := tx.QueryRow(
		`SELECT EXISTS(SELECT 1 FROM `+itemTable+` WHERE id=$1 AND purchase_id=$2)`,
		itemID, purchaseID,
	).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalid
	}
	return nil
}

// recomputeRefundedTotal refreshes the cached refunded_cents column from the sum
// of a purchase's refunds, and likewise the frozen base-currency sum
// (refunded_base_cents = Σ amount_base_cents). The base sum is NULL when no refund
// carries a base projection (FX off, or every refund fx_missing); refunds without a
// base value are simply ignored by SUM, matching how they are excluded from base totals.
func recomputeRefundedTotal(tx *sql.Tx, purchaseID uuid.UUID) error {
	_, err := tx.Exec(
		`UPDATE `+table+` SET
			refunded_cents = (SELECT COALESCE(SUM(amount_cents), 0) FROM `+refundTable+` WHERE purchase_id=$1),
			refunded_base_cents = (SELECT SUM(amount_base_cents) FROM `+refundTable+` WHERE purchase_id=$1)
		 WHERE id=$1`,
		purchaseID,
	)
	return err
}

// --- Resales -----------------------------------------------------------------

// CreateResale records a resale and refreshes the cached resale_proceeds_cents,
// after checking the purchase is owned by the user and (when scoped) the item
// belongs to it. Mirrors CreateRefund.
func (r *PostgresRepository) CreateResale(resale PurchaseResale) error {
	if resale.ID == uuid.Nil {
		resale.ID = uuid.New()
	}
	if resale.SoldAt.IsZero() {
		now := utils.GetNowTZ()
		resale.SoldAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}

	// Resolve the resale's FX rate at its OWN date (sold_at) before the tx. The net
	// proceeds (amount − commission − fees) are what gets projected into the base.
	netProceeds := resale.AmountCents - resale.CommissionCents - resale.FeesCents
	conv := r.eventConversion(resale.PurchaseID, resale.UserID, resale.SoldAt)

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	var ownsPurchase bool
	if err := tx.QueryRow(
		`SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1 AND user_id=$2 AND deleted_at IS NULL)`,
		resale.PurchaseID, resale.UserID,
	).Scan(&ownsPurchase); err != nil {
		return err
	}
	if !ownsPurchase {
		return ErrNotFound
	}

	resale.ItemIDs = dedupeUUIDs(resale.ItemIDs)
	for _, itemID := range resale.ItemIDs {
		var itemInPurchase bool
		if err := tx.QueryRow(
			`SELECT EXISTS(SELECT 1 FROM `+itemTable+` WHERE id=$1 AND purchase_id=$2)`,
			itemID, resale.PurchaseID,
		).Scan(&itemInPurchase); err != nil {
			return err
		}
		if !itemInPurchase {
			return ErrResaleItemInvalid
		}
	}
	if len(resale.ItemIDs) != 1 {
		resale.Quantity = nil
	} else if err := checkUnits(tx, resale.ItemIDs[0], resale.ID, resale.Quantity); err != nil {
		return err
	}

	if _, err := tx.Exec(
		`INSERT INTO `+resaleTable+` (id, purchase_id, user_id, amount_cents, commission_cents, fees_cents, sold_at, buyer, note, net_proceeds_base_cents, fx_rate, quantity)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		resale.ID, resale.PurchaseID, resale.UserID,
		resale.AmountCents, resale.CommissionCents, resale.FeesCents, resale.SoldAt, resale.Buyer, resale.Note,
		conv.centsNullable(netProceeds), conv.rateNullable(), resale.Quantity,
	); err != nil {
		return err
	}
	for _, itemID := range resale.ItemIDs {
		if _, err := tx.Exec(
			`INSERT INTO `+resaleItemTable+` (resale_id, item_id) VALUES ($1,$2)`,
			resale.ID, itemID,
		); err != nil {
			return err
		}
	}
	if err := recomputeResaleTotal(tx, resale.PurchaseID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListResales returns the resales of a purchase owned by the user.
func (r *PostgresRepository) ListResales(userID, purchaseID uuid.UUID) ([]PurchaseResale, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(resaleFields...).
		From(resaleTable).
		Where(sq.Eq{"purchase_id": purchaseID, "user_id": userID}).
		OrderBy("sold_at asc", "created_at asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resales, err := dbutils.ScanAllStruct[PurchaseResale](rows)
	if err != nil {
		return nil, err
	}
	if err := r.fillResaleItems(resales); err != nil {
		return nil, err
	}
	for i := range resales {
		resales[i].fillComputed()
	}
	return resales, nil
}

// fillResaleItems loads the items each resale covers.
func (r *PostgresRepository) fillResaleItems(resales []PurchaseResale) error {
	if len(resales) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(resales))
	index := make(map[uuid.UUID]int, len(resales))
	for i := range resales {
		ids[i] = resales[i].ID
		index[resales[i].ID] = i
		resales[i].ItemIDs = []uuid.UUID{}
	}
	rows, err := dbutils.NewStatement(r.conn).
		Select("resale_id", "item_id").
		From(resaleItemTable).
		Where(sq.Eq{"resale_id": ids}).
		OrderBy("item_id").
		Query()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var resaleID, itemID uuid.UUID
		if err := rows.Scan(&resaleID, &itemID); err != nil {
			return err
		}
		if i, ok := index[resaleID]; ok {
			resales[i].ItemIDs = append(resales[i].ItemIDs, itemID)
		}
	}
	return rows.Err()
}

// dedupeUUIDs drops duplicate and nil ids, keeping the first occurrence order.
func dedupeUUIDs(ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// DeleteResale removes a resale scoped to the user and refreshes the cached
// resale_proceeds_cents. Returns the affected purchase id.
func (r *PostgresRepository) DeleteResale(userID, resaleID uuid.UUID) (uuid.UUID, error) {
	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	var purchaseID uuid.UUID
	err = tx.QueryRow(
		`DELETE FROM `+resaleTable+` WHERE id=$1 AND user_id=$2 RETURNING purchase_id`,
		resaleID, userID,
	).Scan(&purchaseID)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrResaleNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	if err := recomputeResaleTotal(tx, purchaseID); err != nil {
		return uuid.Nil, err
	}
	return purchaseID, tx.Commit()
}

// UpdateResale replaces the editable fields of a resale owned by the user
// (amounts, date, buyer, note, quantity and covered items), re-resolves its FX
// projection and refreshes the cached resale_proceeds_cents. The resale must
// belong to resale.PurchaseID (ErrResaleNotFound otherwise).
func (r *PostgresRepository) UpdateResale(resale PurchaseResale) error {
	if resale.SoldAt.IsZero() {
		now := utils.GetNowTZ()
		resale.SoldAt = utils.NewDate(now.Year(), now.Month(), now.Day())
	}
	netProceeds := resale.AmountCents - resale.CommissionCents - resale.FeesCents
	conv := r.eventConversion(resale.PurchaseID, resale.UserID, resale.SoldAt)

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	resale.ItemIDs = dedupeUUIDs(resale.ItemIDs)
	for _, itemID := range resale.ItemIDs {
		if err := checkItemInPurchase(tx, itemID, resale.PurchaseID, ErrResaleItemInvalid); err != nil {
			return err
		}
	}
	if len(resale.ItemIDs) != 1 {
		resale.Quantity = nil
	} else if err := checkUnits(tx, resale.ItemIDs[0], resale.ID, resale.Quantity); err != nil {
		return err
	}
	res, err := tx.Exec(
		`UPDATE `+resaleTable+` SET amount_cents=$4, commission_cents=$5, fees_cents=$6, sold_at=$7, buyer=$8, note=$9,
			net_proceeds_base_cents=$10, fx_rate=$11, quantity=$12
		 WHERE id=$1 AND user_id=$2 AND purchase_id=$3`,
		resale.ID, resale.UserID, resale.PurchaseID,
		resale.AmountCents, resale.CommissionCents, resale.FeesCents, resale.SoldAt, resale.Buyer, resale.Note,
		conv.centsNullable(netProceeds), conv.rateNullable(), resale.Quantity,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrResaleNotFound
	}
	if _, err := tx.Exec(`DELETE FROM `+resaleItemTable+` WHERE resale_id=$1`, resale.ID); err != nil {
		return err
	}
	for _, itemID := range resale.ItemIDs {
		if _, err := tx.Exec(
			`INSERT INTO `+resaleItemTable+` (resale_id, item_id) VALUES ($1,$2)`,
			resale.ID, itemID,
		); err != nil {
			return err
		}
	}
	if err := recomputeResaleTotal(tx, resale.PurchaseID); err != nil {
		return err
	}
	return tx.Commit()
}

// recomputeResaleTotal refreshes the cached resale_proceeds_cents column from the
// sum of net proceeds (amount − commission − fees) of a purchase's resales, and
// likewise the frozen base-currency sum (resale_proceeds_base_cents = Σ
// net_proceeds_base_cents). The base sum is NULL when no resale carries a base
// projection.
func recomputeResaleTotal(tx *sql.Tx, purchaseID uuid.UUID) error {
	_, err := tx.Exec(
		`UPDATE `+table+` SET
			resale_proceeds_cents = (
				SELECT COALESCE(SUM(amount_cents - commission_cents - fees_cents), 0)
				FROM `+resaleTable+` WHERE purchase_id=$1),
			resale_proceeds_base_cents = (
				SELECT SUM(net_proceeds_base_cents) FROM `+resaleTable+` WHERE purchase_id=$1)
		 WHERE id=$1`,
		purchaseID,
	)
	return err
}

// --- Helpers -----------------------------------------------------------------

// attachRelations fills the computed fields of each purchase and loads its linked
// categories and tags in two batched queries (avoids N+1).
func (r *PostgresRepository) attachRelations(list []Purchase) ([]PurchaseWithRelations, error) {
	result := make([]PurchaseWithRelations, len(list))
	ids := make([]uuid.UUID, len(list))
	for i := range list {
		list[i].fillComputed()
		result[i] = PurchaseWithRelations{
			Purchase:       list[i],
			Tags:           []Reference{},
			PaymentMethods: []SharedReference{},
			Notebooks:      []NotebookRef{},
		}
		ids[i] = list[i].ID
	}
	if len(ids) == 0 {
		return result, nil
	}

	tags, err := r.getLinks(tagLinkTable, "purchase_id", ids)
	if err != nil {
		return nil, err
	}
	paymentMethods, err := r.getSharedLinks(paymentMethodLinkTable, "purchase_id", ids)
	if err != nil {
		return nil, err
	}
	items, err := r.getItems(ids)
	if err != nil {
		return nil, err
	}
	adjustments, err := r.getAdjustments(ids)
	if err != nil {
		return nil, err
	}
	refunds, err := r.getRefunds(ids)
	if err != nil {
		return nil, err
	}
	resales, err := r.getResales(ids)
	if err != nil {
		return nil, err
	}
	notebooks, err := r.getNotebookRefs(ids)
	if err != nil {
		return nil, err
	}

	for i := range result {
		if nb, ok := notebooks[result[i].ID]; ok {
			result[i].Notebooks = nb
		}
		result[i].Items = items[result[i].ID]
		result[i].Adjustments = adjustments[result[i].ID]
		result[i].Refunds = refunds[result[i].ID]
		result[i].Resales = resales[result[i].ID]
		FillItemUnits(&result[i])
		if result[i].Items == nil {
			result[i].Items = []PurchaseItem{}
		}
		if result[i].Adjustments == nil {
			result[i].Adjustments = []PurchaseAdjustment{}
		}
		if result[i].Refunds == nil {
			result[i].Refunds = []PurchaseRefund{}
		}
		if result[i].Resales == nil {
			result[i].Resales = []PurchaseResale{}
		}
		if t, ok := tags[result[i].ID]; ok {
			result[i].Tags = t
		}
		if pm, ok := paymentMethods[result[i].ID]; ok {
			result[i].PaymentMethods = pm
		}
	}
	return result, nil
}

// getNotebookRefs names, per purchase, the notebooks it belongs to (whole or
// through one of its items). Only the purchase owner's notebooks can link it.
func (r *PostgresRepository) getNotebookRefs(purchaseIDs []uuid.UUID) (map[uuid.UUID][]NotebookRef, error) {
	out := make(map[uuid.UUID][]NotebookRef)
	rows, err := r.conn.Query(
		`SELECT DISTINCT e.purchase_id, n.id, n.name, n.color
		 FROM `+notebookEntryTable+` e JOIN `+notebookTable+` n ON n.id = e.notebook_id
		 WHERE e.purchase_id = ANY($1::uuid[])
		 ORDER BY n.name`, pq.Array(uuidStrings(purchaseIDs)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid uuid.UUID
		var ref NotebookRef
		if err := rows.Scan(&pid, &ref.ID, &ref.Name, &ref.Color); err != nil {
			return nil, err
		}
		out[pid] = append(out[pid], ref)
	}
	return out, rows.Err()
}

// uuidStrings renders ids as strings for pq.Array (cast with ::uuid[] in SQL).
func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// getItems returns the items of the given purchases, grouped by purchase id and
// ordered by position.
func (r *PostgresRepository) getItems(purchaseIDs []uuid.UUID) (map[uuid.UUID][]PurchaseItem, error) {
	out := make(map[uuid.UUID][]PurchaseItem)
	rows, err := dbutils.NewStatement(r.conn).
		Select(itemFields...).
		From(itemTable).
		Where(sq.Eq{"purchase_id": purchaseIDs}).
		OrderBy("position asc", "created_at asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := dbutils.ScanAllStruct[PurchaseItem](rows)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		out[it.PurchaseID] = append(out[it.PurchaseID], it)
	}
	return out, nil
}

// getAdjustments returns the adjustments of the given purchases, grouped by
// purchase id and ordered by position.
func (r *PostgresRepository) getAdjustments(purchaseIDs []uuid.UUID) (map[uuid.UUID][]PurchaseAdjustment, error) {
	out := make(map[uuid.UUID][]PurchaseAdjustment)
	rows, err := dbutils.NewStatement(r.conn).
		Select(adjustmentFields...).
		From(adjustmentTable).
		Where(sq.Eq{"purchase_id": purchaseIDs}).
		OrderBy("position asc", "created_at asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	adjustments, err := dbutils.ScanAllStruct[PurchaseAdjustment](rows)
	if err != nil {
		return nil, err
	}
	for _, a := range adjustments {
		out[a.PurchaseID] = append(out[a.PurchaseID], a)
	}
	return out, nil
}

// getRefunds returns the refunds of the given purchases, grouped by purchase id
// and ordered by refund date.
func (r *PostgresRepository) getRefunds(purchaseIDs []uuid.UUID) (map[uuid.UUID][]PurchaseRefund, error) {
	out := make(map[uuid.UUID][]PurchaseRefund)
	rows, err := dbutils.NewStatement(r.conn).
		Select(refundFields...).
		From(refundTable).
		Where(sq.Eq{"purchase_id": purchaseIDs}).
		OrderBy("refunded_at asc", "created_at asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refunds, err := dbutils.ScanAllStruct[PurchaseRefund](rows)
	if err != nil {
		return nil, err
	}
	for _, rf := range refunds {
		out[rf.PurchaseID] = append(out[rf.PurchaseID], rf)
	}
	return out, nil
}

// getResales returns the resales of the given purchases, grouped by purchase id,
// with each resale's net proceeds filled.
func (r *PostgresRepository) getResales(purchaseIDs []uuid.UUID) (map[uuid.UUID][]PurchaseResale, error) {
	out := make(map[uuid.UUID][]PurchaseResale)
	rows, err := dbutils.NewStatement(r.conn).
		Select(resaleFields...).
		From(resaleTable).
		Where(sq.Eq{"purchase_id": purchaseIDs}).
		OrderBy("sold_at asc", "created_at asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resales, err := dbutils.ScanAllStruct[PurchaseResale](rows)
	if err != nil {
		return nil, err
	}
	if err := r.fillResaleItems(resales); err != nil {
		return nil, err
	}
	for i := range resales {
		resales[i].fillComputed()
		out[resales[i].PurchaseID] = append(out[resales[i].PurchaseID], resales[i])
	}
	return out, nil
}

// getLinks returns, for the given purchase ids, the references linked through the
// given link table, grouped by purchase id.
func (r *PostgresRepository) getLinks(linkTable, parentCol string, parentIDs []uuid.UUID) (map[uuid.UUID][]Reference, error) {
	out := make(map[uuid.UUID][]Reference)
	if len(parentIDs) == 0 {
		return out, nil
	}
	rows, err := dbutils.NewStatement(r.conn).
		Select("l."+parentCol+" AS purchase_id", "r.id", "r.user_id", "r.kind", "r.name", "r.color", "r.updated_at", "r.created_at").
		From(linkTable + " l").
		Join(refTable + " r ON r.id = l.reference_id").
		Where(sq.Eq{"l." + parentCol: parentIDs}).
		OrderBy("lower(r.name) asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	links, err := dbutils.ScanAllStruct[refLink](rows)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		out[l.PurchaseID] = append(out[l.PurchaseID], l.Reference)
	}
	return out, nil
}

// getSharedLinks returns, for the given parent ids, the shared references linked
// through the given link table, grouped by parent id. Mirrors getLinks but joins
// shared_references (no user_id / color).
func (r *PostgresRepository) getSharedLinks(linkTable, parentCol string, parentIDs []uuid.UUID) (map[uuid.UUID][]SharedReference, error) {
	out := make(map[uuid.UUID][]SharedReference)
	if len(parentIDs) == 0 {
		return out, nil
	}
	rows, err := dbutils.NewStatement(r.conn).
		Select("l."+parentCol+" AS parent_id", "s.id", "s.kind", "s.name", "s.updated_at", "s.created_at").
		From(linkTable + " l").
		Join(sharedRefTable + " s ON s.id = l.reference_id").
		Where(sq.Eq{"l." + parentCol: parentIDs}).
		OrderBy("lower(s.name) asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	links, err := dbutils.ScanAllStruct[sharedRefLink](rows)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		out[l.ParentID] = append(out[l.ParentID], l.SharedReference)
	}
	return out, nil
}

// nullString maps an empty string to a SQL NULL so optional text columns stay
// NULL rather than being stored as empty strings.
func nullString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// optRefArg returns the id to ownership-check for a patched single-valued
// reference: the target id when it is being set to a concrete value, or nil when
// the field is omitted or explicitly cleared (both need no check).
func optRefArg(o utils.Optional[*uuid.UUID]) *uuid.UUID {
	if o.Present {
		return o.Value
	}
	return nil
}

// assertSharedRefsExist verifies that each provided single-valued shared
// reference exists in the global catalog and has the expected kind. Nil
// references are skipped. Unlike the former per-user check, there is no ownership:
// the catalog is application-wide.
func assertSharedRefsExist(tx *sql.Tx, brand, platform, broker *uuid.UUID) error {
	checks := []struct {
		id   *uuid.UUID
		kind string
	}{
		{brand, KindBrand},
		{platform, KindPlatform},
		{broker, KindBroker},
	}
	for _, c := range checks {
		if c.id == nil {
			continue
		}
		var exists bool
		if err := tx.QueryRow(
			`SELECT EXISTS(SELECT 1 FROM `+sharedRefTable+` WHERE id=$1 AND kind=$2)`,
			*c.id, c.kind,
		).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrReferenceNotOwned
		}
	}
	return nil
}

// assertUserRefExists verifies that a single-valued user-scoped reference (a
// category) exists, belongs to the user and has the expected kind. A nil id is
// skipped (clearing the reference). Mirrors assertSharedRefsExist for private refs.
func assertUserRefExists(tx *sql.Tx, userID uuid.UUID, id *uuid.UUID, kind string) error {
	if id == nil {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(
		`SELECT EXISTS(SELECT 1 FROM `+refTable+` WHERE id=$1 AND user_id=$2 AND kind=$3)`,
		*id, userID, kind,
	).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrReferenceNotOwned
	}
	return nil
}

// setLinks replaces the links for a purchase in the given link table. The
// INSERT ... SELECT guards ownership and kind, so foreign or wrong-kind ids are
// silently ignored rather than trusted. linkTable/kind are internal constants.
// setLinks replaces the category/tag links of a parent row (a purchase or a
// subscription) in the given link table. parentCol is the parent id column
// ("purchase_id" or "subscription_id"); only references owned by the user and of
// the given kind are linked.
func setLinks(tx *sql.Tx, linkTable, parentCol string, parentID, userID uuid.UUID, refIDs []uuid.UUID, kind string) error {
	if _, err := tx.Exec(`DELETE FROM `+linkTable+` WHERE `+parentCol+`=$1`, parentID); err != nil {
		return err
	}
	for _, rid := range refIDs {
		if _, err := tx.Exec(
			`INSERT INTO `+linkTable+` (`+parentCol+`, reference_id)
			 SELECT $1, id FROM purchase_references WHERE id=$2 AND user_id=$3 AND kind=$4
			 ON CONFLICT DO NOTHING`,
			parentID, rid, userID, kind,
		); err != nil {
			return err
		}
	}
	return nil
}

// setSharedLinks replaces the shared-reference links of a parent row (a purchase
// or a subscription) in the given link table. Mirrors setLinks but validates the
// ids against the global shared_references catalog (no ownership): only refs of
// the given kind are linked, foreign/wrong-kind ids are silently ignored.
func setSharedLinks(tx *sql.Tx, linkTable, parentCol string, parentID uuid.UUID, refIDs []uuid.UUID, kind string) error {
	if _, err := tx.Exec(`DELETE FROM `+linkTable+` WHERE `+parentCol+`=$1`, parentID); err != nil {
		return err
	}
	for _, rid := range refIDs {
		if _, err := tx.Exec(
			`INSERT INTO `+linkTable+` (`+parentCol+`, reference_id)
			 SELECT $1, id FROM `+sharedRefTable+` WHERE id=$2 AND kind=$3
			 ON CONFLICT DO NOTHING`,
			parentID, rid, kind,
		); err != nil {
			return err
		}
	}
	return nil
}

// setItems syncs the items of a purchase with the payload and returns their ids
// in input order, so adjustments can resolve their ItemIndex to an id. An input
// carrying the id of one of the purchase's items updates it in place (keeping its
// pictures and refunds); other inputs are inserted; items left out are deleted.
func setItems(tx *sql.Tx, purchaseID, userID uuid.UUID, items []PurchaseItemInput) ([]uuid.UUID, error) {
	existing := map[uuid.UUID]bool{}
	rows, err := tx.Query(`SELECT id FROM `+itemTable+` WHERE purchase_id=$1`, purchaseID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		existing[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	ids := make([]uuid.UUID, len(items))
	kept := map[uuid.UUID]bool{}
	for i, it := range items {
		if it.ID != nil && existing[*it.ID] && !kept[*it.ID] {
			ids[i] = *it.ID
		} else {
			ids[i] = uuid.New()
		}
		kept[ids[i]] = true
	}
	for id := range existing {
		if !kept[id] {
			if _, err := tx.Exec(`DELETE FROM `+itemTable+` WHERE id=$1`, id); err != nil {
				return nil, err
			}
		}
	}

	for i, it := range items {
		args := []any{
			ids[i], purchaseID, userID, it.Label, it.Quantity, it.UnitPriceCents, it.RetailUnitPriceCents, i,
			it.BrandID, it.Status, it.CashbackCents, it.CashbackStatus, it.DeliveryDate,
			it.ReturnDeadline, it.WarrantyUntil, it.ExpectedRefundAt, it.Link, it.Note,
		}
		if _, err := tx.Exec(
			`INSERT INTO `+itemTable+`
			 (id, purchase_id, user_id, label, quantity, unit_price_cents, retail_unit_price_cents, position,
			  brand_id, status, cashback_cents, cashback_status, delivery_date,
			  return_deadline, warranty_until, expected_refund_at, link, note)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
			 ON CONFLICT (id) DO UPDATE SET
			  label=EXCLUDED.label, quantity=EXCLUDED.quantity,
			  unit_price_cents=EXCLUDED.unit_price_cents, retail_unit_price_cents=EXCLUDED.retail_unit_price_cents,
			  position=EXCLUDED.position, brand_id=EXCLUDED.brand_id, status=EXCLUDED.status,
			  cashback_cents=EXCLUDED.cashback_cents, cashback_status=EXCLUDED.cashback_status,
			  delivery_date=EXCLUDED.delivery_date, return_deadline=EXCLUDED.return_deadline,
			  warranty_until=EXCLUDED.warranty_until, expected_refund_at=EXCLUDED.expected_refund_at,
			  link=EXCLUDED.link, note=EXCLUDED.note`,
			args...,
		); err != nil {
			return nil, err
		}
	}

	return ids, nil
}

// setAdjustments replaces all adjustments of a purchase. itemIDs maps a payload
// ItemIndex to the just-inserted item id; an out-of-range or nil index yields a
// purchase-level adjustment (item_id NULL). Deleting items already cascades to
// their adjustments, but we delete explicitly so purchase-level ones are cleared too.
func setAdjustments(tx *sql.Tx, purchaseID, userID uuid.UUID, adjustments []PurchaseAdjustmentInput, itemIDs []uuid.UUID) error {
	if _, err := tx.Exec(`DELETE FROM `+adjustmentTable+` WHERE purchase_id=$1`, purchaseID); err != nil {
		return err
	}
	for i, a := range adjustments {
		var itemID *uuid.UUID
		if a.ItemIndex != nil && *a.ItemIndex >= 0 && *a.ItemIndex < len(itemIDs) {
			itemID = &itemIDs[*a.ItemIndex]
		}
		if _, err := tx.Exec(
			`INSERT INTO `+adjustmentTable+`
			 (purchase_id, user_id, item_id, type, label, amount_cents, percent, tax_included, position)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			purchaseID, userID, itemID, a.Type, a.Label, a.AmountCents, a.Percent, a.TaxIncluded, i,
		); err != nil {
			return err
		}
	}
	return nil
}

// recomputeCachedTotals reloads a purchase's items and adjustments and refreshes
// the cached price_cents / retail_price_cents columns, keeping Stats/filters/sort
// working on plain indexed columns.
// implicitItem is the single item a purchase without articles keeps: named
// after the purchase and priced at the current goods total, so removing the
// last article does not change what the purchase cost.
func implicitItem(tx *sql.Tx, purchaseID uuid.UUID) ([]PurchaseItemInput, error) {
	var it PurchaseItemInput
	err := tx.QueryRow(
		`SELECT p.label,
		        COALESCE((SELECT SUM(quantity * unit_price_cents) FROM `+itemTable+` WHERE purchase_id = p.id), 0),
		        COALESCE((SELECT SUM(quantity * retail_unit_price_cents) FROM `+itemTable+` WHERE purchase_id = p.id), 0)
		 FROM `+table+` p WHERE p.id = $1`, purchaseID).Scan(&it.Label, &it.UnitPriceCents, &it.RetailUnitPriceCents)
	it.Quantity = 1
	return []PurchaseItemInput{it}, err
}

// setImplicitItem collapses the purchase to its single implicit item (Items: [])
// or reprices it (PriceCents / RetailPriceCents). Repriced without Items, a
// purchase that already has a single item keeps it — and its id, so resales, cashback and status stay
// attached; only its prices change.
func setImplicitItem(tx *sql.Tx, purchaseID, userID uuid.UUID, patch PurchasePatch) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	rows, err := tx.Query(`SELECT id FROM `+itemTable+` WHERE purchase_id=$1`, purchaseID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var iid uuid.UUID
		if err := rows.Scan(&iid); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, iid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) > 1 && !patch.Items.Present {
		return nil, ErrPriceWithItems
	}
	if len(ids) == 1 && !patch.Items.Present {
		if patch.PriceCents.Present {
			if _, err := tx.Exec(`UPDATE `+itemTable+` SET quantity=1, unit_price_cents=$2,
				retail_unit_price_cents = retail_unit_price_cents * quantity WHERE id=$1`, ids[0], patch.PriceCents.Value); err != nil {
				return nil, err
			}
		}
		if patch.RetailPriceCents.Present {
			if _, err := tx.Exec(`UPDATE `+itemTable+` SET retail_unit_price_cents=$2 WHERE id=$1`, ids[0], patch.RetailPriceCents.Value); err != nil {
				return nil, err
			}
		}
		return ids, nil
	}
	items, err := implicitItem(tx, purchaseID)
	if err != nil {
		return nil, err
	}
	if patch.PriceCents.Present {
		items[0].UnitPriceCents = patch.PriceCents.Value
	}
	if patch.RetailPriceCents.Present {
		items[0].RetailUnitPriceCents = patch.RetailPriceCents.Value
	}
	return setItems(tx, purchaseID, userID, items)
}

// requireImplicit rejects a breakdown change sent without items on a purchase
// with several articles.
func requireImplicit(tx *sql.Tx, purchaseID uuid.UUID) error {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM `+itemTable+` WHERE purchase_id=$1`, purchaseID).Scan(&n); err != nil {
		return err
	}
	if n > 1 {
		return ErrPriceWithItems
	}
	return nil
}

func recomputeCachedTotals(tx *sql.Tx, purchaseID uuid.UUID) error {
	itemRows, err := tx.Query(
		`SELECT id, quantity, unit_price_cents, retail_unit_price_cents
		 FROM `+itemTable+` WHERE purchase_id=$1`, purchaseID)
	if err != nil {
		return err
	}
	var items []PurchaseItem
	for itemRows.Next() {
		var it PurchaseItem
		if err := itemRows.Scan(&it.ID, &it.Quantity, &it.UnitPriceCents, &it.RetailUnitPriceCents); err != nil {
			itemRows.Close()
			return err
		}
		items = append(items, it)
	}
	itemRows.Close()
	if err := itemRows.Err(); err != nil {
		return err
	}

	adjRows, err := tx.Query(
		`SELECT item_id, type, amount_cents, percent, tax_included
		 FROM `+adjustmentTable+` WHERE purchase_id=$1`, purchaseID)
	if err != nil {
		return err
	}
	var adjustments []PurchaseAdjustment
	for adjRows.Next() {
		var a PurchaseAdjustment
		if err := adjRows.Scan(&a.ItemID, &a.Type, &a.AmountCents, &a.Percent, &a.TaxIncluded); err != nil {
			adjRows.Close()
			return err
		}
		adjustments = append(adjustments, a)
	}
	adjRows.Close()
	if err := adjRows.Err(); err != nil {
		return err
	}

	price, retail := computeTotals(items, adjustments)
	if _, err = tx.Exec(
		`UPDATE `+table+` SET price_cents=$1, retail_price_cents=$2 WHERE id=$3`,
		price, retail, purchaseID); err != nil {
		return err
	}
	return syncItemCashback(tx, purchaseID)
}

// syncItemCashback makes the purchase cashback the sum of its items' cashbacks
// when at least one item has its own (items without one count for 0). With no
// per-item cashback, the purchase-level amount is left as entered.
func syncItemCashback(tx *sql.Tx, purchaseID uuid.UUID) error {
	_, err := tx.Exec(
		`UPDATE `+table+` p SET cashback_cents = s.total
		 FROM (SELECT SUM(cashback_cents) AS total FROM `+itemTable+`
		       WHERE purchase_id = $1 AND cashback_cents IS NOT NULL HAVING COUNT(*) > 0) s
		 WHERE p.id = $1`, purchaseID)
	return err
}
