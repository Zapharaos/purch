package purchases

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Zapharaos/purch-backend/internal/fx"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// This file implements the multi-currency "base projection": every monetary amount
// is converted into the owning user's base currency at the FX rate of the amount's
// OWN event date (purchased_at / refunded_at / sold_at) and stored frozen alongside
// the original *_cents. See internal/fx and the exchange_rates table.
//
// Rates are resolved via fx.S(), which may hit the network on a cache miss, so all
// resolution happens BEFORE opening a DB transaction; only the resulting values are
// written inside the tx.

// fxEnabled reports whether FX conversion is switched on and wired.
func fxEnabled() bool {
	s := fx.S()
	return s != nil && s.Enabled()
}

// baseCurrencyFor returns the user's configured analytics base currency, falling
// back to the service default (or EUR) when unset.
func (r *PostgresRepository) baseCurrencyFor(userID uuid.UUID) string {
	fallback := "EUR"
	if s := fx.S(); s != nil && s.DefaultBaseCurrency() != "" {
		fallback = s.DefaultBaseCurrency()
	}
	var bc sql.NullString
	if err := r.conn.QueryRow(`SELECT base_currency FROM users WHERE id=$1`, userID).Scan(&bc); err != nil {
		return fallback
	}
	if bc.Valid && bc.String != "" {
		return fx.NormalizeCurrency(bc.String)
	}
	return fallback
}

// eventConversion resolves the FX rate for a refund/resale event: it reads the parent
// purchase's currency and the user's base currency, then resolves currency->base on
// the event's own date. Best-effort — returns a not-ok conversion when the purchase
// cannot be read (the caller's transaction enforces ownership).
func (r *PostgresRepository) eventConversion(purchaseID, userID uuid.UUID, date utils.Date) fxConversion {
	if !fxEnabled() {
		return fxConversion{}
	}
	base := r.baseCurrencyFor(userID)
	var currency string
	if err := r.conn.QueryRow(
		`SELECT currency FROM `+table+` WHERE id=$1 AND user_id=$2 AND deleted_at IS NULL`,
		purchaseID, userID).Scan(&currency); err != nil {
		return fxConversion{base: base}
	}
	return resolveConversion(date, currency, base)
}

// fxConversion holds the resolved FX inputs for one amount/event.
type fxConversion struct {
	base    string  // target base currency
	rate    float64 // currency -> base rate on the event date
	ok      bool    // a usable rate was resolved
	missing bool    // FX enabled but the rate could not be resolved (sets fx_missing)
}

// resolveConversion resolves currency->base on the given date. May hit the network,
// so it MUST be called before opening a DB transaction. When FX is off, ok=false and
// missing=false (the amount is simply not projected).
func resolveConversion(date utils.Date, currency, base string) fxConversion {
	s := fx.S()
	if s == nil || !s.Enabled() {
		return fxConversion{base: base}
	}
	// No rate is published for a future day: estimate with today's rate
	// (RefreshFXEstimates re-projects it once the day has come).
	now := utils.GetNowTZ()
	if today := utils.NewDate(now.Year(), now.Month(), now.Day()); date.Time.After(today.Time) {
		date = today
	}
	rate, ok, err := s.RateOn(date, currency, base)
	if err != nil || !ok {
		return fxConversion{base: base, missing: true}
	}
	return fxConversion{base: base, rate: rate, ok: true}
}

// centsNullable returns the base-cents projection of cents, or nil (SQL NULL) when
// no rate is available.
func (c fxConversion) centsNullable(cents int64) interface{} {
	if !c.ok {
		return nil
	}
	return fx.ConvertCents(cents, c.rate)
}

// rateNullable returns the rate to persist, or nil (SQL NULL) when unavailable.
func (c fxConversion) rateNullable() interface{} {
	if !c.ok {
		return nil
	}
	return c.rate
}

// applyPurchaseFXSnapshot writes a purchase's frozen base projection of its OWN
// amounts (price/retail/cashback), reading the current cents so it runs correctly
// after recomputeCachedTotals. The refunded/resale base sums are maintained
// separately by recomputeRefundedTotal / recomputeResaleTotal.
//
// A manual base price (price_base_manual, entered by the user) is never
// overwritten: the implied rate (base / price) replaces the market rate for the
// retail/cashback projection. It is dropped only when the user's base currency
// changed, since the value is then expressed in a stale currency.
func applyPurchaseFXSnapshot(tx *sql.Tx, purchaseID uuid.UUID, conv fxConversion) error {
	var (
		manual       bool
		manualBase   sql.NullInt64
		currentBase  sql.NullString
		priceForRate int64
	)
	if err := tx.QueryRow(
		`SELECT price_base_manual, price_base_cents, base_currency, price_cents FROM `+table+` WHERE id=$1`,
		purchaseID).Scan(&manual, &manualBase, &currentBase, &priceForRate); err != nil {
		return err
	}
	if manual && manualBase.Valid && (!currentBase.Valid || currentBase.String == conv.base) {
		rate := conv.rate
		if priceForRate > 0 {
			rate = float64(manualBase.Int64) / float64(priceForRate)
		}
		var retail, cashback int64
		if err := tx.QueryRow(
			`SELECT retail_price_cents, cashback_cents FROM `+table+` WHERE id=$1`,
			purchaseID).Scan(&retail, &cashback); err != nil {
			return err
		}
		var rateArg, retailArg, cashbackArg interface{}
		if rate > 0 {
			rateArg, retailArg, cashbackArg = rate, fx.ConvertCents(retail, rate), fx.ConvertCents(cashback, rate)
		}
		_, err := tx.Exec(
			`UPDATE `+table+` SET base_currency=$2, fx_rate=$3, fx_missing=false,
			   retail_base_cents=$4, cashback_base_cents=$5
			 WHERE id=$1`,
			purchaseID, conv.base, rateArg, retailArg, cashbackArg)
		return err
	}
	if manual {
		if _, err := tx.Exec(`UPDATE `+table+` SET price_base_manual=false WHERE id=$1`, purchaseID); err != nil {
			return err
		}
	}
	if !conv.ok {
		_, err := tx.Exec(
			`UPDATE `+table+` SET base_currency=$2, fx_rate=NULL, fx_missing=$3,
			   price_base_cents=NULL, retail_base_cents=NULL, cashback_base_cents=NULL
			 WHERE id=$1`,
			purchaseID, conv.base, conv.missing)
		return err
	}
	var price, retail, cashback int64
	if err := tx.QueryRow(
		`SELECT price_cents, retail_price_cents, cashback_cents FROM `+table+` WHERE id=$1`,
		purchaseID).Scan(&price, &retail, &cashback); err != nil {
		return err
	}
	_, err := tx.Exec(
		`UPDATE `+table+` SET base_currency=$2, fx_rate=$3, fx_missing=false,
		   price_base_cents=$4, retail_base_cents=$5, cashback_base_cents=$6
		 WHERE id=$1`,
		purchaseID, conv.base, conv.rate,
		fx.ConvertCents(price, conv.rate), fx.ConvertCents(retail, conv.rate), fx.ConvertCents(cashback, conv.rate))
	return err
}

// fxEvent is a money-bearing child row (refund or resale) to be re-projected.
type fxEvent struct {
	id     uuid.UUID
	date   utils.Date
	amount int64 // amount to convert (refund amount, or resale net proceeds)
}

// reprojectPurchase recomputes the frozen base projection for a purchase and every
// one of its refunds/resales, resolving each amount at the FX rate of its own event
// date against the user's current base currency. It is the shared worker behind the
// startup backfill, a user's base-currency change and post-Patch currency/date edits.
//
// Rates are resolved outside the transaction (network); the writes are then applied
// atomically. A no-op (returns nil) when the purchase no longer exists.
func (r *PostgresRepository) reprojectPurchase(purchaseID uuid.UUID) error {
	var (
		userID                  uuid.UUID
		currency                string
		purchasedAt             utils.Date
		price, retail, cashback int64
	)
	err := r.conn.QueryRow(
		`SELECT user_id, currency, purchased_at, price_cents, retail_price_cents, cashback_cents
		 FROM `+table+` WHERE id=$1 AND deleted_at IS NULL`, purchaseID).
		Scan(&userID, &currency, &purchasedAt, &price, &retail, &cashback)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	base := r.baseCurrencyFor(userID)
	pConv := resolveConversion(purchasedAt, currency, base)

	refunds, err := r.loadFXEvents(refundTable, "amount_cents", purchaseID)
	if err != nil {
		return err
	}
	resales, err := r.loadFXEvents(resaleTable, "amount_cents - commission_cents - fees_cents", purchaseID)
	if err != nil {
		return err
	}

	// Resolve every event rate before touching the DB (each on its own date).
	refundConv := make([]fxConversion, len(refunds))
	for i, e := range refunds {
		refundConv[i] = resolveConversion(e.date, currency, base)
	}
	resaleConv := make([]fxConversion, len(resales))
	for i, e := range resales {
		resaleConv[i] = resolveConversion(e.date, currency, base)
	}

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := applyPurchaseFXSnapshot(tx, purchaseID, pConv); err != nil {
		return err
	}
	for i, e := range refunds {
		if _, err := tx.Exec(
			`UPDATE `+refundTable+` SET amount_base_cents=$2, fx_rate=$3 WHERE id=$1`,
			e.id, refundConv[i].centsNullable(e.amount), refundConv[i].rateNullable()); err != nil {
			return err
		}
	}
	for i, e := range resales {
		if _, err := tx.Exec(
			`UPDATE `+resaleTable+` SET net_proceeds_base_cents=$2, fx_rate=$3 WHERE id=$1`,
			e.id, resaleConv[i].centsNullable(e.amount), resaleConv[i].rateNullable()); err != nil {
			return err
		}
	}
	if err := recomputeRefundedTotal(tx, purchaseID); err != nil {
		return err
	}
	if err := recomputeResaleTotal(tx, purchaseID); err != nil {
		return err
	}
	return tx.Commit()
}

// ReprojectUser recomputes the base projection for every purchase the user owns.
// Best-effort: a failure on one purchase is logged and the rest continue.
func (r *PostgresRepository) ReprojectUser(userID uuid.UUID) error {
	ids, err := r.purchaseIDsWhere(`user_id=$1 AND deleted_at IS NULL`, userID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := r.reprojectPurchase(id); err != nil {
			zap.L().Warn("fx: re-project purchase failed", zap.String("purchase_id", id.String()), zap.Error(err))
		}
	}
	return nil
}

// BackfillFX projects purchases that have never been projected (base_currency IS
// NULL), up to limit. Returns the number processed. Best-effort per purchase.
func (r *PostgresRepository) BackfillFX(limit int) (int, error) {
	ids, err := r.purchaseIDsWhere(`base_currency IS NULL AND deleted_at IS NULL LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, id := range ids {
		if err := r.reprojectPurchase(id); err != nil {
			zap.L().Warn("fx: backfill purchase failed", zap.String("purchase_id", id.String()), zap.Error(err))
			continue
		}
		count++
	}
	return count, nil
}

// RefreshFXEstimates re-projects non-manual purchases dated within the last week
// (or in the future) and those still flagged fx_missing. Idempotent: rates are
// cached, and a manual base price is preserved by applyPurchaseFXSnapshot.
func (r *PostgresRepository) RefreshFXEstimates() (int, error) {
	if !fxEnabled() {
		return 0, nil
	}
	ids, err := r.purchaseIDsWhere(`deleted_at IS NULL AND NOT price_base_manual
		AND (fx_missing OR purchased_at >= CURRENT_DATE - 7) LIMIT 5000`)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, id := range ids {
		if err := r.reprojectPurchase(id); err != nil {
			zap.L().Warn("fx: refresh estimate failed", zap.String("purchase_id", id.String()), zap.Error(err))
			continue
		}
		count++
	}
	return count, nil
}

// purchaseIDsWhere returns the ids of purchases matching the given WHERE fragment,
// binding args positionally ($1, $2, …).
func (r *PostgresRepository) purchaseIDsWhere(where string, args ...interface{}) ([]uuid.UUID, error) {
	rows, err := r.conn.Query(`SELECT id FROM `+table+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// loadFXEvents loads (id, event date, amount) for a purchase's refunds or resales.
// amountExpr is the SQL expression giving the amount to convert; dateCol is inferred
// from the table (refunded_at / sold_at).
func (r *PostgresRepository) loadFXEvents(childTable, amountExpr string, purchaseID uuid.UUID) ([]fxEvent, error) {
	dateCol := "refunded_at"
	if childTable == resaleTable {
		dateCol = "sold_at"
	}
	rows, err := r.conn.Query(
		`SELECT id, `+dateCol+`, `+amountExpr+` FROM `+childTable+` WHERE purchase_id=$1`, purchaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []fxEvent
	for rows.Next() {
		var e fxEvent
		if err := rows.Scan(&e.id, &e.date, &e.amount); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
