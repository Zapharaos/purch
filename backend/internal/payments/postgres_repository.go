package payments

import (
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

const (
	accountCols       = `id, user_id, kind, parent_id, name, network, card_type, last4, color, archived, created_at, updated_at, logo_storage_key, logo_mime_type`
	paymentCols       = `id, purchase_id, user_id, account_id, method_id, amount_cents, base_amount_cents, due_date, paid, plan_id, installment_index, installment_count, note, channel, auto_generated, created_at`
	reimbursementCols = `id, purchase_id, user_id, debtor, amount_cents, expected_at, received_at, note, item_id, quantity, created_at`
)

// PostgresRepository implements Repository against PostgreSQL.
type PostgresRepository struct {
	db *sqlx.DB
}

// NewPostgresRepository returns a new PostgresRepository.
func NewPostgresRepository(db *sqlx.DB) Repository {
	return &PostgresRepository{db: db}
}

func affected(res sql.Result, err error, notFound error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return notFound
	}
	return nil
}

// ownsPurchase checks the purchase exists, is not deleted and belongs to the user.
func (r *PostgresRepository) ownsPurchase(userID, purchaseID uuid.UUID) error {
	var ok bool
	err := r.db.Get(&ok, `SELECT EXISTS(SELECT 1 FROM purchases WHERE id=$1 AND user_id=$2 AND deleted_at IS NULL)`, purchaseID, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPurchaseNotFound
	}
	return nil
}

// checkParent ensures a card's bank belongs to the user and is a bank.
func (r *PostgresRepository) checkParent(userID uuid.UUID, self *uuid.UUID, in AccountInput) error {
	if in.ParentID == nil {
		return nil
	}
	if self != nil && *self == *in.ParentID {
		return ErrAccountInvalid
	}
	var ok bool
	if err := r.db.Get(&ok, `SELECT EXISTS(SELECT 1 FROM payment_accounts WHERE id=$1 AND user_id=$2 AND kind='bank')`, *in.ParentID, userID); err != nil {
		return err
	}
	if !ok {
		return ErrAccountInvalid
	}
	return nil
}

// checkAccount ensures a payment's account belongs to the user.
func (r *PostgresRepository) checkAccount(userID uuid.UUID, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	var ok bool
	if err := r.db.Get(&ok, `SELECT EXISTS(SELECT 1 FROM payment_accounts WHERE id=$1 AND user_id=$2)`, *id, userID); err != nil {
		return err
	}
	if !ok {
		return ErrAccountInvalid
	}
	return nil
}

// ── Accounts ─────────────────────────────────────────────────────────────────

func fillAccounts(list []Account) {
	for i := range list {
		list[i].HasLogo = list[i].LogoStorageKey != ""
	}
}

func (r *PostgresRepository) ListAccounts(userID uuid.UUID) ([]Account, error) {
	out := []Account{}
	err := r.db.Select(&out, `SELECT `+accountCols+` FROM payment_accounts WHERE user_id=$1 ORDER BY kind, archived, lower(name)`, userID)
	fillAccounts(out)
	return out, err
}

func (r *PostgresRepository) GetAccount(userID, id uuid.UUID) (Account, error) {
	var a Account
	err := r.db.Get(&a, `SELECT `+accountCols+` FROM payment_accounts WHERE id=$1 AND user_id=$2`, id, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	a.HasLogo = a.LogoStorageKey != ""
	return a, err
}

func (r *PostgresRepository) SetAccountLogo(userID, id uuid.UUID, key, mimeType string) (string, error) {
	var prev string
	err := r.db.Get(&prev, `UPDATE payment_accounts a SET logo_storage_key=$3, logo_mime_type=$4, updated_at=NOW()
		FROM payment_accounts old WHERE a.id=$1 AND a.user_id=$2 AND old.id=a.id RETURNING old.logo_storage_key`, id, userID, key, mimeType)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return prev, err
}

func (r *PostgresRepository) CreateAccount(userID uuid.UUID, in AccountInput) (Account, error) {
	if err := r.checkParent(userID, nil, in); err != nil {
		return Account{}, err
	}
	var a Account
	err := r.db.Get(&a, `INSERT INTO payment_accounts (user_id, kind, parent_id, name, network, card_type, last4, color, archived)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+accountCols,
		userID, in.Kind, in.ParentID, in.Name, in.Network, in.CardType, in.Last4, in.Color, in.Archived)
	return a, err
}

func (r *PostgresRepository) UpdateAccount(userID, id uuid.UUID, in AccountInput) (Account, error) {
	if err := r.checkParent(userID, &id, in); err != nil {
		return Account{}, err
	}
	var a Account
	err := r.db.Get(&a, `UPDATE payment_accounts SET kind=$3, parent_id=$4, name=$5, network=$6, card_type=$7, last4=$8, color=$9, archived=$10, updated_at=NOW()
		WHERE id=$1 AND user_id=$2 RETURNING `+accountCols,
		id, userID, in.Kind, in.ParentID, in.Name, in.Network, in.CardType, in.Last4, in.Color, in.Archived)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	a.HasLogo = a.LogoStorageKey != ""
	return a, err
}

func (r *PostgresRepository) DeleteAccount(userID, id uuid.UUID) error {
	var used bool
	if err := r.db.Get(&used, `SELECT EXISTS (SELECT 1 FROM purchase_payments WHERE user_id=$1 AND account_id=$2)
		OR EXISTS (SELECT 1 FROM purchase_subscriptions WHERE user_id=$1 AND payment_splits @> jsonb_build_array(jsonb_build_object('accountId', $2::text)))`,
		userID, id); err != nil {
		return err
	}
	if used {
		return ErrAccountInUse
	}
	res, err := r.db.Exec(`DELETE FROM payment_accounts WHERE id=$1 AND user_id=$2`, id, userID)
	return affected(res, err, ErrNotFound)
}

// ── Payments ─────────────────────────────────────────────────────────────────

func (r *PostgresRepository) ListPayments(userID, purchaseID uuid.UUID) ([]Payment, error) {
	out := []Payment{}
	err := r.db.Select(&out, `SELECT `+paymentCols+` FROM purchase_payments WHERE purchase_id=$1 AND user_id=$2
		ORDER BY due_date, installment_index, created_at`, purchaseID, userID)
	return out, err
}

func (r *PostgresRepository) CreatePayments(userID, purchaseID uuid.UUID, rows []Payment) error {
	if err := r.ownsPurchase(userID, purchaseID); err != nil {
		return err
	}
	if len(rows) > 0 {
		if err := r.checkAccount(userID, rows[0].AccountID); err != nil {
			return err
		}
	}
	tx, err := r.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// A manual payment means the user took over the breakdown of this purchase:
	// the subscription's auto-generated ones are no longer recomputed.
	if _, err := tx.Exec(`UPDATE purchase_payments SET auto_generated=false WHERE purchase_id=$1 AND user_id=$2 AND auto_generated`, purchaseID, userID); err != nil {
		return err
	}
	for _, p := range rows {
		if _, err := tx.Exec(`INSERT INTO purchase_payments (id, purchase_id, user_id, account_id, method_id, amount_cents, due_date, paid, plan_id, installment_index, installment_count, note, channel, base_amount_cents)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
			p.ID, purchaseID, userID, p.AccountID, p.MethodID, p.AmountCents, p.DueDate, p.Paid, p.PlanID, p.InstallmentIndex, p.InstallmentCount, p.Note, p.Channel, p.BaseAmountCents); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *PostgresRepository) PatchPayment(userID, id uuid.UUID, patch PaymentPatch) error {
	if err := patch.Validate(); err != nil {
		return err
	}
	if err := r.checkAccount(userID, patch.AccountID); err != nil {
		return err
	}
	var due interface{}
	if patch.DueDate != nil && !patch.DueDate.IsZero() {
		due = *patch.DueDate
	}
	tx, err := r.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Editing the amount / account / channel of one payment takes over the whole
	// breakdown of the purchase (toggling paid or the date does not).
	if patch.AmountCents != nil || patch.AccountID != nil || patch.ClearAccount || patch.Channel != nil {
		if err := takeOver(tx, userID, id); err != nil {
			return err
		}
	}
	res, err := tx.Exec(`UPDATE purchase_payments SET paid=COALESCE($3, paid), due_date=COALESCE($4::date, due_date),
		amount_cents=COALESCE($5, amount_cents),
		account_id=CASE WHEN $7 THEN NULL ELSE COALESCE($6, account_id) END,
		channel=COALESCE($8, channel),
		base_amount_cents=CASE WHEN $10 THEN NULL ELSE COALESCE($9, base_amount_cents) END
		WHERE id=$1 AND user_id=$2`, id, userID, patch.Paid, due, patch.AmountCents, patch.AccountID, patch.ClearAccount, patch.Channel, patch.BaseAmountCents, patch.ClearBaseAmount)
	if err := affected(res, err, ErrNotFound); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) ReplacePayment(userID, purchaseID, id uuid.UUID, rows []Payment) error {
	if err := r.ownsPurchase(userID, purchaseID); err != nil {
		return err
	}
	if len(rows) > 0 {
		if err := r.checkAccount(userID, rows[0].AccountID); err != nil {
			return err
		}
	}
	tx, err := r.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := takeOver(tx, userID, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM purchase_payments WHERE user_id=$2 AND purchase_id=$3
		AND (id=$1 OR plan_id=(SELECT plan_id FROM purchase_payments WHERE id=$1 AND user_id=$2 AND purchase_id=$3))`, id, userID, purchaseID)
	if err := affected(res, err, ErrNotFound); err != nil {
		return err
	}
	for _, p := range rows {
		if _, err := tx.Exec(`INSERT INTO purchase_payments (id, purchase_id, user_id, account_id, method_id, amount_cents, due_date, paid, plan_id, installment_index, installment_count, note, channel, base_amount_cents)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
			p.ID, purchaseID, userID, p.AccountID, p.MethodID, p.AmountCents, p.DueDate, p.Paid, p.PlanID, p.InstallmentIndex, p.InstallmentCount, p.Note, p.Channel, p.BaseAmountCents); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// takeOver flags every payment of the purchase of payment id as user-managed.
func takeOver(tx *sqlx.Tx, userID, id uuid.UUID) error {
	_, err := tx.Exec(`UPDATE purchase_payments SET auto_generated=false
		WHERE user_id=$2 AND auto_generated AND purchase_id=(SELECT purchase_id FROM purchase_payments WHERE id=$1 AND user_id=$2)`, id, userID)
	return err
}

func (r *PostgresRepository) DeletePayment(userID, id uuid.UUID, wholePlan bool) error {
	tx, err := r.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Deleting one payment takes over the breakdown of the purchase.
	if err := takeOver(tx, userID, id); err != nil {
		return err
	}
	q := `DELETE FROM purchase_payments WHERE id=$1 AND user_id=$2`
	if wholePlan {
		q = `DELETE FROM purchase_payments WHERE user_id=$2 AND (id=$1 OR plan_id=(SELECT plan_id FROM purchase_payments WHERE id=$1 AND user_id=$2))`
	}
	res, err := tx.Exec(q, id, userID)
	if err := affected(res, err, ErrNotFound); err != nil {
		return err
	}
	return tx.Commit()
}

// ── Reimbursements ───────────────────────────────────────────────────────────

func (r *PostgresRepository) ListReimbursements(userID, purchaseID uuid.UUID) ([]Reimbursement, error) {
	out := []Reimbursement{}
	err := r.db.Select(&out, `SELECT `+reimbursementCols+` FROM purchase_reimbursements WHERE purchase_id=$1 AND user_id=$2
		ORDER BY created_at`, purchaseID, userID)
	return out, err
}

func (r *PostgresRepository) ListPendingReimbursements(userID uuid.UUID) ([]Reimbursement, error) {
	out := []Reimbursement{}
	err := r.db.Select(&out, `SELECT rb.id, rb.purchase_id, rb.user_id, rb.debtor, rb.amount_cents, rb.expected_at, rb.received_at, rb.note, rb.item_id, rb.quantity, rb.created_at,
			p.label AS purchase_label, p.currency AS purchase_currency
		FROM purchase_reimbursements rb JOIN purchases p ON p.id = rb.purchase_id AND p.deleted_at IS NULL
		WHERE rb.user_id=$1 AND rb.received_at IS NULL
		ORDER BY lower(rb.debtor), rb.expected_at NULLS LAST, rb.created_at`, userID)
	return out, err
}

func (r *PostgresRepository) CreateReimbursement(userID, purchaseID uuid.UUID, in ReimbursementInput) (Reimbursement, error) {
	if err := r.ownsPurchase(userID, purchaseID); err != nil {
		return Reimbursement{}, err
	}
	if err := r.checkItem(purchaseID, in.ItemID); err != nil {
		return Reimbursement{}, err
	}
	var rb Reimbursement
	err := r.db.Get(&rb, `INSERT INTO purchase_reimbursements (purchase_id, user_id, debtor, amount_cents, expected_at, received_at, note, item_id, quantity)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+reimbursementCols,
		purchaseID, userID, in.Debtor, in.AmountCents, in.ExpectedAt, in.ReceivedAt, in.Note, in.ItemID, in.Quantity)
	return rb, err
}

func (r *PostgresRepository) UpdateReimbursement(userID, purchaseID, id uuid.UUID, in ReimbursementInput) (Reimbursement, error) {
	if err := r.checkItem(purchaseID, in.ItemID); err != nil {
		return Reimbursement{}, err
	}
	var rb Reimbursement
	err := r.db.Get(&rb, `UPDATE purchase_reimbursements SET debtor=$4, amount_cents=$5, expected_at=$6, received_at=$7, note=$8, item_id=$9, quantity=$10
		WHERE id=$1 AND user_id=$2 AND purchase_id=$3 RETURNING `+reimbursementCols,
		id, userID, purchaseID, in.Debtor, in.AmountCents, in.ExpectedAt, in.ReceivedAt, in.Note, in.ItemID, in.Quantity)
	if errors.Is(err, sql.ErrNoRows) {
		return Reimbursement{}, ErrReimbursementNotFound
	}
	return rb, err
}

// checkItem ensures an article belongs to the purchase.
func (r *PostgresRepository) checkItem(purchaseID uuid.UUID, itemID *uuid.UUID) error {
	if itemID == nil {
		return nil
	}
	var ok bool
	if err := r.db.Get(&ok, `SELECT EXISTS(SELECT 1 FROM purchase_items WHERE id=$1 AND purchase_id=$2)`, *itemID, purchaseID); err != nil {
		return err
	}
	if !ok {
		return ErrItemInvalid
	}
	return nil
}

func (r *PostgresRepository) PatchReimbursement(userID, id uuid.UUID, patch ReimbursementPatch) error {
	var received interface{}
	if patch.Received {
		received = patch.ReceivedAt
	}
	res, err := r.db.Exec(`UPDATE purchase_reimbursements SET received_at=$3::date WHERE id=$1 AND user_id=$2`, id, userID, received)
	return affected(res, err, ErrReimbursementNotFound)
}

func (r *PostgresRepository) DeleteReimbursement(userID, id uuid.UUID) error {
	res, err := r.db.Exec(`DELETE FROM purchase_reimbursements WHERE id=$1 AND user_id=$2`, id, userID)
	return affected(res, err, ErrReimbursementNotFound)
}
