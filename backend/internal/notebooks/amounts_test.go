package notebooks

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

func i64(v int64) *int64 { return &v }

func ptr(id uuid.UUID) *uuid.UUID { return &id }

// pcOrder is one order with a CPU (300) and RAM (100), 10 shipping on the order,
// a 20 discount on the CPU only, 40 cashback on the order, a 50 refund of the RAM
// and a 30 refund on the whole order. Price = 300 + 100 + 10 − 20 = 390.
func pcOrder() (purchases.PurchaseWithRelations, uuid.UUID, uuid.UUID) {
	cpu, ram := uuid.New(), uuid.New()
	p := purchases.PurchaseWithRelations{
		Purchase: purchases.Purchase{
			ID: uuid.New(), Label: "PC order", Currency: "EUR",
			PriceCents: 390, CashbackCents: 40, RefundedCents: 80,
			PurchasedAt: utils.NewDate(2026, 3, 1),
		},
		Items: []purchases.PurchaseItem{
			{ID: cpu, Label: "CPU", Quantity: 1, UnitPriceCents: 300},
			{ID: ram, Label: "RAM", Quantity: 2, UnitPriceCents: 50},
		},
		Adjustments: []purchases.PurchaseAdjustment{
			{Type: purchases.AdjustmentShipping, AmountCents: i64(10)},
			{Type: purchases.AdjustmentDiscount, AmountCents: i64(20), ItemID: &cpu},
		},
		Refunds: []purchases.PurchaseRefund{
			{AmountCents: 50, ItemID: &ram},
			{AmountCents: 30},
		},
	}
	return p, cpu, ram
}

func TestEntryAmountsWholePurchase(t *testing.T) {
	p, _, _ := pcOrder()
	p.ResaleProceedsCents = 25
	a, ok := EntryAmounts(p, nil)
	if !ok {
		t.Fatal("whole purchase not found")
	}
	want := Amounts{Currency: "EUR", PriceCents: 390, CashbackCents: 40, RefundedCents: 80,
		ResaleProceedsCents: 25, FinalCostCents: 270, NetCostCents: 245}
	if a != want {
		t.Fatalf("got %+v, want %+v", a, want)
	}
}

func TestEntryAmountsItemsSumToPurchase(t *testing.T) {
	p, cpu, ram := pcOrder()
	c, ok := EntryAmounts(p, &cpu)
	if !ok {
		t.Fatal("cpu not found")
	}
	r, ok := EntryAmounts(p, &ram)
	if !ok {
		t.Fatal("ram not found")
	}
	// CPU: 300 − 20 + 10 × 300/400 = 287.5 ; RAM: 100 + 2.5 = 102.5. The largest
	// remainder gives the odd cent to the first item so they add up to 390.
	if c.PriceCents != 288 || r.PriceCents != 102 {
		t.Fatalf("prices cpu=%d ram=%d", c.PriceCents, r.PriceCents)
	}
	// Items always add up exactly to the purchase.
	if c.PriceCents+r.PriceCents != p.PriceCents || c.CashbackCents+r.CashbackCents != p.CashbackCents ||
		c.RefundedCents+r.RefundedCents != p.RefundedCents {
		t.Fatalf("items do not add up: cpu=%+v ram=%+v", c, r)
	}
	// The RAM refund (50) is the RAM's own; the order refund (30) is shared.
	if r.RefundedCents < 50 || c.RefundedCents > 30 {
		t.Fatalf("refunds cpu=%d ram=%d", c.RefundedCents, r.RefundedCents)
	}
	if c.FinalCostCents != c.PriceCents-c.CashbackCents-c.RefundedCents {
		t.Fatalf("final cost not derived: %+v", c)
	}
}

func TestEntryAmountsUnknownItem(t *testing.T) {
	p, _, _ := pcOrder()
	other := uuid.New()
	if _, ok := EntryAmounts(p, &other); ok {
		t.Fatal("an item of another purchase must not be found")
	}
}

func TestEntryAmountsFreeItems(t *testing.T) {
	// All items free (subtotal 0) but shipping paid: split evenly.
	a, b := uuid.New(), uuid.New()
	p := purchases.PurchaseWithRelations{
		Purchase: purchases.Purchase{Currency: "EUR", PriceCents: 10},
		Items:    []purchases.PurchaseItem{{ID: a, Quantity: 1}, {ID: b, Quantity: 1}},
		Adjustments: []purchases.PurchaseAdjustment{
			{Type: purchases.AdjustmentShipping, AmountCents: i64(10)},
		},
	}
	x, _ := EntryAmounts(p, &a)
	if x.PriceCents != 5 {
		t.Fatalf("got %d, want 5", x.PriceCents)
	}
}

func TestAllocate(t *testing.T) {
	cases := []struct {
		total   int64
		weights []int64
		want    []int64
	}{
		{10, []int64{1, 1, 1}, []int64{4, 3, 3}},
		{-10, []int64{1, 1, 1}, []int64{-4, -3, -3}},
		{100, []int64{0, 0}, []int64{50, 50}},
		{7, []int64{3, 0, 1}, []int64{5, 0, 2}},
		{0, []int64{3, 1}, []int64{0, 0}},
	}
	for _, c := range cases {
		got := allocate(c.total, c.weights)
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("allocate(%d, %v) = %v, want %v", c.total, c.weights, got, c.want)
				break
			}
		}
	}
}

func TestEntryAmountsTaxIncludedAndPercent(t *testing.T) {
	a := uuid.New()
	pct := 10.0
	p := purchases.PurchaseWithRelations{
		// 200 − 10% discount on the item = 180; included tax does not count.
		Purchase: purchases.Purchase{Currency: "EUR", PriceCents: 180},
		Items:    []purchases.PurchaseItem{{ID: a, Quantity: 2, UnitPriceCents: 100}},
		Adjustments: []purchases.PurchaseAdjustment{
			{Type: purchases.AdjustmentDiscount, Percent: &pct, ItemID: &a},
			{Type: purchases.AdjustmentTax, AmountCents: i64(30), TaxIncluded: true},
		},
	}
	x, _ := EntryAmounts(p, &a)
	if x.PriceCents != 180 {
		t.Fatalf("got %d, want 180", x.PriceCents)
	}
}

func TestBaseEntryAmounts(t *testing.T) {
	p := purchases.PurchaseWithRelations{Purchase: purchases.Purchase{Currency: "USD", PriceCents: 200, CashbackCents: 20}}
	entry := Amounts{Currency: "USD", PriceCents: 100, CashbackCents: 10}
	entry.finalize()

	got := BaseEntryAmounts(p, entry, BaseAmounts{BaseCurrency: "EUR", PriceBaseCents: i64(180), CashbackBaseCents: i64(18)})
	if got == nil || got.Currency != "EUR" || got.PriceCents != 90 || got.CashbackCents != 9 || got.FinalCostCents != 81 {
		t.Fatalf("got %+v", got)
	}
	// Cashback present but not projected: no base value.
	if got := BaseEntryAmounts(p, entry, BaseAmounts{BaseCurrency: "EUR", PriceBaseCents: i64(180)}); got != nil {
		t.Fatalf("expected nil, got %+v", got)
	}
	// Never projected.
	if got := BaseEntryAmounts(p, entry, BaseAmounts{}); got != nil {
		t.Fatalf("expected nil, got %+v", got)
	}
}

func TestBuildDetail(t *testing.T) {
	p, cpu, ram := pcOrder()
	gpu := purchases.PurchaseWithRelations{Purchase: purchases.Purchase{
		ID: uuid.New(), Label: "GPU", Currency: "EUR", PriceCents: 500, PurchasedAt: utils.NewDate(2026, 4, 1)}}
	usd := purchases.PurchaseWithRelations{Purchase: purchases.Purchase{
		ID: uuid.New(), Label: "Case", Currency: "USD", PriceCents: 80, PurchasedAt: utils.NewDate(2026, 2, 1)}}

	secCPU := Section{ID: uuid.New(), Name: "CPU"}
	secGPU := Section{ID: uuid.New(), Name: "GPU", Position: 1}
	budget := int64(2000)
	nb := Notebook{ID: uuid.New(), Name: "Mon PC", Currency: "EUR", BudgetCents: &budget}

	entries := []Entry{
		{ID: uuid.New(), PurchaseID: &p.ID, ItemID: &cpu, SectionID: &secCPU.ID},
		{ID: uuid.New(), PurchaseID: &p.ID, ItemID: &ram},
		{ID: uuid.New(), PurchaseID: &gpu.ID, SectionID: &secGPU.ID},
		// Purchase deleted since: skipped.
		{ID: uuid.New(), PurchaseID: ptr(uuid.New())},
	}
	byPurchase := map[uuid.UUID]purchases.PurchaseWithRelations{p.ID: p, gpu.ID: gpu}

	d := BuildDetail(nb, []Section{secCPU, secGPU}, entries, byPurchase, nil, nil)
	if len(d.Entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(d.Entries))
	}
	// Most recent first, labels from the items.
	if d.Entries[0].Label != "GPU" || d.Entries[1].Label != "CPU" || d.Entries[2].Label != "RAM" {
		t.Fatalf("order/labels: %s, %s, %s", d.Entries[0].Label, d.Entries[1].Label, d.Entries[2].Label)
	}
	if d.Entries[2].Quantity != 2 {
		t.Fatalf("ram quantity = %d", d.Entries[2].Quantity)
	}
	if d.Sections[0].Totals.EntryCount != 1 || d.Sections[1].Totals.ByCurrency[0].PriceCents != 500 {
		t.Fatalf("section totals: %+v", d.Sections)
	}
	if d.Unsectioned.EntryCount != 1 {
		t.Fatalf("unsectioned = %d", d.Unsectioned.EntryCount)
	}
	if len(d.Totals.ByCurrency) != 1 || d.Totals.Base != nil || d.Totals.BaseMissing != 3 {
		t.Fatalf("totals: %+v", d.Totals)
	}
	// Single-currency notebook: the budget can be computed from the EUR total.
	spent := d.Totals.ByCurrency[0].FinalCostCents
	if d.BudgetSpentCents == nil || *d.BudgetSpentCents != spent || *d.BudgetRemainingCents != budget-spent {
		t.Fatalf("budget: spent=%v remaining=%v", d.BudgetSpentCents, d.BudgetRemainingCents)
	}

	// Mixing currencies without a base projection: no budget figure.
	entries = append(entries, Entry{ID: uuid.New(), PurchaseID: &usd.ID})
	byPurchase[usd.ID] = usd
	d = BuildDetail(nb, []Section{secCPU, secGPU}, entries, byPurchase, nil, nil)
	if len(d.Totals.ByCurrency) != 2 || d.BudgetSpentCents != nil {
		t.Fatalf("mixed currencies: %+v spent=%v", d.Totals.ByCurrency, d.BudgetSpentCents)
	}

	// With a base projection for everything, the base total drives the budget.
	base := map[uuid.UUID]BaseAmounts{
		p.ID:   {BaseCurrency: "EUR", PriceBaseCents: i64(390), CashbackBaseCents: i64(40), RefundedBaseCents: i64(80)},
		gpu.ID: {BaseCurrency: "EUR", PriceBaseCents: i64(500)},
		usd.ID: {BaseCurrency: "EUR", PriceBaseCents: i64(70)},
	}
	d = BuildDetail(nb, []Section{secCPU, secGPU}, entries, byPurchase, base, nil)
	if d.Totals.Base == nil || d.Totals.BaseMissing != 0 {
		t.Fatalf("base totals: %+v", d.Totals)
	}
	if *d.BudgetSpentCents != d.Totals.Base.FinalCostCents {
		t.Fatalf("budget spent %d, base final %d", *d.BudgetSpentCents, d.Totals.Base.FinalCostCents)
	}

	s := BuildSummary(d)
	if s.PurchaseCount != 3 || s.SectionCount != 2 {
		t.Fatalf("summary: %+v", s)
	}
}

func TestInputValidation(t *testing.T) {
	neg := int64(-1)
	cases := []struct {
		in   Input
		want error
	}{
		{Input{Name: "  "}, ErrNameRequired},
		{Input{Name: "PC", Color: "red"}, ErrColorInvalid},
		{Input{Name: "PC", Currency: "EURO"}, ErrCurrencyInvalid},
		{Input{Name: "PC", BudgetCents: &neg}, ErrBudgetNegative},
		{Input{Name: "PC", Color: "#4F46E5"}, nil},
	}
	for _, c := range cases {
		in := c.in
		in.Normalize()
		_, err := in.IsValid()
		if err != c.want {
			t.Errorf("%+v: got %v, want %v", c.in, err, c.want)
		}
	}
	in := Input{Name: "pc"}
	in.Normalize()
	if in.Currency != "EUR" {
		t.Errorf("default currency = %q", in.Currency)
	}
	if _, err := (SectionInput{Name: ""}).IsValid(); err != ErrNameRequired {
		t.Errorf("section without name: %v", err)
	}
	if _, err := (EntryInput{}).IsValid(); err != ErrPurchaseRequired {
		t.Errorf("entry without purchase: %v", err)
	}
}

func TestCurrentTotalsAndResales(t *testing.T) {
	cpu, ram := uuid.New(), uuid.New()
	old := purchases.PurchaseWithRelations{
		Purchase: purchases.Purchase{ID: uuid.New(), Label: "Old build", Currency: "EUR", PriceCents: 15000,
			ResaleProceedsCents: 4413, PurchasedAt: utils.NewDate(2020, 8, 24)},
		Items: []purchases.PurchaseItem{
			{ID: cpu, Label: "Ryzen 7 1700", Quantity: 1, UnitPriceCents: 10000},
			{ID: ram, Label: "RAM 2x8", Quantity: 1, UnitPriceCents: 5000},
		},
		Resales: []purchases.PurchaseResale{
			{ItemIDs: []uuid.UUID{ram}, AmountCents: 4413, Buyer: "Cécile", SoldAt: utils.NewDate(2024, 8, 21)},
			{ItemIDs: []uuid.UUID{cpu}, AmountCents: 0, Buyer: "Cécile", SoldAt: utils.NewDate(2024, 8, 21)},
		},
	}
	gpu := purchases.PurchaseWithRelations{Purchase: purchases.Purchase{
		ID: uuid.New(), Label: "RTX 3070", Currency: "EUR", PriceCents: 108325, PurchasedAt: utils.NewDate(2022, 1, 19)}}

	entries := []Entry{
		{ID: uuid.New(), PurchaseID: &old.ID, ItemID: &cpu, Status: StatusSold},
		{ID: uuid.New(), PurchaseID: &old.ID, ItemID: &ram, Status: StatusSold},
		{ID: uuid.New(), PurchaseID: &gpu.ID, Status: StatusInUse},
	}
	d := BuildDetail(Notebook{Currency: "EUR"}, nil, entries,
		map[uuid.UUID]purchases.PurchaseWithRelations{old.ID: old, gpu.ID: gpu}, nil, nil)

	if d.Totals.EntryCount != 3 || d.Current.EntryCount != 1 || d.Current.ByCurrency[0].PriceCents != 108325 {
		t.Fatalf("totals=%+v current=%+v", d.Totals, d.Current)
	}
	all := d.Totals.ByCurrency[0]
	if all.PriceCents != 123325 || all.ResaleProceedsCents != 4413 || all.NetCostCents != 123325-4413 {
		t.Fatalf("overall: %+v", all)
	}
	for _, e := range d.Entries {
		switch e.Label {
		case "RAM 2x8":
			if len(e.Resales) != 1 || e.Resales[0].Buyer != "Cécile" || e.Amounts.ResaleProceedsCents != 4413 {
				t.Fatalf("ram resales: %+v amounts %+v", e.Resales, e.Amounts)
			}
		case "Ryzen 7 1700":
			if len(e.Resales) != 1 || e.Resales[0].AmountCents != 0 {
				t.Fatalf("cpu resales: %+v", e.Resales)
			}
		case "RTX 3070":
			if len(e.Resales) != 0 {
				t.Fatalf("gpu resales: %+v", e.Resales)
			}
		}
	}

	// A whole-purchase sale shows on each item entry as shared.
	shared := entryResales(purchases.PurchaseWithRelations{Resales: []purchases.PurchaseResale{{AmountCents: 100}}}, &cpu)
	if len(shared) != 1 || !shared[0].Shared {
		t.Fatalf("shared: %+v", shared)
	}
	if got := entryResales(old, nil); len(got) != 2 || got[0].Shared {
		t.Fatalf("whole entry resales: %+v", got)
	}
}

func TestEntryStatusValidation(t *testing.T) {
	if _, err := (EntryInput{PurchaseID: uuid.New(), Status: "broken"}).IsValid(); err != ErrStatusInvalid {
		t.Fatalf("got %v", err)
	}
	if _, err := (EntryInput{PurchaseID: uuid.New(), Status: StatusLost}).IsValid(); err != nil {
		t.Fatalf("got %v", err)
	}
	p := EntryPatch{}
	p.Status.Present, p.Status.Value = true, ""
	if _, err := p.IsValid(); err != ErrStatusInvalid {
		t.Fatalf("empty status patch: %v", err)
	}
}

func TestBuildDetailSubscription(t *testing.T) {
	sub := purchases.Subscription{
		ID: uuid.New(), Label: "Cloud backup", Currency: "EUR", Status: purchases.SubStatusActive,
		AmountCents: 1200, IntervalUnit: purchases.IntervalYear, IntervalCount: 1,
		StartAt: utils.NewDate(2025, 1, 10),
	}
	occ := func(y int, price int64) purchases.PurchaseWithRelations {
		return purchases.PurchaseWithRelations{Purchase: purchases.Purchase{
			ID: uuid.New(), Label: "Cloud backup", Currency: "EUR", PriceCents: price,
			PurchasedAt: utils.NewDate(y, 1, 10), SubscriptionID: &sub.ID}}
	}
	o1, o2, o3 := occ(2025, 1000), occ(2026, 1200), occ(2027, 1200)
	nas := purchases.PurchaseWithRelations{Purchase: purchases.Purchase{
		ID: uuid.New(), Label: "NAS", Currency: "EUR", PriceCents: 50000, PurchasedAt: utils.NewDate(2024, 12, 1)}}
	byPurchase := map[uuid.UUID]purchases.PurchaseWithRelations{o1.ID: o1, o2.ID: o2, o3.ID: o3, nas.ID: nas}
	subs := map[uuid.UUID]purchases.Subscription{sub.ID: sub}

	entries := []Entry{
		{ID: uuid.New(), PurchaseID: &nas.ID, Status: StatusInUse},
		{ID: uuid.New(), SubscriptionID: &sub.ID, Status: StatusInUse, IncludeCharges: true},
		// The 2027 charge is also filed on its own: it must not count twice.
		{ID: uuid.New(), PurchaseID: &o3.ID, Status: StatusInUse},
	}
	d := BuildDetail(Notebook{Currency: "EUR"}, nil, entries, byPurchase, nil, subs)
	if len(d.Entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(d.Entries))
	}
	var se *EntryDetail
	for i := range d.Entries {
		if d.Entries[i].Subscription != nil {
			se = &d.Entries[i]
		}
	}
	if se == nil || se.Subscription.OccurrenceCount != 2 || se.Amounts.PriceCents != 2200 {
		t.Fatalf("subscription entry = %+v", se)
	}
	if !se.PurchasedAt.Time.Equal(o2.PurchasedAt.Time) {
		t.Fatalf("subscription entry date = %v, want last counted charge", se.PurchasedAt)
	}
	if got := d.Totals.ByCurrency[0].PriceCents; got != 50000+2200+1200 {
		t.Fatalf("total price = %d", got)
	}
	if len(d.Recurring) != 1 || d.Recurring[0].MonthlyCents != 100 || d.Recurring[0].YearlyCents != 1200 {
		t.Fatalf("recurring = %+v", d.Recurring)
	}
	if s := BuildSummary(d); s.PurchaseCount != 2 || s.SubscriptionCount != 1 {
		t.Fatalf("summary counts = %d purchases, %d subscriptions", s.PurchaseCount, s.SubscriptionCount)
	}

	// Cancelled: still counts what was paid, but no running cost.
	sub.Status = purchases.SubStatusCancelled
	subs[sub.ID] = sub
	d = BuildDetail(Notebook{Currency: "EUR"}, nil, entries, byPurchase, nil, subs)
	if len(d.Recurring) != 0 {
		t.Fatalf("recurring after cancel = %+v", d.Recurring)
	}

	// Nothing charged yet: listed, no amounts, totals untouched.
	fresh := purchases.Subscription{ID: uuid.New(), Label: "Domain", Currency: "EUR",
		Status: purchases.SubStatusActive, AmountCents: 1500, IntervalUnit: purchases.IntervalYear, IntervalCount: 1}
	subs[fresh.ID] = fresh
	d = BuildDetail(Notebook{Currency: "EUR"}, nil,
		[]Entry{{ID: uuid.New(), SubscriptionID: &fresh.ID}}, byPurchase, nil, subs)
	if len(d.Entries) != 1 || d.Totals.EntryCount != 0 || d.Entries[0].Amounts.Currency != "EUR" {
		t.Fatalf("fresh subscription detail = %+v", d)
	}
}

func TestEntryInputTarget(t *testing.T) {
	sub := uuid.New()
	if _, err := (EntryInput{}).IsValid(); err != ErrPurchaseRequired {
		t.Fatalf("empty: %v", err)
	}
	if _, err := (EntryInput{PurchaseID: uuid.New(), SubscriptionID: &sub}).IsValid(); err != ErrTargetInvalid {
		t.Fatalf("both: %v", err)
	}
	if _, err := (EntryInput{SubscriptionID: &sub, ItemIDs: []uuid.UUID{uuid.New()}}).IsValid(); err != ErrItemInvalid {
		t.Fatalf("items on subscription: %v", err)
	}
	if _, err := (EntryInput{SubscriptionID: &sub}).IsValid(); err != nil {
		t.Fatalf("subscription: %v", err)
	}
}

func TestWholeEntryListsItemsWithRetail(t *testing.T) {
	p, cpu, ram := pcOrder()
	p.RetailPriceCents = 450
	p.Items[0].RetailUnitPriceCents = 350
	p.Items[0].Link = "https://shop/cpu"
	p.Items[1].RetailUnitPriceCents = 50
	nb := Notebook{ID: uuid.New(), Name: "PC", Currency: "EUR"}
	entries := []Entry{{ID: uuid.New(), PurchaseID: &p.ID, Status: StatusSold}}
	base := map[uuid.UUID]BaseAmounts{p.ID: {BaseCurrency: "EUR", PriceBaseCents: i64(390),
		CashbackBaseCents: i64(40), RefundedBaseCents: i64(80)}}
	d := BuildDetail(nb, nil, entries, map[uuid.UUID]purchases.PurchaseWithRelations{p.ID: p}, base, nil)
	if len(d.Entries) != 1 {
		t.Fatalf("entries = %d", len(d.Entries))
	}
	e := d.Entries[0]
	if e.Amounts.RetailCents != 450 || d.Totals.ByCurrency[0].RetailCents != 450 {
		t.Fatalf("retail = %d / total %d", e.Amounts.RetailCents, d.Totals.ByCurrency[0].RetailCents)
	}
	// Missing retail projection falls back to the price rate (1:1 here).
	if e.BaseAmounts == nil || e.BaseAmounts.RetailCents != 450 {
		t.Fatalf("base = %+v", e.BaseAmounts)
	}
	if len(e.Items) != 2 || e.Items[0].ID != cpu || e.Items[1].ID != ram {
		t.Fatalf("items = %+v", e.Items)
	}
	if e.Items[0].Link != "https://shop/cpu" || e.Items[0].Amounts.RetailCents != 350 || e.Items[1].Amounts.RetailCents != 100 {
		t.Fatalf("item details = %+v", e.Items)
	}
	if e.Items[0].Amounts.PriceCents+e.Items[1].Amounts.PriceCents != 390 {
		t.Fatalf("items do not add up")
	}
	// A returned part is not in the current build.
	if d.Current.EntryCount != 0 {
		t.Fatalf("current = %d", d.Current.EntryCount)
	}
	if !IsValidStatus(StatusReturned) || !IsValidStatus(StatusRefunded) {
		t.Fatal("return statuses invalid")
	}
}

func TestRefundedEntriesLeftOutOfTotals(t *testing.T) {
	kept, _, _ := pcOrder()
	refundedEntry, _, _ := pcOrder()
	refundedEntry.ID = uuid.New()
	refundedPurchase, _, _ := pcOrder()
	refundedPurchase.ID = uuid.New()
	refundedPurchase.Status = purchases.StatusRefunded
	nb := Notebook{ID: uuid.New(), Name: "PC", Currency: "EUR"}
	entries := []Entry{
		{ID: uuid.New(), PurchaseID: &kept.ID},
		{ID: uuid.New(), PurchaseID: &refundedEntry.ID, Status: StatusRefunded},
		{ID: uuid.New(), PurchaseID: &refundedPurchase.ID},
	}
	byPurchase := map[uuid.UUID]purchases.PurchaseWithRelations{
		kept.ID: kept, refundedEntry.ID: refundedEntry, refundedPurchase.ID: refundedPurchase,
	}
	d := BuildDetail(nb, nil, entries, byPurchase, nil, nil)
	if len(d.Entries) != 3 {
		t.Fatalf("entries = %d, all must stay listed", len(d.Entries))
	}
	if d.Totals.EntryCount != 1 || d.Totals.ByCurrency[0].PriceCents != kept.PriceCents {
		t.Fatalf("totals = %+v, want only the kept purchase", d.Totals)
	}
}

// A sale of several items is allocated on those items only, by price share.
func TestResaleOfSeveralItems(t *testing.T) {
	cpu, ram, psu := uuid.New(), uuid.New(), uuid.New()
	p := purchases.PurchaseWithRelations{
		Purchase: purchases.Purchase{ID: uuid.New(), Currency: "EUR", PriceCents: 600, ResaleProceedsCents: 300},
		Items: []purchases.PurchaseItem{
			{ID: cpu, Quantity: 1, UnitPriceCents: 300},
			{ID: ram, Quantity: 1, UnitPriceCents: 100},
			{ID: psu, Quantity: 1, UnitPriceCents: 200},
		},
		Resales: []purchases.PurchaseResale{{AmountCents: 320, FeesCents: 20, ItemIDs: []uuid.UUID{cpu, ram}}},
	}
	want := map[uuid.UUID]int64{cpu: 225, ram: 75, psu: 0}
	for id, w := range want {
		a, ok := EntryAmounts(p, ptr(id))
		if !ok || a.ResaleProceedsCents != w {
			t.Errorf("item resale = %d, want %d", a.ResaleProceedsCents, w)
		}
	}
	if got := entryResales(p, ptr(cpu)); len(got) != 1 || !got[0].Shared {
		t.Errorf("cpu resales = %+v, want one shared", got)
	}
	if got := entryResales(p, ptr(psu)); len(got) != 0 {
		t.Errorf("psu resales = %+v, want none", got)
	}
}
