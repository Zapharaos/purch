package notifications

import (
	"encoding/json"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

const table = "notifications"

const (
	DefaultLimit = 25
	MaxLimit     = 100
)

// settledStatuses is purchases.SettledStatuses as a SQL literal (keep in sync).
const settledStatuses = `('refunded', 'closed', 'cancelled')`

type PostgresRepository struct {
	conn *sqlx.DB
}

func NewPostgresRepository(dbClient *sqlx.DB) Repository {
	return &PostgresRepository{conn: dbClient}
}

const selectColumns = `n.id, n.user_id, n.type, n.purchase_id, n.subscription_id, n.data,
	n.read_at, n.created_at,
	COALESCE(p.label, '') AS purchase_label,
	COALESCE(s.label, '') AS subscription_label`

const fromJoins = ` FROM ` + table + ` n
	LEFT JOIN purchases p              ON p.id = n.purchase_id
	LEFT JOIN purchase_subscriptions s ON s.id = n.subscription_id`

// visible hides deleted notifications and those about a (soft-)deleted purchase.
const visible = ` n.deleted_at IS NULL AND (n.purchase_id IS NULL OR p.deleted_at IS NULL)`

func (r *PostgresRepository) List(userID uuid.UUID, onlyUnread bool, limit, offset uint64) (ListResult, error) {
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}

	var total, unread int64
	if err := r.conn.QueryRow(
		`SELECT count(*), count(*) FILTER (WHERE n.read_at IS NULL)`+fromJoins+
			` WHERE n.user_id = $1 AND`+visible,
		userID,
	).Scan(&total, &unread); err != nil {
		return ListResult{}, err
	}

	query := `SELECT ` + selectColumns + fromJoins + ` WHERE n.user_id = $1 AND` + visible
	if onlyUnread {
		query += ` AND n.read_at IS NULL`
	}
	query += ` ORDER BY n.created_at DESC LIMIT $2 OFFSET $3`

	rows, err := r.conn.Queryx(query, userID, limit, offset)
	if err != nil {
		return ListResult{}, err
	}
	defer rows.Close()

	items := make([]Notification, 0)
	for rows.Next() {
		var n Notification
		if err := rows.StructScan(&n); err != nil {
			return ListResult{}, err
		}
		items = append(items, n)
	}
	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}

	return ListResult{Items: items, Total: total, Unread: unread, Limit: limit, Offset: offset}, nil
}

func (r *PostgresRepository) CountUnread(userID uuid.UUID) (int64, error) {
	var count int64
	err := r.conn.QueryRow(
		`SELECT count(*)`+fromJoins+` WHERE n.user_id = $1 AND n.read_at IS NULL AND`+visible, userID,
	).Scan(&count)
	return count, err
}

func (r *PostgresRepository) MarkRead(userID, id uuid.UUID) error {
	result, err := r.conn.Exec(
		`UPDATE `+table+` SET read_at = COALESCE(read_at, $1)
		 WHERE id = $2 AND user_id = $3 AND deleted_at IS NULL`,
		utils.GetNowTZ(), id, userID,
	)
	if err != nil {
		return err
	}
	return requireOne(result.RowsAffected())
}

func (r *PostgresRepository) MarkAllRead(userID uuid.UUID) error {
	_, err := r.conn.Exec(
		`UPDATE `+table+` SET read_at = $1 WHERE user_id = $2 AND read_at IS NULL AND deleted_at IS NULL`,
		utils.GetNowTZ(), userID,
	)
	return err
}

// Delete hides the notification (soft delete) so the reminders job, which dedupes on
// existing rows, does not emit it again.
func (r *PostgresRepository) Delete(userID, id uuid.UUID) error {
	now := utils.GetNowTZ()
	result, err := r.conn.Exec(
		`UPDATE `+table+` SET deleted_at = $1, read_at = COALESCE(read_at, $1)
		 WHERE id = $2 AND user_id = $3 AND deleted_at IS NULL`,
		now, id, userID,
	)
	if err != nil {
		return err
	}
	return requireOne(result.RowsAffected())
}

// reminderQuery is an INSERT … SELECT statement producing one reminder type, with
// the settings it binds (Postgres rejects bound parameters a statement does not use,
// so each query declares its own).
type reminderQuery struct {
	sql  string
	args func(today string, s ReminderSettings, lookback time.Time) []any
}

// reminderQueries derive a dedupe key from what makes each reminder distinct (e.g.
// the expected refund date: moving it later re-arms the reminder) and rely on the
// unique (user_id, dedupe_key) index to stay idempotent.
var reminderQueries = []reminderQuery{
	// Expected refund date passed, purchase not settled.
	{
		sql: `INSERT INTO notifications (user_id, type, purchase_id, data, dedupe_key)
	 SELECT p.user_id, '` + TypeRefundOverdue + `', p.id,
	        jsonb_build_object('expectedRefundAt', p.expected_refund_at,
	                           'amountCents', GREATEST(p.price_cents - p.refunded_cents, 0),
	                           'currency', p.currency),
	        '` + TypeRefundOverdue + `:' || p.id || ':' || p.expected_refund_at
	 FROM purchases p
	 WHERE p.deleted_at IS NULL
	   AND p.expected_refund_at IS NOT NULL AND p.expected_refund_at < $1::date
	   AND p.status NOT IN ` + settledStatuses + `
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(today string, _ ReminderSettings, _ time.Time) []any { return []any{today} },
	},

	// Cashback still expected/waiting long after the purchase.
	{
		sql: `INSERT INTO notifications (user_id, type, purchase_id, data, dedupe_key)
	 SELECT p.user_id, '` + TypeCashbackPending + `', p.id,
	        jsonb_build_object('cashbackCents', p.cashback_cents, 'currency', p.currency,
	                           'cashbackStatus', p.cashback_status, 'purchasedAt', p.purchased_at,
	                           'days', $1::date - p.purchased_at),
	        '` + TypeCashbackPending + `:' || p.id || ':' || p.cashback_status
	 FROM purchases p
	 WHERE p.deleted_at IS NULL
	   AND p.cashback_status IN ('expected', 'waiting') AND p.cashback_cents > 0
	   AND p.status <> 'cancelled'
	   AND p.purchased_at <= $1::date - $2::int
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(today string, s ReminderSettings, _ time.Time) []any { return []any{today, s.CashbackPendingDays} },
	},

	// Active subscription about to generate its next purchase (per-subscription
	// remind_days_before; 0 = off). Occurrences inside the trial cost 0.
	{
		sql: `INSERT INTO notifications (user_id, type, subscription_id, data, dedupe_key)
	 SELECT s.user_id, '` + TypeSubscriptionUpcoming + `', s.id,
	        jsonb_build_object('nextOccurrenceAt', s.next_occurrence_at,
	                           'amountCents', CASE WHEN s.trial_end_at > s.next_occurrence_at THEN 0 ELSE s.amount_cents END,
	                           'currency', s.currency),
	        '` + TypeSubscriptionUpcoming + `:' || s.id || ':' || s.next_occurrence_at
	 FROM purchase_subscriptions s
	 WHERE s.status = 'active' AND s.remind_days_before > 0
	   AND s.next_occurrence_at BETWEEN $1::date AND $1::date + s.remind_days_before
	   AND (s.end_at IS NULL OR s.end_at >= s.next_occurrence_at)
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(today string, _ ReminderSettings, _ time.Time) []any { return []any{today} },
	},

	// Trial ending soon (trial_end_at - remind_days_before reached).
	{
		sql: `INSERT INTO notifications (user_id, type, subscription_id, data, dedupe_key)
	 SELECT s.user_id, '` + TypeSubscriptionTrialEnding + `', s.id,
	        jsonb_build_object('trialEndAt', s.trial_end_at, 'amountCents', s.amount_cents,
	                           'currency', s.currency, 'days', s.trial_end_at - $1::date),
	        '` + TypeSubscriptionTrialEnding + `:' || s.id || ':' || s.trial_end_at
	 FROM purchase_subscriptions s
	 WHERE s.status = 'active' AND s.remind_days_before > 0 AND s.trial_end_at IS NOT NULL
	   AND s.trial_end_at BETWEEN $1::date AND $1::date + s.remind_days_before
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(today string, _ ReminderSettings, _ time.Time) []any { return []any{today} },
	},

	// Purchase recently generated from a subscription.
	{
		sql: `INSERT INTO notifications (user_id, type, purchase_id, subscription_id, data, dedupe_key)
	 SELECT p.user_id, '` + TypeSubscriptionGenerated + `', p.id, p.subscription_id,
	        jsonb_build_object('amountCents', p.price_cents, 'currency', p.currency,
	                           'purchasedAt', p.purchased_at),
	        '` + TypeSubscriptionGenerated + `:' || p.id
	 FROM purchases p
	 WHERE p.deleted_at IS NULL AND p.subscription_id IS NOT NULL AND p.created_at >= $1
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(_ string, _ ReminderSettings, lookback time.Time) []any { return []any{lookback} },
	},

	// Return deadline coming up for a purchase that is still open.
	{
		sql: `INSERT INTO notifications (user_id, type, purchase_id, data, dedupe_key)
	 SELECT p.user_id, '` + TypeReturnDeadline + `', p.id,
	        jsonb_build_object('returnDeadline', p.return_deadline, 'days', p.return_deadline - $1::date,
	                           'amountCents', p.price_cents, 'currency', p.currency),
	        '` + TypeReturnDeadline + `:' || p.id || ':' || p.return_deadline
	 FROM purchases p
	 WHERE p.deleted_at IS NULL
	   AND p.return_deadline BETWEEN $1::date AND $1::date + $2::int
	   AND p.status NOT IN ` + settledStatuses + `
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(today string, s ReminderSettings, _ time.Time) []any { return []any{today, s.ReturnDeadlineDays} },
	},

	// Warranty ending soon (not for cancelled / refunded purchases).
	{
		sql: `INSERT INTO notifications (user_id, type, purchase_id, data, dedupe_key)
	 SELECT p.user_id, '` + TypeWarrantyExpiring + `', p.id,
	        jsonb_build_object('warrantyUntil', p.warranty_until, 'days', p.warranty_until - $1::date),
	        '` + TypeWarrantyExpiring + `:' || p.id || ':' || p.warranty_until
	 FROM purchases p
	 WHERE p.deleted_at IS NULL
	   AND p.warranty_until BETWEEN $1::date AND $1::date + $2::int
	   AND p.status NOT IN ('cancelled', 'refunded')
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(today string, s ReminderSettings, _ time.Time) []any { return []any{today, s.WarrantyExpiringDays} },
	},

	// Document forwarded by e-mail, read and waiting in the inbox.
	{
		sql: `INSERT INTO notifications (user_id, type, data, dedupe_key)
	 SELECT d.user_id, '` + TypeDraftReady + `',
	        jsonb_build_object('draftId', d.id, 'fileName', d.file_name,
	                           'label', coalesce(d.suggestion->>'label', ''), 'subject', d.email_subject),
	        '` + TypeDraftReady + `:' || d.id
	 FROM document_drafts d
	 WHERE d.source = 'email' AND d.status IN ('ready', 'failed') AND d.created_at >= $1
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(_ string, _ ReminderSettings, lookback time.Time) []any { return []any{lookback} },
	},

	// Sign-in from an unusual country (flagged at login time).
	{
		sql: `INSERT INTO notifications (user_id, type, data, dedupe_key)
	 SELECT e.user_id, '` + TypeLoginSuspicious + `',
	        jsonb_build_object('countryCode', COALESCE(e.country_code, ''),
	                           'userAgent', COALESCE(e.user_agent, ''), 'occurredAt', e.occurred_at),
	        '` + TypeLoginSuspicious + `:' || e.id
	 FROM auth_events e
	 WHERE e.event_type = 'login_suspicious' AND e.user_id IS NOT NULL AND e.occurred_at >= $1
	 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		args: func(_ string, _ ReminderSettings, lookback time.Time) []any { return []any{lookback} },
	},
}

func (r *PostgresRepository) GenerateReminders(s ReminderSettings) (int64, error) {
	today := s.Today.Format(utils.DateLayout)
	lookback := s.Today.AddDate(0, 0, -max(s.LookbackDays, 1))

	tx, err := r.conn.Beginx()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var created int64
	for _, q := range reminderQueries {
		res, err := tx.Exec(q.sql, q.args(today, s, lookback)...)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		created += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return created, nil
}

func (r *PostgresRepository) PurgeRead(olderThanDays int) (int64, error) {
	if olderThanDays <= 0 {
		return 0, nil
	}
	cutoff := utils.GetNowTZ().Add(-time.Duration(olderThanDays) * 24 * time.Hour)
	res, err := r.conn.Exec(
		`DELETE FROM `+table+` WHERE COALESCE(deleted_at, read_at) < $1`, cutoff,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// requireOne maps "no row affected" to ErrNotFound.
func requireOne(affected int64, err error) error {
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// Create emits one event notification (see Repository.Create).
func (r *PostgresRepository) Create(userID uuid.UUID, ntype string, data any, dedupeKey string) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = r.conn.Exec(
		`INSERT INTO `+table+` (user_id, type, data, dedupe_key) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (user_id, dedupe_key) DO NOTHING`,
		userID, ntype, payload, dedupeKey,
	)
	return err
}
