package documents

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const (
	DefaultLimit = 25
	MaxLimit     = 100
)

type PostgresRepository struct {
	conn *sqlx.DB
}

func NewPostgresRepository(db *sqlx.DB) Repository {
	return &PostgresRepository{conn: db}
}

const draftColumns = `id, user_id, source, status, file_name, mime_type, size_bytes, storage_key,
	email_from, email_subject, email_date, email_text, suggestion, model, error, attempts, purchase_id,
	created_at, updated_at`

// ── Library ───────────────────────────────────────────────────────────────────

func (r *PostgresRepository) ListDocuments(userID uuid.UUID, f DocumentFilter) (DocumentPage, error) {
	if f.Limit == 0 {
		f.Limit = DefaultLimit
	}
	if f.Limit > MaxLimit {
		f.Limit = MaxLimit
	}

	where := []string{"a.user_id = $1", "p.deleted_at IS NULL"}
	args := []any{userID}
	q := strings.TrimSpace(f.Query)
	snippet := "''"
	if q != "" {
		args = append(args, q, "%"+q+"%")
		n := len(args)
		where = append(where, "(to_tsvector('simple', coalesce(a.extracted_text, '')) @@ websearch_to_tsquery('simple', $"+strconv.Itoa(n-1)+
			") OR a.file_name ILIKE $"+strconv.Itoa(n)+" OR p.label ILIKE $"+strconv.Itoa(n)+")")
		snippet = "ts_headline('simple', coalesce(a.extracted_text, ''), websearch_to_tsquery('simple', $" + strconv.Itoa(n-1) +
			"), 'StartSel=«, StopSel=», MaxWords=18, MinWords=6, MaxFragments=1')"
	}
	if len(f.Types) > 0 {
		placeholders := make([]string, len(f.Types))
		for i, t := range f.Types {
			args = append(args, t)
			placeholders[i] = "$" + strconv.Itoa(len(args))
		}
		where = append(where, "a.type IN ("+strings.Join(placeholders, ", ")+")")
	}

	from := ` FROM purchase_attachments a
		JOIN purchases p ON p.id = a.purchase_id
		LEFT JOIN shared_references pl ON pl.id = p.platform_id
		WHERE ` + strings.Join(where, " AND ")

	var total int64
	if err := r.conn.Get(&total, `SELECT count(*)`+from, args...); err != nil {
		return DocumentPage{}, err
	}

	args = append(args, f.Limit, f.Offset)
	rows := []Document{}
	err := r.conn.Select(&rows, `SELECT a.id, a.purchase_id, a.type, a.label, a.file_name, a.mime_type, a.size_bytes,
			a.text_status, a.created_at, p.label AS purchase_label, p.purchased_at,
			coalesce(pl.name, '') AS platform, `+snippet+` AS snippet`+from+`
		ORDER BY p.purchased_at DESC, a.created_at DESC
		LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return DocumentPage{}, err
	}
	// ts_headline returns the start of the text when nothing matched (file name or
	// label hit): drop it rather than show an unrelated extract.
	for i := range rows {
		if !strings.Contains(rows[i].Snippet, "«") {
			rows[i].Snippet = ""
		}
	}
	return DocumentPage{Items: rows, Total: total, Limit: f.Limit, Offset: f.Offset}, nil
}

// ── Drafts ────────────────────────────────────────────────────────────────────

func (r *PostgresRepository) CreateDraft(d Draft) error {
	now := utils.GetNowTZ()
	_, err := r.conn.Exec(`INSERT INTO document_drafts
		(id, user_id, source, status, file_name, mime_type, size_bytes, storage_key,
		 email_from, email_subject, email_date, email_text, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)`,
		d.ID, d.UserID, d.Source, StatusProcessing, d.FileName, d.MimeType, d.SizeBytes, d.StorageKey,
		d.EmailFrom, d.EmailSubject, d.EmailDate, d.EmailText, now)
	return err
}

func (r *PostgresRepository) GetDraft(userID, id uuid.UUID) (Draft, bool, error) {
	var d Draft
	err := r.conn.Get(&d, `SELECT `+draftColumns+` FROM document_drafts WHERE id = $1 AND user_id = $2`, id, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, false, nil
	}
	return d, err == nil, err
}

func (r *PostgresRepository) ListDrafts(userID uuid.UUID, statuses []string) ([]Draft, error) {
	out := []Draft{}
	query := `SELECT ` + draftColumns + ` FROM document_drafts WHERE user_id = $1`
	args := []any{userID}
	if len(statuses) > 0 {
		query += ` AND status = ANY($2)`
		args = append(args, pq.Array(statuses))
	}
	query += ` ORDER BY created_at DESC LIMIT 200`
	err := r.conn.Select(&out, query, args...)
	return out, err
}

func (r *PostgresRepository) CountOpenDrafts(userID uuid.UUID) (int64, error) {
	var n int64
	err := r.conn.Get(&n, `SELECT count(*) FROM document_drafts WHERE user_id = $1 AND status <> 'done'`, userID)
	return n, err
}

func (r *PostgresRepository) SaveResult(id uuid.UUID, status string, suggestion json.RawMessage, model, errCode string) error {
	var sug any
	if len(suggestion) > 0 {
		sug = []byte(suggestion)
	}
	_, err := r.conn.Exec(`UPDATE document_drafts
		SET status = $2, suggestion = $3, model = $4, error = $5, updated_at = $6
		WHERE id = $1 AND status = 'processing'`,
		id, status, sug, model, errCode, utils.GetNowTZ())
	return err
}

func (r *PostgresRepository) MarkProcessing(userID, id uuid.UUID) error {
	res, err := r.conn.Exec(`UPDATE document_drafts
		SET status = 'processing', error = '', attempts = attempts + 1, updated_at = $3
		WHERE id = $1 AND user_id = $2 AND status IN ('ready', 'failed')`, id, userID, utils.GetNowTZ())
	if err != nil {
		return err
	}
	return requireOne(res, ErrDraftNotOpen)
}

func (r *PostgresRepository) MarkDone(userID, id, purchaseID uuid.UUID) error {
	res, err := r.conn.Exec(`UPDATE document_drafts
		SET status = 'done', purchase_id = $3, updated_at = $4
		WHERE id = $1 AND user_id = $2 AND status <> 'done'`, id, userID, purchaseID, utils.GetNowTZ())
	if err != nil {
		return err
	}
	return requireOne(res, ErrDraftNotOpen)
}

func (r *PostgresRepository) DeleteDraft(userID, id uuid.UUID) (Draft, error) {
	var d Draft
	err := r.conn.Get(&d, `DELETE FROM document_drafts WHERE id = $1 AND user_id = $2 RETURNING `+draftColumns, id, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, ErrDraftNotFound
	}
	return d, err
}

func (r *PostgresRepository) ListProcessing(limit uint64) ([]Draft, error) {
	out := []Draft{}
	err := r.conn.Select(&out, `SELECT `+draftColumns+` FROM document_drafts
		WHERE status = 'processing' ORDER BY created_at LIMIT $1`, limit)
	return out, err
}

// ── Inbound address ───────────────────────────────────────────────────────────

func (r *PostgresRepository) InboxToken(userID uuid.UUID) (string, error) {
	var token string
	err := r.conn.Get(&token, `SELECT token FROM inbox_tokens WHERE user_id = $1`, userID)
	if err == nil {
		return token, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	token = newToken()
	_, err = r.conn.Exec(`INSERT INTO inbox_tokens (user_id, token) VALUES ($1, $2)
		ON CONFLICT (user_id) DO NOTHING`, userID, token)
	if err != nil {
		return "", err
	}
	// A concurrent first call may have won the insert: read back the stored token.
	err = r.conn.Get(&token, `SELECT token FROM inbox_tokens WHERE user_id = $1`, userID)
	return token, err
}

func (r *PostgresRepository) RotateInboxToken(userID uuid.UUID) (string, error) {
	token := newToken()
	_, err := r.conn.Exec(`INSERT INTO inbox_tokens (user_id, token) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET token = EXCLUDED.token, created_at = NOW()`, userID, token)
	return token, err
}

func (r *PostgresRepository) UserByInboxToken(token string) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := r.conn.Get(&id, `SELECT user_id FROM inbox_tokens WHERE token = $1`, strings.ToLower(token))
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// newToken returns 16 random bytes as lowercase hex (unguessable, e-mail safe).
func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func requireOne(res sql.Result, notFound error) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound
	}
	return nil
}
