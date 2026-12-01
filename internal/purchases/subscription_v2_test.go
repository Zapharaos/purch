package purchases

import (
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

func d(y, m, day int) utils.Date { return utils.NewDate(y, time.Month(m), day) }

func ymd(x utils.Date) string { return x.Time.Format(utils.DateLayout) }

func TestScheduleOccurrencesWithVersionsAndTrial(t *testing.T) {
	versions := []SubscriptionVersion{
		{EffectiveFrom: d(2026, 1, 10), AmountCents: 1000, IntervalUnit: IntervalMonth, IntervalCount: 1},
		// From April: price rise and switch to every 2 months.
		{EffectiveFrom: d(2026, 4, 1), AmountCents: 1500, IntervalUnit: IntervalMonth, IntervalCount: 2},
	}
	trialEnd := d(2026, 2, 15) // Jan + Feb 10 are free
	occ := ScheduleOccurrences(d(2026, 1, 10), versions, trialEnd, utils.Date{}, utils.Date{}, d(2026, 9, 30), 100)

	want := []struct {
		date   string
		amount int64
	}{
		{"2026-01-10", 0},
		{"2026-02-10", 0},
		{"2026-03-10", 1000},
		{"2026-04-01", 1500}, // new version re-anchors on its effective date, every 2 months
		{"2026-06-01", 1500},
		{"2026-08-01", 1500},
	}
	if len(occ) != len(want) {
		t.Fatalf("got %d occurrences, want %d: %+v", len(occ), len(want), occ)
	}
	for i, w := range want {
		if ymd(occ[i].Date) != w.date || occ[i].AmountCents != w.amount {
			t.Errorf("occ[%d] = %s/%d, want %s/%d", i, ymd(occ[i].Date), occ[i].AmountCents, w.date, w.amount)
		}
	}

	// endAt and from bounds.
	occ = ScheduleOccurrences(d(2026, 1, 10), versions, utils.Date{}, d(2026, 4, 10), d(2026, 2, 1), d(2026, 12, 31), 100)
	if len(occ) != 3 || ymd(occ[0].Date) != "2026-02-10" || ymd(occ[2].Date) != "2026-04-01" {
		t.Fatalf("bounded schedule wrong: %+v", occ)
	}
}

func TestVersionAtBeforeFirstUsesEarliest(t *testing.T) {
	vs := []SubscriptionVersion{{EffectiveFrom: d(2026, 5, 1), AmountCents: 7}}
	if VersionAt(vs, d(2026, 1, 1)).AmountCents != 7 {
		t.Fatal("expected earliest version before its effective date")
	}
}

func TestPreviewSubscription(t *testing.T) {
	in := SubscriptionInput{
		Currency: "EUR", AmountCents: 999, IntervalUnit: IntervalMonth, IntervalCount: 1,
		StartAt: d(2026, 1, 1), TrialEndAt: d(2026, 2, 1),
	}
	p := PreviewSubscription(in, d(2026, 4, 15))
	if p.Count != 4 || p.TotalCents != 3*999 || p.Currency != "EUR" {
		t.Fatalf("unexpected preview %+v", p)
	}
}

func TestComputeAffectedSkipsLockedInDelta(t *testing.T) {
	vOld := SubscriptionVersion{ID: uuid.New(), EffectiveFrom: d(2026, 1, 1), AmountCents: 1000, IntervalUnit: IntervalMonth, IntervalCount: 1}
	gens := []generatedPurchase{
		{ID: uuid.New(), Occurrence: d(2026, 1, 1), AmountCents: 1000},
		{ID: uuid.New(), Occurrence: d(2026, 2, 1), AmountCents: 1000},
		{ID: uuid.New(), Occurrence: d(2026, 3, 1), AmountCents: 1234, Locked: true},
		{ID: uuid.New(), Occurrence: d(2026, 4, 1), AmountCents: 1000},
	}
	in := SubscriptionVersionPreviewInput{SubscriptionVersionInput: SubscriptionVersionInput{
		EffectiveFrom: d(2026, 3, 1), AmountCents: 1200, RetailPriceCents: 1500, IntervalUnit: IntervalMonth, IntervalCount: 1,
	}}
	versions, from, err := applyVersionChange([]SubscriptionVersion{vOld}, in)
	if err != nil {
		t.Fatal(err)
	}
	p := computeAffected(gens, versions, scheduleCtx{Start: d(2026, 1, 1), Today: d(2026, 4, 15)}, from)
	if p.Count != 2 {
		t.Fatalf("want 2 affected (Mar locked, Apr), got %+v", p.Affected)
	}
	if !p.Affected[0].Locked || p.Affected[0].PurchaseID != gens[2].ID {
		t.Fatalf("first affected should be the locked March purchase: %+v", p.Affected[0])
	}
	if p.Affected[1].NewAmountCents != 1200 || p.Affected[1].newRetailCents != 1500 {
		t.Fatalf("april should move to 1200: %+v", p.Affected[1])
	}
	if p.DeltaCents != 200 { // locked purchase excluded from delta
		t.Fatalf("delta = %d, want 200", p.DeltaCents)
	}

	// Deleting the new version brings purchases back to the original amount.
	versions2 := append([]SubscriptionVersion{}, versions...)
	del := versions2[1].ID
	after, from2, err := applyVersionChange(versions2, SubscriptionVersionPreviewInput{DeleteID: &del})
	if err != nil || len(after) != 1 {
		t.Fatalf("delete failed: %v %+v", err, after)
	}
	gens[3].AmountCents = 1200
	p2 := computeAffected(gens, after, scheduleCtx{Start: d(2026, 1, 1), Today: d(2026, 4, 15)}, from2)
	if p2.Count != 2 || p2.DeltaCents != -200 {
		t.Fatalf("unexpected delete preview %+v", p2)
	}

	// The last version cannot be deleted; duplicate dates are rejected.
	only := after[0].ID
	if _, _, err := applyVersionChange(after, SubscriptionVersionPreviewInput{DeleteID: &only}); err != ErrVersionLast {
		t.Fatalf("want ErrVersionLast, got %v", err)
	}
	dup := SubscriptionVersionPreviewInput{SubscriptionVersionInput: SubscriptionVersionInput{EffectiveFrom: d(2026, 1, 1), IntervalUnit: IntervalMonth, IntervalCount: 1}}
	if _, _, err := applyVersionChange(after, dup); err != ErrVersionDateTaken {
		t.Fatalf("want ErrVersionDateTaken, got %v", err)
	}
}

func TestPauseResumeSchedule(t *testing.T) {
	s := Subscription{
		Status: SubStatusActive, Active: true, StartAt: d(2026, 1, 5), NextOccurrenceAt: d(2026, 3, 5),
		Versions: []SubscriptionVersion{{EffectiveFrom: d(2026, 1, 5), IntervalUnit: IntervalMonth, IntervalCount: 1}},
	}
	if err := s.Resume(d(2026, 3, 1)); err != ErrSubscriptionNotPaused {
		t.Fatalf("resume of an active subscription should fail, got %v", err)
	}
	if err := s.Pause(d(2026, 3, 1)); err != nil {
		t.Fatal(err)
	}
	if s.Status != SubStatusPaused || s.Active || ymd(s.PausedAt) != "2026-03-01" {
		t.Fatalf("pause state wrong: %+v", s)
	}
	if err := s.Pause(d(2026, 3, 2)); err != ErrSubscriptionInactive {
		t.Fatalf("double pause should fail, got %v", err)
	}
	// Resume on June 20: March/April/May/June 5 are skipped, next is July 5.
	if err := s.Resume(d(2026, 6, 20)); err != nil {
		t.Fatal(err)
	}
	if s.Status != SubStatusActive || !s.Active || !s.PausedAt.IsZero() || ymd(s.NextOccurrenceAt) != "2026-07-05" {
		t.Fatalf("resume state wrong: status=%s next=%s", s.Status, ymd(s.NextOccurrenceAt))
	}
	// Resume exactly on a schedule date keeps that date.
	_ = s.Pause(d(2026, 7, 1))
	_ = s.Resume(d(2026, 8, 5))
	if ymd(s.NextOccurrenceAt) != "2026-08-05" {
		t.Fatalf("next = %s, want 2026-08-05", ymd(s.NextOccurrenceAt))
	}
	if err := s.Cancel(d(2026, 9, 1), "too expensive"); err != nil {
		t.Fatal(err)
	}
	if s.Status != SubStatusCancelled || s.CancelReason != "too expensive" || s.Active {
		t.Fatalf("cancel state wrong: %+v", s)
	}
	if err := s.Resume(d(2026, 10, 1)); err == nil {
		t.Fatal("cancelled subscription must not resume")
	}
}

func TestDetectSuggestions(t *testing.T) {
	brand := uuid.New()
	mk := func(b *uuid.UUID, label string, cents int64, date utils.Date) suggestionCandidate {
		return suggestionCandidate{ID: uuid.New(), BrandID: b, Label: label, Currency: "EUR", AmountCents: cents, Date: date}
	}
	cands := []suggestionCandidate{
		// Monthly brand-based pattern (amounts within 15%).
		mk(&brand, "Spotify", 1099, d(2026, 1, 3)),
		mk(&brand, "Spotify", 1099, d(2026, 2, 3)),
		mk(&brand, "Spotify family", 1199, d(2026, 3, 4)),
		// Weekly label-based pattern.
		mk(nil, "Panier bio", 2500, d(2026, 5, 1)),
		mk(nil, "panier BIO ", 2600, d(2026, 5, 8)),
		mk(nil, "Panier bio", 2450, d(2026, 5, 15)),
		// Irregular gaps: rejected.
		mk(nil, "Cinema", 1200, d(2026, 1, 1)),
		mk(nil, "Cinema", 1200, d(2026, 1, 20)),
		mk(nil, "Cinema", 1200, d(2026, 3, 30)),
		// Amounts too different: rejected.
		mk(nil, "Gas", 1000, d(2026, 1, 1)),
		mk(nil, "Gas", 2000, d(2026, 2, 1)),
		mk(nil, "Gas", 1000, d(2026, 3, 1)),
		// Only two purchases: rejected.
		mk(nil, "Gym", 3000, d(2026, 1, 1)),
		mk(nil, "Gym", 3000, d(2026, 2, 1)),
	}
	got := detectSuggestions(cands)
	if len(got) != 2 {
		t.Fatalf("want 2 suggestions, got %d: %+v", len(got), got)
	}
	byUnit := map[string]SubscriptionSuggestion{}
	for _, s := range got {
		byUnit[s.IntervalUnit] = s
	}
	m, ok := byUnit[IntervalMonth]
	if !ok || m.BrandID == nil || *m.BrandID != brand || len(m.PurchaseIDs) != 3 || ymd(m.FirstDate) != "2026-01-03" || m.AvgAmountCents != 1132 {
		t.Fatalf("monthly suggestion wrong: %+v", m)
	}
	w, ok := byUnit[IntervalWeek]
	if !ok || w.BrandID != nil || len(w.PurchaseIDs) != 3 || ymd(w.LastDate) != "2026-05-15" {
		t.Fatalf("weekly suggestion wrong: %+v", w)
	}
}

func TestPriceChangePercent(t *testing.T) {
	s := Subscription{Versions: []SubscriptionVersion{
		{EffectiveFrom: d(2025, 1, 1), AmountCents: 1000, PlanLabel: "Basic"},
		{EffectiveFrom: d(2026, 1, 1), AmountCents: 1250, PlanLabel: "Premium"},
	}}
	s.fillDerived(d(2026, 6, 1))
	if s.PriceChangePercent != 25 || s.CurrentPlanLabel != "Premium" {
		t.Fatalf("got %v %q", s.PriceChangePercent, s.CurrentPlanLabel)
	}
}

func monthly(ef utils.Date, amount int64) SubscriptionVersion {
	return SubscriptionVersion{ID: uuid.New(), EffectiveFrom: ef, AmountCents: amount, IntervalUnit: IntervalMonth, IntervalCount: 1}
}

func dates(occ []Occurrence) []string {
	out := make([]string, len(occ))
	for i, o := range occ {
		out[i] = ymd(o.Date)
	}
	return out
}

func eqStrings(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestReanchorMonthly(t *testing.T) {
	vs := []SubscriptionVersion{monthly(d(2026, 5, 12), 1000), monthly(d(2026, 6, 26), 1200)}
	occ := ScheduleOccurrences(d(2026, 5, 12), vs, utils.Date{}, utils.Date{}, utils.Date{}, d(2026, 9, 30), 100)
	eqStrings(t, dates(occ), []string{"2026-05-12", "2026-06-12", "2026-06-26", "2026-07-26", "2026-08-26", "2026-09-26"})
	if occ[1].AmountCents != 1000 || occ[2].AmountCents != 1200 {
		t.Fatalf("amounts wrong: %+v", occ)
	}
	// Next occurrence after the last generated one follows the new anchor.
	if got := ymd(NextScheduleOnOrAfter(d(2026, 5, 12), vs, d(2026, 6, 13))); got != "2026-06-26" {
		t.Fatalf("next = %s", got)
	}
	// Previous-version occurrences on/after the new date are dropped (07-12 never appears).
	vs2 := []SubscriptionVersion{monthly(d(2026, 5, 12), 1000), monthly(d(2026, 7, 12), 1200)}
	occ = ScheduleOccurrences(d(2026, 5, 12), vs2, utils.Date{}, utils.Date{}, utils.Date{}, d(2026, 8, 31), 100)
	eqStrings(t, dates(occ), []string{"2026-05-12", "2026-06-12", "2026-07-12", "2026-08-12"})
}

func TestReanchorWeeklyAndYearly(t *testing.T) {
	weekly := []SubscriptionVersion{
		{EffectiveFrom: d(2026, 1, 1), IntervalUnit: IntervalWeek, IntervalCount: 1},
		{EffectiveFrom: d(2026, 1, 18), IntervalUnit: IntervalWeek, IntervalCount: 2},
	}
	occ := ScheduleOccurrences(d(2026, 1, 1), weekly, utils.Date{}, utils.Date{}, utils.Date{}, d(2026, 2, 28), 100)
	eqStrings(t, dates(occ), []string{"2026-01-01", "2026-01-08", "2026-01-15", "2026-01-18", "2026-02-01", "2026-02-15"})

	yearly := []SubscriptionVersion{
		{EffectiveFrom: d(2024, 3, 1), IntervalUnit: IntervalYear, IntervalCount: 1},
		{EffectiveFrom: d(2025, 9, 15), IntervalUnit: IntervalYear, IntervalCount: 1},
	}
	occ = ScheduleOccurrences(d(2024, 3, 1), yearly, utils.Date{}, utils.Date{}, utils.Date{}, d(2027, 12, 31), 100)
	eqStrings(t, dates(occ), []string{"2024-03-01", "2025-03-01", "2025-09-15", "2026-09-15", "2027-09-15"})
}

func TestReconcileApplyRedatesExistingPurchases(t *testing.T) {
	v1 := monthly(d(2026, 5, 12), 1000)
	gens := []generatedPurchase{
		{ID: uuid.New(), Occurrence: d(2026, 5, 12), AmountCents: 1000},
		{ID: uuid.New(), Occurrence: d(2026, 6, 12), AmountCents: 1000},
		{ID: uuid.New(), Occurrence: d(2026, 7, 12), AmountCents: 1000},
		{ID: uuid.New(), Occurrence: d(2026, 8, 12), AmountCents: 1000, Locked: true},
		{ID: uuid.New(), Occurrence: d(2026, 9, 12), AmountCents: 1000},
	}
	in := SubscriptionVersionPreviewInput{SubscriptionVersionInput: SubscriptionVersionInput{
		EffectiveFrom: d(2026, 6, 26), AmountCents: 1000, IntervalUnit: IntervalMonth, IntervalCount: 1,
	}}
	versions, from, err := applyVersionChange([]SubscriptionVersion{v1}, in)
	if err != nil {
		t.Fatal(err)
	}
	sc := scheduleCtx{Start: d(2026, 5, 12), Today: d(2026, 10, 30)}
	p := computeAffected(gens, versions, sc, from)
	// New occurrences from 06-26: 06-26, 07-26, 08-26, 09-26, 10-26.
	type row struct{ action, oldD, newD string }
	got := []row{}
	byID := map[uuid.UUID]AffectedPurchase{}
	for _, a := range p.Affected {
		got = append(got, row{a.Action, ymd(a.OldDate), ymd(a.NewDate)})
		byID[a.PurchaseID] = a
	}
	if a := byID[gens[2].ID]; a.Action != AffectedActionUpdate || ymd(a.NewDate) != "2026-06-26" {
		t.Fatalf("07-12 should move to 06-26: %+v", got)
	}
	if a := byID[gens[4].ID]; a.Action != AffectedActionUpdate || ymd(a.NewDate) != "2026-07-26" {
		t.Fatalf("09-12 should move to 07-26: %+v", got)
	}
	if a := byID[gens[3].ID]; !a.Locked || !sameDay(a.NewDate, gens[3].Occurrence) {
		t.Fatalf("locked purchase must be kept: %+v", got)
	}
	if _, ok := byID[gens[0].ID]; ok {
		t.Fatalf("purchases before effectiveFrom untouched: %+v", got)
	}
	if _, ok := byID[gens[1].ID]; ok {
		t.Fatalf("06-12 is still valid: %+v", got)
	}
	creates := []string{}
	for _, a := range p.Affected {
		if a.Action == AffectedActionCreate {
			creates = append(creates, ymd(a.NewDate))
		}
	}
	eqStrings(t, creates, []string{"2026-08-26", "2026-09-26", "2026-10-26"})

	// Fewer occurrences than purchases: extra unlocked ones are deleted.
	v2 := []SubscriptionVersion{v1, {ID: uuid.New(), EffectiveFrom: d(2026, 6, 26), AmountCents: 1000, IntervalUnit: IntervalMonth, IntervalCount: 6}}
	p = computeAffected(gens, v2, sc, d(2026, 6, 26))
	dels := 0
	for _, a := range p.Affected {
		if a.Action == AffectedActionDelete {
			dels++
			if a.Locked {
				t.Fatal("locked purchase deleted")
			}
		}
	}
	if dels != 1 {
		t.Fatalf("want 1 delete, got %+v", p.Affected)
	}
}

func TestVersionNoApplyKeepsPurchasesButMovesNext(t *testing.T) {
	// apply=false: purchases stay; the generator resumes on the new anchor after
	// the last generated occurrence.
	vs := []SubscriptionVersion{monthly(d(2026, 5, 12), 1000), monthly(d(2026, 6, 26), 1000)}
	lastGen := d(2026, 7, 12) // generated under the old schedule
	next := NextScheduleOnOrAfter(d(2026, 5, 12), vs, utils.Date{Time: lastGen.Time.AddDate(0, 0, 1)})
	if ymd(next) != "2026-07-26" {
		t.Fatalf("next = %s, want 2026-07-26", ymd(next))
	}
}
