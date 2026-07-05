package purchases

import (
	"context"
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
	subCategoryLinkTable      = "subscription_category_links"
	subTagLinkTable           = "subscription_tag_links"
	subPaymentMethodLinkTable = "subscription_payment_method_links"
)

// maxOccurrencesPerRun caps how many purchases a single subscription may generate
// in one pass, guarding against a far-past start date producing a runaway loop.
const maxOccurrencesPerRun = 120

var subscriptionFields = []string{
	"id", "user_id", "label", "brand_id", "platform_id", "broker_id", "currency",
	"amount_cents", "retail_price_cents", "cashback_cents", "interval_unit", "interval_count",
	"next_occurrence_at", "end_at", "active", "link", "note",
	"last_generated_at", "updated_at", "created_at",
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
	if _, err := dbutils.NewTransactionStatement(tx).
		Insert(subscriptionTable).
		Columns(subscriptionFields...).
		Values(id, userID, in.Label, in.BrandID, in.PlatformID, in.BrokerID, in.Currency,
			in.AmountCents, in.RetailPriceCents, in.CashbackCents, in.IntervalUnit, in.IntervalCount,
			in.NextOccurrenceAt, in.EndAt, activeOrDefault(in.Active), in.Link, in.Note,
			utils.Date{}, now, now).
		Exec(); err != nil {
		return uuid.Nil, err
	}
	if err := setLinks(tx, subCategoryLinkTable, "subscription_id", id, userID, in.CategoryIDs, KindCategory); err != nil {
		return uuid.Nil, err
	}
	if err := setLinks(tx, subTagLinkTable, "subscription_id", id, userID, in.TagIDs, KindTag); err != nil {
		return uuid.Nil, err
	}
	if err := setSharedLinks(tx, subPaymentMethodLinkTable, "subscription_id", id, in.PaymentMethodIDs, KindPaymentMethod); err != nil {
		return uuid.Nil, err
	}
	return id, tx.Commit()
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
	return subs, nil
}

// SubscriptionCommitment projects the user's active subscriptions into a monthly
// recurring commitment, split by currency. Subscriptions past their end date are
// excluded; each amount is scaled by its monthly occurrence factor.
func (r *PostgresRepository) SubscriptionCommitment(userID uuid.UUID) (SubscriptionCommitment, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select("currency", "amount_cents", "cashback_cents", "interval_unit", "interval_count", "end_at").
		From(subscriptionTable).
		Where(sq.Eq{"user_id": userID, "active": true}).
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
	for rows.Next() {
		var currency, unit string
		var amount, cashback int64
		var intervalCount int
		var endAt utils.Date
		if err := rows.Scan(&currency, &amount, &cashback, &unit, &intervalCount, &endAt); err != nil {
			return SubscriptionCommitment{}, err
		}
		// Skip subscriptions whose end date has already passed.
		if !endAt.IsZero() && dateNotAfter(endAt, today) {
			continue
		}
		f := monthlyFactor(unit, intervalCount)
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
	tx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := assertSharedRefsExist(tx, in.BrandID, in.PlatformID, in.BrokerID); err != nil {
		return err
	}
	result, err := dbutils.NewTransactionStatement(tx).
		Update(subscriptionTable).
		Set("label", in.Label).
		Set("brand_id", in.BrandID).
		Set("platform_id", in.PlatformID).
		Set("broker_id", in.BrokerID).
		Set("currency", in.Currency).
		Set("amount_cents", in.AmountCents).
		Set("retail_price_cents", in.RetailPriceCents).
		Set("cashback_cents", in.CashbackCents).
		Set("interval_unit", in.IntervalUnit).
		Set("interval_count", in.IntervalCount).
		Set("next_occurrence_at", in.NextOccurrenceAt).
		Set("end_at", in.EndAt).
		Set("active", activeOrDefault(in.Active)).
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
	if err := setLinks(tx, subCategoryLinkTable, "subscription_id", id, userID, in.CategoryIDs, KindCategory); err != nil {
		return err
	}
	if err := setLinks(tx, subTagLinkTable, "subscription_id", id, userID, in.TagIDs, KindTag); err != nil {
		return err
	}
	if err := setSharedLinks(tx, subPaymentMethodLinkTable, "subscription_id", id, in.PaymentMethodIDs, KindPaymentMethod); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteSubscription removes a subscription. Generated purchases keep their data
// (subscription_id is set to NULL by the FK).
func (r *PostgresRepository) DeleteSubscription(userID, id uuid.UUID) error {
	result, err := dbutils.NewStatement(r.conn).
		Delete(subscriptionTable).
		Where(sq.Eq{"id": id, "user_id": userID}).
		Exec()
	if err != nil {
		return err
	}
	if err := dbutils.CheckRowAffected(result, 1); err != nil {
		return ErrSubscriptionNotFound
	}
	return nil
}

// ListDueSubscriptions returns active subscriptions whose next occurrence is due
// on or before today, with their relations.
func (r *PostgresRepository) ListDueSubscriptions(today utils.Date) ([]Subscription, error) {
	rows, err := dbutils.NewStatement(r.conn).
		Select(subscriptionFields...).
		From(subscriptionTable).
		Where(sq.Eq{"active": true}).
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
		Set("active", sub.Active).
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
		n, err := r.generateOccurrences(sub, today)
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
	now := utils.GetNowTZ()
	today := utils.NewDate(now.Year(), now.Month(), now.Day())
	return r.generateOccurrences(sub, today)
}

// generateOccurrences creates a purchase for each occurrence due on or before
// today (and within end_at), advancing and persisting the schedule after each so
// a mid-run failure never re-creates an already-generated occurrence.
func (r *PostgresRepository) generateOccurrences(sub Subscription, today utils.Date) (int, error) {
	occ := sub.NextOccurrenceAt
	count := 0
	for count < maxOccurrencesPerRun &&
		dateNotAfter(occ, today) &&
		(sub.EndAt.IsZero() || dateNotAfter(occ, sub.EndAt)) {

		if _, err := r.Create(sub.UserID, sub.toPurchaseInput(occ)); err != nil {
			return count, err
		}
		sub.LastGeneratedAt = occ
		occ = advanceDate(occ, sub.IntervalUnit, sub.IntervalCount)
		sub.NextOccurrenceAt = occ
		if !sub.EndAt.IsZero() && !dateNotAfter(occ, sub.EndAt) {
			sub.Active = false
		}
		if err := r.UpdateSubscriptionSchedule(sub); err != nil {
			return count, err
		}
		count++
	}
	if count == maxOccurrencesPerRun {
		zap.L().Warn("subscription hit the per-run occurrence cap; remaining occurrences will be generated on the next run",
			zap.String("subscription", sub.ID.String()), zap.Int("cap", maxOccurrencesPerRun))
	}
	return count, nil
}

// loadSubRelations fills the Categories/Tags of the given subscriptions in place.
func (r *PostgresRepository) loadSubRelations(subs []Subscription) error {
	if len(subs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(subs))
	for i := range subs {
		ids[i] = subs[i].ID
		subs[i].Categories = []Reference{}
		subs[i].Tags = []Reference{}
		subs[i].PaymentMethods = []SharedReference{}
	}
	cats, err := r.getLinks(subCategoryLinkTable, "subscription_id", ids)
	if err != nil {
		return err
	}
	tags, err := r.getLinks(subTagLinkTable, "subscription_id", ids)
	if err != nil {
		return err
	}
	paymentMethods, err := r.getSharedLinks(subPaymentMethodLinkTable, "subscription_id", ids)
	if err != nil {
		return err
	}
	for i := range subs {
		if c, ok := cats[subs[i].ID]; ok {
			subs[i].Categories = c
		}
		if t, ok := tags[subs[i].ID]; ok {
			subs[i].Tags = t
		}
		if pm, ok := paymentMethods[subs[i].ID]; ok {
			subs[i].PaymentMethods = pm
		}
	}
	return nil
}
