package events

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

type PostgresRepository struct {
	db *sqlx.DB
}

func NewPostgresRepository(db *sqlx.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) CountLoginsByCountry(userID *uuid.UUID) ([]LoginCountryStats, error) {
	query := `
		SELECT country_code,
		       COUNT(*) AS count,
		       COUNT(*) FILTER (WHERE event_type = 'login_suspicious') AS suspicious_count
		FROM auth_events
		WHERE country_code IS NOT NULL
		  AND event_type IN ('login_success', 'login_suspicious')`
	args := []any{}
	if userID != nil {
		query += ` AND user_id = $1`
		args = append(args, *userID)
	}
	query += ` GROUP BY country_code ORDER BY count DESC`

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []LoginCountryStats
	for rows.Next() {
		var s LoginCountryStats
		if err := rows.Scan(&s.CountryCode, &s.Count, &s.SuspiciousCount); err != nil {
			return nil, err
		}
		results = append(results, s)
	}
	return results, rows.Err()
}

func (r *PostgresRepository) ListSuspiciousLogins(filter SuspiciousLoginFilter) (SuspiciousLoginPage, error) {
	args := []any{}
	argN := 1
	nextArg := func(v any) string {
		s := fmt.Sprintf("$%d", argN)
		args = append(args, v)
		argN++
		return s
	}

	cond := "WHERE ae.event_type = 'login_suspicious'"
	if filter.From != nil {
		cond += " AND ae.occurred_at >= " + nextArg(*filter.From)
	}
	if filter.To != nil {
		cond += " AND ae.occurred_at <= " + nextArg(*filter.To)
	}

	var total int
	if err := r.db.QueryRow(
		"SELECT COUNT(*) FROM auth_events ae "+cond, args...,
	).Scan(&total); err != nil {
		return SuspiciousLoginPage{}, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize

	query := fmt.Sprintf(`
		SELECT ae.id, ae.user_id, ae.country_code, ae.user_agent, ae.occurred_at,
		       u.email, u.first_name, u.last_name
		FROM auth_events ae
		LEFT JOIN users u ON u.id = ae.user_id
		%s
		ORDER BY ae.occurred_at DESC
		LIMIT %s OFFSET %s`, cond, nextArg(pageSize), nextArg(offset))

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return SuspiciousLoginPage{}, err
	}
	defer rows.Close()

	out := make([]SuspiciousLoginRecord, 0, pageSize)
	for rows.Next() {
		var rec SuspiciousLoginRecord
		if err := rows.Scan(
			&rec.EventID, &rec.UserID, &rec.CountryCode, &rec.UserAgent, &rec.OccurredAt,
			&rec.UserEmail, &rec.UserFirstName, &rec.UserLastName,
		); err != nil {
			return SuspiciousLoginPage{}, err
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return SuspiciousLoginPage{}, err
	}
	return SuspiciousLoginPage{Items: out, Total: total, Page: page, PageSize: pageSize}, nil
}

func (r *PostgresRepository) ListAuthEvents(filter AuthEventFilter) (AuthEventPage, error) {
	args := []any{}
	nextArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	from := ` FROM auth_events ae
		LEFT JOIN users u ON u.id = ae.user_id
		LEFT JOIN users target ON target.id = ae.resource_id AND ae.resource_type = 'user'
		WHERE TRUE`
	if filter.UserID != nil {
		id := nextArg(*filter.UserID)
		from += " AND (ae.user_id = " + id + " OR ae.resource_type = 'user' AND ae.resource_id = " + id + ")"
	}
	if len(filter.Types) > 0 {
		from += " AND ae.event_type = ANY(" + nextArg(pq.Array(filter.Types)) + ")"
	}
	if filter.Status != "" {
		from += " AND ae.status = " + nextArg(filter.Status)
	}
	if filter.From != nil {
		from += " AND ae.occurred_at >= " + nextArg(*filter.From)
	}
	if filter.To != nil {
		from += " AND ae.occurred_at <= " + nextArg(*filter.To)
	}
	if filter.Search != "" {
		// The hashes still find a deleted account, and an IP whose plain value was cleared.
		part, exact := nextArg("%"+filter.Search+"%"), nextArg(filter.Search)
		from += " AND (u.email ILIKE " + part + " OR target.email ILIKE " + part +
			" OR ae.ip_raw = " + exact + " OR ae.resource_id::text = " + exact +
			" OR ae.email_hash = " + nextArg(hashEmail(filter.Search)) + " OR ae.ip_hash = " + nextArg(HashIP(filter.Search)) + ")"
	}

	page := max(filter.Page, 1)
	pageSize := min(filter.PageSize, 100)
	if pageSize < 1 {
		pageSize = 20
	}

	var total int
	if err := r.db.QueryRow("SELECT COUNT(*)"+from, args...).Scan(&total); err != nil {
		return AuthEventPage{}, err
	}

	rows, err := r.db.Query(`
		SELECT ae.id, ae.user_id, ae.email_hash, ae.event_type, ae.ip_raw, ae.ip_hash, ae.user_agent, ae.country_code,
		       ae.occurred_at, ae.expires_at, ae.status, ae.resource_type, ae.resource_id, ae.metadata,
		       COALESCE(u.email, ''), TRIM(CONCAT(u.first_name, ' ', u.last_name)), COALESCE(target.email, '')`+from+`
		ORDER BY ae.occurred_at DESC, ae.id
		LIMIT `+nextArg(pageSize)+` OFFSET `+nextArg((page-1)*pageSize), args...)
	if err != nil {
		return AuthEventPage{}, err
	}
	defer rows.Close()

	items := make([]AuthEvent, 0, pageSize)
	for rows.Next() {
		var ev AuthEvent
		var metadata []byte
		if err := rows.Scan(
			&ev.ID, &ev.UserID, &ev.EmailHash, &ev.EventType,
			&ev.IPRaw, &ev.IPHash, &ev.UserAgent, &ev.CountryCode,
			&ev.OccurredAt, &ev.ExpiresAt, &ev.Status, &ev.ResourceType, &ev.ResourceID, &metadata,
			&ev.UserEmail, &ev.UserName, &ev.TargetEmail,
		); err != nil {
			return AuthEventPage{}, err
		}
		if len(metadata) > 0 {
			if err := json.Unmarshal(metadata, &ev.Metadata); err != nil {
				return AuthEventPage{}, err
			}
		}
		items = append(items, ev)
	}
	if err := rows.Err(); err != nil {
		return AuthEventPage{}, err
	}
	return AuthEventPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (r *PostgresRepository) Log(event AuthEvent) error {
	var metadata any
	if len(event.Metadata) > 0 {
		data, err := json.Marshal(event.Metadata)
		if err != nil {
			return err
		}
		metadata = string(data)
	}
	_, err := r.db.Exec(`
		INSERT INTO auth_events
			(id, user_id, email_hash, event_type, ip_raw, ip_hash, user_agent, country_code, occurred_at, expires_at,
			 status, resource_type, resource_id, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		uuid.New(), event.UserID, event.EmailHash, event.EventType,
		event.IPRaw, event.IPHash, event.UserAgent, event.CountryCode,
		time.Now(), time.Now().Add(365*24*time.Hour),
		event.Status, event.ResourceType, event.ResourceID, metadata,
	)
	return err
}
