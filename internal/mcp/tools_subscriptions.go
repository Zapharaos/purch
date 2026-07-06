package mcp

import (
	"context"
	"errors"
	"fmt"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Zapharaos/purch-backend/internal/purchases"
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
}

type subscriptionUpdateInput struct {
	ID string `json:"id" jsonschema:"The subscription id (UUID) to update"`
	subscriptionInput
}

type subscriptionIDInput struct {
	ID string `json:"id" jsonschema:"The subscription id (UUID)"`
}

type subscriptionDTO struct {
	ID               string   `json:"id"`
	Label            string   `json:"label,omitempty"`
	Brand            string   `json:"brand,omitempty"`
	Platform         string   `json:"platform,omitempty"`
	Broker           string   `json:"broker,omitempty"`
	Category         string   `json:"category,omitempty"`
	Tags             []string `json:"tags"`
	Currency         string   `json:"currency"`
	AmountCents      int64    `json:"amountCents"`
	RetailPriceCents int64    `json:"retailPriceCents"`
	CashbackCents    int64    `json:"cashbackCents"`
	IntervalUnit     string   `json:"intervalUnit"`
	IntervalCount    int      `json:"intervalCount"`
	NextOccurrenceAt string   `json:"nextOccurrenceAt,omitempty"`
	EndAt            string   `json:"endAt,omitempty"`
	Active           bool     `json:"active"`
	PaymentMethods   []string `json:"paymentMethods"`
	Link             string   `json:"link,omitempty"`
	Note             string   `json:"note,omitempty"`
	LastGeneratedAt  string   `json:"lastGeneratedAt,omitempty"`
}

type subscriptionOutput struct {
	Subscription subscriptionDTO `json:"subscription"`
}

type subscriptionListOutput struct {
	Subscriptions []subscriptionDTO `json:"subscriptions"`
}

type subscriptionGenerateOutput struct {
	Generated int `json:"generated"`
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
	return out, nil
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
	repoInput, err := in.subscriptionInput.toRepoInput(user.ID)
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
	if err := purchases.R().DeleteSubscription(user.ID, id); err != nil {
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
	n, err := purchases.R().GenerateSubscription(user.ID, id)
	if err != nil {
		if errors.Is(err, purchases.ErrSubscriptionNotFound) {
			return nil, subscriptionGenerateOutput{}, errors.New("subscription not found")
		}
		return nil, subscriptionGenerateOutput{}, toolErr(err, "subscription_generate")
	}
	return nil, subscriptionGenerateOutput{Generated: n}, nil
}
