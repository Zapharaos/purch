package purchases

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

const (
	table             = "purchases"
	refTable          = "purchase_references"
	categoryLinkTable = "purchase_category_links"
	tagLinkTable      = "purchase_tag_links"
	attachmentTable   = "purchase_attachments"
)

var attachmentFields = []string{
	"id", "purchase_id", "user_id", "type", "file_name", "storage_key",
	"mime_type", "size_bytes", "created_at",
}

// purchaseFields lists every persisted column, in the order used for both SELECT
// and INSERT. Derived columns (deleted_at) and computed fields are excluded.
var purchaseFields = []string{
	"id", "user_id", "label", "brand_id", "platform_id", "broker_id", "currency",
	"price_cents", "retail_price_cents", "cashback_cents", "refunded_cents",
	"status", "purchased_at", "expected_refund_at", "refunded_at",
	"order_number", "link", "payment_method", "note", "updated_at", "created_at",
}

var refFields = []string{"id", "user_id", "kind", "name", "color", "updated_at", "created_at"}

// refLink is the scan target used when loading category/tag links joined with
// their reference rows.
type refLink struct {
	PurchaseID uuid.UUID `db:"purchase_id"`
	Reference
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

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := assertRefsOwned(tx, userID, input.BrandID, input.PlatformID, input.BrokerID); err != nil {
		return uuid.Nil, err
	}

	if _, err := dbutils.NewTransactionStatement(tx).
		Insert(table).
		Columns(purchaseFields...).
		Values(id, userID, input.Label, input.BrandID, input.PlatformID, input.BrokerID,
			input.Currency, input.PriceCents, input.RetailPriceCents, input.CashbackCents, input.RefundedCents,
			input.Status, input.PurchasedAt, input.ExpectedRefundAt, input.RefundedAt,
			input.OrderNumber, input.Link, input.PaymentMethod, input.Note, now, now).
		Exec(); err != nil {
		return uuid.Nil, err
	}

	if err := setLinks(tx, categoryLinkTable, id, userID, input.CategoryIDs, KindCategory); err != nil {
		return uuid.Nil, err
	}
	if err := setLinks(tx, tagLinkTable, id, userID, input.TagIDs, KindTag); err != nil {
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
		Select(purchaseFields...).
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
		Select(purchaseFields...).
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

// Patch applies a partial update (and optional link replacement) in a transaction.
func (r *PostgresRepository) Patch(userID, id uuid.UUID, patch PurchasePatch) error {
	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	// Only verify ownership for references being set to a concrete id; clearing
	// (explicit null) or omitting them needs no check.
	if err := assertRefsOwned(tx, userID,
		optRefArg(patch.BrandID), optRefArg(patch.PlatformID), optRefArg(patch.BrokerID)); err != nil {
		return err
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
	if patch.Currency.Present {
		ub = ub.Set("currency", patch.Currency.Value)
	}
	if patch.PriceCents.Present {
		ub = ub.Set("price_cents", patch.PriceCents.Value)
	}
	if patch.RetailPriceCents.Present {
		ub = ub.Set("retail_price_cents", patch.RetailPriceCents.Value)
	}
	if patch.CashbackCents.Present {
		ub = ub.Set("cashback_cents", patch.CashbackCents.Value)
	}
	if patch.RefundedCents.Present {
		ub = ub.Set("refunded_cents", patch.RefundedCents.Value)
	}
	if patch.Status.Present {
		ub = ub.Set("status", patch.Status.Value)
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
	if patch.OrderNumber.Present {
		ub = ub.Set("order_number", patch.OrderNumber.Value)
	}
	if patch.Link.Present {
		ub = ub.Set("link", patch.Link.Value)
	}
	if patch.PaymentMethod.Present {
		ub = ub.Set("payment_method", patch.PaymentMethod.Value)
	}
	if patch.Note.Present {
		ub = ub.Set("note", patch.Note.Value)
	}

	// Convenience: moving to "refunded" without an explicit timestamp stamps now.
	if patch.Status.Present && patch.Status.Value == StatusRefunded && !patch.RefundedAt.Present {
		ub = ub.Set("refunded_at", utils.GetNowTZ())
	}

	// Always bump updated_at; this also guarantees the UPDATE has a SET clause
	// even when only links change, so RowsAffected reflects existence.
	ub = ub.Set("updated_at", utils.GetNowTZ())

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

	if patch.CategoryIDs.Present {
		if err := setLinks(tx, categoryLinkTable, id, userID, patch.CategoryIDs.Value, KindCategory); err != nil {
			return err
		}
	}
	if patch.TagIDs.Present {
		if err := setLinks(tx, tagLinkTable, id, userID, patch.TagIDs.Value, KindTag); err != nil {
			return err
		}
	}

	return tx.Commit()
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

// Stats returns aggregated financial totals over the filtered set.
func (r *PostgresRepository) Stats(userID uuid.UUID, filter ListFilter) (Stats, error) {
	conds := filter.conditions(userID)
	rows, err := dbutils.NewStatement(r.conn).
		Select(
			"count(*)",
			"COALESCE(SUM(price_cents), 0)",
			"COALESCE(SUM(retail_price_cents), 0)",
			"COALESCE(SUM(cashback_cents), 0)",
			"COALESCE(SUM(refunded_cents), 0)",
		).
		From(table).
		Where(conds).
		Query()
	if err != nil {
		return Stats{}, err
	}
	defer rows.Close()

	var s Stats
	if rows.Next() {
		if err := rows.Scan(&s.Count, &s.TotalSpentCents, &s.TotalRetailCents,
			&s.TotalCashbackCents, &s.TotalRefundedCents); err != nil {
			return Stats{}, err
		}
	}
	s.NetCostCents = s.TotalSpentCents - s.TotalCashbackCents - s.TotalRefundedCents
	s.MarginCents = s.TotalRetailCents - s.NetCostCents
	return s, nil
}

// --- References --------------------------------------------------------------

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

// --- Attachments -------------------------------------------------------------

// CreateAttachment inserts the metadata row only when the parent purchase is
// owned by att.UserID and not soft-deleted (enforced by the INSERT ... SELECT).
func (r *PostgresRepository) CreateAttachment(att Attachment) error {
	result, err := r.conn.Exec(
		`INSERT INTO `+attachmentTable+`
		 (id, purchase_id, user_id, type, file_name, storage_key, mime_type, size_bytes)
		 SELECT $1, $2, $3, $4, $5, $6, $7, $8
		 WHERE EXISTS (
		     SELECT 1 FROM `+table+`
		     WHERE id = $2 AND user_id = $3 AND deleted_at IS NULL
		 )`,
		att.ID, att.PurchaseID, att.UserID, att.Type, att.FileName,
		att.StorageKey, att.MimeType, att.SizeBytes,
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

// --- Helpers -----------------------------------------------------------------

// attachRelations fills the computed fields of each purchase and loads its linked
// categories and tags in two batched queries (avoids N+1).
func (r *PostgresRepository) attachRelations(list []Purchase) ([]PurchaseWithRelations, error) {
	result := make([]PurchaseWithRelations, len(list))
	ids := make([]uuid.UUID, len(list))
	for i := range list {
		list[i].fillComputed()
		result[i] = PurchaseWithRelations{
			Purchase:   list[i],
			Categories: []Reference{},
			Tags:       []Reference{},
		}
		ids[i] = list[i].ID
	}
	if len(ids) == 0 {
		return result, nil
	}

	cats, err := r.getLinks(categoryLinkTable, ids)
	if err != nil {
		return nil, err
	}
	tags, err := r.getLinks(tagLinkTable, ids)
	if err != nil {
		return nil, err
	}

	for i := range result {
		if c, ok := cats[result[i].ID]; ok {
			result[i].Categories = c
		}
		if t, ok := tags[result[i].ID]; ok {
			result[i].Tags = t
		}
	}
	return result, nil
}

// getLinks returns, for the given purchase ids, the references linked through the
// given link table, grouped by purchase id.
func (r *PostgresRepository) getLinks(linkTable string, purchaseIDs []uuid.UUID) (map[uuid.UUID][]Reference, error) {
	out := make(map[uuid.UUID][]Reference)
	if len(purchaseIDs) == 0 {
		return out, nil
	}
	rows, err := dbutils.NewStatement(r.conn).
		Select("l.purchase_id", "r.id", "r.user_id", "r.kind", "r.name", "r.color", "r.updated_at", "r.created_at").
		From(linkTable + " l").
		Join(refTable + " r ON r.id = l.reference_id").
		Where(sq.Eq{"l.purchase_id": purchaseIDs}).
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

// assertRefsOwned verifies that each provided single-valued reference exists,
// belongs to the user and has the expected kind. Nil references are skipped.
func assertRefsOwned(tx *sql.Tx, userID uuid.UUID, brand, platform, broker *uuid.UUID) error {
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
			`SELECT EXISTS(SELECT 1 FROM purchase_references WHERE id=$1 AND user_id=$2 AND kind=$3)`,
			*c.id, userID, c.kind,
		).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrReferenceNotOwned
		}
	}
	return nil
}

// setLinks replaces the links for a purchase in the given link table. The
// INSERT ... SELECT guards ownership and kind, so foreign or wrong-kind ids are
// silently ignored rather than trusted. linkTable/kind are internal constants.
func setLinks(tx *sql.Tx, linkTable string, purchaseID, userID uuid.UUID, refIDs []uuid.UUID, kind string) error {
	if _, err := tx.Exec(`DELETE FROM `+linkTable+` WHERE purchase_id=$1`, purchaseID); err != nil {
		return err
	}
	for _, rid := range refIDs {
		if _, err := tx.Exec(
			`INSERT INTO `+linkTable+` (purchase_id, reference_id)
			 SELECT $1, id FROM purchase_references WHERE id=$2 AND user_id=$3 AND kind=$4
			 ON CONFLICT DO NOTHING`,
			purchaseID, rid, userID, kind,
		); err != nil {
			return err
		}
	}
	return nil
}
