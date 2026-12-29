package household

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const (
	householdTable  = "households"
	memberTable     = "household_members"
	invitationTable = "household_invitations"
	shareTable      = "purchase_household_shares"
)

// PostgresRepository implements Repository against PostgreSQL.
type PostgresRepository struct {
	conn *sqlx.DB
}

// NewPostgresRepository returns a new PostgresRepository.
func NewPostgresRepository(db *sqlx.DB) Repository {
	return &PostgresRepository{conn: db}
}

// userName renders "First Last" (falling back to the e-mail) for a users alias.
func userName(alias string) string {
	return `COALESCE(NULLIF(TRIM(COALESCE(` + alias + `.first_name, '') || ' ' || COALESCE(` + alias + `.last_name, '')), ''), ` + alias + `.email, '')`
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

// ── Lifecycle ─────────────────────────────────────────────────────────────────

func (r *PostgresRepository) Create(creatorID uuid.UUID, name string) (uuid.UUID, error) {
	id := uuid.New()
	now := utils.GetNowTZ()
	tx, err := r.conn.Begin()
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`INSERT INTO `+householdTable+` (id, name, updated_at, created_at) VALUES ($1, $2, $3, $3)`, id, name, now); err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(`INSERT INTO `+memberTable+` (id, household_id, user_id, role, joined_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $5)`, uuid.New(), id, creatorID, RoleOwner, now); err != nil {
		return uuid.Nil, err
	}
	return id, tx.Commit()
}

func (r *PostgresRepository) Rename(householdID, actorID uuid.UUID, name string) error {
	if err := r.requirePrivileged(householdID, actorID); err != nil {
		return err
	}
	res, err := r.conn.Exec(`UPDATE `+householdTable+` SET name = $1, updated_at = $2 WHERE id = $3`, name, utils.GetNowTZ(), householdID)
	return affected(res, err, ErrNotFound)
}

func (r *PostgresRepository) Delete(householdID, actorID uuid.UUID) error {
	role, found, err := r.Role(actorID, householdID)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotMember
	}
	if role != RoleOwner {
		return ErrForbidden
	}
	res, err := r.conn.Exec(`DELETE FROM `+householdTable+` WHERE id = $1`, householdID)
	return affected(res, err, ErrNotFound)
}

// ── Membership ────────────────────────────────────────────────────────────────

func (r *PostgresRepository) Role(userID, householdID uuid.UUID) (string, bool, error) {
	var role string
	err := r.conn.QueryRow(`SELECT role FROM `+memberTable+` WHERE user_id = $1 AND household_id = $2`, userID, householdID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return role, true, nil
}

func (r *PostgresRepository) detail(householdID uuid.UUID, role string) (Detail, bool, error) {
	rows, err := r.conn.Query(`SELECT id, name, updated_at, created_at FROM `+householdTable+` WHERE id = $1`, householdID)
	if err != nil {
		return Detail{}, false, err
	}
	h, found, err := dbutils.ScanFirstStruct[Household](rows)
	rows.Close()
	if err != nil || !found {
		return Detail{}, false, err
	}
	members, err := r.ListMembers(householdID)
	if err != nil {
		return Detail{}, false, err
	}
	invitations, err := r.listPending(householdID)
	if err != nil {
		return Detail{}, false, err
	}
	return Detail{Household: h, MyRole: role, Members: members, PendingInvitations: invitations}, true, nil
}

func (r *PostgresRepository) Get(userID, householdID uuid.UUID) (Detail, bool, error) {
	role, found, err := r.Role(userID, householdID)
	if err != nil || !found {
		return Detail{}, false, err
	}
	return r.detail(householdID, role)
}

func (r *PostgresRepository) ListMine(userID uuid.UUID) ([]Detail, error) {
	rows, err := r.conn.Query(`SELECT household_id, role FROM `+memberTable+` WHERE user_id = $1 ORDER BY joined_at`, userID)
	if err != nil {
		return nil, err
	}
	type membership struct {
		id   uuid.UUID
		role string
	}
	var mine []membership
	for rows.Next() {
		var m membership
		if err := rows.Scan(&m.id, &m.role); err != nil {
			rows.Close()
			return nil, err
		}
		mine = append(mine, m)
	}
	rows.Close()
	out := make([]Detail, 0, len(mine))
	for _, m := range mine {
		d, found, err := r.detail(m.id, m.role)
		if err != nil {
			return nil, err
		}
		if found {
			out = append(out, d)
		}
	}
	return out, nil
}

func (r *PostgresRepository) ListRefs(userID uuid.UUID) ([]Ref, error) {
	out := []Ref{}
	err := r.conn.Select(&out, `SELECT h.id, h.name FROM `+householdTable+` h
		JOIN `+memberTable+` m ON m.household_id = h.id WHERE m.user_id = $1 ORDER BY m.joined_at`, userID)
	return out, err
}

func (r *PostgresRepository) ListMembers(householdID uuid.UUID) ([]Member, error) {
	out := []Member{}
	err := r.conn.Select(&out, `SELECT m.id, m.household_id, m.user_id, m.role, m.share_new_purchases, m.invited_by_id, m.joined_at,
		COALESCE(u.email, '') AS user_email, `+userName("u")+` AS user_name
		FROM `+memberTable+` m JOIN users u ON u.id = m.user_id
		WHERE m.household_id = $1
		ORDER BY CASE m.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, m.joined_at`, householdID)
	return out, err
}

// removeMember deletes a membership and the member's shares with the household.
func (r *PostgresRepository) removeMember(householdID, userID uuid.UUID) error {
	tx, err := r.conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`DELETE FROM `+shareTable+` s USING purchases p
		WHERE s.purchase_id = p.id AND s.household_id = $1 AND p.user_id = $2`, householdID, userID); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM `+memberTable+` WHERE household_id = $1 AND user_id = $2`, householdID, userID)
	if err := affected(res, err, ErrNotMember); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM `+householdTable+` WHERE id = $1
		AND NOT EXISTS (SELECT 1 FROM `+memberTable+` WHERE household_id = $1)`, householdID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) RemoveMember(householdID, actorID, targetID uuid.UUID) error {
	if actorID == targetID {
		return ErrCannotRemoveSelf
	}
	if err := r.requirePrivileged(householdID, actorID); err != nil {
		return err
	}
	role, found, err := r.Role(targetID, householdID)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotMember
	}
	if role == RoleOwner {
		return ErrForbidden
	}
	return r.removeMember(householdID, targetID)
}

func (r *PostgresRepository) Leave(householdID, userID uuid.UUID) error {
	role, found, err := r.Role(userID, householdID)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotMember
	}
	if IsPrivileged(role) {
		// Unlike flav, the owner counts as privileged too: leaving must never orphan
		// the remaining members without anyone able to manage the household.
		var others, privileged int
		if err := r.conn.QueryRow(`SELECT COUNT(*) FILTER (WHERE user_id <> $2),
				COUNT(*) FILTER (WHERE user_id <> $2 AND role IN ('owner', 'admin'))
			FROM `+memberTable+` WHERE household_id = $1`, householdID, userID).Scan(&others, &privileged); err != nil {
			return err
		}
		if others > 0 && privileged == 0 {
			return ErrLastAdmin
		}
	}
	return r.removeMember(householdID, userID)
}

func (r *PostgresRepository) SetRole(householdID, actorID, targetID uuid.UUID, role string) error {
	if err := r.requirePrivileged(householdID, actorID); err != nil {
		return err
	}
	if role != RoleAdmin && role != RoleMember {
		return ErrForbidden
	}
	current, found, err := r.Role(targetID, householdID)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotMember
	}
	if current == RoleOwner {
		return ErrForbidden
	}
	_, err = r.conn.Exec(`UPDATE `+memberTable+` SET role = $1 WHERE household_id = $2 AND user_id = $3`, role, householdID, targetID)
	return err
}

func (r *PostgresRepository) SetShareNewPurchases(householdID, userID uuid.UUID, share bool) error {
	res, err := r.conn.Exec(`UPDATE `+memberTable+` SET share_new_purchases = $1 WHERE household_id = $2 AND user_id = $3`, share, householdID, userID)
	return affected(res, err, ErrNotMember)
}

// ── Invitations ───────────────────────────────────────────────────────────────

const invitationSelect = `SELECT i.id, i.household_id, i.invited_by_id, i.invited_user_id, i.accepted_at, i.declined_at,
	i.expires_at, i.created_at,
	COALESCE(iu.email, '') AS invited_user_email, ` + `COALESCE(NULLIF(TRIM(COALESCE(iu.first_name, '') || ' ' || COALESCE(iu.last_name, '')), ''), iu.email, '')` + ` AS invited_user_name,
	COALESCE(NULLIF(TRIM(COALESCE(ib.first_name, '') || ' ' || COALESCE(ib.last_name, '')), ''), ib.email, '') AS invited_by_name,
	COALESCE(h.name, '') AS household_name
	FROM ` + invitationTable + ` i
	JOIN users iu ON iu.id = i.invited_user_id
	LEFT JOIN users ib ON ib.id = i.invited_by_id
	JOIN ` + householdTable + ` h ON h.id = i.household_id`

const pendingPredicate = ` i.accepted_at IS NULL AND i.declined_at IS NULL AND i.expires_at > NOW()`

func (r *PostgresRepository) CreateInvitation(householdID, inviterID, invitedUserID uuid.UUID, expiresAt time.Time) (uuid.UUID, error) {
	if err := r.requirePrivileged(householdID, inviterID); err != nil {
		return uuid.Nil, err
	}
	if _, found, err := r.Role(invitedUserID, householdID); err != nil {
		return uuid.Nil, err
	} else if found {
		return uuid.Nil, ErrAlreadyMember
	}
	id := uuid.New()
	tx, err := r.conn.Begin()
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	// An expired pending invitation is dead: it must not block a fresh one.
	if _, err := tx.Exec(`DELETE FROM `+invitationTable+` WHERE household_id = $1 AND invited_user_id = $2
		AND accepted_at IS NULL AND declined_at IS NULL AND expires_at <= NOW()`, householdID, invitedUserID); err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(`INSERT INTO `+invitationTable+` (id, household_id, invited_by_id, invited_user_id, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, householdID, inviterID, invitedUserID, expiresAt, utils.GetNowTZ()); err != nil {
		if utils.UniqueViolation(err) != nil {
			return uuid.Nil, ErrInvitationAlreadyPending
		}
		return uuid.Nil, err
	}
	return id, tx.Commit()
}

func (r *PostgresRepository) GetInvitation(id uuid.UUID) (Invitation, bool, error) {
	rows, err := r.conn.Query(invitationSelect+` WHERE i.id = $1`, id)
	if err != nil {
		return Invitation{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[Invitation](rows)
}

func (r *PostgresRepository) listPending(householdID uuid.UUID) ([]Invitation, error) {
	out := []Invitation{}
	err := r.conn.Select(&out, invitationSelect+` WHERE i.household_id = $1 AND`+pendingPredicate+` ORDER BY i.created_at`, householdID)
	return out, err
}

func (r *PostgresRepository) ListMyInvitations(userID uuid.UUID) ([]Invitation, error) {
	out := []Invitation{}
	err := r.conn.Select(&out, invitationSelect+` WHERE i.invited_user_id = $1 AND`+pendingPredicate+` ORDER BY i.created_at DESC`, userID)
	return out, err
}

// usableInvitation loads an invitation addressed to userID that is still pending.
func (r *PostgresRepository) usableInvitation(invitationID, userID uuid.UUID) (Invitation, error) {
	inv, found, err := r.GetInvitation(invitationID)
	if err != nil {
		return Invitation{}, err
	}
	if !found || inv.InvitedUserID != userID {
		return Invitation{}, ErrInvitationNotFound
	}
	if inv.AcceptedAt != nil || inv.DeclinedAt != nil {
		return Invitation{}, ErrInvitationUsed
	}
	if !inv.ExpiresAt.After(utils.GetNowTZ()) {
		return Invitation{}, ErrInvitationExpired
	}
	return inv, nil
}

func (r *PostgresRepository) AcceptInvitation(invitationID, userID uuid.UUID) (uuid.UUID, error) {
	inv, err := r.usableInvitation(invitationID, userID)
	if err != nil {
		return uuid.Nil, err
	}
	now := utils.GetNowTZ()
	tx, err := r.conn.Begin()
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`UPDATE `+invitationTable+` SET accepted_at = $1 WHERE id = $2`, now, invitationID); err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(`INSERT INTO `+memberTable+` (id, household_id, user_id, role, invited_by_id, joined_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)`, uuid.New(), inv.HouseholdID, userID, RoleMember, inv.InvitedByID, now); err != nil {
		if utils.UniqueViolation(err) != nil {
			return uuid.Nil, ErrAlreadyMember
		}
		return uuid.Nil, err
	}
	return inv.HouseholdID, tx.Commit()
}

func (r *PostgresRepository) DeclineInvitation(invitationID, userID uuid.UUID) error {
	if _, err := r.usableInvitation(invitationID, userID); err != nil {
		return err
	}
	_, err := r.conn.Exec(`UPDATE `+invitationTable+` SET declined_at = $1 WHERE id = $2`, utils.GetNowTZ(), invitationID)
	return err
}

func (r *PostgresRepository) CancelInvitation(householdID, actorID, invitationID uuid.UUID) error {
	if err := r.requirePrivileged(householdID, actorID); err != nil {
		return err
	}
	res, err := r.conn.Exec(`DELETE FROM `+invitationTable+` WHERE id = $1 AND household_id = $2
		AND accepted_at IS NULL AND declined_at IS NULL`, invitationID, householdID)
	return affected(res, err, ErrInvitationNotFound)
}

// ── Purchase sharing ──────────────────────────────────────────────────────────

func (r *PostgresRepository) PurchaseHouseholds(ownerID, purchaseID uuid.UUID) ([]Ref, error) {
	out := []Ref{}
	err := r.conn.Select(&out, `SELECT h.id, h.name FROM `+shareTable+` s
		JOIN `+householdTable+` h ON h.id = s.household_id
		JOIN purchases p ON p.id = s.purchase_id
		WHERE s.purchase_id = $1 AND p.user_id = $2 ORDER BY h.name`, purchaseID, ownerID)
	return out, err
}

func (r *PostgresRepository) SetPurchaseHouseholds(ownerID, purchaseID uuid.UUID, householdIDs []uuid.UUID) error {
	var owned bool
	if err := r.conn.QueryRow(`SELECT EXISTS (SELECT 1 FROM purchases WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL)`, purchaseID, ownerID).Scan(&owned); err != nil {
		return err
	}
	if !owned {
		return ErrNotFound
	}
	ids := make([]string, 0, len(householdIDs))
	for _, id := range householdIDs {
		ids = append(ids, id.String())
	}
	if len(ids) > 0 {
		var mine int
		if err := r.conn.QueryRow(`SELECT COUNT(DISTINCT household_id) FROM `+memberTable+`
			WHERE user_id = $1 AND household_id = ANY($2::uuid[])`, ownerID, pq.Array(ids)).Scan(&mine); err != nil {
			return err
		}
		if mine != len(uniq(ids)) {
			return ErrNotMember
		}
	}
	tx, err := r.conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`DELETE FROM `+shareTable+` WHERE purchase_id = $1 AND NOT (household_id = ANY($2::uuid[]))`, purchaseID, pq.Array(ids)); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO `+shareTable+` (purchase_id, household_id)
		SELECT $1, unnest($2::uuid[]) ON CONFLICT DO NOTHING`, purchaseID, pq.Array(ids)); err != nil {
		return err
	}
	return tx.Commit()
}

func uniq(ids []string) []string {
	seen := map[string]bool{}
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// visibleShares restricts shares to the household's current members' purchases
// (a share outliving its owner's membership is never exposed).
const visibleShares = ` FROM ` + shareTable + ` s
	JOIN purchases p ON p.id = s.purchase_id AND p.deleted_at IS NULL
	JOIN ` + memberTable + ` om ON om.household_id = s.household_id AND om.user_id = p.user_id`

func (r *PostgresRepository) SharedPurchaseOwner(viewerID, householdID, purchaseID uuid.UUID) (uuid.UUID, bool, error) {
	var owner uuid.UUID
	err := r.conn.QueryRow(`SELECT p.user_id`+visibleShares+`
		JOIN `+memberTable+` vm ON vm.household_id = s.household_id AND vm.user_id = $1
		WHERE s.household_id = $2 AND s.purchase_id = $3`, viewerID, householdID, purchaseID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return owner, true, nil
}

// feedWhere builds the WHERE clause of the household feed.
func feedWhere(householdID uuid.UUID, ownerID *uuid.UUID, query string, from, to *time.Time) (string, []any) {
	args := []any{householdID}
	conds := []string{"s.household_id = $1"}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if ownerID != nil {
		add("p.user_id = ?", *ownerID)
	}
	if q := strings.TrimSpace(query); q != "" {
		add("(p.label ILIKE ? OR p.order_number ILIKE ? OR b.name ILIKE ? OR pl.name ILIKE ?)", "%"+q+"%")
	}
	if from != nil {
		add("p.purchased_at >= ?", *from)
	}
	if to != nil {
		add("p.purchased_at <= ?", *to)
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

const feedJoins = `
	JOIN users u ON u.id = p.user_id
	LEFT JOIN shared_references b ON b.id = p.brand_id
	LEFT JOIN shared_references pl ON pl.id = p.platform_id
	LEFT JOIN purchase_references c ON c.id = p.category_id`

// feedSelect is the SELECT list of a SharedPurchase row.
var feedSelect = `SELECT p.id, p.user_id AS owner_id, ` + userName("u") + ` AS owner_name,
	p.label, p.status, p.currency, p.price_cents, p.cashback_cents, p.refunded_cents,
	p.purchased_at, p.return_deadline, p.warranty_until,
	COALESCE(b.name, '') AS brand_name, COALESCE(pl.name, '') AS platform_name, COALESCE(c.name, '') AS category_name,
	(SELECT COUNT(*) FROM purchase_attachments a WHERE a.purchase_id = p.id) AS attachment_count`

func (r *PostgresRepository) SharedPurchase(householdID, purchaseID uuid.UUID) (SharedPurchase, bool, error) {
	rows, err := r.conn.Query(feedSelect+visibleShares+feedJoins+` WHERE s.household_id = $1 AND s.purchase_id = $2`, householdID, purchaseID)
	if err != nil {
		return SharedPurchase{}, false, err
	}
	defer rows.Close()
	return dbutils.ScanFirstStruct[SharedPurchase](rows)
}

func (r *PostgresRepository) ListPurchases(householdID uuid.UUID, f PurchaseFilter) (PurchasePage, error) {
	if f.Limit == 0 || f.Limit > 200 {
		f.Limit = 50
	}
	where, args := feedWhere(householdID, f.OwnerID, f.Query, f.From, f.To)
	page := PurchasePage{Items: []SharedPurchase{}, Limit: f.Limit, Offset: f.Offset}
	if err := r.conn.QueryRow(`SELECT COUNT(*)`+visibleShares+feedJoins+where, args...).Scan(&page.Total); err != nil {
		return PurchasePage{}, err
	}
	args = append(args, f.Limit, f.Offset)
	err := r.conn.Select(&page.Items, feedSelect+visibleShares+feedJoins+where+`
		ORDER BY p.purchased_at DESC NULLS LAST, p.created_at DESC
		LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return PurchasePage{}, err
	}
	return page, nil
}

func (r *PostgresRepository) Summary(householdID uuid.UUID, from, to *time.Time) (Summary, error) {
	where, args := feedWhere(householdID, nil, "", from, to)
	where += " AND p.status <> 'cancelled'"
	out := Summary{Members: []MemberTotal{}}
	err := r.conn.Select(&out.Members, `SELECT p.user_id, `+userName("u")+` AS user_name, p.currency,
			COUNT(*) AS count, COALESCE(SUM(p.price_cents), 0) AS price_cents,
			COALESCE(SUM(p.cashback_cents), 0) AS cashback_cents, COALESCE(SUM(p.refunded_cents), 0) AS refunded_cents`+
		visibleShares+feedJoins+where+`
		GROUP BY p.user_id, u.first_name, u.last_name, u.email, p.currency
		ORDER BY price_cents DESC`, args...)
	return out, err
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (r *PostgresRepository) requirePrivileged(householdID, actorID uuid.UUID) error {
	role, found, err := r.Role(actorID, householdID)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotMember
	}
	if !IsPrivileged(role) {
		return ErrForbidden
	}
	return nil
}
