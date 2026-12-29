package wishlists

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const (
	wishlistColumns = `w.id, w.user_id, w.name, w.description, w.visibility, w.share_token, w.theme_color,
		w.budget_cents, w.currency, w.event_date, w.archived_at, w.show_reservations,
		(w.cover_key IS NOT NULL) AS has_cover, w.updated_at, w.created_at,
		(SELECT COUNT(*) FROM wishlist_items i WHERE i.wishlist_id = w.id) AS item_count`
	sectionColumns = `s.id, s.wishlist_id, s.title, s.description, (s.image_key IS NOT NULL) AS has_image, s.position, s.created_at`
	itemColumns    = `i.id, i.wishlist_id, i.section_id, i.label, i.link, i.link_title, i.link_site, i.note,
		i.price_cents, i.currency, i.priority, i.quantity, i.group_gift, i.tags, (i.image_key IS NOT NULL) AS has_image,
		i.position, i.purchased_at, i.purchase_id, i.created_at`
)

// PostgresRepository implements Repository against PostgreSQL.
type PostgresRepository struct {
	conn *sqlx.DB
}

// NewPostgresRepository returns a new PostgresRepository.
func NewPostgresRepository(db *sqlx.DB) Repository {
	return &PostgresRepository{conn: db}
}

type querier interface {
	QueryRow(query string, args ...any) *sql.Row
}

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

// requireWishlist checks the wishlist exists and belongs to the user.
func requireWishlist(q querier, userID, wishlistID uuid.UUID) error {
	var one int
	err := q.QueryRow(`SELECT 1 FROM wishlists WHERE id = $1 AND user_id = $2`, wishlistID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// requireSection checks the section belongs to the wishlist (nil = no section).
func requireSection(q querier, wishlistID uuid.UUID, sectionID *uuid.UUID) error {
	if sectionID == nil {
		return nil
	}
	var one int
	err := q.QueryRow(`SELECT 1 FROM wishlist_sections WHERE id = $1 AND wishlist_id = $2`, *sectionID, wishlistID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSectionNotFound
	}
	return err
}

func archivedAt(archived bool) any {
	if !archived {
		return nil
	}
	return utils.GetNowTZ()
}

func withDerived(ws []Wishlist) []Wishlist {
	now := utils.GetNowTZ()
	for i := range ws {
		ws[i].Ended = IsEnded(ws[i].ArchivedAt, ws[i].EventDate, now)
	}
	return ws
}

func itemsWithDomain(items []Item) []Item {
	for i := range items {
		items[i].LinkDomain = LinkDomain(items[i].Link)
		if items[i].Tags == nil {
			items[i].Tags = pq.StringArray{}
		}
	}
	return items
}

// ── Wishlists ────────────────────────────────────────────────────────────────

func (r *PostgresRepository) List(userID uuid.UUID) ([]Wishlist, error) {
	rows, err := r.conn.Query(`SELECT `+wishlistColumns+` FROM wishlists w
		WHERE w.user_id = $1 ORDER BY w.archived_at IS NOT NULL, w.event_date NULLS LAST, LOWER(w.name)`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ws, err := dbutils.ScanAllStruct[Wishlist](rows)
	return withDerived(ws), err
}

func (r *PostgresRepository) Get(userID, id uuid.UUID) (Wishlist, bool, error) {
	rows, err := r.conn.Query(`SELECT `+wishlistColumns+` FROM wishlists w WHERE w.id = $1 AND w.user_id = $2`, id, userID)
	if err != nil {
		return Wishlist{}, false, err
	}
	defer rows.Close()
	w, found, err := dbutils.ScanFirstStruct[Wishlist](rows)
	if found {
		w = withDerived([]Wishlist{w})[0]
	}
	return w, found, err
}

// tokenFor returns a fresh token when publishing, nil otherwise (private lists
// keep whatever token they already had, see Update).
func tokenFor(visibility string) *string {
	if visibility != VisibilityPublic {
		return nil
	}
	t := NewToken()
	return &t
}

func (r *PostgresRepository) Create(userID uuid.UUID, in Input) (uuid.UUID, error) {
	id := uuid.New()
	now := utils.GetNowTZ()
	_, err := r.conn.Exec(`INSERT INTO wishlists (id, user_id, name, description, visibility, share_token,
		theme_color, budget_cents, currency, event_date, archived_at, show_reservations, updated_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)`,
		id, userID, in.Name, in.Description, in.Visibility, tokenFor(in.Visibility),
		in.ThemeColor, in.BudgetCents, in.Currency, in.EventDate, archivedAt(in.Archived), in.ShowReservations, now)
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *PostgresRepository) Update(userID, id uuid.UUID, in Input) error {
	// The first publication mints a token; later ones reuse it. Archiving keeps
	// the original timestamp; un-archiving clears it.
	res, err := r.conn.Exec(`UPDATE wishlists SET name = $3, description = $4, visibility = $5,
		share_token = COALESCE(share_token, $6), theme_color = $7, budget_cents = $8, currency = $9,
		event_date = $10, archived_at = CASE WHEN $11::boolean THEN COALESCE(archived_at, $13) ELSE NULL END,
		show_reservations = $12, updated_at = $13
		WHERE id = $1 AND user_id = $2`,
		id, userID, in.Name, in.Description, in.Visibility, tokenFor(in.Visibility), in.ThemeColor,
		in.BudgetCents, in.Currency, in.EventDate, in.Archived, in.ShowReservations, utils.GetNowTZ())
	return affected(res, err, ErrNotFound)
}

func (r *PostgresRepository) Delete(userID, id uuid.UUID) ([]string, error) {
	tx, err := r.conn.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireWishlist(tx, userID, id); err != nil {
		return nil, err
	}
	var keys []string
	if err := tx.Select(&keys, `SELECT cover_key FROM wishlists WHERE id = $1 AND cover_key IS NOT NULL
		UNION ALL SELECT image_key FROM wishlist_sections WHERE wishlist_id = $1 AND image_key IS NOT NULL
		UNION ALL SELECT image_key FROM wishlist_items WHERE wishlist_id = $1 AND image_key IS NOT NULL`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM wishlists WHERE id = $1 AND user_id = $2`, id, userID); err != nil {
		return nil, err
	}
	return keys, tx.Commit()
}

func (r *PostgresRepository) RegenerateToken(userID, id uuid.UUID) error {
	res, err := r.conn.Exec(`UPDATE wishlists SET share_token = $3, updated_at = $4 WHERE id = $1 AND user_id = $2`,
		id, userID, NewToken(), utils.GetNowTZ())
	return affected(res, err, ErrNotFound)
}

// ── Sections ─────────────────────────────────────────────────────────────────

func (r *PostgresRepository) listSections(wishlistID uuid.UUID) ([]Section, error) {
	rows, err := r.conn.Query(`SELECT `+sectionColumns+` FROM wishlist_sections s
		WHERE s.wishlist_id = $1 ORDER BY s.position, s.created_at`, wishlistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Section](rows)
}

func (r *PostgresRepository) ListSections(userID, wishlistID uuid.UUID) ([]Section, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return nil, err
	}
	return r.listSections(wishlistID)
}

func (r *PostgresRepository) CreateSection(userID, wishlistID uuid.UUID, in SectionInput) (uuid.UUID, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return uuid.Nil, err
	}
	id := uuid.New()
	_, err := r.conn.Exec(`INSERT INTO wishlist_sections (id, wishlist_id, title, description, position, created_at)
		VALUES ($1, $2, $3, $4, (SELECT COALESCE(MAX(position) + 1, 0) FROM wishlist_sections WHERE wishlist_id = $2), $5)`,
		id, wishlistID, in.Title, in.Description, utils.GetNowTZ())
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *PostgresRepository) UpdateSection(userID, wishlistID, sectionID uuid.UUID, in SectionInput) error {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return err
	}
	res, err := r.conn.Exec(`UPDATE wishlist_sections SET title = $3, description = $4 WHERE id = $1 AND wishlist_id = $2`,
		sectionID, wishlistID, in.Title, in.Description)
	return affected(res, err, ErrSectionNotFound)
}

func (r *PostgresRepository) DeleteSection(userID, wishlistID, sectionID uuid.UUID) (*string, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return nil, err
	}
	var key *string
	err := r.conn.QueryRow(`DELETE FROM wishlist_sections WHERE id = $1 AND wishlist_id = $2 RETURNING image_key`,
		sectionID, wishlistID).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSectionNotFound
	}
	return key, err
}

// reorder sets positions from the full ordered id list of a wishlist's rows.
func (r *PostgresRepository) reorder(userID, wishlistID uuid.UUID, table string, ids []uuid.UUID, orderErr error) error {
	tx, err := r.conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireWishlist(tx, userID, wishlistID); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE wishlist_id = $1`, wishlistID).Scan(&count); err != nil {
		return err
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return orderErr
		}
		seen[id] = true
	}
	if count != len(ids) {
		return orderErr
	}
	for pos, id := range ids {
		res, err := tx.Exec(`UPDATE `+table+` SET position = $3 WHERE id = $1 AND wishlist_id = $2`, id, wishlistID, pos)
		if err := affected(res, err, orderErr); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *PostgresRepository) ReorderSections(userID, wishlistID uuid.UUID, sectionIDs []uuid.UUID) error {
	return r.reorder(userID, wishlistID, "wishlist_sections", sectionIDs, ErrSectionOrder)
}

// ── Items ────────────────────────────────────────────────────────────────────

func (r *PostgresRepository) listItems(wishlistID uuid.UUID) ([]Item, error) {
	rows, err := r.conn.Query(`SELECT `+itemColumns+` FROM wishlist_items i
		WHERE i.wishlist_id = $1 ORDER BY i.position, i.created_at`, wishlistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := dbutils.ScanAllStruct[Item](rows)
	return itemsWithDomain(items), err
}

func (r *PostgresRepository) ListItems(userID, wishlistID uuid.UUID) ([]Item, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return nil, err
	}
	return r.listItems(wishlistID)
}

func (r *PostgresRepository) GetItem(userID, wishlistID, itemID uuid.UUID) (Item, bool, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return Item{}, false, err
	}
	rows, err := r.conn.Query(`SELECT `+itemColumns+` FROM wishlist_items i WHERE i.id = $1 AND i.wishlist_id = $2`, itemID, wishlistID)
	if err != nil {
		return Item{}, false, err
	}
	defer rows.Close()
	it, found, err := dbutils.ScanFirstStruct[Item](rows)
	if found {
		it = itemsWithDomain([]Item{it})[0]
	}
	return it, found, err
}

func purchasedAt(purchased bool) any {
	if !purchased {
		return nil
	}
	return utils.GetNowTZ()
}

func (r *PostgresRepository) CreateItem(userID, wishlistID uuid.UUID, in ItemInput) (uuid.UUID, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return uuid.Nil, err
	}
	if err := requireSection(r.conn, wishlistID, in.SectionID); err != nil {
		return uuid.Nil, err
	}
	id := uuid.New()
	_, err := r.conn.Exec(`INSERT INTO wishlist_items
		(id, wishlist_id, section_id, label, link, link_title, link_site, note, price_cents, currency, priority,
		 quantity, group_gift, tags, position, purchased_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
			(SELECT COALESCE(MAX(position) + 1, 0) FROM wishlist_items WHERE wishlist_id = $2), $15, $16)`,
		id, wishlistID, in.SectionID, in.Label, in.Link, in.LinkTitle, in.LinkSite, in.Note, in.PriceCents,
		in.Currency, *in.Priority, in.Quantity, in.GroupGift, pq.Array(in.Tags), purchasedAt(in.Purchased), utils.GetNowTZ())
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *PostgresRepository) UpdateItem(userID, wishlistID, itemID uuid.UUID, in ItemInput) error {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return err
	}
	if err := requireSection(r.conn, wishlistID, in.SectionID); err != nil {
		return err
	}
	// Marking purchased keeps the original timestamp; un-marking clears it.
	res, err := r.conn.Exec(`UPDATE wishlist_items SET section_id = $3, label = $4, link = $5, link_title = $6,
		link_site = $7, note = $8, price_cents = $9, currency = $10, priority = $11, quantity = $12, group_gift = $13,
		tags = $14, purchased_at = CASE WHEN $15::boolean THEN COALESCE(purchased_at, $16) ELSE NULL END
		WHERE id = $1 AND wishlist_id = $2`,
		itemID, wishlistID, in.SectionID, in.Label, in.Link, in.LinkTitle, in.LinkSite, in.Note, in.PriceCents,
		in.Currency, *in.Priority, in.Quantity, in.GroupGift, pq.Array(in.Tags), in.Purchased, utils.GetNowTZ())
	return affected(res, err, ErrItemNotFound)
}

func (r *PostgresRepository) DeleteItem(userID, wishlistID, itemID uuid.UUID) (*string, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return nil, err
	}
	var key *string
	err := r.conn.QueryRow(`DELETE FROM wishlist_items WHERE id = $1 AND wishlist_id = $2 RETURNING image_key`,
		itemID, wishlistID).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrItemNotFound
	}
	return key, err
}

func (r *PostgresRepository) ReorderItems(userID, wishlistID uuid.UUID, itemIDs []uuid.UUID) error {
	return r.reorder(userID, wishlistID, "wishlist_items", itemIDs, ErrItemOrder)
}

func (r *PostgresRepository) MarkPurchased(userID, wishlistID, itemID, purchaseID uuid.UUID) error {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return err
	}
	res, err := r.conn.Exec(`UPDATE wishlist_items SET purchase_id = $3, purchased_at = COALESCE(purchased_at, $4)
		WHERE id = $1 AND wishlist_id = $2`, itemID, wishlistID, purchaseID, utils.GetNowTZ())
	return affected(res, err, ErrItemNotFound)
}

func (r *PostgresRepository) ListContributions(userID, wishlistID uuid.UUID) ([]Contribution, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return nil, err
	}
	rows, err := r.conn.Query(`SELECT c.id, c.item_id, c.reserver_name, c.quantity, c.message, c.created_at
		FROM wishlist_reservations c JOIN wishlist_items i ON i.id = c.item_id
		WHERE i.wishlist_id = $1 ORDER BY c.created_at`, wishlistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Contribution](rows)
}

// ── Images ───────────────────────────────────────────────────────────────────

// imageSQL returns the table, key/mime columns and row filter of an image slot.
// Every filter binds $1 = user id, $2 = wishlist id, $3 = ref id (unused for
// the cover, kept so all slots share the same argument list).
func imageSQL(kind ImageKind) (table, keyCol, mimeCol, where string, err error) {
	switch kind {
	case ImageCover:
		return "wishlists", "cover_key", "cover_mime",
			`id = $2 AND user_id = $1 AND $3::uuid IS NOT NULL`, nil
	case ImageSection:
		return "wishlist_sections", "image_key", "image_mime",
			`id = $3 AND wishlist_id = $2 AND EXISTS (SELECT 1 FROM wishlists WHERE id = $2 AND user_id = $1)`, nil
	case ImageItem:
		return "wishlist_items", "image_key", "image_mime",
			`id = $3 AND wishlist_id = $2 AND EXISTS (SELECT 1 FROM wishlists WHERE id = $2 AND user_id = $1)`, nil
	}
	return "", "", "", "", fmt.Errorf("unknown image kind %q", kind)
}

func notFoundFor(kind ImageKind) error {
	switch kind {
	case ImageSection:
		return ErrSectionNotFound
	case ImageItem:
		return ErrItemNotFound
	}
	return ErrNotFound
}

func (r *PostgresRepository) setImage(userID uuid.UUID, t ImageTarget, key, mime *string) (*string, error) {
	table, keyCol, mimeCol, where, err := imageSQL(t.Kind)
	if err != nil {
		return nil, err
	}
	tx, err := r.conn.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var prev *string
	err = tx.QueryRow(`SELECT `+keyCol+` FROM `+table+` WHERE `+where+` FOR UPDATE`,
		userID, t.WishlistID, t.RefID).Scan(&prev)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundFor(t.Kind)
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE `+table+` SET `+keyCol+` = $4, `+mimeCol+` = $5 WHERE `+where,
		userID, t.WishlistID, t.RefID, key, mime); err != nil {
		return nil, err
	}
	return prev, tx.Commit()
}

func (r *PostgresRepository) SetImage(userID uuid.UUID, t ImageTarget, ref ImageRef) (*string, error) {
	return r.setImage(userID, t, &ref.Key, &ref.Mime)
}

func (r *PostgresRepository) ClearImage(userID uuid.UUID, t ImageTarget) (*string, error) {
	return r.setImage(userID, t, nil, nil)
}

func (r *PostgresRepository) Image(userID uuid.UUID, t ImageTarget) (ImageRef, bool, error) {
	table, keyCol, mimeCol, where, err := imageSQL(t.Kind)
	if err != nil {
		return ImageRef{}, false, err
	}
	var key, mime *string
	err = r.conn.QueryRow(`SELECT `+keyCol+`, `+mimeCol+` FROM `+table+` WHERE `+where,
		userID, t.WishlistID, t.RefID).Scan(&key, &mime)
	if errors.Is(err, sql.ErrNoRows) {
		return ImageRef{}, false, notFoundFor(t.Kind)
	}
	if err != nil || key == nil {
		return ImageRef{}, false, err
	}
	return ImageRef{Key: *key, Mime: deref(mime)}, true, nil
}

func (r *PostgresRepository) PublicImage(token string, kind ImageKind, refID uuid.UUID) (ImageRef, bool, error) {
	var q string
	switch kind {
	case ImageCover:
		q = `SELECT cover_key, cover_mime FROM wishlists w WHERE w.share_token = $1 AND w.visibility = 'public' AND $2::uuid IS NOT NULL`
	case ImageSection:
		q = `SELECT s.image_key, s.image_mime FROM wishlist_sections s JOIN wishlists w ON w.id = s.wishlist_id
			WHERE s.id = $2 AND w.share_token = $1 AND w.visibility = 'public'`
	case ImageItem:
		q = `SELECT i.image_key, i.image_mime FROM wishlist_items i JOIN wishlists w ON w.id = i.wishlist_id
			WHERE i.id = $2 AND w.share_token = $1 AND w.visibility = 'public'`
	default:
		return ImageRef{}, false, fmt.Errorf("unknown image kind %q", kind)
	}
	var key, mime *string
	err := r.conn.QueryRow(q, token, refID).Scan(&key, &mime)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && key == nil) {
		return ImageRef{}, false, nil
	}
	if err != nil {
		return ImageRef{}, false, err
	}
	return ImageRef{Key: *key, Mime: deref(mime)}, true, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ── Public side (share token) ────────────────────────────────────────────────

func (r *PostgresRepository) GetPublic(token string) (PublicWishlist, bool, error) {
	var out PublicWishlist
	var id uuid.UUID
	var first, last string
	var archived sql.NullTime
	err := r.conn.QueryRow(`SELECT w.id, w.name, w.description, w.theme_color, w.event_date, w.archived_at,
		(w.cover_key IS NOT NULL), w.show_reservations, u.first_name, u.last_name
		FROM wishlists w JOIN users u ON u.id = w.user_id
		WHERE w.share_token = $1 AND w.visibility = 'public'`, token).
		Scan(&id, &out.Name, &out.Description, &out.ThemeColor, &out.EventDate, &archived, &out.HasCover, &out.ShowReservations, &first, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	var archivedAt *time.Time
	if archived.Valid {
		archivedAt = &archived.Time
	}
	out.Ended = IsEnded(archivedAt, out.EventDate, utils.GetNowTZ())
	// Only the first name and last initial: the page is public.
	out.OwnerName = strings.TrimSpace(first)
	if l := []rune(strings.TrimSpace(last)); len(l) > 0 {
		out.OwnerName += " " + string(l[0]) + "."
	}
	if out.Sections, err = r.listSections(id); err != nil {
		return out, false, err
	}
	rows, err := r.conn.Query(`SELECT `+itemColumns+`,
			COALESCE(SUM(c.quantity), 0) AS reserved_qty, COUNT(c.id) AS contributors,
			COALESCE(array_agg(c.reserver_name ORDER BY c.created_at) FILTER (WHERE c.reserver_name <> ''), '{}') AS reserved_by
		FROM wishlist_items i LEFT JOIN wishlist_reservations c ON c.item_id = i.id
		WHERE i.wishlist_id = $1 GROUP BY i.id ORDER BY i.position, i.created_at`, id)
	if err != nil {
		return out, false, err
	}
	defer rows.Close()
	if out.Items, err = dbutils.ScanAllStruct[PublicItem](rows); err != nil {
		return out, false, err
	}
	for i := range out.Items {
		it := &out.Items[i]
		it.LinkDomain = LinkDomain(it.Link)
		if it.Tags == nil {
			it.Tags = pq.StringArray{}
		}
		it.Full = it.PurchasedAt != nil || (!it.GroupGift && it.ReservedQty >= it.Quantity)
		// Who bought what stays private.
		it.PurchaseID = nil
		if !out.ShowReservations || it.ReservedBy == nil {
			it.ReservedBy = pq.StringArray{}
		}
	}
	out.Tags = collectTags(publicItemsTags(out.Items))
	return out, true, nil
}

// lockReservable locks an item of the public wishlist behind token and returns
// what a reservation needs to know about it.
func lockReservable(tx *sql.Tx, token string, itemID uuid.UUID) (quantity int, groupGift bool, err error) {
	var purchased sql.NullTime
	var archived sql.NullTime
	var eventDate utils.Date
	err = tx.QueryRow(`SELECT i.quantity, i.group_gift, i.purchased_at, w.archived_at, w.event_date
		FROM wishlist_items i JOIN wishlists w ON w.id = i.wishlist_id
		WHERE i.id = $1 AND w.share_token = $2 AND w.visibility = 'public'
		FOR UPDATE OF i`, itemID, token).Scan(&quantity, &groupGift, &purchased, &archived, &eventDate)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, ErrItemNotFound
	}
	if err != nil {
		return 0, false, err
	}
	var archivedAt *time.Time
	if archived.Valid {
		archivedAt = &archived.Time
	}
	if IsEnded(archivedAt, eventDate, utils.GetNowTZ()) {
		return 0, false, ErrWishlistEnded
	}
	if purchased.Valid {
		return 0, false, ErrItemNotReservable
	}
	return quantity, groupGift, nil
}

func (r *PostgresRepository) Reserve(token string, itemID uuid.UUID, in ReserveInput) (string, error) {
	tx, err := r.conn.Begin()
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	quantity, groupGift, err := lockReservable(tx, token, itemID)
	if err != nil {
		return "", err
	}
	if groupGift {
		in.Quantity = 1
	} else {
		var taken int
		if err := tx.QueryRow(`SELECT COALESCE(SUM(quantity), 0) FROM wishlist_reservations WHERE item_id = $1`, itemID).Scan(&taken); err != nil {
			return "", err
		}
		switch left := quantity - taken; {
		case left <= 0:
			return "", ErrAlreadyReserved
		case in.Quantity > left:
			return "", ErrNotEnoughLeft
		}
	}
	release := NewToken()
	if _, err := tx.Exec(`INSERT INTO wishlist_reservations (id, item_id, reserver_name, quantity, message, release_token, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		uuid.New(), itemID, in.Name, in.Quantity, in.Message, release, utils.GetNowTZ()); err != nil {
		return "", err
	}
	return release, tx.Commit()
}

func (r *PostgresRepository) Release(token string, itemID uuid.UUID, releaseToken string) error {
	res, err := r.conn.Exec(`DELETE FROM wishlist_reservations c USING wishlist_items i, wishlists w
		WHERE c.item_id = $1 AND c.release_token = $3 AND i.id = c.item_id AND w.id = i.wishlist_id
			AND w.share_token = $2 AND w.visibility = 'public'`, itemID, token, releaseToken)
	return affected(res, err, ErrNotReserved)
}
