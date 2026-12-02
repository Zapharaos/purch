package purchases

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// ErrPaymentSplitsInvalid: the default payment breakdown of a subscription is invalid.
var ErrPaymentSplitsInvalid = errors.New("subscription-payment-splits-invalid")

// Payment channels (mirrors purchase_payments_channel_check and payments.Channel*).
var validPaymentChannels = map[string]struct{}{
	"": {}, "card": {}, "direct_debit": {}, "transfer": {}, "wallet": {}, "cash": {}, "other": {},
}

// MaxPaymentSplits bounds the default breakdown of a subscription.
const MaxPaymentSplits = 8

// PaymentSplit is one line of a subscription's default payment breakdown: an
// account (card, current account, wallet…) with a channel and a fixed amount in
// the subscription currency, or the remaining amount when AmountCents is 0.
type PaymentSplit struct {
	AccountID   *uuid.UUID `json:"accountId,omitempty"`
	Channel     string     `json:"channel"`
	AmountCents int64      `json:"amountCents"`
}

// PaymentSplits is stored as jsonb on the subscription.
type PaymentSplits []PaymentSplit

// Value implements driver.Valuer.
func (s PaymentSplits) Value() (driver.Value, error) {
	if s == nil {
		s = PaymentSplits{}
	}
	b, err := json.Marshal(s)
	return string(b), err
}

// Scan implements sql.Scanner.
func (s *PaymentSplits) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case nil:
		*s = PaymentSplits{}
		return nil
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return fmt.Errorf("payment splits: unsupported type %T", src)
	}
	out := PaymentSplits{}
	if err := json.Unmarshal(b, &out); err != nil {
		return err
	}
	*s = out
	return nil
}

// Validate checks the breakdown: bounded size, known channels, positive fixed
// amounts and at most one "remaining amount" line.
func (s PaymentSplits) Validate() error {
	if len(s) > MaxPaymentSplits {
		return ErrPaymentSplitsInvalid
	}
	remaining := 0
	for _, p := range s {
		if _, ok := validPaymentChannels[p.Channel]; !ok {
			return ErrPaymentSplitsInvalid
		}
		if p.AmountCents < 0 || p.AmountCents > 1_000_000_000_00 {
			return ErrPaymentSplitsInvalid
		}
		if p.AmountCents == 0 {
			remaining++
		}
	}
	if remaining > 1 {
		return ErrPaymentSplitsInvalid
	}
	return nil
}

// SplitAmounts distributes total over the breakdown: fixed amounts first (capped
// so the sum never exceeds total), then the remainder to the "remaining" line.
// Lines whose amount ends up 0 are returned as 0 (callers skip them). When no
// line is "remaining", the uncovered difference is left uncovered.
func (s PaymentSplits) SplitAmounts(total int64) []int64 {
	out := make([]int64, len(s))
	left := total
	if left < 0 {
		left = 0
	}
	rem := -1
	for i, p := range s {
		if p.AmountCents == 0 {
			rem = i
			continue
		}
		a := p.AmountCents
		if a > left {
			a = left
		}
		out[i] = a
		left -= a
	}
	if rem >= 0 {
		out[rem] = left
	}
	return out
}

// execQueryer is satisfied by *sql.DB, *sqlx.DB and *sql.Tx.
type execQueryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

// assertSplitAccounts checks every account of the breakdown belongs to the user.
func assertSplitAccounts(q execQueryer, userID uuid.UUID, s PaymentSplits) error {
	for _, p := range s {
		if p.AccountID == nil {
			continue
		}
		var ok bool
		if err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM payment_accounts WHERE id=$1 AND user_id=$2)`,
			*p.AccountID, userID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrPaymentSplitsInvalid
		}
	}
	return nil
}

// applySubscriptionPayments (re)creates the payments of a generated occurrence
// from the subscription's default breakdown. It never touches a purchase whose
// payments were entered or edited by the user: it only acts when the purchase has
// no payment, or only untouched auto-generated ones (replace=true, e.g. after a
// version changed the occurrence amount).
func applySubscriptionPayments(q execQueryer, userID, purchaseID uuid.UUID, splits PaymentSplits, total int64, due utils.Date, replace bool) error {
	var manual, auto int
	if err := q.QueryRow(`SELECT COUNT(*) FILTER (WHERE NOT auto_generated), COUNT(*) FILTER (WHERE auto_generated)
		FROM purchase_payments WHERE purchase_id=$1`, purchaseID).Scan(&manual, &auto); err != nil {
		return err
	}
	if manual > 0 || (auto > 0 && !replace) {
		return nil
	}
	if auto > 0 {
		if _, err := q.Exec(`DELETE FROM purchase_payments WHERE purchase_id=$1 AND auto_generated`, purchaseID); err != nil {
			return err
		}
	}
	if len(splits) == 0 {
		return nil
	}
	paid := dateNotAfter(due, Today())
	for i, a := range splits.SplitAmounts(total) {
		if a <= 0 {
			continue
		}
		if _, err := q.Exec(`INSERT INTO purchase_payments (purchase_id, user_id, account_id, amount_cents, due_date, paid, channel, auto_generated)
			SELECT $1, $2, (SELECT id FROM payment_accounts WHERE id=$3 AND user_id=$2), $4, $5, $6, $7, true`,
			purchaseID, userID, splits[i].AccountID, a, due, paid, splits[i].Channel); err != nil {
			return err
		}
	}
	return nil
}
