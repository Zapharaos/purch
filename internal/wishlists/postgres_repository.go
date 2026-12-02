package wishlists

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const (
	wishlistColumns = `w.id, w.user_id, w.name, w.description, w.visibility, w.share_token, w.updated_at, w.created_at,
		(SELECT COUNT(*) FROM wishlist_items i WHERE i.wishlist_id = w.id) AS item_count`
	itemColumns = `i.id, i.wishlist_id, i.label, i.link, i.note, i.price_cents, i.currency, i.priority, i.position, i.purchased_at, i.created_at`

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

type querier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == pgUniqueViolation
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

// ── Owner side ───────────────────────────────────────────────────────────────

func (r *PostgresRepository) List(userID uuid.UUID) ([]Wishlist, error) {
	rows, err := r.conn.Query(`SELECT `+wishlistColumns+` FROM wishlists w
		WHERE w.user_id = $1 ORDER BY LOWER(w.name)`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Wishlist](rows)
}

func (r *PostgresRepository) Get(userID, id uuid.UUID) (Wishlist, bool, error) {
	rows, err := r.conn.Query(`SELECT `+wishlistColumns+` FROM wishlists w WHERE w.id = $1 AND w.user_id = $2`, id, userID)
	if err != nil {
		return Wishlist{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[Wishlist](rows)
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
	_, err := r.conn.Exec(`INSERT INTO wishlists (id, user_id, name, description, visibility, share_token, updated_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`,
		id, userID, in.Name, in.Description, in.Visibility, tokenFor(in.Visibility), now)
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *PostgresRepository) Update(userID, id uuid.UUID, in Input) error {
	// The first publication mints a token; later ones reuse it.
	res, err := r.conn.Exec(`UPDATE wishlists SET name = $3, description = $4, visibility = $5,
		share_token = COALESCE(share_token, $6), updated_at = $7
		WHERE id = $1 AND user_id = $2`,
		id, userID, in.Name, in.Description, in.Visibility, tokenFor(in.Visibility), utils.GetNowTZ())
	return affected(res, err, ErrNotFound)
}

func (r *PostgresRepository) Delete(userID, id uuid.UUID) error {
	res, err := r.conn.Exec(`DELETE FROM wishlists WHERE id = $1 AND user_id = $2`, id, userID)
	return affected(res, err, ErrNotFound)
}

func (r *PostgresRepository) RegenerateToken(userID, id uuid.UUID) error {
	res, err := r.conn.Exec(`UPDATE wishlists SET share_token = $3, updated_at = $4 WHERE id = $1 AND user_id = $2`,
		id, userID, NewToken(), utils.GetNowTZ())
	return affected(res, err, ErrNotFound)
}

func (r *PostgresRepository) ListItems(userID, wishlistID uuid.UUID) ([]Item, error) {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return nil, err
	}
	rows, err := r.conn.Query(`SELECT `+itemColumns+` FROM wishlist_items i
		WHERE i.wishlist_id = $1 ORDER BY i.position, i.created_at`, wishlistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return dbutils.ScanAllStruct[Item](rows)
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
	id := uuid.New()
	_, err := r.conn.Exec(`INSERT INTO wishlist_items
		(id, wishlist_id, label, link, note, price_cents, currency, priority, position, purchased_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8,
			(SELECT COALESCE(MAX(position) + 1, 0) FROM wishlist_items WHERE wishlist_id = $2), $9, $10)`,
		id, wishlistID, in.Label, in.Link, in.Note, in.PriceCents, in.Currency, *in.Priority, purchasedAt(in.Purchased), utils.GetNowTZ())
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *PostgresRepository) UpdateItem(userID, wishlistID, itemID uuid.UUID, in ItemInput) error {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return err
	}
	// Marking purchased keeps the original timestamp; un-marking clears it.
	res, err := r.conn.Exec(`UPDATE wishlist_items SET label = $3, link = $4, note = $5, price_cents = $6,
		currency = $7, priority = $8,
		purchased_at = CASE WHEN $9::boolean THEN COALESCE(purchased_at, $10) ELSE NULL END
		WHERE id = $1 AND wishlist_id = $2`,
		itemID, wishlistID, in.Label, in.Link, in.Note, in.PriceCents, in.Currency, *in.Priority, in.Purchased, utils.GetNowTZ())
	return affected(res, err, ErrItemNotFound)
}

func (r *PostgresRepository) DeleteItem(userID, wishlistID, itemID uuid.UUID) error {
	if err := requireWishlist(r.conn, userID, wishlistID); err != nil {
		return err
	}
	res, err := r.conn.Exec(`DELETE FROM wishlist_items WHERE id = $1 AND wishlist_id = $2`, itemID, wishlistID)
	return affected(res, err, ErrItemNotFound)
}

func (r *PostgresRepository) ReorderItems(userID, wishlistID uuid.UUID, itemIDs []uuid.UUID) error {
	tx, err := r.conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireWishlist(tx, userID, wishlistID); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM wishlist_items WHERE wishlist_id = $1`, wishlistID).Scan(&count); err != nil {
		return err
	}
	seen := make(map[uuid.UUID]bool, len(itemIDs))
	for _, id := range itemIDs {
		if seen[id] {
			return ErrItemOrder
		}
		seen[id] = true
	}
	if count != len(itemIDs) {
		return ErrItemOrder
	}
	for pos, id := range itemIDs {
		res, err := tx.Exec(`UPDATE wishlist_items SET position = $3 WHERE id = $1 AND wishlist_id = $2`, id, wishlistID, pos)
		if err := affected(res, err, ErrItemOrder); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ── Public side (share token) ────────────────────────────────────────────────

func (r *PostgresRepository) GetPublic(token string) (PublicWishlist, bool, error) {
	var out PublicWishlist
	var id uuid.UUID
	var first, last string
	err := r.conn.QueryRow(`SELECT w.id, w.name, w.description, u.first_name, u.last_name
		FROM wishlists w JOIN users u ON u.id = w.user_id
		WHERE w.share_token = $1 AND w.visibility = 'public'`, token).
		Scan(&id, &out.Name, &out.Description, &first, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	// Only the first name and last initial: the page is public.
	out.OwnerName = strings.TrimSpace(first)
	if l := []rune(strings.TrimSpace(last)); len(l) > 0 {
		out.OwnerName += " " + string(l[0]) + "."
	}
	rows, err := r.conn.Query(`SELECT `+itemColumns+`, (res.item_id IS NOT NULL) AS reserved
		FROM wishlist_items i LEFT JOIN wishlist_reservations res ON res.item_id = i.id
		WHERE i.wishlist_id = $1 ORDER BY i.position, i.created_at`, id)
	if err != nil {
		return out, false, err
	}
	defer rows.Close()
	out.Items, err = dbutils.ScanAllStruct[PublicItem](rows)
	return out, err == nil, err
}

// publicItem checks the item belongs to the public wishlist behind token.
func publicItem(q querier, token string, itemID uuid.UUID) (purchased bool, err error) {
	var p sql.NullTime
	err = q.QueryRow(`SELECT i.purchased_at FROM wishlist_items i JOIN wishlists w ON w.id = i.wishlist_id
		WHERE i.id = $1 AND w.share_token = $2 AND w.visibility = 'public'`, itemID, token).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrItemNotFound
	}
	return p.Valid, err
}

func (r *PostgresRepository) Reserve(token string, itemID uuid.UUID, name string) (string, error) {
	purchased, err := publicItem(r.conn, token, itemID)
	if err != nil {
		return "", err
	}
	if purchased {
		return "", ErrItemNotReservable
	}
	release := NewToken()
	_, err = r.conn.Exec(`INSERT INTO wishlist_reservations (item_id, reserver_name, release_token, created_at)
		VALUES ($1, $2, $3, $4)`, itemID, name, release, utils.GetNowTZ())
	if isUniqueViolation(err) {
		return "", ErrAlreadyReserved
	}
	if err != nil {
		return "", err
	}
	return release, nil
}

func (r *PostgresRepository) Release(token string, itemID uuid.UUID, releaseToken string) error {
	if _, err := publicItem(r.conn, token, itemID); err != nil {
		return err
	}
	res, err := r.conn.Exec(`DELETE FROM wishlist_reservations WHERE item_id = $1 AND release_token = $2`, itemID, releaseToken)
	return affected(res, err, ErrNotReserved)
}
