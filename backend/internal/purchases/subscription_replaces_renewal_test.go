package purchases

import (
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
)

func day(y int, m time.Month, d int) utils.Date {
	return utils.Date{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

func occDates(occ []Occurrence) []string {
	out := []string{}
	for _, o := range occ {
		out = append(out, o.Date.Format("2006-01-02"))
	}
	return out
}

// A version replacing the renewal moves it (no extra occurrence).
func TestVersionReplacingRenewalMovesIt(t *testing.T) {
	in := SubscriptionInput{
		AmountCents: 20808, IntervalUnit: IntervalYear, IntervalCount: 1, StartAt: day(2024, 11, 28),
		Versions: []SubscriptionVersionInput{{EffectiveFrom: day(2025, 12, 1), AmountCents: 21528, ReplacesRenewal: true}},
	}
	in.Normalize()
	occ := ScheduleOccurrences(in.StartAt, in.versions(), utils.Date{}, utils.Date{}, utils.Date{}, day(2026, 12, 31), 10)
	got := occDates(occ)
	want := []string{"2024-11-28", "2025-12-01", "2026-12-01"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("occurrences = %v, want %v", got, want)
	}
	if occ[1].AmountCents != 21528 {
		t.Fatalf("moved renewal amount = %d", occ[1].AmountCents)
	}
}

// A version dated mid-period keeps the scheduled occurrence before it.
func TestVersionMidPeriodKeepsPreviousOccurrence(t *testing.T) {
	in := SubscriptionInput{
		AmountCents: 1000, IntervalUnit: IntervalMonth, IntervalCount: 1, StartAt: day(2025, 1, 15),
		Versions: []SubscriptionVersionInput{{EffectiveFrom: day(2025, 3, 1), AmountCents: 1200}},
	}
	in.Normalize()
	got := occDates(ScheduleOccurrences(in.StartAt, in.versions(), utils.Date{}, utils.Date{}, utils.Date{}, day(2025, 3, 31), 10))
	want := []string{"2025-01-15", "2025-02-15", "2025-03-01"}
	if len(got) != 3 || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("occurrences = %v, want %v", got, want)
	}
}

// Without the flag, a version after a renewal comes in addition to it.
func TestVersionWithoutReplaceKeepsRenewal(t *testing.T) {
	in := SubscriptionInput{
		AmountCents: 20808, IntervalUnit: IntervalYear, IntervalCount: 1, StartAt: day(2024, 11, 28),
		Versions: []SubscriptionVersionInput{{EffectiveFrom: day(2025, 12, 1), AmountCents: 21528}},
	}
	in.Normalize()
	got := occDates(ScheduleOccurrences(in.StartAt, in.versions(), utils.Date{}, utils.Date{}, utils.Date{}, day(2026, 1, 1), 10))
	if len(got) != 3 || got[1] != "2025-11-28" || got[2] != "2025-12-01" {
		t.Fatalf("occurrences = %v", got)
	}
}
