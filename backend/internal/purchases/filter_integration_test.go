package purchases

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// The payment / document / resale / debt / currency / kind filters, end to end.
func TestListFilterPaymentAndFlags(t *testing.T) {
	db, repo := setupDB(t)
	user := newTestUser(t, db)

	mk := func(label, currency string) uuid.UUID {
		t.Helper()
		id, err := repo.Create(user, PurchaseInput{
			Label: label, Currency: currency, Status: StatusPaid, CashbackStatus: CashbackNone,
			PurchasedAt: utils.NewDate(2026, 10, 2),
			Items:       []PurchaseItemInput{{Label: label, Quantity: 1, UnitPriceCents: 1000}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	paid, sold := mk("Paid by card", "EUR"), mk("Sold", "USD")

	bank, card := uuid.New(), uuid.New()
	exec(`INSERT INTO payment_accounts (id, user_id, kind, name) VALUES ($1, $2, 'bank', 'Bank')`, bank, user)
	exec(`INSERT INTO payment_accounts (id, user_id, kind, parent_id, name) VALUES ($1, $2, 'card', $3, 'Card')`, card, user, bank)
	exec(`INSERT INTO purchase_payments (purchase_id, user_id, account_id, amount_cents, channel) VALUES ($1, $2, $3, 1000, 'card')`, paid, user, card)
	exec(`INSERT INTO purchase_attachments (purchase_id, user_id, type, file_name, storage_key) VALUES ($1, $2, 'invoice', 'f.pdf', 'k1')`, paid, user)
	exec(`INSERT INTO purchase_attachments (purchase_id, user_id, type, file_name, storage_key) VALUES ($1, $2, 'image', 'p.jpg', 'k2')`, sold, user)
	exec(`INSERT INTO purchase_resales (purchase_id, user_id, amount_cents) VALUES ($1, $2, 500)`, sold, user)
	exec(`INSERT INTO purchase_reimbursements (purchase_id, user_id, debtor, amount_cents) VALUES ($1, $2, 'Alex', 300)`, sold, user)

	yes, no := true, false
	cases := []struct {
		name string
		f    ListFilter
		want []uuid.UUID
	}{
		{"bank matches its card", ListFilter{PaymentAccountIDs: []uuid.UUID{bank}}, []uuid.UUID{paid}},
		{"card", ListFilter{PaymentAccountIDs: []uuid.UUID{card}}, []uuid.UUID{paid}},
		{"channel", ListFilter{PaymentChannels: []string{"card"}}, []uuid.UUID{paid}},
		{"other channel", ListFilter{PaymentChannels: []string{"transfer"}}, nil},
		{"currency", ListFilter{Currencies: []string{"USD"}}, []uuid.UUID{sold}},
		{"with document (pictures don't count)", ListFilter{HasDocument: &yes}, []uuid.UUID{paid}},
		{"without document", ListFilter{HasDocument: &no}, []uuid.UUID{sold}},
		{"with resale", ListFilter{HasResale: &yes}, []uuid.UUID{sold}},
		{"with debt", ListFilter{HasDebt: &yes}, []uuid.UUID{sold}},
		{"without debt", ListFilter{HasDebt: &no}, []uuid.UUID{paid}},
		{"standard kind", ListFilter{Kind: KindStandard}, []uuid.UUID{paid, sold}},
		{"subscription kind", ListFilter{Kind: KindSubscription}, nil},
	}
	for _, c := range cases {
		c.f.Normalize()
		got, total, err := repo.List(user, c.f)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		ids := map[uuid.UUID]bool{}
		for _, p := range got {
			ids[p.ID] = true
		}
		if int(total) != len(c.want) || len(got) != len(c.want) {
			t.Errorf("%s: got %d (total %d), want %d", c.name, len(got), total, len(c.want))
			continue
		}
		for _, id := range c.want {
			if !ids[id] {
				t.Errorf("%s: missing %s", c.name, id)
			}
		}
	}
}
