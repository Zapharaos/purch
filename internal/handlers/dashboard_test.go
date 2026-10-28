package handlers

import (
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/purchases/mocks"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
)

// TestUpcomingSubscriptions checks the dashboard's selection of subscriptions due
// soon: active only, within the horizon, not ended before their next occurrence,
// soonest first and capped to the list size.
func TestUpcomingSubscriptions(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	defer purchases.ReplaceGlobals(repo)()

	today := utils.NewDate(2026, time.October, 28)
	day := func(offset int) utils.Date { return utils.Date{Time: today.AddDate(0, 0, offset)} }
	sub := func(label string, next int, active bool, end *int) purchases.Subscription {
		s := purchases.Subscription{ID: uuid.New(), Label: label, NextOccurrenceAt: day(next), Active: active}
		if end != nil {
			s.EndAt = day(*end)
		}
		return s
	}
	endsBefore := 4

	userID := uuid.New()
	repo.EXPECT().ListSubscriptions(userID).Return([]purchases.Subscription{
		sub("later", 20, true, nil),
		sub("inactive", 2, false, nil),
		sub("past", -1, true, nil),
		sub("beyond horizon", dashboardUpcomingDays+1, true, nil),
		sub("ended", 5, true, &endsBefore),
		sub("today", 0, true, nil),
		sub("soon", 3, true, nil),
		sub("a", 10, true, nil),
		sub("b", 11, true, nil),
		sub("c", 12, true, nil),
	}, nil)

	got, err := upcomingSubscriptions(userID, today)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"today", "soon", "a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("got %d subscriptions, want %d", len(got), len(want))
	}
	for i, s := range got {
		if s.Label != want[i] {
			t.Errorf("position %d: got %q, want %q", i, s.Label, want[i])
		}
	}
}
