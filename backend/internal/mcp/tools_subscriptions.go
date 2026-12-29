package mcp

import (
	"context"
	"errors"
	"fmt"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

type subscriptionInput struct {
	Label            string   `json:"label,omitempty" jsonschema:"Subscription label, e.g. Netflix"`
	Brand            string   `json:"brand,omitempty" jsonschema:"Brand name; created if new"`
	Platform         string   `json:"platform,omitempty" jsonschema:"Platform/store name; created if new"`
	Broker           string   `json:"broker,omitempty" jsonschema:"Cashback broker name; created if new"`
	Category         string   `json:"category,omitempty" jsonschema:"Single category / collection name inherited by generated purchases; created if new"`
	Tags             []string `json:"tags,omitempty" jsonschema:"Tag names inherited by generated purchases; created if new"`
	Currency         string   `json:"currency,omitempty" jsonschema:"ISO 4217 currency, 3 letters (default EUR)"`
	AmountCents      int64    `json:"amountCents,omitempty" jsonschema:"Recurring amount in cents (becomes the generated purchase's single item)"`
	RetailPriceCents int64    `json:"retailPriceCents,omitempty" jsonschema:"Reference retail price in cents"`
	CashbackCents    int64    `json:"cashbackCents,omitempty" jsonschema:"Expected cashback per occurrence, in cents"`
	IntervalUnit     string   `json:"intervalUnit" jsonschema:"Recurrence unit: day, week, month or year"`
	IntervalCount    int      `json:"intervalCount,omitempty" jsonschema:"Number of units between occurrences (default 1)"`
	NextOccurrenceAt string   `json:"nextOccurrenceAt,omitempty" jsonschema:"Next due date, YYYY-MM-DD (default today)"`
	EndAt            string   `json:"endAt,omitempty" jsonschema:"Optional end date, YYYY-MM-DD; after it the subscription deactivates"`
	Active           *bool    `json:"active,omitempty" jsonschema:"Whether the subscription is active (default true); set false to pause"`
	PaymentMethods   []string `json:"paymentMethods,omitempty" jsonschema:"Shared payment method names inherited by generated purchases; created in the global catalog if new"`
	Link             string   `json:"link,omitempty" jsonschema:"URL"`
	Note             string   `json:"note,omitempty" jsonschema:"Free-form note"`
	StartAt          string   `json:"startAt,omitempty" jsonschema:"First occurrence of the schedule, YYYY-MM-DD (default nextOccurrenceAt or today)"`
	TrialEndAt       string   `json:"trialEndAt,omitempty" jsonschema:"Optional trial end, YYYY-MM-DD; occurrences before it are generated at 0 cents"`
	RemindDaysBefore *int     `json:"remindDaysBefore,omitempty" jsonschema:"Days before each occurrence to send a reminder (0 = off, default 3)"`
	SharePercent     int      `json:"sharePercent,omitempty" jsonschema:"User's share of the cost in a household, 1..100 (default 100)"`
	PlanLabel        string   `json:"planLabel,omitempty" jsonschema:"Plan name of the current version, e.g. Premium"`
	GeneratePast     bool     `json:"generatePast,omitempty" jsonschema:"Generate every occurrence from startAt to today"`
}

// subscriptionUpdateInput is a partial update: an omitted field is left untouched.
type subscriptionUpdateInput struct {
	ID               string    `json:"id" jsonschema:"The subscription id (UUID) to update"`
	Label            *string   `json:"label,omitempty"`
	Brand            *string   `json:"brand,omitempty" jsonschema:"Set brand by name (created if new); empty string clears it"`
	Platform         *string   `json:"platform,omitempty" jsonschema:"Set platform by name; empty string clears it"`
	Broker           *string   `json:"broker,omitempty" jsonschema:"Set broker by name; empty string clears it"`
	Category         *string   `json:"category,omitempty" jsonschema:"Set category by name; empty string clears it"`
	Tags             *[]string `json:"tags,omitempty" jsonschema:"Replace the tag set with these names; empty array clears all"`
	Currency         *string   `json:"currency,omitempty"`
	AmountCents      *int64    `json:"amountCents,omitempty" jsonschema:"Recurring amount in cents of the version in force. For a price change from a given date, use subscription_version_upsert"`
	RetailPriceCents *int64    `json:"retailPriceCents,omitempty" jsonschema:"Reference retail price in cents"`
	CashbackCents    *int64    `json:"cashbackCents,omitempty" jsonschema:"Expected cashback per occurrence, in cents"`
	IntervalUnit     *string   `json:"intervalUnit,omitempty" jsonschema:"Recurrence unit: day, week, month or year"`
	IntervalCount    *int      `json:"intervalCount,omitempty" jsonschema:"Number of units between occurrences"`
	NextOccurrenceAt *string   `json:"nextOccurrenceAt,omitempty" jsonschema:"Next due date, YYYY-MM-DD. Recomputed when omitted and the interval or startAt changes"`
	EndAt            *string   `json:"endAt,omitempty" jsonschema:"End date, YYYY-MM-DD; empty string clears it"`
	Active           *bool     `json:"active,omitempty" jsonschema:"false pauses, true resumes"`
	PaymentMethods   *[]string `json:"paymentMethods,omitempty" jsonschema:"Replace the payment method set with these names; empty array clears all"`
	Link             *string   `json:"link,omitempty"`
	Note             *string   `json:"note,omitempty"`
	StartAt          *string   `json:"startAt,omitempty" jsonschema:"First occurrence of the schedule, YYYY-MM-DD"`
	TrialEndAt       *string   `json:"trialEndAt,omitempty" jsonschema:"Trial end, YYYY-MM-DD; empty string clears it"`
	RemindDaysBefore *int      `json:"remindDaysBefore,omitempty" jsonschema:"Days before each occurrence to send a reminder (0 = off)"`
	SharePercent     *int      `json:"sharePercent,omitempty" jsonschema:"User's share of the cost in a household, 1..100"`
	PlanLabel        *string   `json:"planLabel,omitempty" jsonschema:"Plan name of the version in force"`
}

type subscriptionIDInput struct {
	ID string `json:"id" jsonschema:"The subscription id (UUID)"`
}

type subscriptionDTO struct {
	ID                 string       `json:"id"`
	Label              string       `json:"label,omitempty"`
	Brand              string       `json:"brand,omitempty"`
	Platform           string       `json:"platform,omitempty"`
	Broker             string       `json:"broker,omitempty"`
	Category           string       `json:"category,omitempty"`
	Tags               []string     `json:"tags"`
	Currency           string       `json:"currency"`
	AmountCents        int64        `json:"amountCents"`
	RetailPriceCents   int64        `json:"retailPriceCents"`
	CashbackCents      int64        `json:"cashbackCents"`
	IntervalUnit       string       `json:"intervalUnit"`
	IntervalCount      int          `json:"intervalCount"`
	NextOccurrenceAt   string       `json:"nextOccurrenceAt,omitempty"`
	EndAt              string       `json:"endAt,omitempty"`
	Active             bool         `json:"active"`
	PaymentMethods     []string     `json:"paymentMethods"`
	Link               string       `json:"link,omitempty"`
	Note               string       `json:"note,omitempty"`
	LastGeneratedAt    string       `json:"lastGeneratedAt,omitempty"`
	StartAt            string       `json:"startAt,omitempty"`
	Status             string       `json:"status"`
	PausedAt           string       `json:"pausedAt,omitempty"`
	CancelledAt        string       `json:"cancelledAt,omitempty"`
	CancelReason       string       `json:"cancelReason,omitempty"`
	TrialEndAt         string       `json:"trialEndAt,omitempty"`
	RemindDaysBefore   int          `json:"remindDaysBefore"`
	SharePercent       int          `json:"sharePercent"`
	CurrentPlanLabel   string       `json:"currentPlanLabel,omitempty"`
	PriceChangePercent float64      `json:"priceChangePercent"`
	Versions           []versionDTO `json:"versions"`
}

type subscriptionOutput struct {
	Subscription subscriptionDTO `json:"subscription"`
}

type subscriptionListOutput struct {
	Subscriptions []subscriptionDTO `json:"subscriptions"`
}

type subscriptionGenerateOutput struct {
	Generated   int         `json:"generated"`
	PurchaseIDs []uuid.UUID `json:"purchaseIds,omitempty"`
}

func toSubscriptionDTO(s purchases.Subscription, names map[uuid.UUID]string) subscriptionDTO {
	tags := make([]string, 0, len(s.Tags))
	for _, t := range s.Tags {
		tags = append(tags, t.Name)
	}
	paymentMethods := make([]string, 0, len(s.PaymentMethods))
	for _, pm := range s.PaymentMethods {
		paymentMethods = append(paymentMethods, pm.Name)
	}
	return subscriptionDTO{
		ID:               s.ID.String(),
		Label:            s.Label,
		Brand:            refName(names, s.BrandID),
		Platform:         refName(names, s.PlatformID),
		Broker:           refName(names, s.BrokerID),
		Category:         refName(names, s.CategoryID),
		Tags:             tags,
		Currency:         s.Currency,
		AmountCents:      s.AmountCents,
		RetailPriceCents: s.RetailPriceCents,
		CashbackCents:    s.CashbackCents,
		IntervalUnit:     s.IntervalUnit,
		IntervalCount:    s.IntervalCount,
		NextOccurrenceAt: fmtDate(s.NextOccurrenceAt),
		EndAt:            fmtDate(s.EndAt),
		Active:           s.Active,
		PaymentMethods:   paymentMethods,
		Link:             s.Link,
		Note:             s.Note,
		LastGeneratedAt:  fmtDate(s.LastGeneratedAt),

		StartAt:            fmtDate(s.StartAt),
		Status:             s.Status,
		PausedAt:           fmtDate(s.PausedAt),
		CancelledAt:        fmtDate(s.CancelledAt),
		CancelReason:       s.CancelReason,
		TrialEndAt:         fmtDate(s.TrialEndAt),
		RemindDaysBefore:   s.RemindDaysBefore,
		SharePercent:       s.SharePercent,
		CurrentPlanLabel:   s.CurrentPlanLabel,
		PriceChangePercent: s.PriceChangePercent,
		Versions:           toVersionDTOs(s.Versions),
	}
}

// toRepoInput resolves reference names (creating them if new) and dates into a
// repository SubscriptionInput.
func (in subscriptionInput) toRepoInput(userID uuid.UUID) (purchases.SubscriptionInput, error) {
	out := purchases.SubscriptionInput{
		Label:            in.Label,
		Currency:         in.Currency,
		AmountCents:      in.AmountCents,
		RetailPriceCents: in.RetailPriceCents,
		CashbackCents:    in.CashbackCents,
		IntervalUnit:     in.IntervalUnit,
		IntervalCount:    in.IntervalCount,
		Active:           in.Active,
		Link:             in.Link,
		Note:             in.Note,
		RemindDaysBefore: in.RemindDaysBefore,
		SharePercent:     in.SharePercent,
		PlanLabel:        in.PlanLabel,
		GeneratePast:     in.GeneratePast,
	}
	var err error
	if out.BrandID, err = resolveCreateShared(purchases.KindBrand, in.Brand); err != nil {
		return out, err
	}
	if out.PlatformID, err = resolveCreateShared(purchases.KindPlatform, in.Platform); err != nil {
		return out, err
	}
	if out.BrokerID, err = resolveCreateShared(purchases.KindBroker, in.Broker); err != nil {
		return out, err
	}
	if out.CategoryID, err = resolveCreate(userID, purchases.KindCategory, in.Category); err != nil {
		return out, err
	}
	if out.TagIDs, err = resolveCreateMany(userID, purchases.KindTag, in.Tags); err != nil {
		return out, err
	}
	if out.PaymentMethodIDs, err = resolveCreateManyShared(purchases.KindPaymentMethod, in.PaymentMethods); err != nil {
		return out, err
	}
	if in.NextOccurrenceAt != "" {
		if out.NextOccurrenceAt, err = parseDate(in.NextOccurrenceAt); err != nil {
			return out, err
		}
	}
	if in.EndAt != "" {
		if out.EndAt, err = parseDate(in.EndAt); err != nil {
			return out, err
		}
	}
	if in.StartAt != "" {
		if out.StartAt, err = parseDate(in.StartAt); err != nil {
			return out, err
		}
	}
	if in.TrialEndAt != "" {
		if out.TrialEndAt, err = parseDate(in.TrialEndAt); err != nil {
			return out, err
		}
	}
	return out, nil
}

// applyTo returns the full payload the repository expects: the current subscription with
// the provided fields changed.
func (in subscriptionUpdateInput) applyTo(userID uuid.UUID, current purchases.Subscription) (purchases.SubscriptionInput, error) {
	out := purchases.SubscriptionInput{
		Label:            current.Label,
		BrandID:          current.BrandID,
		PlatformID:       current.PlatformID,
		BrokerID:         current.BrokerID,
		CategoryID:       current.CategoryID,
		Currency:         current.Currency,
		AmountCents:      current.AmountCents,
		RetailPriceCents: current.RetailPriceCents,
		CashbackCents:    current.CashbackCents,
		IntervalUnit:     current.IntervalUnit,
		IntervalCount:    current.IntervalCount,
		NextOccurrenceAt: current.NextOccurrenceAt,
		EndAt:            current.EndAt,
		Active:           &current.Active,
		Link:             current.Link,
		Note:             current.Note,
		StartAt:          current.StartAt,
		TrialEndAt:       current.TrialEndAt,
		RemindDaysBefore: &current.RemindDaysBefore,
		SharePercent:     current.SharePercent,
		PlanLabel:        current.CurrentPlanLabel,
	}
	for _, t := range current.Tags {
		out.TagIDs = append(out.TagIDs, t.ID)
	}
	for _, pm := range current.PaymentMethods {
		out.PaymentMethodIDs = append(out.PaymentMethodIDs, pm.ID)
	}

	set(&out.Label, in.Label)
	set(&out.Currency, in.Currency)
	set(&out.AmountCents, in.AmountCents)
	set(&out.RetailPriceCents, in.RetailPriceCents)
	set(&out.CashbackCents, in.CashbackCents)
	set(&out.IntervalUnit, in.IntervalUnit)
	set(&out.IntervalCount, in.IntervalCount)
	set(&out.Link, in.Link)
	set(&out.Note, in.Note)
	set(&out.SharePercent, in.SharePercent)
	set(&out.PlanLabel, in.PlanLabel)
	if in.Active != nil {
		out.Active = in.Active
	}
	if in.RemindDaysBefore != nil {
		out.RemindDaysBefore = in.RemindDaysBefore
	}
	// Normalize computes the next occurrence when it is empty.
	if in.IntervalUnit != nil || in.IntervalCount != nil || in.StartAt != nil {
		out.NextOccurrenceAt = utils.Date{}
	}
	err := errors.Join(setDate(&out.NextOccurrenceAt, in.NextOccurrenceAt), setDate(&out.EndAt, in.EndAt),
		setDate(&out.StartAt, in.StartAt), setDate(&out.TrialEndAt, in.TrialEndAt))
	if err != nil {
		return out, err
	}
	for _, f := range []struct {
		dst  **uuid.UUID
		kind string
		name *string
	}{{&out.BrandID, purchases.KindBrand, in.Brand}, {&out.PlatformID, purchases.KindPlatform, in.Platform}, {&out.BrokerID, purchases.KindBroker, in.Broker}} {
		if f.name == nil {
			continue
		}
		if *f.dst, err = resolveCreateShared(f.kind, *f.name); err != nil {
			return out, err
		}
	}
	if in.Category != nil {
		if out.CategoryID, err = resolveCreate(userID, purchases.KindCategory, *in.Category); err != nil {
			return out, err
		}
	}
	if in.Tags != nil {
		if out.TagIDs, err = resolveCreateMany(userID, purchases.KindTag, *in.Tags); err != nil {
			return out, err
		}
	}
	if in.PaymentMethods != nil {
		if out.PaymentMethodIDs, err = resolveCreateManyShared(purchases.KindPaymentMethod, *in.PaymentMethods); err != nil {
			return out, err
		}
	}
	return out, nil
}

// set overwrites dst when a value was provided.
func set[T any](dst, value *T) {
	if value != nil {
		*dst = *value
	}
}

// setDate is set for a date; an empty string removes it.
func setDate(dst *utils.Date, value *string) error {
	if value == nil {
		return nil
	}
	d, err := parseDate(*value)
	if err == nil {
		*dst = d
	}
	return err
}

// setItem is set for the id of an item; an empty string removes it.
func setItem(dst **uuid.UUID, value *string) error {
	if value == nil {
		return nil
	}
	if *value == "" {
		*dst = nil
		return nil
	}
	id, err := uuid.Parse(*value)
	if err != nil {
		return fmt.Errorf("invalid itemId %q", *value)
	}
	*dst = &id
	return nil
}

// setBudget is set for a budget; 0 removes it.
func setBudget(dst **int64, value *int64) {
	if value == nil {
		return
	}
	*dst = value
	if *value == 0 {
		*dst = nil
	}
}

func subscriptionOutputFor(userID, id uuid.UUID) (*mcpsdk.CallToolResult, subscriptionOutput, error) {
	sub, found, err := purchases.R().GetSubscription(userID, id)
	if err != nil {
		return nil, subscriptionOutput{}, toolErr(err, "subscription_get")
	}
	if !found {
		return nil, subscriptionOutput{}, errors.New("subscription not found")
	}
	names, err := loadSingleRefNames(userID)
	if err != nil {
		return nil, subscriptionOutput{}, err
	}
	return nil, subscriptionOutput{Subscription: toSubscriptionDTO(sub, names)}, nil
}

func toolSubscriptionCreate(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionInput) (*mcpsdk.CallToolResult, subscriptionOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionOutput{}, errUnauthenticated
	}
	repoInput, err := in.toRepoInput(user.ID)
	if err != nil {
		return nil, subscriptionOutput{}, err
	}
	repoInput.Normalize()
	if ok, err := repoInput.IsValid(); !ok {
		return nil, subscriptionOutput{}, err
	}
	id, err := purchases.R().CreateSubscription(user.ID, repoInput)
	if err != nil {
		return nil, subscriptionOutput{}, toolErr(err, "subscription_create")
	}
	return subscriptionOutputFor(user.ID, id)
}

func toolSubscriptionList(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, subscriptionListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionListOutput{}, errUnauthenticated
	}
	subs, err := purchases.R().ListSubscriptions(user.ID)
	if err != nil {
		return nil, subscriptionListOutput{}, toolErr(err, "subscription_list")
	}
	names, err := loadSingleRefNames(user.ID)
	if err != nil {
		return nil, subscriptionListOutput{}, err
	}
	dtos := make([]subscriptionDTO, 0, len(subs))
	for _, s := range subs {
		dtos = append(dtos, toSubscriptionDTO(s, names))
	}
	return nil, subscriptionListOutput{Subscriptions: dtos}, nil
}

func toolSubscriptionGet(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionIDInput) (*mcpsdk.CallToolResult, subscriptionOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, subscriptionOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	return subscriptionOutputFor(user.ID, id)
}

func toolSubscriptionUpdate(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionUpdateInput) (*mcpsdk.CallToolResult, subscriptionOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, subscriptionOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	current, found, err := purchases.R().GetSubscription(user.ID, id)
	if err != nil {
		return nil, subscriptionOutput{}, toolErr(err, "subscription_update")
	}
	if !found {
		return nil, subscriptionOutput{}, errors.New("subscription not found")
	}
	repoInput, err := in.applyTo(user.ID, current)
	if err != nil {
		return nil, subscriptionOutput{}, err
	}
	repoInput.Normalize()
	if ok, err := repoInput.IsValid(); !ok {
		return nil, subscriptionOutput{}, err
	}
	if err := purchases.R().UpdateSubscription(user.ID, id, repoInput); err != nil {
		if errors.Is(err, purchases.ErrSubscriptionNotFound) {
			return nil, subscriptionOutput{}, errors.New("subscription not found")
		}
		return nil, subscriptionOutput{}, toolErr(err, "subscription_update")
	}
	return subscriptionOutputFor(user.ID, id)
}

func toolSubscriptionDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionIDInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	if err := purchases.R().DeleteSubscription(user.ID, id, false); err != nil {
		if errors.Is(err, purchases.ErrSubscriptionNotFound) {
			return nil, deleteOutput{}, errors.New("subscription not found")
		}
		return nil, deleteOutput{}, toolErr(err, "subscription_delete")
	}
	return nil, deleteOutput{Deleted: true}, nil
}

func toolSubscriptionGenerate(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionIDInput) (*mcpsdk.CallToolResult, subscriptionGenerateOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionGenerateOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, subscriptionGenerateOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	res, err := purchases.R().GenerateNextSubscription(user.ID, id)
	if err != nil {
		if errors.Is(err, purchases.ErrSubscriptionNotFound) {
			return nil, subscriptionGenerateOutput{}, errors.New("subscription not found")
		}
		if errors.Is(err, purchases.ErrSubscriptionInactive) {
			return nil, subscriptionGenerateOutput{}, errors.New("subscription is not active")
		}
		return nil, subscriptionGenerateOutput{}, toolErr(err, "subscription_generate")
	}
	return nil, subscriptionGenerateOutput{Generated: res.Generated, PurchaseIDs: res.PurchaseIDs}, nil
}

// --- Subscriptions v2: lifecycle, versions, stats, suggestions ---

type subscriptionDateToolInput struct {
	ID   string `json:"id" jsonschema:"The subscription id (UUID)"`
	Date string `json:"date,omitempty" jsonschema:"Optional date, YYYY-MM-DD (default today)"`
}

type subscriptionCancelToolInput struct {
	ID     string `json:"id" jsonschema:"The subscription id (UUID)"`
	Date   string `json:"date,omitempty" jsonschema:"Optional cancellation date, YYYY-MM-DD (default today)"`
	Reason string `json:"reason,omitempty" jsonschema:"Why the subscription is cancelled"`
}

type subscriptionVersionToolInput struct {
	ID               string `json:"id" jsonschema:"The subscription id (UUID)"`
	VersionID        string `json:"versionId,omitempty" jsonschema:"Version id to edit; omit to add a new version"`
	EffectiveFrom    string `json:"effectiveFrom" jsonschema:"First occurrence date the version applies to, YYYY-MM-DD"`
	PlanLabel        string `json:"planLabel,omitempty" jsonschema:"Plan name, e.g. Premium"`
	AmountCents      int64  `json:"amountCents" jsonschema:"Amount per occurrence in cents"`
	RetailPriceCents int64  `json:"retailPriceCents,omitempty" jsonschema:"Reference retail price in cents"`
	CashbackCents    int64  `json:"cashbackCents,omitempty" jsonschema:"Expected cashback per occurrence in cents"`
	IntervalUnit     string `json:"intervalUnit" jsonschema:"Recurrence unit: day, week, month or year"`
	IntervalCount    int    `json:"intervalCount,omitempty" jsonschema:"Units between occurrences (default 1)"`
	Note             string `json:"note,omitempty" jsonschema:"Free-form note"`
	Apply            bool   `json:"apply,omitempty" jsonschema:"Rewrite the amounts of affected unlocked generated purchases"`
	Preview          bool   `json:"preview,omitempty" jsonschema:"Only report the affected purchases, write nothing"`
}

type subscriptionVersionDeleteToolInput struct {
	ID        string `json:"id" jsonschema:"The subscription id (UUID)"`
	VersionID string `json:"versionId" jsonschema:"The version id (UUID) to delete"`
	Apply     bool   `json:"apply,omitempty" jsonschema:"Recompute affected unlocked generated purchases"`
}

type versionDTO struct {
	ID               string `json:"id"`
	EffectiveFrom    string `json:"effectiveFrom"`
	PlanLabel        string `json:"planLabel,omitempty"`
	AmountCents      int64  `json:"amountCents"`
	RetailPriceCents int64  `json:"retailPriceCents"`
	CashbackCents    int64  `json:"cashbackCents"`
	IntervalUnit     string `json:"intervalUnit"`
	IntervalCount    int    `json:"intervalCount"`
	Note             string `json:"note,omitempty"`
}

func toVersionDTO(v purchases.SubscriptionVersion) versionDTO {
	return versionDTO{
		ID: v.ID.String(), EffectiveFrom: fmtDate(v.EffectiveFrom), PlanLabel: v.PlanLabel,
		AmountCents: v.AmountCents, RetailPriceCents: v.RetailPriceCents, CashbackCents: v.CashbackCents,
		IntervalUnit: v.IntervalUnit, IntervalCount: v.IntervalCount, Note: v.Note,
	}
}

func toVersionDTOs(vs []purchases.SubscriptionVersion) []versionDTO {
	out := make([]versionDTO, 0, len(vs))
	for _, v := range vs {
		out = append(out, toVersionDTO(v))
	}
	return out
}

type affectedDTO struct {
	PurchaseID     string `json:"purchaseId"`
	Date           string `json:"date"`
	OldAmountCents int64  `json:"oldAmountCents"`
	NewAmountCents int64  `json:"newAmountCents"`
	Locked         bool   `json:"locked"`
}

type versionPreviewDTO struct {
	Affected   []affectedDTO `json:"affected"`
	Count      int           `json:"count"`
	DeltaCents int64         `json:"deltaCents"`
}

type statsPurchaseDTO struct {
	ID          string `json:"id"`
	Date        string `json:"date"`
	AmountCents int64  `json:"amountCents"`
	Locked      bool   `json:"locked"`
}

type pricePointDTO struct {
	Date        string `json:"date"`
	AmountCents int64  `json:"amountCents"`
	PlanLabel   string `json:"planLabel,omitempty"`
}

type statsDTO struct {
	TotalSpentCents    int64              `json:"totalSpentCents"`
	TotalCashbackCents int64              `json:"totalCashbackCents"`
	OccurrenceCount    int                `json:"occurrenceCount"`
	MonthlyCostCents   int64              `json:"monthlyCostCents"`
	YearlyCostCents    int64              `json:"yearlyCostCents"`
	SinceDays          int                `json:"sinceDays"`
	StartAt            string             `json:"startAt,omitempty"`
	NextOccurrenceAt   string             `json:"nextOccurrenceAt,omitempty"`
	PriceChangePercent float64            `json:"priceChangePercent"`
	Currency           string             `json:"currency"`
	PriceHistory       []pricePointDTO    `json:"priceHistory"`
	Purchases          []statsPurchaseDTO `json:"purchases"`
}

type suggestionDTO struct {
	Key            string   `json:"key"`
	BrandID        string   `json:"brandId,omitempty"`
	Label          string   `json:"label"`
	Currency       string   `json:"currency"`
	AvgAmountCents int64    `json:"avgAmountCents"`
	IntervalUnit   string   `json:"intervalUnit"`
	IntervalCount  int      `json:"intervalCount"`
	PurchaseIDs    []string `json:"purchaseIds"`
	FirstDate      string   `json:"firstDate"`
	LastDate       string   `json:"lastDate"`
}

type subscriptionVersionsOutput struct {
	Versions []versionDTO `json:"versions"`
}

type subscriptionVersionUpsertOutput struct {
	Version *versionDTO        `json:"version,omitempty"`
	Preview *versionPreviewDTO `json:"preview,omitempty"`
}

type subscriptionStatsOutput struct {
	Stats statsDTO `json:"stats"`
}

type subscriptionSuggestionsOutput struct {
	Suggestions []suggestionDTO `json:"suggestions"`
}

// subscriptionToolErr maps the subscription domain errors to readable tool errors.
func subscriptionToolErr(err error, op string) error {
	switch {
	case errors.Is(err, purchases.ErrSubscriptionNotFound):
		return errors.New("subscription not found")
	case errors.Is(err, purchases.ErrVersionNotFound):
		return errors.New("version not found")
	case errors.Is(err, purchases.ErrSubscriptionInactive):
		return errors.New("subscription is not active")
	case errors.Is(err, purchases.ErrSubscriptionNotPaused):
		return errors.New("subscription is not paused")
	case errors.Is(err, purchases.ErrVersionLast):
		return errors.New("cannot delete the last version")
	case errors.Is(err, purchases.ErrVersionDateTaken):
		return errors.New("a version already starts on that date")
	}
	return toolErr(err, op)
}

func parseOptionalDate(s string) (utils.Date, error) {
	if s == "" {
		return utils.Date{}, nil
	}
	return parseDate(s)
}

func toolSubscriptionCatchUp(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionIDInput) (*mcpsdk.CallToolResult, subscriptionGenerateOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionGenerateOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, subscriptionGenerateOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	n, err := purchases.R().GenerateSubscription(user.ID, id)
	if err != nil {
		return nil, subscriptionGenerateOutput{}, subscriptionToolErr(err, "subscription_catch_up")
	}
	return nil, subscriptionGenerateOutput{Generated: n}, nil
}

func subscriptionLifecycleTool(ctx context.Context, rawID, rawDate, op string, do func(userID, id uuid.UUID, d utils.Date) error) (*mcpsdk.CallToolResult, subscriptionOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(rawID)
	if err != nil {
		return nil, subscriptionOutput{}, fmt.Errorf("invalid id %q", rawID)
	}
	d, err := parseOptionalDate(rawDate)
	if err != nil {
		return nil, subscriptionOutput{}, err
	}
	if err := do(user.ID, id, d); err != nil {
		return nil, subscriptionOutput{}, subscriptionToolErr(err, op)
	}
	return subscriptionOutputFor(user.ID, id)
}

func toolSubscriptionPause(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionDateToolInput) (*mcpsdk.CallToolResult, subscriptionOutput, error) {
	return subscriptionLifecycleTool(ctx, in.ID, in.Date, "subscription_pause", purchases.R().PauseSubscription)
}

func toolSubscriptionResume(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionDateToolInput) (*mcpsdk.CallToolResult, subscriptionOutput, error) {
	return subscriptionLifecycleTool(ctx, in.ID, in.Date, "subscription_resume", purchases.R().ResumeSubscription)
}

func toolSubscriptionCancel(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionCancelToolInput) (*mcpsdk.CallToolResult, subscriptionOutput, error) {
	return subscriptionLifecycleTool(ctx, in.ID, in.Date, "subscription_cancel", func(userID, id uuid.UUID, d utils.Date) error {
		return purchases.R().CancelSubscription(userID, id, d, in.Reason)
	})
}

func toolSubscriptionStats(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionIDInput) (*mcpsdk.CallToolResult, subscriptionStatsOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionStatsOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, subscriptionStatsOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	st, err := purchases.R().SubscriptionStats(user.ID, id)
	if err != nil {
		return nil, subscriptionStatsOutput{}, subscriptionToolErr(err, "subscription_stats")
	}
	out := statsDTO{
		TotalSpentCents: st.TotalSpentCents, TotalCashbackCents: st.TotalCashbackCents,
		OccurrenceCount: st.OccurrenceCount, MonthlyCostCents: st.MonthlyCostCents,
		YearlyCostCents: st.YearlyCostCents, SinceDays: st.SinceDays, StartAt: fmtDate(st.StartAt),
		NextOccurrenceAt: fmtDate(st.NextOccurrenceAt), PriceChangePercent: st.PriceChangePercent,
		Currency: st.Currency, PriceHistory: []pricePointDTO{}, Purchases: []statsPurchaseDTO{},
	}
	for _, p := range st.PriceHistory {
		out.PriceHistory = append(out.PriceHistory, pricePointDTO{Date: fmtDate(p.Date), AmountCents: p.AmountCents, PlanLabel: p.PlanLabel})
	}
	for _, p := range st.Purchases {
		out.Purchases = append(out.Purchases, statsPurchaseDTO{ID: p.ID.String(), Date: fmtDate(p.Date), AmountCents: p.AmountCents, Locked: p.Locked})
	}
	return nil, subscriptionStatsOutput{Stats: out}, nil
}

func toolSubscriptionVersionList(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionIDInput) (*mcpsdk.CallToolResult, subscriptionVersionsOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionVersionsOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, subscriptionVersionsOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	vs, err := purchases.R().ListSubscriptionVersions(user.ID, id)
	if err != nil {
		return nil, subscriptionVersionsOutput{}, subscriptionToolErr(err, "subscription_version_list")
	}
	return nil, subscriptionVersionsOutput{Versions: toVersionDTOs(vs)}, nil
}

func toolSubscriptionVersionUpsert(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionVersionToolInput) (*mcpsdk.CallToolResult, subscriptionVersionUpsertOutput, error) {
	var out subscriptionVersionUpsertOutput
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, out, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, out, fmt.Errorf("invalid id %q", in.ID)
	}
	eff, err := parseDate(in.EffectiveFrom)
	if err != nil {
		return nil, out, err
	}
	vin := purchases.SubscriptionVersionInput{
		EffectiveFrom: eff, PlanLabel: in.PlanLabel, AmountCents: in.AmountCents,
		RetailPriceCents: in.RetailPriceCents, CashbackCents: in.CashbackCents,
		IntervalUnit: in.IntervalUnit, IntervalCount: in.IntervalCount, Note: in.Note, Apply: in.Apply,
	}
	vin.Normalize()
	if ok, err := vin.IsValid(); !ok {
		return nil, out, err
	}
	var vid *uuid.UUID
	if in.VersionID != "" {
		v, err := uuid.Parse(in.VersionID)
		if err != nil {
			return nil, out, fmt.Errorf("invalid versionId %q", in.VersionID)
		}
		vid = &v
	}
	if in.Preview {
		p, err := purchases.R().PreviewSubscriptionVersion(user.ID, id, purchases.SubscriptionVersionPreviewInput{SubscriptionVersionInput: vin, ID: vid})
		if err != nil {
			return nil, out, subscriptionToolErr(err, "subscription_version_preview")
		}
		pd := versionPreviewDTO{Affected: []affectedDTO{}, Count: p.Count, DeltaCents: p.DeltaCents}
		for _, a := range p.Affected {
			pd.Affected = append(pd.Affected, affectedDTO{
				PurchaseID: a.PurchaseID.String(), Date: fmtDate(a.Date),
				OldAmountCents: a.OldAmountCents, NewAmountCents: a.NewAmountCents, Locked: a.Locked,
			})
		}
		out.Preview = &pd
		return nil, out, nil
	}
	var v purchases.SubscriptionVersion
	if vid != nil {
		v, err = purchases.R().UpdateSubscriptionVersion(user.ID, id, *vid, vin)
	} else {
		v, err = purchases.R().CreateSubscriptionVersion(user.ID, id, vin)
	}
	if err != nil {
		return nil, out, subscriptionToolErr(err, "subscription_version_upsert")
	}
	vd := toVersionDTO(v)
	out.Version = &vd
	return nil, out, nil
}

func toolSubscriptionVersionDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in subscriptionVersionDeleteToolInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid id %q", in.ID)
	}
	vid, err := uuid.Parse(in.VersionID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid versionId %q", in.VersionID)
	}
	if err := purchases.R().DeleteSubscriptionVersion(user.ID, id, vid, in.Apply); err != nil {
		return nil, deleteOutput{}, subscriptionToolErr(err, "subscription_version_delete")
	}
	return nil, deleteOutput{Deleted: true}, nil
}

func toolSubscriptionSuggestions(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, subscriptionSuggestionsOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, subscriptionSuggestionsOutput{}, errUnauthenticated
	}
	list, err := purchases.R().SubscriptionSuggestions(user.ID)
	if err != nil {
		return nil, subscriptionSuggestionsOutput{}, toolErr(err, "subscription_suggestions")
	}
	out := make([]suggestionDTO, 0, len(list))
	for _, sg := range list {
		ids := make([]string, len(sg.PurchaseIDs))
		for i, id := range sg.PurchaseIDs {
			ids[i] = id.String()
		}
		out = append(out, suggestionDTO{
			Key: sg.Key, BrandID: subscriptionIDString(sg.BrandID), Label: sg.Label, Currency: sg.Currency,
			AvgAmountCents: sg.AvgAmountCents, IntervalUnit: sg.IntervalUnit, IntervalCount: sg.IntervalCount,
			PurchaseIDs: ids, FirstDate: fmtDate(sg.FirstDate), LastDate: fmtDate(sg.LastDate),
		})
	}
	return nil, subscriptionSuggestionsOutput{Suggestions: out}, nil
}
