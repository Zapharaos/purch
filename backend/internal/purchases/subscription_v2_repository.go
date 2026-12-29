package purchases

import (
	"context"
	"database/sql"
	"github.com/Zapharaos/purch-backend/internal/fx"
	"math"
	"sort"

	sq "github.com/Masterminds/squirrel"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"
)

// --- Subscription stats / overview types ---------------------------------------

// SubscriptionStatPoint is one point of the cumulative spend curve.
type SubscriptionStatPoint struct {
	Date      utils.Date `json:"date" swaggertype:"string" format:"date"`
	Cents     int64      `json:"cents"`
	BaseCents int64      `json:"baseCents"`
}

// SubscriptionPricePoint is one step of the price history (one per version).
type SubscriptionPricePoint struct {
	Date        utils.Date `json:"date" swaggertype:"string" format:"date"`
	AmountCents int64      `json:"amountCents"`
	PlanLabel   string     `json:"planLabel"`
	// AmountBaseCents: AmountCents at today's rate (foreign currency only).
	AmountBaseCents *int64 `json:"amountBaseCents,omitempty"`
}

// SubscriptionStatPurchase is a generated purchase listed in the stats.
type SubscriptionStatPurchase struct {
	ID          uuid.UUID  `json:"id"`
	Date        utils.Date `json:"date" swaggertype:"string" format:"date"`
	AmountCents int64      `json:"amountCents"`
	Locked      bool       `json:"locked"`
	// AmountBaseCents is the price in the base currency (foreign currency only):
	// the manual value when BaseManual, else the FX estimate.
	AmountBaseCents *int64 `json:"amountBaseCents,omitempty"`
	BaseManual      bool   `json:"baseManual"`
}

// SubscriptionStats summarizes one subscription's history.
type SubscriptionStats struct {
	TotalSpentCents    int64      `json:"totalSpentCents"`
	TotalCashbackCents int64      `json:"totalCashbackCents"`
	OccurrenceCount    int        `json:"occurrenceCount"`
	MonthlyCostCents   int64      `json:"monthlyCostCents"`
	YearlyCostCents    int64      `json:"yearlyCostCents"`
	SinceDays          int        `json:"sinceDays"`
	StartAt            utils.Date `json:"startAt" swaggertype:"string" format:"date"`
	NextOccurrenceAt   utils.Date `json:"nextOccurrenceAt" swaggertype:"string" format:"date"`
	PriceChangePercent float64    `json:"priceChangePercent"`
	Currency           string     `json:"currency"`
	// Base-currency figures, set only for a foreign-currency subscription with FX on:
	// occurrences use their own (manual or estimated) base price, monthly/yearly
	// costs today's rate. Cumulative[].BaseCents follows the same rule.
	BaseCurrency           string                     `json:"baseCurrency,omitempty"`
	TotalSpentBaseCents    int64                      `json:"totalSpentBaseCents"`
	TotalCashbackBaseCents int64                      `json:"totalCashbackBaseCents"`
	MonthlyCostBaseCents   int64                      `json:"monthlyCostBaseCents"`
	YearlyCostBaseCents    int64                      `json:"yearlyCostBaseCents"`
	Cumulative             []SubscriptionStatPoint    `json:"cumulative"`
	PriceHistory           []SubscriptionPricePoint   `json:"priceHistory"`
	Purchases              []SubscriptionStatPurchase `json:"purchases"`
}

// SubscriptionUpcoming is a scheduled occurrence in the overview.
type SubscriptionUpcoming struct {
	SubscriptionID uuid.UUID  `json:"subscriptionId"`
	Label          string     `json:"label"`
	Date           utils.Date `json:"date" swaggertype:"string" format:"date"`
	AmountCents    int64      `json:"amountCents"`
	Currency       string     `json:"currency"`
	// AmountBaseCents / BaseCurrency: the amount at today's rate (foreign currency only).
	AmountBaseCents *int64 `json:"amountBaseCents,omitempty"`
	BaseCurrency    string `json:"baseCurrency,omitempty"`
}

// SubscriptionCategoryMonthly is the monthly cost of active subscriptions per category.
type SubscriptionCategoryMonthly struct {
	CategoryID *uuid.UUID `json:"categoryId"`
	Label      string     `json:"label"`
	Cents      int64      `json:"cents"`
	Currency   string     `json:"currency"`
}

// SubscriptionMonthTotal is the total of generated subscription purchases in a month.
type SubscriptionMonthTotal struct {
	Month    string `json:"month"` // YYYY-MM
	Cents    int64  `json:"cents"`
	Currency string `json:"currency"`
}

// SubscriptionOverview is the cross-subscription overview.
type SubscriptionOverview struct {
	Upcoming          []SubscriptionUpcoming        `json:"upcoming"`
	MonthlyByCategory []SubscriptionCategoryMonthly `json:"monthlyByCategory"`
	MonthlyTotals     []SubscriptionMonthTotal      `json:"monthlyTotals"`
}

const overviewUpcomingDays = 60

// mirrorVersion builds a version from the subscription row's mirrored fields.
func (s Subscription) mirrorVersion() SubscriptionVersion {
	return SubscriptionVersion{
		EffectiveFrom: s.StartAt, AmountCents: s.AmountCents, RetailPriceCents: s.RetailPriceCents,
		CashbackCents: s.CashbackCents, IntervalUnit: s.IntervalUnit, IntervalCount: s.IntervalCount,
	}
}

// --- Version persistence ----------------------------------------------------------

var versionFields = []string{
	"id", "subscription_id", "effective_from", "plan_label", "amount_cents", "retail_price_cents",
	"cashback_cents", "interval_unit", "interval_count", "note", "replaces_renewal", "updated_at", "created_at",
}

type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func insertVersion(tx *sql.Tx, subID uuid.UUID, v SubscriptionVersion) error {
	if v.ID == uuid.Nil {
		v.ID = uuid.New()
	}
	now := utils.GetNowTZ()
	_, err := tx.Exec(
		`INSERT INTO `+subVersionTable+` (id, subscription_id, effective_from, plan_label, amount_cents,
		 retail_price_cents, cashback_cents, interval_unit, interval_count, note, replaces_renewal, updated_at, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$12)`,
		v.ID, subID, v.EffectiveFrom, v.PlanLabel, v.AmountCents, v.RetailPriceCents, v.CashbackCents,
		v.IntervalUnit, v.IntervalCount, v.Note, v.ReplacesRenewal, now)
	return err
}

// loadVersions returns the versions of the given subscriptions, sorted ascending.
func loadVersions(q queryer, subIDs []uuid.UUID) (map[uuid.UUID][]SubscriptionVersion, error) {
	out := map[uuid.UUID][]SubscriptionVersion{}
	if len(subIDs) == 0 {
		return out, nil
	}
	query, args, err := sq.Select(versionFields...).From(subVersionTable).
		Where(sq.Eq{"subscription_id": subIDs}).
		OrderBy("effective_from asc").
		PlaceholderFormat(sq.Dollar).ToSql()
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []SubscriptionVersion
	if err := sqlx.StructScan(rows, &list); err != nil {
		return nil, err
	}
	for _, v := range list {
		out[v.SubscriptionID] = append(out[v.SubscriptionID], v)
	}
	return out, nil
}

// refreshSubscriptionMirror copies the current version's amounts/interval onto
// the subscription row.
func refreshSubscriptionMirror(tx *sql.Tx, subID uuid.UUID) error {
	vs, err := loadVersions(tx, []uuid.UUID{subID})
	if err != nil {
		return err
	}
	if len(vs[subID]) == 0 {
		return nil
	}
	v := VersionAt(vs[subID], Today())
	_, err = tx.Exec(
		`UPDATE `+subscriptionTable+` SET amount_cents=$1, retail_price_cents=$2, cashback_cents=$3,
		 interval_unit=$4, interval_count=$5, updated_at=$6 WHERE id=$7`,
		v.AmountCents, v.RetailPriceCents, v.CashbackCents, v.IntervalUnit, v.IntervalCount,
		utils.GetNowTZ(), subID)
	return err
}

// lockedSub is the row-locked subscription state a version change needs.
type lockedSub struct {
	Label    string
	Status   string
	StartAt  utils.Date
	TrialEnd utils.Date
	EndAt    utils.Date
	LastGen  utils.Date
}

// lockSubscription verifies ownership (row-locked) and returns its schedule state.
func lockSubscription(tx *sql.Tx, userID, subID uuid.UUID) (ls lockedSub, err error) {
	err = tx.QueryRow(
		`SELECT label, status, start_at, trial_end_at, end_at, last_generated_at FROM `+subscriptionTable+`
		 WHERE id=$1 AND user_id=$2 FOR UPDATE`,
		subID, userID).Scan(&ls.Label, &ls.Status, &ls.StartAt, &ls.TrialEnd, &ls.EndAt, &ls.LastGen)
	if err == sql.ErrNoRows {
		err = ErrSubscriptionNotFound
	}
	return
}

func loadGeneratedPurchases(q queryer, subID uuid.UUID) ([]generatedPurchase, error) {
	rows, err := q.Query(
		`SELECT id, subscription_occurrence, price_cents, subscription_locked FROM `+table+`
		 WHERE subscription_id=$1 AND deleted_at IS NULL AND subscription_occurrence IS NOT NULL
		 ORDER BY subscription_occurrence`, subID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []generatedPurchase
	if err := sqlx.StructScan(rows, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListSubscriptionVersions returns the versions of a subscription (ascending).
func (r *PostgresRepository) ListSubscriptionVersions(userID, subID uuid.UUID) ([]SubscriptionVersion, error) {
	sub, found, err := r.GetSubscription(userID, subID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrSubscriptionNotFound
	}
	return sub.Versions, nil
}

// PreviewSubscriptionVersion computes which generated purchases a proposed version
// change would alter (no writes).
func (r *PostgresRepository) PreviewSubscriptionVersion(userID, subID uuid.UUID, in SubscriptionVersionPreviewInput) (SubscriptionVersionPreview, error) {
	sub, found, err := r.GetSubscription(userID, subID)
	if err != nil {
		return SubscriptionVersionPreview{}, err
	}
	if !found {
		return SubscriptionVersionPreview{}, ErrSubscriptionNotFound
	}
	versions, from, err := applyVersionChange(sub.Versions, in)
	if err != nil {
		return SubscriptionVersionPreview{}, err
	}
	gens, err := loadGeneratedPurchases(r.conn, subID)
	if err != nil {
		return SubscriptionVersionPreview{}, err
	}
	sc := scheduleCtx{Start: scheduleStart(sub.StartAt, versions), TrialEnd: sub.TrialEndAt, EndAt: sub.EndAt, Today: Today()}
	return computeAffected(gens, versions, sc, from), nil
}

// CreateSubscriptionVersion adds a version (optionally recomputing purchases).
func (r *PostgresRepository) CreateSubscriptionVersion(userID, subID uuid.UUID, in SubscriptionVersionInput) (SubscriptionVersion, error) {
	return r.changeVersion(userID, subID, SubscriptionVersionPreviewInput{SubscriptionVersionInput: in})
}

// UpdateSubscriptionVersion edits a version (optionally recomputing purchases).
func (r *PostgresRepository) UpdateSubscriptionVersion(userID, subID, versionID uuid.UUID, in SubscriptionVersionInput) (SubscriptionVersion, error) {
	return r.changeVersion(userID, subID, SubscriptionVersionPreviewInput{SubscriptionVersionInput: in, ID: &versionID})
}

// DeleteSubscriptionVersion removes a version; the last one cannot be deleted.
func (r *PostgresRepository) DeleteSubscriptionVersion(userID, subID, versionID uuid.UUID, apply bool) error {
	_, err := r.changeVersion(userID, subID, SubscriptionVersionPreviewInput{
		SubscriptionVersionInput: SubscriptionVersionInput{Apply: apply}, DeleteID: &versionID,
	})
	return err
}

// changeVersion applies a create/update/delete of a version in one transaction,
// refreshes the subscription mirror and, when Apply is set, rewrites the amounts of
// the affected unlocked generated purchases.
func (r *PostgresRepository) changeVersion(userID, subID uuid.UUID, in SubscriptionVersionPreviewInput) (SubscriptionVersion, error) {
	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return SubscriptionVersion{}, err
	}
	defer tx.Rollback() //nolint:errcheck

	ls, err := lockSubscription(tx, userID, subID)
	if err != nil {
		return SubscriptionVersion{}, err
	}
	vs, err := loadVersions(tx, []uuid.UUID{subID})
	if err != nil {
		return SubscriptionVersion{}, err
	}
	versions, from, err := applyVersionChange(vs[subID], in)
	if err != nil {
		return SubscriptionVersion{}, err
	}

	var result SubscriptionVersion
	now := utils.GetNowTZ()

	// A version dated before the subscription start extends the schedule back to it,
	// so its occurrences exist (otherwise the walk would still begin at start_at).
	start := scheduleStart(ls.StartAt, versions)
	if !sameDay(start, ls.StartAt) {
		if _, err := tx.Exec(`UPDATE `+subscriptionTable+` SET start_at=$1 WHERE id=$2`, start, subID); err != nil {
			return SubscriptionVersion{}, err
		}
	}
	switch {
	case in.DeleteID != nil:
		if _, err := tx.Exec(`DELETE FROM `+subVersionTable+` WHERE id=$1 AND subscription_id=$2`, *in.DeleteID, subID); err != nil {
			return SubscriptionVersion{}, err
		}
	case in.ID != nil:
		result = in.toVersion(*in.ID)
		if _, err := tx.Exec(
			`UPDATE `+subVersionTable+` SET effective_from=$1, plan_label=$2, amount_cents=$3, retail_price_cents=$4,
			 cashback_cents=$5, interval_unit=$6, interval_count=$7, note=$8, replaces_renewal=$9, updated_at=$10
			 WHERE id=$11 AND subscription_id=$12`,
			in.EffectiveFrom, in.PlanLabel, in.AmountCents, in.RetailPriceCents, in.CashbackCents,
			in.IntervalUnit, in.IntervalCount, in.Note, in.ReplacesRenewal, now, *in.ID, subID); err != nil {
			return SubscriptionVersion{}, err
		}
	default:
		for _, v := range versions {
			if sameDay(v.EffectiveFrom, in.EffectiveFrom) {
				result = v
			}
		}
		if err := insertVersion(tx, subID, result); err != nil {
			return SubscriptionVersion{}, err
		}
	}

	var touched []uuid.UUID
	var toCreate []Occurrence
	today := Today()
	lastGen := ls.LastGen
	if in.Apply {
		var splits PaymentSplits
		if err := tx.QueryRow(`SELECT payment_splits FROM `+subscriptionTable+` WHERE id=$1`, subID).Scan(&splits); err != nil {
			return SubscriptionVersion{}, err
		}
		gens, err := loadGeneratedPurchases(tx, subID)
		if err != nil {
			return SubscriptionVersion{}, err
		}
		sc := scheduleCtx{Start: start, TrialEnd: ls.TrialEnd, EndAt: ls.EndAt, Today: today}
		preview := computeAffected(gens, versions, sc, from)
		for _, a := range preview.Affected {
			if a.Locked {
				continue
			}
			switch a.Action {
			case AffectedActionCreate:
				toCreate = append(toCreate, Occurrence{Date: a.NewDate, AmountCents: a.NewAmountCents,
					RetailPriceCents: a.newRetailCents, CashbackCents: a.newCashbackCents})
				continue
			case AffectedActionDelete:
				if _, err := tx.Exec(`UPDATE `+table+` SET deleted_at=$1, updated_at=$1 WHERE id=$2 AND user_id=$3`,
					now, a.PurchaseID, userID); err != nil {
					return SubscriptionVersion{}, err
				}
				continue
			}
			if !sameDay(a.OldDate, a.NewDate) {
				if _, err := tx.Exec(`UPDATE `+table+` SET purchased_at=$1, subscription_occurrence=$1, updated_at=$2 WHERE id=$3 AND user_id=$4`,
					a.NewDate, now, a.PurchaseID, userID); err != nil {
					return SubscriptionVersion{}, err
				}
				if lastGen.IsZero() || dateNotAfter(lastGen, a.NewDate) {
					lastGen = a.NewDate
				}
			}
			if a.OldAmountCents != a.NewAmountCents {
				if _, err := setItems(tx, a.PurchaseID, userID, []PurchaseItemInput{{
					Label: ls.Label, Quantity: 1, UnitPriceCents: a.NewAmountCents, RetailUnitPriceCents: a.newRetailCents,
				}}); err != nil {
					return SubscriptionVersion{}, err
				}
				if _, err := tx.Exec(`DELETE FROM `+adjustmentTable+` WHERE purchase_id=$1`, a.PurchaseID); err != nil {
					return SubscriptionVersion{}, err
				}
			}
			if err := recomputeCachedTotals(tx, a.PurchaseID); err != nil {
				return SubscriptionVersion{}, err
			}
			if a.OldAmountCents != a.NewAmountCents || !sameDay(a.OldDate, a.NewDate) {
				if err := applySubscriptionPayments(tx, userID, a.PurchaseID, splits, a.NewAmountCents, a.NewDate, true); err != nil {
					return SubscriptionVersion{}, err
				}
			}
			touched = append(touched, a.PurchaseID)
		}
		for _, o := range toCreate {
			if lastGen.IsZero() || dateNotAfter(lastGen, o.Date) {
				lastGen = o.Date
			}
		}
	}
	// Re-anchor the generator: next occurrence of the new schedule after the last
	// generated one (start_at when nothing was generated yet).
	next := start
	if !lastGen.IsZero() {
		next = NextScheduleOnOrAfter(start, versions, utils.Date{Time: dayOf(lastGen).Time.AddDate(0, 0, 1)})
	}
	if _, err := tx.Exec(`UPDATE `+subscriptionTable+` SET next_occurrence_at=$1, last_generated_at=$2 WHERE id=$3`,
		next, lastGen, subID); err != nil {
		return SubscriptionVersion{}, err
	}
	if err := refreshSubscriptionMirror(tx, subID); err != nil {
		return SubscriptionVersion{}, err
	}
	if err := tx.Commit(); err != nil {
		return SubscriptionVersion{}, err
	}
	if len(toCreate) > 0 {
		sub, found, err := r.GetSubscription(userID, subID)
		if err != nil {
			return result, err
		}
		if found {
			for _, o := range toCreate {
				id, err := r.Create(userID, sub.toPurchaseInput(o))
				if err != nil {
					return result, err
				}
				if err := applySubscriptionPayments(r.conn, userID, id, sub.PaymentSplits, o.AmountCents, o.Date, false); err != nil {
					return result, err
				}
			}
		}
	}
	if fxEnabled() {
		for _, id := range touched {
			if err := r.reprojectPurchase(id); err != nil {
				zap.L().Warn("fx: failed to re-project recomputed subscription purchase",
					zap.String("purchase_id", id.String()), zap.Error(err))
			}
		}
	}
	return result, nil
}

// --- Lifecycle ----------------------------------------------------------------------

func (r *PostgresRepository) lifecycle(userID, id uuid.UUID, apply func(*Subscription) error) error {
	sub, found, err := r.GetSubscription(userID, id)
	if err != nil {
		return err
	}
	if !found {
		return ErrSubscriptionNotFound
	}
	if err := apply(&sub); err != nil {
		return err
	}
	return r.UpdateSubscriptionSchedule(sub)
}

// PauseSubscription pauses an active subscription (date defaults to today).
func (r *PostgresRepository) PauseSubscription(userID, id uuid.UUID, date utils.Date) error {
	return r.lifecycle(userID, id, func(s *Subscription) error { return s.Pause(orToday(date)) })
}

// ResumeSubscription resumes a paused subscription at date (default today).
func (r *PostgresRepository) ResumeSubscription(userID, id uuid.UUID, date utils.Date) error {
	return r.lifecycle(userID, id, func(s *Subscription) error { return s.Resume(orToday(date)) })
}

// CancelSubscription cancels a subscription at date (default today).
func (r *PostgresRepository) CancelSubscription(userID, id uuid.UUID, date utils.Date, reason string) error {
	return r.lifecycle(userID, id, func(s *Subscription) error { return s.Cancel(orToday(date), reason) })
}

func orToday(d utils.Date) utils.Date {
	if d.IsZero() {
		return Today()
	}
	return dayOf(d)
}

// GenerateNextSubscription generates the next occurrence now (even in the future)
// and advances the schedule. Returns ErrSubscriptionInactive when not active.
func (r *PostgresRepository) GenerateNextSubscription(userID, id uuid.UUID) (GenerateResult, error) {
	res := GenerateResult{PurchaseIDs: []uuid.UUID{}}
	sub, found, err := r.GetSubscription(userID, id)
	if err != nil {
		return res, err
	}
	if !found {
		return res, ErrSubscriptionNotFound
	}
	if sub.Status != SubStatusActive || (!sub.EndAt.IsZero() && !dateNotAfter(sub.NextOccurrenceAt, sub.EndAt)) {
		return res, ErrSubscriptionInactive
	}
	pid, err := r.generateOne(&sub)
	if err != nil {
		return res, err
	}
	if pid != uuid.Nil {
		res.Generated = 1
		res.PurchaseIDs = append(res.PurchaseIDs, pid)
	}
	return res, nil
}

// --- Stats / overview -----------------------------------------------------------------

// SubscriptionStats summarizes a subscription's generated purchases and versions.
func (r *PostgresRepository) SubscriptionStats(userID, id uuid.UUID) (SubscriptionStats, error) {
	sub, found, err := r.GetSubscription(userID, id)
	if err != nil {
		return SubscriptionStats{}, err
	}
	if !found {
		return SubscriptionStats{}, ErrSubscriptionNotFound
	}
	rows, err := r.conn.Query(
		`SELECT id, purchased_at, price_cents, cashback_cents, subscription_locked,
		        price_base_cents, cashback_base_cents, price_base_manual FROM `+table+`
		 WHERE subscription_id=$1 AND user_id=$2 AND deleted_at IS NULL
		 ORDER BY purchased_at, created_at`, id, userID)
	if err != nil {
		return SubscriptionStats{}, err
	}
	defer rows.Close()
	var list []statInput
	for rows.Next() {
		var x statInput
		if err := rows.Scan(&x.p.ID, &x.p.Date, &x.p.AmountCents, &x.cashback, &x.p.Locked,
			&x.priceBase, &x.cashbackBase, &x.p.BaseManual); err != nil {
			return SubscriptionStats{}, err
		}
		list = append(list, x)
	}
	if err := rows.Err(); err != nil {
		return SubscriptionStats{}, err
	}
	st := buildStats(sub, list, Today())
	if sub.fxRate > 0 {
		fillStatsBase(&st, sub, list)
	}
	return st, nil
}

type statInput struct {
	p            SubscriptionStatPurchase
	cashback     int64
	priceBase    sql.NullInt64
	cashbackBase sql.NullInt64
}

// fillStatsBase converts the stats of a foreign-currency subscription into the
// base currency: each occurrence uses its own base price (manual or estimated at
// its date), falling back to today's rate when it has none; the monthly/yearly
// costs and the price history use today's rate.
func fillStatsBase(st *SubscriptionStats, sub Subscription, list []statInput) {
	rate := sub.fxRate
	conv := func(v sql.NullInt64, cents int64) int64 {
		if v.Valid {
			return v.Int64
		}
		return fx.ConvertCents(cents, rate)
	}
	st.BaseCurrency = sub.BaseCurrency
	ci := -1
	for i, x := range list {
		b := conv(x.priceBase, x.p.AmountCents)
		st.Purchases[i].AmountBaseCents = &b
		st.TotalSpentBaseCents += b
		st.TotalCashbackBaseCents += conv(x.cashbackBase, x.cashback)
		if ci < 0 || !sameDay(st.Cumulative[ci].Date, x.p.Date) {
			ci++
		}
		st.Cumulative[ci].BaseCents = st.TotalSpentBaseCents
	}
	st.MonthlyCostBaseCents = fx.ConvertCents(st.MonthlyCostCents, rate)
	st.YearlyCostBaseCents = st.MonthlyCostBaseCents * 12
	for i := range st.PriceHistory {
		b := fx.ConvertCents(st.PriceHistory[i].AmountCents, rate)
		st.PriceHistory[i].AmountBaseCents = &b
	}
}

// buildStats assembles the stats from the subscription and its purchases (sorted).
func buildStats(sub Subscription, list []statInput, today utils.Date) SubscriptionStats {
	st := SubscriptionStats{
		StartAt: sub.StartAt, NextOccurrenceAt: sub.NextOccurrenceAt, Currency: sub.Currency,
		PriceChangePercent: sub.PriceChangePercent,
		Cumulative:         []SubscriptionStatPoint{}, PriceHistory: []SubscriptionPricePoint{},
		Purchases: []SubscriptionStatPurchase{},
	}
	for _, x := range list {
		st.TotalSpentCents += x.p.AmountCents
		st.TotalCashbackCents += x.cashback
		st.OccurrenceCount++
		st.Purchases = append(st.Purchases, x.p)
		if n := len(st.Cumulative); n > 0 && sameDay(st.Cumulative[n-1].Date, x.p.Date) {
			st.Cumulative[n-1].Cents = st.TotalSpentCents
		} else {
			st.Cumulative = append(st.Cumulative, SubscriptionStatPoint{Date: x.p.Date, Cents: st.TotalSpentCents})
		}
	}
	cur := sub.mirrorVersion()
	if len(sub.Versions) > 0 {
		cur = VersionAt(sub.Versions, today)
	}
	st.MonthlyCostCents = int64(math.Round(float64(cur.AmountCents) * monthlyFactor(cur.IntervalUnit, cur.IntervalCount)))
	st.YearlyCostCents = st.MonthlyCostCents * 12
	if !sub.StartAt.IsZero() && dateNotAfter(sub.StartAt, today) {
		st.SinceDays = int(dayOf(today).Time.Sub(dayOf(sub.StartAt).Time).Hours() / 24)
	}
	for _, v := range sub.Versions {
		st.PriceHistory = append(st.PriceHistory, SubscriptionPricePoint{Date: v.EffectiveFrom, AmountCents: v.AmountCents, PlanLabel: v.PlanLabel})
	}
	return st
}

// SubscriptionOverview returns upcoming occurrences (60 days), the monthly cost per
// category (user's share) and the last 24 months of generated purchase totals.
func (r *PostgresRepository) SubscriptionOverview(userID uuid.UUID) (SubscriptionOverview, error) {
	subs, err := r.ListSubscriptions(userID)
	if err != nil {
		return SubscriptionOverview{}, err
	}
	cats, err := r.ListReferences(userID, KindCategory)
	if err != nil {
		return SubscriptionOverview{}, err
	}
	catNames := map[uuid.UUID]string{}
	for _, c := range cats {
		catNames[c.ID] = c.Name
	}
	today := Today()
	ov := buildOverview(subs, catNames, today)

	start := utils.NewDate(today.Year(), today.Month()-23, 1)
	rows, err := r.conn.Query(
		`SELECT to_char(purchased_at, 'YYYY-MM') AS month,
		        CASE WHEN price_base_cents IS NOT NULL THEN base_currency ELSE currency END,
		        COALESCE(SUM(COALESCE(price_base_cents, price_cents)), 0)
		 FROM `+table+`
		 WHERE user_id=$1 AND deleted_at IS NULL AND subscription_id IS NOT NULL AND purchased_at >= $2
		 GROUP BY 1, 2 ORDER BY 1, 2`, userID, start)
	if err != nil {
		return SubscriptionOverview{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var m SubscriptionMonthTotal
		if err := rows.Scan(&m.Month, &m.Currency, &m.Cents); err != nil {
			return SubscriptionOverview{}, err
		}
		ov.MonthlyTotals = append(ov.MonthlyTotals, m)
	}
	return ov, rows.Err()
}

func buildOverview(subs []Subscription, catNames map[uuid.UUID]string, today utils.Date) SubscriptionOverview {
	ov := SubscriptionOverview{
		Upcoming: []SubscriptionUpcoming{}, MonthlyByCategory: []SubscriptionCategoryMonthly{},
		MonthlyTotals: []SubscriptionMonthTotal{},
	}
	horizon := utils.Date{Time: today.Time.AddDate(0, 0, overviewUpcomingDays)}
	type catKey struct {
		id  uuid.UUID
		cur string
	}
	perCat := map[catKey]float64{}
	var order []catKey
	for _, s := range subs {
		if s.Status != SubStatusActive {
			continue
		}
		versions := s.Versions
		if len(versions) == 0 {
			versions = []SubscriptionVersion{s.mirrorVersion()}
		}
		d := s.NextOccurrenceAt
		for i := 0; i < maxScheduleSteps && dateNotAfter(d, horizon); i++ {
			if !s.EndAt.IsZero() && !dateNotAfter(d, s.EndAt) {
				break
			}
			if dateNotAfter(today, d) {
				o := occurrenceAt(versions, s.TrialEndAt, d)
				up := SubscriptionUpcoming{
					SubscriptionID: s.ID, Label: s.Label, Date: d, AmountCents: o.AmountCents, Currency: s.Currency,
				}
				if s.fxRate > 0 {
					b := fx.ConvertCents(o.AmountCents, s.fxRate)
					up.AmountBaseCents, up.BaseCurrency = &b, s.BaseCurrency
				}
				ov.Upcoming = append(ov.Upcoming, up)
			}
			d = nextAfter(versions, d)
		}
		if !s.EndAt.IsZero() && dateNotAfter(s.EndAt, today) {
			continue
		}
		cur := VersionAt(versions, today)
		// Category totals are in the base currency for foreign subscriptions.
		k := catKey{cur: s.Currency}
		factor := 1.0
		if s.fxRate > 0 {
			k.cur, factor = s.BaseCurrency, s.fxRate
		}
		if s.CategoryID != nil {
			k.id = *s.CategoryID
		}
		if _, ok := perCat[k]; !ok {
			order = append(order, k)
		}
		perCat[k] += float64(cur.AmountCents) * factor * monthlyFactor(cur.IntervalUnit, cur.IntervalCount) * float64(s.SharePercent) / 100
	}
	sort.SliceStable(ov.Upcoming, func(i, j int) bool { return ov.Upcoming[i].Date.Time.Before(ov.Upcoming[j].Date.Time) })
	for _, k := range order {
		c := SubscriptionCategoryMonthly{Label: catNames[k.id], Cents: int64(math.Round(perCat[k])), Currency: k.cur}
		if k.id != uuid.Nil {
			id := k.id
			c.CategoryID = &id
		}
		ov.MonthlyByCategory = append(ov.MonthlyByCategory, c)
	}
	sort.SliceStable(ov.MonthlyByCategory, func(i, j int) bool { return ov.MonthlyByCategory[i].Cents > ov.MonthlyByCategory[j].Cents })
	return ov
}

// --- Suggestions ------------------------------------------------------------------------

// SubscriptionSuggestions detects recurring purchases not linked to a subscription.
func (r *PostgresRepository) SubscriptionSuggestions(userID uuid.UUID) ([]SubscriptionSuggestion, error) {
	since := utils.Date{Time: Today().Time.AddDate(-3, 0, 0)}
	rows, err := r.conn.Query(
		`SELECT id, brand_id, label, currency, price_cents, purchased_at FROM `+table+`
		 WHERE user_id=$1 AND deleted_at IS NULL AND subscription_id IS NULL
		   AND purchased_at IS NOT NULL AND purchased_at >= $2 AND status <> 'cancelled'`, userID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cands []suggestionCandidate
	if err := sqlx.StructScan(rows, &cands); err != nil {
		return nil, err
	}
	return detectSuggestions(cands), nil
}

// ConvertSuggestion creates a subscription from detected purchases: startAt is the
// first purchase date and the purchases are linked to it.
func (r *PostgresRepository) ConvertSuggestion(userID uuid.UUID, in ConvertSuggestionInput) (uuid.UUID, error) {
	if len(in.PurchaseIDs) == 0 {
		return uuid.Nil, ErrSuggestionPurchases
	}
	query, args, err := sq.Select("id", "purchased_at").From(table).
		Where(sq.Eq{"id": in.PurchaseIDs, "user_id": userID, "deleted_at": nil, "subscription_id": nil}).
		OrderBy("purchased_at asc").PlaceholderFormat(sq.Dollar).ToSql()
	if err != nil {
		return uuid.Nil, err
	}
	rows, err := r.conn.Query(query, args...)
	if err != nil {
		return uuid.Nil, err
	}
	type pd struct {
		id   uuid.UUID
		date utils.Date
	}
	var found []pd
	for rows.Next() {
		var x pd
		if err := rows.Scan(&x.id, &x.date); err != nil {
			rows.Close()
			return uuid.Nil, err
		}
		found = append(found, x)
	}
	rows.Close()
	if len(found) != len(in.PurchaseIDs) {
		return uuid.Nil, ErrSuggestionPurchases
	}

	sin := in.SubscriptionInput
	sin.StartAt = dayOf(found[0].date)
	sin.GeneratePast = false
	last := dayOf(found[len(found)-1].date)
	sin.NextOccurrenceAt = NextScheduleOnOrAfter(sin.StartAt, sin.versions(), utils.Date{Time: last.Time.AddDate(0, 0, 1)})
	id, err := r.CreateSubscription(userID, sin)
	if err != nil {
		return uuid.Nil, err
	}
	for _, p := range found {
		if _, err := r.conn.Exec(
			`UPDATE `+table+` SET subscription_id=$1, subscription_occurrence=$2, updated_at=$3 WHERE id=$4 AND user_id=$5`,
			id, p.date, utils.GetNowTZ(), p.id, userID); err != nil {
			return id, err
		}
	}
	_, err = r.conn.Exec(`UPDATE `+subscriptionTable+` SET last_generated_at=$1 WHERE id=$2`, last, id)
	return id, err
}
