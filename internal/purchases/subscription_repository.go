package purchases

import (
	"context"
	"github.com/Zapharaos/purch-backend/internal/fx"
	"math"
	"sort"

	sq "github.com/Masterminds/squirrel"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const (
	subscriptionTable         = "purchase_subscriptions"
	subTagLinkTable           = "subscription_tag_links"
	subPaymentMethodLinkTable = "subscription_payment_method_links"
	subVersionTable           = "subscription_versions"
)

// maxOccurrencesPerRun caps how many purchases a single subscription may generate
// in one pass, guarding against a far-past start date producing a runaway loop.
const maxOccurrencesPerRun = 120

var subscriptionFields = []string{
	"id", "user_id", "label", "brand_id", "platform_id", "broker_id", "category_id", "currency",
	"amount_cents", "retail_price_cents", "cashback_cents", "interval_unit", "interval_count",
	"next_occurrence_at", "end_at", "active", "link", "note",
	"last_generated_at", "start_at", "status", "paused_at", "cancelled_at", "cancel_reason",
	"trial_end_at", "remind_days_before", "share_percent", "payment_splits", "updated_at", "created_at",
}

// activeOrDefault resolves the optional Active flag (defaults to true).
func activeOrDefault(a *bool) bool {
	if a == nil {
		return true
	}
	return *a
}

// CreateSubscription inserts a subscription and its category/tag links.
func (r *PostgresRepository) CreateSubscription(userID uuid.UUID, in SubscriptionInput) (uuid.UUID, error) {
	id := uuid.New()
	now := utils.GetNowTZ()

	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := assertSharedRefsExist(tx, in.BrandID, in.PlatformID, in.BrokerID); err != nil {
		return uuid.Nil, err
	}
	if err := assertUserRefExists(tx, userID, in.CategoryID, KindCategory); err != nil {
		return uuid.Nil, err
	}
	if err := assertSplitAccounts(tx, userID, in.PaymentSplits); err != nil {
		return uuid.Nil, err
	}
	next := in.NextOccurrenceAt
	if in.GeneratePast {
		next = in.StartAt
	}
	// An inactive subscription is created paused from today; its past occurrences
	// (generatePast) are still generated: it was running until now.
	active := activeOrDefault(in.Active)
	status := SubStatusActive
	var pausedAt utils.Date
	if !active {
		status = SubStatusPaused
		pausedAt = Today()
	}
	if _, err := dbutils.NewTransactionStatement(tx).
		Insert(subscriptionTable).
		Columns(subscriptionFields...).
		Values(id, userID, in.Label, in.BrandID, in.PlatformID, in.BrokerID, in.CategoryID, in.Currency,
			in.AmountCents, in.RetailPriceCents, in.CashbackCents, in.IntervalUnit, in.IntervalCount,
			next, in.EndAt, active, in.Link, in.Note,
			utils.Date{}, in.StartAt, status, pausedAt, utils.Date{}, "",
			in.TrialEndAt, remindOrDefault(in.RemindDaysBefore), in.SharePercent, in.PaymentSplits, now, now).
		Exec(); err != nil {
		return uuid.Nil, err
	}
	for _, v := range in.versions() {
		if err := insertVersion(tx, id, v); err != nil {
			return uuid.Nil, err
		}
	}
	if len(in.Versions) > 0 {
		if err := refreshSubscriptionMirror(tx, id); err != nil {
			return uuid.Nil, err
		}
	}
	if err := setLinks(tx, subTagLinkTable, "subscription_id", id, userID, in.TagIDs, KindTag); err != nil {
		return uuid.Nil, err
	}
	if err := setSharedLinks(tx, subPaymentMethodLinkTable, "subscription_id", id, in.PaymentMethodIDs, KindPaymentMethod); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	if in.GeneratePast {
		sub, found, err := r.GetSubscription(userID, id)
		if err != nil {
			return id, err
		}
		if found {
			if _, err := r.generateOccurrences(sub, Today(), maxPastOccurrences); err != nil {
				return id, err
			}
		}
	}
	return id, nil
}

// remindOrDefault resolves the optional reminder delay (defaults to 3 days).
func remindOrDefault(d *int) int {
	if d == nil {
		return 3
	}
	return *d
}

// GetSubscription returns a subscription owned by the user, with its relations.
func (r *PostgresRepository) GetSubscription(userID, id uuid.UUID) (Subscription, bool, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(subscriptionFields...).
		From(subscriptionTable).
		Where(sq.Eq{"id": id, "user_id": userID}).
		Query()
	if err != nil {
		return Subscription{}, false, err
	}
	defer rows.Close()
	sub, found, err := dbutils.ScanFirstStruct[Subscription](rows)
	if err != nil || !found {
		return Subscription{}, found, err
	}
	list := []Subscription{sub}
	if err := r.loadSubRelations(list); err != nil {
		return Subscription{}, false, err
	}
	r.fillSubscriptionFX(userID, list)
	return list[0], true, nil
}

// ListSubscriptions returns the user's subscriptions with their relations.
func (r *PostgresRepository) ListSubscriptions(userID uuid.UUID) ([]Subscription, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(subscriptionFields...).
		From(subscriptionTable).
		Where(sq.Eq{"user_id": userID}).
		OrderBy("created_at desc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	subs, err := dbutils.ScanAllStruct[Subscription](rows)
	if err != nil {
		return nil, err
	}
	if err := r.loadSubRelations(subs); err != nil {
		return nil, err
	}
	r.fillSubscriptionFX(userID, subs)
	return subs, nil
}

// UpcomingSubscriptions returns the user's active subscriptions whose next
// occurrence falls in [from, to] and is not past their end date, soonest first,
// capped at limit (<= 0 means no cap).
func (r *PostgresRepository) UpcomingSubscriptions(userID uuid.UUID, from, to utils.Date, limit int) ([]Subscription, error) {
	stmt := dbutils.NewStatement(r.conn).
		Select(subscriptionFields...).
		From(subscriptionTable).
		Where(sq.Eq{"user_id": userID, "active": true}).
		Where(sq.GtOrEq{"next_occurrence_at": from}).
		Where(sq.LtOrEq{"next_occurrence_at": to}).
		Where("(end_at IS NULL OR end_at >= next_occurrence_at)").
		OrderBy("next_occurrence_at asc")
	if limit > 0 {
		stmt = stmt.Limit(uint64(limit))
	}
	rows, err := stmt.Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	subs, err := dbutils.ScanAllStruct[Subscription](rows)
	if err != nil {
		return nil, err
	}
	if err := r.loadSubRelations(subs); err != nil {
		return nil, err
	}
	r.fillSubscriptionFX(userID, subs)
	return subs, nil
}

// fillSubscriptionFX sets the base-currency estimate (today's rate) on every
// foreign-currency subscription. Best-effort: FX off or a missing rate simply
// leaves the estimate unset. Rates are resolved once per currency.
func (r *PostgresRepository) fillSubscriptionFX(userID uuid.UUID, subs []Subscription) {
	if len(subs) == 0 {
		return
	}
	rateOf := r.todayRates(userID)
	today := Today()
	for i := range subs {
		base, rate, ok := rateOf(subs[i].Currency)
		if !ok {
			continue
		}
		est := fx.ConvertCents(subs[i].AmountCents, rate)
		subs[i].BaseCurrency = base
		subs[i].AmountBaseEstimateCents = &est
		subs[i].FxRateDate = today
		subs[i].fxRate = rate
		for j := range subs[i].Versions {
			v := fx.ConvertCents(subs[i].Versions[j].AmountCents, rate)
			subs[i].Versions[j].AmountBaseEstimateCents = &v
		}
	}
}

// todayRates returns a resolver giving, for a currency, the user's base currency
// and today's currency->base rate. ok is false when FX is off, the currency is
// already the base one, or no rate is available. Rates are memoized per call.
func (r *PostgresRepository) todayRates(userID uuid.UUID) func(currency string) (string, float64, bool) {
	if !fxEnabled() {
		return func(string) (string, float64, bool) { return "", 0, false }
	}
	base := r.baseCurrencyFor(userID)
	today := Today()
	rates := map[string]fxConversion{}
	return func(currency string) (string, float64, bool) {
		cur := fx.NormalizeCurrency(currency)
		if cur == "" || cur == base {
			return base, 1, false
		}
		conv, seen := rates[cur]
		if !seen {
			conv = resolveConversion(today, cur, base)
			rates[cur] = conv
		}
		return base, conv.rate, conv.ok
	}
}

// SubscriptionCommitment projects the user's active subscriptions into a monthly
// recurring commitment, split by currency. Subscriptions past their end date are
// excluded; each amount is scaled by its monthly occurrence factor.
func (r *PostgresRepository) SubscriptionCommitment(userID uuid.UUID) (SubscriptionCommitment, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select("currency", "amount_cents", "cashback_cents", "interval_unit", "interval_count", "end_at", "share_percent").
		From(subscriptionTable).
		Where(sq.Eq{"user_id": userID, "status": SubStatusActive}).
		Query()
	if err != nil {
		return SubscriptionCommitment{}, err
	}
	defer rows.Close()

	now := utils.GetNowTZ()
	today := utils.NewDate(now.Year(), now.Month(), now.Day())

	// Accumulate in floats to avoid per-subscription rounding drift.
	type acc struct {
		count            int64
		amount, cashback float64
	}
	perCur := map[string]*acc{}
	rateOf := r.todayRates(userID)
	for rows.Next() {
		var currency, unit string
		var amount, cashback int64
		var intervalCount, share int
		var endAt utils.Date
		if err := rows.Scan(&currency, &amount, &cashback, &unit, &intervalCount, &endAt, &share); err != nil {
			return SubscriptionCommitment{}, err
		}
		// Skip subscriptions whose end date has already passed.
		if !endAt.IsZero() && dateNotAfter(endAt, today) {
			continue
		}
		// Only the user's share of a household subscription counts.
		f := monthlyFactor(unit, intervalCount) * float64(share) / 100
		// Foreign-currency subscriptions count in the base currency (today's rate).
		if base, rate, ok := rateOf(currency); ok {
			currency, f = base, f*rate
		}
		a := perCur[currency]
		if a == nil {
			a = &acc{}
			perCur[currency] = a
		}
		a.count++
		a.amount += float64(amount) * f
		a.cashback += float64(cashback) * f
	}
	if err := rows.Err(); err != nil {
		return SubscriptionCommitment{}, err
	}

	currencies := make([]string, 0, len(perCur))
	for cur := range perCur {
		currencies = append(currencies, cur)
	}
	sort.Strings(currencies)

	out := SubscriptionCommitment{ByCurrency: []SubscriptionCommitmentCurrency{}}
	for _, cur := range currencies {
		a := perCur[cur]
		c := SubscriptionCommitmentCurrency{
			Currency:             cur,
			Count:                a.count,
			MonthlyAmountCents:   int64(math.Round(a.amount)),
			MonthlyCashbackCents: int64(math.Round(a.cashback)),
		}
		c.MonthlyNetCents = c.MonthlyAmountCents - c.MonthlyCashbackCents
		c.YearlyNetCents = c.MonthlyNetCents * 12
		out.ByCurrency = append(out.ByCurrency, c)
	}
	return out, nil
}

// UpdateSubscription replaces a subscription's editable fields and its links.
// last_generated_at is managed by the generator and left untouched.
func (r *PostgresRepository) UpdateSubscription(userID, id uuid.UUID, in SubscriptionInput) error {
	now := utils.GetNowTZ()
	current, found, err := r.GetSubscription(userID, id)
	if err != nil {
		return err
	}
	if !found {
		return ErrSubscriptionNotFound
	}
	if in.PaymentSplits == nil { // omitted: keep the current breakdown
		in.PaymentSplits = current.PaymentSplits
	}
	// The legacy active flag maps onto pause/resume.
	if in.Active != nil && *in.Active != current.Active {
		if *in.Active {
			err = current.Resume(Today())
		} else {
			err = current.Pause(Today())
		}
		if err == nil {
			in.NextOccurrenceAt = current.NextOccurrenceAt
		}
	}
	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := assertSharedRefsExist(tx, in.BrandID, in.PlatformID, in.BrokerID); err != nil {
		return err
	}
	if err := assertUserRefExists(tx, userID, in.CategoryID, KindCategory); err != nil {
		return err
	}
	if err := assertSplitAccounts(tx, userID, in.PaymentSplits); err != nil {
		return err
	}
	result, err := dbutils.NewTransactionStatement(tx).
		Update(subscriptionTable).
		Set("label", in.Label).
		Set("brand_id", in.BrandID).
		Set("platform_id", in.PlatformID).
		Set("broker_id", in.BrokerID).
		Set("category_id", in.CategoryID).
		Set("currency", in.Currency).
		Set("amount_cents", in.AmountCents).
		Set("retail_price_cents", in.RetailPriceCents).
		Set("cashback_cents", in.CashbackCents).
		Set("interval_unit", in.IntervalUnit).
		Set("interval_count", in.IntervalCount).
		Set("next_occurrence_at", in.NextOccurrenceAt).
		Set("end_at", in.EndAt).
		Set("active", current.Status == SubStatusActive).
		Set("status", current.Status).
		Set("paused_at", current.PausedAt).
		Set("start_at", in.StartAt).
		Set("payment_splits", in.PaymentSplits).
		Set("trial_end_at", in.TrialEndAt).
		Set("remind_days_before", remindOrDefault(in.RemindDaysBefore)).
		Set("share_percent", in.SharePercent).
		Set("link", in.Link).
		Set("note", in.Note).
		Set("updated_at", now).
		Where(sq.Eq{"id": id, "user_id": userID}).
		Exec()
	if err != nil {
		return err
	}
	if err := dbutils.CheckRowAffected(result, 1); err != nil {
		return ErrSubscriptionNotFound
	}
	if err := setLinks(tx, subTagLinkTable, "subscription_id", id, userID, in.TagIDs, KindTag); err != nil {
		return err
	}
	if err := setSharedLinks(tx, subPaymentMethodLinkTable, "subscription_id", id, in.PaymentMethodIDs, KindPaymentMethod); err != nil {
		return err
	}
	// The amount/interval fields edit the version currently in force.
	if len(current.Versions) > 0 {
		cur := VersionAt(current.Versions, Today())
		if _, err := tx.Exec(
			`UPDATE `+subVersionTable+` SET amount_cents=$1, retail_price_cents=$2, cashback_cents=$3,
			 interval_unit=$4, interval_count=$5, plan_label=$6, updated_at=$7 WHERE id=$8`,
			in.AmountCents, in.RetailPriceCents, in.CashbackCents, in.IntervalUnit, in.IntervalCount,
			in.PlanLabel, now, cur.ID); err != nil {
			return err
		}
	} else if err := insertVersion(tx, id, in.firstVersion()); err != nil {
		return err
	}
	if err := refreshSubscriptionMirror(tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteSubscription removes a subscription. By default generated purchases keep
// their data (subscription_id is set to NULL by the FK). With deletePurchases,
// its generated purchases are soft-deleted (deleted_at) in the same transaction.
func (r *PostgresRepository) DeleteSubscription(userID, id uuid.UUID, deletePurchases bool) error {
	tx, err := r.conn.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if deletePurchases {
		if _, err := tx.Exec(`UPDATE purchases SET deleted_at = now(), updated_at = now()
			WHERE subscription_id = $1 AND user_id = $2 AND deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM purchase_subscriptions WHERE id = $1 AND user_id = $2)`, id, userID); err != nil {
			return err
		}
	}
	result, err := tx.Exec(`DELETE FROM purchase_subscriptions WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return err
	}
	if err := dbutils.CheckRowAffected(result, 1); err != nil {
		return ErrSubscriptionNotFound
	}
	return tx.Commit()
}

// ListDueSubscriptions returns active subscriptions whose next occurrence is due
// on or before today, with their relations.
func (r *PostgresRepository) ListDueSubscriptions(today utils.Date) ([]Subscription, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(subscriptionFields...).
		From(subscriptionTable).
		Where(sq.Eq{"status": SubStatusActive}).
		Where(sq.LtOrEq{"next_occurrence_at": today}).
		OrderBy("next_occurrence_at asc").
		Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	subs, err := dbutils.ScanAllStruct[Subscription](rows)
	if err != nil {
		return nil, err
	}
	if err := r.loadSubRelations(subs); err != nil {
		return nil, err
	}
	return subs, nil
}

// UpdateSubscriptionSchedule persists the fields advanced by the generator.
func (r *PostgresRepository) UpdateSubscriptionSchedule(sub Subscription) error {
	_, err := dbutils.NewStatement(r.conn).
		Update(subscriptionTable).
		Set("next_occurrence_at", sub.NextOccurrenceAt).
		Set("last_generated_at", sub.LastGeneratedAt).
		Set("active", sub.Status == SubStatusActive).
		Set("status", sub.Status).
		Set("paused_at", sub.PausedAt).
		Set("cancelled_at", sub.CancelledAt).
		Set("cancel_reason", sub.CancelReason).
		Set("updated_at", utils.GetNowTZ()).
		Where(sq.Eq{"id": sub.ID}).
		Exec()
	return err
}

// GenerateDueSubscriptions generates purchases for every due occurrence of every
// active subscription (all users). Best-effort: a failing subscription is logged
// and skipped. Returns the total number of purchases created.
func (r *PostgresRepository) GenerateDueSubscriptions() (int, error) {
	now := utils.GetNowTZ()
	today := utils.NewDate(now.Year(), now.Month(), now.Day())
	due, err := r.ListDueSubscriptions(today)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, sub := range due {
		n, err := r.generateOccurrences(sub, today, maxOccurrencesPerRun)
		total += n
		if err != nil {
			zap.L().Warn("subscription generation failed",
				zap.String("subscription", sub.ID.String()), zap.Error(err))
		}
	}
	return total, nil
}

// GenerateSubscription generates the due occurrences of a single subscription
// (manual trigger). Returns the number of purchases created.
func (r *PostgresRepository) GenerateSubscription(userID, id uuid.UUID) (int, error) {
	sub, found, err := r.GetSubscription(userID, id)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, ErrSubscriptionNotFound
	}
	// An inactive subscription is caught up to the day before it was paused or
	// cancelled: the occurrences of the period it was running.
	until := Today()
	switch sub.Status {
	case SubStatusPaused:
		until = earlierDate(until, dayBefore(sub.PausedAt))
	case SubStatusCancelled:
		until = earlierDate(until, dayBefore(sub.CancelledAt))
	}
	// Nothing generated yet (created without its past purchases): catch up from
	// the start; generation skips occurrences that already have a purchase.
	if sub.LastGeneratedAt.IsZero() && !sub.StartAt.IsZero() {
		sub.NextOccurrenceAt = sub.StartAt
	}
	return r.generateOccurrences(sub, until, maxPastOccurrences)
}

// dayBefore returns the day before d (zero stays zero).
func dayBefore(d utils.Date) utils.Date {
	if d.IsZero() {
		return d
	}
	return utils.Date{Time: d.AddDate(0, 0, -1)}
}

// earlierDate returns the earlier of a and b, ignoring a zero b.
func earlierDate(a, b utils.Date) utils.Date {
	if b.IsZero() || dateNotAfter(a, b) {
		return a
	}
	return b
}

// generateOccurrences creates a purchase for each occurrence due on or before
// until (and within end_at), advancing and persisting the schedule after each so
// a mid-run failure never re-creates an already-generated occurrence. Generation is
// idempotent per (subscription, occurrence date).
func (r *PostgresRepository) generateOccurrences(sub Subscription, until utils.Date, limit int) (int, error) {
	count := 0
	steps := 0
	status := sub.Status
	for steps < limit && sub.Status == status && dateNotAfter(sub.NextOccurrenceAt, until) {
		steps++
		before := sub.NextOccurrenceAt
		created, err := r.generateOne(&sub)
		if err != nil {
			return count, err
		}
		if created != uuid.Nil {
			count++
		}
		if sub.NextOccurrenceAt.Equal(before.Time) {
			break // past end_at: nothing more to generate
		}
	}
	if steps == limit {
		zap.L().Warn("subscription hit the per-run occurrence cap; remaining occurrences will be generated on the next run",
			zap.String("subscription", sub.ID.String()), zap.Int("cap", limit))
	}
	return count, nil
}

// generateOne generates the purchase of sub.NextOccurrenceAt (unless one already
// exists for that occurrence), advances the schedule and persists it. Returns the
// created purchase id (uuid.Nil when skipped or past end_at).
func (r *PostgresRepository) generateOne(sub *Subscription) (uuid.UUID, error) {
	occ := sub.NextOccurrenceAt
	if !sub.EndAt.IsZero() && !dateNotAfter(occ, sub.EndAt) {
		sub.Status, sub.Active, sub.CancelledAt = SubStatusCancelled, false, sub.EndAt
		return uuid.Nil, r.UpdateSubscriptionSchedule(*sub)
	}
	if len(sub.Versions) == 0 {
		sub.Versions = []SubscriptionVersion{sub.mirrorVersion()}
	}
	var exists bool
	if err := r.conn.QueryRow(
		`SELECT EXISTS(SELECT 1 FROM `+table+` WHERE subscription_id=$1 AND subscription_occurrence=$2)`,
		sub.ID, occ).Scan(&exists); err != nil {
		return uuid.Nil, err
	}
	id := uuid.Nil
	if !exists {
		var err error
		o := occurrenceAt(sub.Versions, sub.TrialEndAt, occ)
		id, err = r.Create(sub.UserID, sub.toPurchaseInput(o))
		if err != nil {
			return uuid.Nil, err
		}
		if err := applySubscriptionPayments(r.conn, sub.UserID, id, sub.PaymentSplits, o.AmountCents, o.Date, false); err != nil {
			return uuid.Nil, err
		}
	}
	sub.LastGeneratedAt = occ
	sub.NextOccurrenceAt = nextAfter(sub.Versions, occ)
	if !sub.EndAt.IsZero() && !dateNotAfter(sub.NextOccurrenceAt, sub.EndAt) {
		sub.Status, sub.Active, sub.CancelledAt = SubStatusCancelled, false, sub.EndAt
	}
	return id, r.UpdateSubscriptionSchedule(*sub)
}

// loadSubRelations fills the Tags/PaymentMethods of the given subscriptions in
// place. The single category lives on the subscription row (category_id), so it is
// not loaded here.
func (r *PostgresRepository) loadSubRelations(subs []Subscription) error {
	if len(subs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(subs))
	for i := range subs {
		ids[i] = subs[i].ID
		subs[i].Tags = []Reference{}
		subs[i].PaymentMethods = []SharedReference{}
	}
	tags, err := r.getLinks(subTagLinkTable, "subscription_id", ids)
	if err != nil {
		return err
	}
	paymentMethods, err := r.getSharedLinks(subPaymentMethodLinkTable, "subscription_id", ids)
	if err != nil {
		return err
	}
	versions, err := loadVersions(r.conn, ids)
	if err != nil {
		return err
	}
	today := Today()
	for i := range subs {
		subs[i].Versions = versions[subs[i].ID]
		if subs[i].Versions == nil {
			subs[i].Versions = []SubscriptionVersion{}
		}
		subs[i].fillDerived(today)
		if t, ok := tags[subs[i].ID]; ok {
			subs[i].Tags = t
		}
		if pm, ok := paymentMethods[subs[i].ID]; ok {
			subs[i].PaymentMethods = pm
		}
	}
	return nil
}
