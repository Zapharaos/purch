package mcp

import (
	"reflect"
	"testing"
)

// A field left out of subscription_update keeps its value, and a paused subscription stays paused.
func TestMCPSubscriptionUpdateIsPartial(t *testing.T) {
	ctx := setupMCP(t)
	_, created, err := toolSubscriptionCreate(ctx, nil, subscriptionInput{
		Label: "Netflix", Brand: "Netflix", Category: "video", Tags: []string{"home"}, PaymentMethods: []string{"Visa"},
		AmountCents: 1399, CashbackCents: 50, IntervalUnit: "month", StartAt: "2026-01-15", TrialEndAt: "2026-02-01",
		EndAt: "2090-01-01", RemindDaysBefore: ptr(0), SharePercent: 50, PlanLabel: "Standard", Note: "shared",
	})
	if err != nil {
		t.Fatal(err)
	}
	id := created.Subscription.ID
	_, before, err := toolSubscriptionPause(ctx, nil, subscriptionDateToolInput{ID: id})
	if err != nil {
		t.Fatal(err)
	}

	_, after, err := toolSubscriptionUpdate(ctx, nil, subscriptionUpdateInput{ID: id, Label: ptr("Netflix 4K")})
	if err != nil {
		t.Fatal(err)
	}
	want := before.Subscription
	want.Label = "Netflix 4K"
	if !reflect.DeepEqual(after.Subscription, want) {
		t.Errorf("got  %+v\nwant %+v", after.Subscription, want)
	}

	_, after, err = toolSubscriptionUpdate(ctx, nil, subscriptionUpdateInput{
		ID: id, Brand: ptr(""), Tags: ptr([]string{}), EndAt: ptr(""), AmountCents: ptr(int64(1599)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := after.Subscription; s.Brand != "" || len(s.Tags) != 0 || s.EndAt != "" || s.AmountCents != 1599 || s.Category != "video" {
		t.Errorf("not cleared or changed: %+v", s)
	}
}
