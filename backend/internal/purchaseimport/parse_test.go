package purchaseimport

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
)

func TestParseCents(t *testing.T) {
	cases := map[string]int64{
		"":           0,
		"1149.99":    114999,
		"1149,99":    114999,
		"1 149,99 €": 114999,
		"1 149,99":   114999,
		"1,149.99":   114999,
		"1.149,99":   114999,
		"$1,149.99":  114999,
		"1,149":      114900,
		"12,5":       1250,
		"EUR 20":     2000,
		"1.149.000":  114900000,
		"0":          0,
	}
	for in, want := range cases {
		got, err := parseCents(in)
		if err != nil {
			t.Errorf("parseCents(%q): unexpected error %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("parseCents(%q) = %d, want %d", in, got, want)
		}
	}
	for _, bad := range []string{"abc", "-", "€"} {
		if _, err := parseCents(bad); err == nil {
			t.Errorf("parseCents(%q): expected an error", bad)
		}
	}
}

func TestParseDate(t *testing.T) {
	want := utils.NewDate(2026, 10, 28)
	for _, in := range []string{"2026-10-28", "28/10/2026", "28.10.2026", "28-10-2026", "2026/10/28", "46323"} {
		got, err := parseDate(in)
		if err != nil {
			t.Errorf("parseDate(%q): unexpected error %v", in, err)
			continue
		}
		if !got.Equal(want.Time) {
			t.Errorf("parseDate(%q) = %s, want %s", in, got.Format(utils.DateLayout), want.Format(utils.DateLayout))
		}
	}
	if d, err := parseDate(""); err != nil || !d.IsZero() {
		t.Errorf("parseDate(\"\") = %v, %v; want zero, nil", d, err)
	}
	for _, bad := range []string{"2026", "next week", "31/02/2026", "13/13/2026"} {
		if _, err := parseDate(bad); err == nil {
			t.Errorf("parseDate(%q): expected an error", bad)
		}
	}
}

func TestParseEnum(t *testing.T) {
	cases := []struct {
		in, want string
		values   map[string]string
	}{
		{"Clôturé", purchases.StatusClosed, statusAliases},
		{"closed", purchases.StatusClosed, statusAliases},
		{"Cashback demandé", purchases.StatusCashbackRequested, statusAliases},
		{"cashback_requested", purchases.StatusCashbackRequested, statusAliases},
		{"", purchases.StatusOrdered, statusAliases},
		{"En attente", purchases.CashbackWaiting, cashbackStatusAliases},
		{"Versé", purchases.CashbackPaid, cashbackStatusAliases},
	}
	for _, c := range cases {
		got, ok := parseEnum(c.in, purchases.StatusOrdered, c.values)
		if !ok || got != c.want {
			t.Errorf("parseEnum(%q) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}
	if _, ok := parseEnum("whatever", "", statusAliases); ok {
		t.Error("parseEnum(\"whatever\"): expected not ok")
	}
}

func TestMapColumns(t *testing.T) {
	// French export headers, a synonym, an ignored derived column and a duplicate.
	m := MapColumns([]string{"Date d'achat", "Libellé", "Prix", "Coût final", "Boutique", "N° commande", "Garantie jusqu’au", "Prix"})
	want := map[int]Field{0: FieldPurchasedAt, 1: FieldLabel, 2: FieldPrice, 4: FieldPlatform, 5: FieldOrderNumber, 6: FieldWarrantyUntil}
	if len(m.ByIndex) != len(want) {
		t.Fatalf("mapped %d columns, want %d: %v", len(m.ByIndex), len(want), m.ByIndex)
	}
	for idx, f := range want {
		if m.ByIndex[idx] != f {
			t.Errorf("column %d mapped to %q, want %q", idx, m.ByIndex[idx], f)
		}
	}
	if len(m.Missing) != 0 {
		t.Errorf("unexpected missing fields %v", m.Missing)
	}
	if missing := MapColumns([]string{"Libellé"}).Missing; len(missing) != 2 {
		t.Errorf("missing = %v, want purchasedAt and price", missing)
	}
}

func TestReadCSV(t *testing.T) {
	data := []byte("\xEF\xBB\xBFDate d'achat;Libellé;Prix;Tags\r\n2026-10-28;Casque;279,00;\"Black Friday, Revente\"\r\n;;;\r\n")
	s, err := Read(t.Context(), data, "achats.csv")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(s.Headers) != 4 || s.Headers[0] != "Date d'achat" {
		t.Errorf("headers = %q", s.Headers)
	}
	if len(s.Rows) != 1 {
		t.Fatalf("rows = %d, want 1 (blank row dropped)", len(s.Rows))
	}
	if got := splitList(s.Rows[0][3]); len(got) != 2 || got[1] != "Revente" {
		t.Errorf("tags = %q", got)
	}
	if _, err := Read(t.Context(), data, "achats.pdf"); err != ErrUnsupportedFormat {
		t.Errorf("Read(.pdf) error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestBuildRow(t *testing.T) {
	m := MapColumns([]string{"date", "label", "price", "cashback", "status", "returnDeadline"})
	r := buildRow(2, []string{"28/10/2026", "Casque", "279,00", "22", "Reçu", "11/11/2026"}, m, "EUR")
	if len(r.Errors) != 0 {
		t.Fatalf("unexpected errors %v", r.Errors)
	}
	in := r.input
	if in.PriceCents != 27900 || in.CashbackCents != 2200 || in.Status != purchases.StatusReceived {
		t.Errorf("parsed %+v", in)
	}
	if in.CashbackStatus != purchases.CashbackExpected {
		t.Errorf("cashback status = %q, want expected (cashback > 0, no status given)", in.CashbackStatus)
	}
	if in.Currency != "EUR" {
		t.Errorf("currency = %q, want the default", in.Currency)
	}

	bad := buildRow(3, []string{"hier", "", "abc", "", "", "01/01/2020"}, m, "EUR")
	codes := map[Field]string{}
	for _, e := range bad.Errors {
		codes[e.Field] = e.Code
	}
	if codes[FieldPurchasedAt] != "invalid-date" || codes[FieldLabel] != "required" || codes[FieldPrice] != "invalid-amount" {
		t.Errorf("errors = %v", bad.Errors)
	}
}
