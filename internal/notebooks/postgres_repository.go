package notebooks

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const (
	notebookTable = "notebooks"
	sectionTable  = "notebook_sections"
	entryTable    = "notebook_entries"
	purchaseTable = "purchases"
	itemTable     = "purchase_items"
	subTable      = "purchase_subscriptions"

	notebookColumns = `id, user_id, name, description, color, icon, budget_cents, currency, archived_at, image_storage_key, image_mime_type, (image_storage_key <> '') AS has_image, updated_at, created_at`
	sectionColumns  = `id, notebook_id, name, color, position, created_at`
	entryColumns    = `e.id, e.notebook_id, e.purchase_id, e.subscription_id, e.item_id, e.section_id, e.include_charges, e.note, e.status, e.position, e.created_at`

	pgUniqueViolation = "23505"
)

// PostgresRepository implements Repository against PostgreSQL.
type PostgresRepository struct {
	conn *sqlx.DB
}

// NewPostgresRepository returns a new PostgresRepository.
func NewPostgresRepository(db *sqlx.DB) Repository {
	return &PostgresRepository{conn: db}
}

// querier is satisfied by both *sqlx.DB and *sql.Tx.
type querier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == pgUniqueViolation
}

// affected maps "no row touched" to notFound.
func affected(res sql.Result, err error, notFound error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound
	}
	return nil
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// requireNotebook checks the notebook exists and belongs to the user.
func requireNotebook(q querier, userID, notebookID uuid.UUID) error {
	var one int
	err := q.QueryRow(`SELECT 1 FROM `+notebookTable+` WHERE id = $1 AND user_id = $2`, notebookID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// requireSection checks the section belongs to the notebook (nil = no section).
func requireSection(q querier, notebookID uuid.UUID, sectionID *uuid.UUID) error {
	if sectionID == nil {
		return nil
	}
	var one int
	err := q.QueryRow(`SELECT 1 FROM `+sectionTable+` WHERE id = $1 AND notebook_id = $2`, *sectionID, notebookID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSectionNotFound
	}
	return err
}

func archivedAt(archived bool) *time.Time {
	if !archived {
		return nil
	}
	now := utils.GetNowTZ()
	return &now
}

// ── Notebooks ─────────────────────────────────────────────────────────────────

func (r *PostgresRepository) List(userID uuid.UUID) ([]Notebook, error) {
	rows, err := r.conn.Query(`SELECT `+notebookColumns+` FROM `+notebookTable+`
		WHERE user_id = $1 ORDER BY archived_at IS NOT NULL, LOWER(name)`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Notebook](rows)
}

func (r *PostgresRepository) Get(userID, id uuid.UUID) (Notebook, bool, error) {
	rows, err := r.conn.Query(`SELECT `+notebookColumns+` FROM `+notebookTable+` WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return Notebook{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[Notebook](rows)
}

func (r *PostgresRepository) Create(userID uuid.UUID, in Input) (uuid.UUID, error) {
	id := uuid.New()
	now := utils.GetNowTZ()
	_, err := r.conn.Exec(`INSERT INTO `+notebookTable+`
		(id, user_id, name, description, color, icon, budget_cents, currency, archived_at, updated_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)`,
		id, userID, in.Name, in.Description, in.Color, in.Icon, in.BudgetCents, in.Currency, archivedAt(in.Archived), now)
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *PostgresRepository) Update(userID, id uuid.UUID, in Input) error {
	// Archiving keeps the original timestamp; un-archiving clears it.
	res, err := r.conn.Exec(`UPDATE `+notebookTable+` SET
		name = $3, description = $4, color = $5, icon = $6, budget_cents = $7, currency = $8,
		archived_at = CASE WHEN $9::boolean THEN COALESCE(archived_at, $10) ELSE NULL END,
		updated_at = $10
		WHERE id = $1 AND user_id = $2`,
		id, userID, in.Name, in.Description, in.Color, in.Icon, in.BudgetCents, in.Currency, in.Archived, utils.GetNowTZ())
	return affected(res, err, ErrNotFound)
}

func (r *PostgresRepository) SetImage(userID, id uuid.UUID, key, mimeType string) (string, error) {
	var prev string
	err := r.conn.Get(&prev, `UPDATE `+notebookTable+` n SET image_storage_key = $3, image_mime_type = $4, updated_at = NOW()
		FROM `+notebookTable+` old WHERE n.id = $1 AND n.user_id = $2 AND old.id = n.id RETURNING old.image_storage_key`, id, userID, key, mimeType)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return prev, err
}

func (r *PostgresRepository) Delete(userID, id uuid.UUID) error {
	res, err := r.conn.Exec(`DELETE FROM `+notebookTable+` WHERE id = $1 AND user_id = $2`, id, userID)
	return affected(res, err, ErrNotFound)
}

func (r *PostgresRepository) touch(q interface {
	Exec(query string, args ...any) (sql.Result, error)
}, notebookID uuid.UUID) error {
	_, err := q.Exec(`UPDATE `+notebookTable+` SET updated_at = $2 WHERE id = $1`, notebookID, utils.GetNowTZ())
	return err
}

// ── Sections ──────────────────────────────────────────────────────────────────

func (r *PostgresRepository) ListSections(userID, notebookID uuid.UUID) ([]Section, error) {
	rows, err := r.conn.Query(`SELECT s.id, s.notebook_id, s.name, s.color, s.position, s.created_at
		FROM `+sectionTable+` s JOIN `+notebookTable+` n ON n.id = s.notebook_id
		WHERE s.notebook_id = $1 AND n.user_id = $2
		ORDER BY s.position, s.created_at`, notebookID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Section](rows)
}

func (r *PostgresRepository) CreateSection(userID, notebookID uuid.UUID, in SectionInput) (uuid.UUID, error) {
	if err := requireNotebook(r.conn, userID, notebookID); err != nil {
		return uuid.Nil, err
	}
	id := uuid.New()
	_, err := r.conn.Exec(`INSERT INTO `+sectionTable+` (`+sectionColumns+`)
		VALUES ($1, $2, $3, $4,
			(SELECT COALESCE(MAX(position) + 1, 0) FROM `+sectionTable+` WHERE notebook_id = $2), $5)`,
		id, notebookID, in.Name, in.Color, utils.GetNowTZ())
	if isUniqueViolation(err) {
		return uuid.Nil, ErrSectionNameTaken
	}
	if err != nil {
		return uuid.Nil, err
	}
	return id, r.touch(r.conn, notebookID)
}

func (r *PostgresRepository) UpdateSection(userID, notebookID, sectionID uuid.UUID, in SectionInput) error {
	if err := requireNotebook(r.conn, userID, notebookID); err != nil {
		return err
	}
	res, err := r.conn.Exec(`UPDATE `+sectionTable+` SET name = $3, color = $4 WHERE id = $1 AND notebook_id = $2`,
		sectionID, notebookID, in.Name, in.Color)
	if isUniqueViolation(err) {
		return ErrSectionNameTaken
	}
	if err := affected(res, err, ErrSectionNotFound); err != nil {
		return err
	}
	return r.touch(r.conn, notebookID)
}

func (r *PostgresRepository) DeleteSection(userID, notebookID, sectionID uuid.UUID) error {
	if err := requireNotebook(r.conn, userID, notebookID); err != nil {
		return err
	}
	// Entries of the section stay in the notebook, unsectioned (ON DELETE SET NULL).
	res, err := r.conn.Exec(`DELETE FROM `+sectionTable+` WHERE id = $1 AND notebook_id = $2`, sectionID, notebookID)
	if err := affected(res, err, ErrSectionNotFound); err != nil {
		return err
	}
	return r.touch(r.conn, notebookID)
}

func (r *PostgresRepository) ReorderSections(userID, notebookID uuid.UUID, sectionIDs []uuid.UUID) error {
	tx, err := r.conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := requireNotebook(tx, userID, notebookID); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM `+sectionTable+` WHERE notebook_id = $1`, notebookID).Scan(&count); err != nil {
		return err
	}
	seen := make(map[uuid.UUID]struct{}, len(sectionIDs))
	for _, id := range sectionIDs {
		seen[id] = struct{}{}
	}
	if len(seen) != len(sectionIDs) || len(sectionIDs) != count {
		return ErrSectionOrder
	}
	for i, id := range sectionIDs {
		res, err := tx.Exec(`UPDATE `+sectionTable+` SET position = $3 WHERE id = $1 AND notebook_id = $2`, id, notebookID, i)
		if err := affected(res, err, ErrSectionOrder); err != nil {
			return err
		}
	}
	if err := r.touch(tx, notebookID); err != nil {
		return err
	}
	return tx.Commit()
}

// ── Entries ───────────────────────────────────────────────────────────────────

func (r *PostgresRepository) ListEntries(userID uuid.UUID, notebookIDs []uuid.UUID) ([]Entry, error) {
	if len(notebookIDs) == 0 {
		return []Entry{}, nil
	}
	rows, err := r.conn.Query(`SELECT `+entryColumns+`
		FROM `+entryTable+` e JOIN `+notebookTable+` n ON n.id = e.notebook_id
		WHERE n.user_id = $1 AND e.notebook_id = ANY($2::uuid[])
		ORDER BY e.position, e.created_at`, userID, pq.Array(uuidStrings(notebookIDs)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Entry](rows)
}

func (r *PostgresRepository) AddEntries(userID, notebookID uuid.UUID, in EntryInput) ([]uuid.UUID, error) {
	tx, err := r.conn.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := requireNotebook(tx, userID, notebookID); err != nil {
		return nil, err
	}
	if in.SubscriptionID != nil && *in.SubscriptionID != uuid.Nil {
		id, err := r.addSubscriptionEntry(tx, userID, notebookID, in)
		if err != nil {
			return nil, err
		}
		return []uuid.UUID{id}, tx.Commit()
	}
	var one int
	err = tx.QueryRow(`SELECT 1 FROM `+purchaseTable+` WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`,
		in.PurchaseID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPurchaseNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := requireSection(tx, notebookID, in.SectionID); err != nil {
		return nil, err
	}

	// How the purchase is already filed in this notebook.
	rows, err := tx.Query(`SELECT item_id FROM `+entryTable+` WHERE notebook_id = $1 AND purchase_id = $2`,
		notebookID, in.PurchaseID)
	if err != nil {
		return nil, err
	}
	var hasWhole bool
	filedItems := map[uuid.UUID]bool{}
	for rows.Next() {
		var itemID *uuid.UUID
		if err := rows.Scan(&itemID); err != nil {
			rows.Close()
			return nil, err
		}
		if itemID == nil {
			hasWhole = true
		} else {
			filedItems[*itemID] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Filing the purchase whole and item by item would count it twice.
	if hasWhole || (len(in.ItemIDs) == 0 && len(filedItems) > 0) {
		return nil, ErrEntryConflict
	}

	itemIDs := []*uuid.UUID{nil}
	if len(in.ItemIDs) > 0 {
		itemIDs = make([]*uuid.UUID, 0, len(in.ItemIDs))
		seen := map[uuid.UUID]bool{}
		for i := range in.ItemIDs {
			id := in.ItemIDs[i]
			if seen[id] {
				continue
			}
			seen[id] = true
			if filedItems[id] {
				return nil, ErrEntryConflict
			}
			err := tx.QueryRow(`SELECT 1 FROM `+itemTable+` WHERE id = $1 AND purchase_id = $2`, id, in.PurchaseID).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrItemInvalid
			}
			if err != nil {
				return nil, err
			}
			itemIDs = append(itemIDs, &id)
		}
	}

	var position int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position) + 1, 0) FROM `+entryTable+` WHERE notebook_id = $1`,
		notebookID).Scan(&position); err != nil {
		return nil, err
	}
	status := in.Status
	if status == "" {
		status = StatusInUse
	}
	ids := make([]uuid.UUID, 0, len(itemIDs))
	now := utils.GetNowTZ()
	for i, itemID := range itemIDs {
		id := uuid.New()
		_, err := tx.Exec(`INSERT INTO `+entryTable+`
			(id, notebook_id, purchase_id, item_id, section_id, note, status, position, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, notebookID, in.PurchaseID, itemID, in.SectionID, in.Note, status, position+i, now)
		if isUniqueViolation(err) {
			return nil, ErrEntryConflict
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := r.touch(tx, notebookID); err != nil {
		return nil, err
	}
	return ids, tx.Commit()
}

// addSubscriptionEntry files a subscription of the user in the notebook (inside tx).
func (r *PostgresRepository) addSubscriptionEntry(tx *sql.Tx, userID, notebookID uuid.UUID, in EntryInput) (uuid.UUID, error) {
	var one int
	err := tx.QueryRow(`SELECT 1 FROM `+subTable+` WHERE id = $1 AND user_id = $2`, *in.SubscriptionID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrSubscriptionNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	if err := requireSection(tx, notebookID, in.SectionID); err != nil {
		return uuid.Nil, err
	}
	status := in.Status
	if status == "" {
		status = StatusInUse
	}
	id := uuid.New()
	_, err = tx.Exec(`INSERT INTO `+entryTable+`
		(id, notebook_id, subscription_id, section_id, note, status, position, created_at, include_charges)
		VALUES ($1, $2, $3, $4, $5, $6,
			(SELECT COALESCE(MAX(position) + 1, 0) FROM `+entryTable+` WHERE notebook_id = $2), $7, $8)`,
		id, notebookID, *in.SubscriptionID, in.SectionID, in.Note, status, utils.GetNowTZ(), in.IncludeCharges)
	if isUniqueViolation(err) {
		return uuid.Nil, ErrEntryConflict
	}
	if err != nil {
		return uuid.Nil, err
	}
	return id, r.touch(tx, notebookID)
}

func (r *PostgresRepository) UpdateEntry(userID, notebookID, entryID uuid.UUID, patch EntryPatch) error {
	if err := requireNotebook(r.conn, userID, notebookID); err != nil {
		return err
	}
	if patch.SectionID.Present {
		if err := requireSection(r.conn, notebookID, patch.SectionID.Value); err != nil {
			return err
		}
	}
	res, err := r.conn.Exec(`UPDATE `+entryTable+` SET
		section_id = CASE WHEN $3::boolean THEN $4::uuid ELSE section_id END,
		note       = CASE WHEN $5::boolean THEN $6 ELSE note END,
		status     = CASE WHEN $7::boolean THEN $8 ELSE status END,
		include_charges = CASE WHEN $9::boolean AND subscription_id IS NOT NULL THEN $10 ELSE include_charges END
		WHERE id = $1 AND notebook_id = $2`,
		entryID, notebookID, patch.SectionID.Present, patch.SectionID.Value, patch.Note.Present, patch.Note.Value,
		patch.Status.Present, patch.Status.Value, patch.IncludeCharges.Present, patch.IncludeCharges.Value)
	if err := affected(res, err, ErrEntryNotFound); err != nil {
		return err
	}
	return r.touch(r.conn, notebookID)
}

func (r *PostgresRepository) SplitEntry(userID, notebookID, entryID uuid.UUID) error {
	tx, err := r.conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := requireNotebook(tx, userID, notebookID); err != nil {
		return err
	}
	var (
		purchaseID, itemID *uuid.UUID
		sectionID          *uuid.UUID
		note, status       string
		position           int
	)
	err = tx.QueryRow(`SELECT purchase_id, item_id, section_id, note, status, position
		FROM `+entryTable+` WHERE id = $1 AND notebook_id = $2 FOR UPDATE`, entryID, notebookID).
		Scan(&purchaseID, &itemID, &sectionID, &note, &status, &position)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrEntryNotFound
	}
	if err != nil {
		return err
	}
	if purchaseID == nil || itemID != nil {
		return ErrTargetInvalid
	}

	rows, err := tx.Query(`SELECT id FROM `+itemTable+` WHERE purchase_id = $1 ORDER BY position, id`, *purchaseID)
	if err != nil {
		return err
	}
	var items []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		items = append(items, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(items) == 0 {
		return ErrTargetInvalid
	}

	if _, err := tx.Exec(`DELETE FROM `+entryTable+` WHERE id = $1`, entryID); err != nil {
		return err
	}
	// Make room right after the entry so the items stay where the purchase was.
	if _, err := tx.Exec(`UPDATE `+entryTable+` SET position = position + $3
		WHERE notebook_id = $1 AND position > $2`, notebookID, position, len(items)-1); err != nil {
		return err
	}
	now := utils.GetNowTZ()
	for i, item := range items {
		if _, err := tx.Exec(`INSERT INTO `+entryTable+`
			(id, notebook_id, purchase_id, item_id, section_id, note, status, position, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			uuid.New(), notebookID, *purchaseID, item, sectionID, note, status, position+i, now); err != nil {
			return err
		}
	}
	if err := r.touch(tx, notebookID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) DeleteEntry(userID, notebookID, entryID uuid.UUID) error {
	if err := requireNotebook(r.conn, userID, notebookID); err != nil {
		return err
	}
	res, err := r.conn.Exec(`DELETE FROM `+entryTable+` WHERE id = $1 AND notebook_id = $2`, entryID, notebookID)
	if err := affected(res, err, ErrEntryNotFound); err != nil {
		return err
	}
	return r.touch(r.conn, notebookID)
}

func (r *PostgresRepository) PurchaseEntries(userID, purchaseID uuid.UUID) ([]PurchaseEntry, error) {
	rows, err := r.conn.Query(`SELECT `+entryColumns+`,
			n.name AS notebook_name, n.color AS notebook_color, COALESCE(s.name, '') AS section_name
		FROM `+entryTable+` e
		JOIN `+notebookTable+` n ON n.id = e.notebook_id
		LEFT JOIN `+sectionTable+` s ON s.id = e.section_id
		WHERE n.user_id = $1 AND e.purchase_id = $2
		ORDER BY LOWER(n.name), e.position`, userID, purchaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[PurchaseEntry](rows)
}

func (r *PostgresRepository) SubscriptionEntries(userID, subscriptionID uuid.UUID) ([]PurchaseEntry, error) {
	rows, err := r.conn.Query(`SELECT `+entryColumns+`,
			n.name AS notebook_name, n.color AS notebook_color, COALESCE(s.name, '') AS section_name
		FROM `+entryTable+` e
		JOIN `+notebookTable+` n ON n.id = e.notebook_id
		LEFT JOIN `+sectionTable+` s ON s.id = e.section_id
		WHERE n.user_id = $1 AND e.subscription_id = $2
		ORDER BY LOWER(n.name), e.position`, userID, subscriptionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[PurchaseEntry](rows)
}

func (r *PostgresRepository) BaseAmounts(userID uuid.UUID, purchaseIDs []uuid.UUID) (map[uuid.UUID]BaseAmounts, error) {
	out := make(map[uuid.UUID]BaseAmounts, len(purchaseIDs))
	if len(purchaseIDs) == 0 {
		return out, nil
	}
	rows, err := r.conn.Query(`SELECT id, COALESCE(base_currency, ''), price_base_cents, retail_base_cents, cashback_base_cents,
			refunded_base_cents, resale_proceeds_base_cents
		FROM `+purchaseTable+` WHERE user_id = $1 AND id = ANY($2::uuid[])`,
		userID, pq.Array(uuidStrings(purchaseIDs)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var b BaseAmounts
		if err := rows.Scan(&id, &b.BaseCurrency, &b.PriceBaseCents, &b.RetailBaseCents, &b.CashbackBaseCents,
			&b.RefundedBaseCents, &b.ResaleBaseCents); err != nil {
			return nil, err
		}
		out[id] = b
	}
	return out, rows.Err()
}

// ItemImages returns, per item of the user's purchases, its oldest image attachment.
func (r *PostgresRepository) ItemImages(userID uuid.UUID, purchaseIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	out := map[uuid.UUID]uuid.UUID{}
	if len(purchaseIDs) == 0 {
		return out, nil
	}
	// Keyed by item id for item pictures, by purchase id for the purchase's own
	// pictures (type image, no item).
	rows, err := r.conn.Query(`SELECT DISTINCT ON (COALESCE(a.item_id, a.purchase_id))
			COALESCE(a.item_id, a.purchase_id), a.id
		FROM purchase_attachments a
		WHERE a.purchase_id = ANY($1::uuid[]) AND a.mime_type LIKE 'image/%'
			AND (a.item_id IS NOT NULL OR a.type = 'image')
		ORDER BY COALESCE(a.item_id, a.purchase_id), a.created_at, a.id`, pq.Array(uuidStrings(purchaseIDs)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var itemID, id uuid.UUID
		if err := rows.Scan(&itemID, &id); err != nil {
			return nil, err
		}
		out[itemID] = id
	}
	return out, rows.Err()
}
