// Package payments holds the detailed payment information of purchases: the
// user's banks and cards, the actual debits of a purchase (including payments in
// several instalments such as PayPal 4x or Klarna) and the money a person owes
// the user for a purchase (reimbursements, distinct from merchant refunds).
package payments

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

var (
	ErrNotFound            = errors.New("payment-not-found")
	ErrPurchaseNotFound    = errors.New("purchase-not-found")
	ErrAccountInvalid      = errors.New("payment-account-invalid")
	ErrAccountNameRequired = errors.New("payment-account-name-required")
	ErrAmountInvalid       = errors.New("payment-amount-invalid")
	ErrInstallmentsInvalid = errors.New("payment-installments-invalid")
	ErrChannelInvalid      = errors.New("payment-channel-invalid")
	// ErrAccountInUse: the account is referenced by payments or subscription
	// splits; archive it instead of deleting it.
	ErrAccountInUse          = errors.New("payment-account-in-use")
	ErrDebtorRequired        = errors.New("reimbursement-debtor-required")
	ErrReimbursementNotFound = errors.New("reimbursement-not-found")
	// ErrItemInvalid: the targeted article does not belong to the purchase.
	ErrItemInvalid = errors.New("reimbursement-item-invalid")
	// ErrQuantityInvalid: a quantity must be >= 1 (or omitted for "whole").
	ErrQuantityInvalid = errors.New("reimbursement-quantity-invalid")
)

const (
	KindBank = "bank"
	KindCard = "card"
	// KindCurrent is a current account (compte courant): only the last 4
	// characters of its IBAN are stored, never the full IBAN.
	KindCurrent = "current"
	// KindWallet is an e-wallet balance (PayPal, Lydia...).
	KindWallet = "wallet"

	// Payment channels: how a payment was made.
	ChannelCard        = "card"
	ChannelDirectDebit = "direct_debit"
	ChannelTransfer    = "transfer"
	ChannelWallet      = "wallet"
	ChannelCash        = "cash"
	ChannelOther       = "other"

	MaxInstallments = 48
)

// ValidChannel reports whether c is a known payment channel ("" = unspecified).
func ValidChannel(c string) bool {
	switch c {
	case "", ChannelCard, ChannelDirectDebit, ChannelTransfer, ChannelWallet, ChannelCash, ChannelOther:
		return true
	}
	return false
}

// Account is a bank, a card, a current account or an e-wallet owned by the
// user. A card or a current account may point to its bank.
type Account struct {
	ID        uuid.UUID  `json:"id" db:"id"`
	UserID    uuid.UUID  `json:"userId" db:"user_id"`
	Kind      string     `json:"kind" db:"kind"`
	ParentID  *uuid.UUID `json:"parentId,omitempty" db:"parent_id"`
	Name      string     `json:"name" db:"name"`
	Network   string     `json:"network" db:"network"`
	CardType  string     `json:"cardType" db:"card_type"`
	Last4     string     `json:"last4" db:"last4"`
	Color     string     `json:"color" db:"color"`
	Archived  bool       `json:"archived" db:"archived"`
	CreatedAt time.Time  `json:"createdAt" db:"created_at"`
	// UpdatedAt changes on every edit / logo change (cache-buster for the logo URL).
	UpdatedAt      time.Time `json:"updatedAt" db:"updated_at"`
	LogoStorageKey string    `json:"-" db:"logo_storage_key"`
	LogoMimeType   string    `json:"-" db:"logo_mime_type"`
	HasLogo        bool      `json:"hasLogo" db:"-"`
}

// AccountInput is the create/update payload of an Account.
type AccountInput struct {
	Kind     string     `json:"kind"`
	ParentID *uuid.UUID `json:"parentId"`
	Name     string     `json:"name"`
	Network  string     `json:"network"`
	CardType string     `json:"cardType"`
	Last4    string     `json:"last4"`
	Color    string     `json:"color"`
	Archived bool       `json:"archived"`
}

// Normalize trims the input and validates it.
func (in *AccountInput) Normalize() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Last4 = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in.Last4), " ", ""))
	switch in.Kind {
	case KindBank, KindCard, KindCurrent, KindWallet:
	default:
		return ErrAccountInvalid
	}
	if in.Name == "" || len(in.Name) > 80 {
		return ErrAccountNameRequired
	}
	if len(in.Last4) > 4 {
		return ErrAccountInvalid
	}
	for _, c := range in.Last4 {
		digit := c >= '0' && c <= '9'
		// IBAN tails may hold letters (current accounts only).
		if !digit && !(in.Kind == KindCurrent && c >= 'A' && c <= 'Z') {
			return ErrAccountInvalid
		}
	}
	switch in.Kind {
	case KindBank, KindWallet:
		in.ParentID, in.Network, in.CardType, in.Last4 = nil, "", "", ""
	case KindCurrent:
		in.Network, in.CardType = "", ""
	}
	return nil
}

// Payment is one debit of a purchase. Instalments of one plan share PlanID.
type Payment struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	PurchaseID  uuid.UUID  `json:"purchaseId" db:"purchase_id"`
	UserID      uuid.UUID  `json:"userId" db:"user_id"`
	AccountID   *uuid.UUID `json:"accountId,omitempty" db:"account_id"`
	MethodID    *uuid.UUID `json:"methodId,omitempty" db:"method_id"`
	AmountCents int64      `json:"amountCents" db:"amount_cents"`
	// BaseAmountCents: what the payment really cost in the base currency (bank
	// statement) for a foreign-currency purchase; nil = unknown (estimated).
	BaseAmountCents  *int64     `json:"baseAmountCents,omitempty" db:"base_amount_cents"`
	DueDate          utils.Date `json:"dueDate" db:"due_date" swaggertype:"string" format:"date"`
	Paid             bool       `json:"paid" db:"paid"`
	PlanID           *uuid.UUID `json:"planId,omitempty" db:"plan_id"`
	InstallmentIndex int        `json:"installmentIndex" db:"installment_index"`
	InstallmentCount int        `json:"installmentCount" db:"installment_count"`
	Note             string     `json:"note" db:"note"`
	// Channel: card, direct_debit, transfer, wallet, cash, other ("" = unspecified).
	Channel string `json:"channel" db:"channel"`
	// AutoGenerated: created from the subscription's default breakdown and not
	// edited since (only those are recomputed when the occurrence changes).
	AutoGenerated bool      `json:"autoGenerated" db:"auto_generated"`
	CreatedAt     time.Time `json:"createdAt" db:"created_at"`
}

// PaymentInput creates one payment, or a plan of N instalments when
// Installments > 1: the total AmountCents is split evenly (the remainder goes to
// the first instalment), the first instalment is due on DueDate and the next
// ones every IntervalDays (or every month when IntervalDays is 0). Instalments
// already past are marked paid when FirstPaid is true or their date is past.
type PaymentInput struct {
	AccountID   *uuid.UUID `json:"accountId"`
	MethodID    *uuid.UUID `json:"methodId"`
	AmountCents int64      `json:"amountCents"`
	// BaseAmountCents: real amount in the base currency (single payment only).
	BaseAmountCents *int64     `json:"baseAmountCents"`
	DueDate         utils.Date `json:"dueDate" swaggertype:"string" format:"date"`
	Paid            *bool      `json:"paid"`
	Installments    int        `json:"installments"`
	IntervalDays    int        `json:"intervalDays"`
	Note            string     `json:"note"`
	Channel         string     `json:"channel"`
}

// PaymentPatch edits one payment (or one instalment of a plan) individually:
// paid flag, due date and/or amount. Omitted fields are left unchanged.
//
// Totals: instalments are independent rows, so editing one amount changes the
// sum of the plan (e.g. to include fees) without touching the other
// instalments nor the purchase price. The payments total is always the sum of
// the rows; its difference with the purchase price is shown as uncovered /
// over-covered by the UI.
type PaymentPatch struct {
	Paid        *bool       `json:"paid"`
	DueDate     *utils.Date `json:"dueDate" swaggertype:"string" format:"date"`
	AmountCents *int64      `json:"amountCents"`
	// BaseAmountCents sets the real base-currency amount; ClearBaseAmount
	// reverts it to the estimate.
	BaseAmountCents *int64 `json:"baseAmountCents"`
	ClearBaseAmount bool   `json:"clearBaseAmount"`
	// AccountID / Channel re-assign the payment (split across accounts).
	AccountID *uuid.UUID `json:"accountId"`
	// ClearAccount detaches the payment from any account.
	ClearAccount bool    `json:"clearAccount"`
	Channel      *string `json:"channel"`
}

// MaxAmountCents bounds a single payment amount (sanity check).
const MaxAmountCents = int64(1_000_000_000_00)

// Validate checks the patch values.
func (p PaymentPatch) Validate() error {
	if p.AmountCents != nil && (*p.AmountCents <= 0 || *p.AmountCents > MaxAmountCents) {
		return ErrAmountInvalid
	}
	if p.Channel != nil && !ValidChannel(*p.Channel) {
		return ErrChannelInvalid
	}
	if p.BaseAmountCents != nil && (*p.BaseAmountCents <= 0 || *p.BaseAmountCents > MaxAmountCents) {
		return ErrAmountInvalid
	}
	return nil
}

// BuildPayments validates the input and expands it into payment rows.
func (in PaymentInput) BuildPayments(userID, purchaseID uuid.UUID, today utils.Date) ([]Payment, error) {
	if in.AmountCents <= 0 {
		return nil, ErrAmountInvalid
	}
	if !ValidChannel(in.Channel) {
		return nil, ErrChannelInvalid
	}
	if in.BaseAmountCents != nil && (*in.BaseAmountCents <= 0 || *in.BaseAmountCents > MaxAmountCents) {
		return nil, ErrAmountInvalid
	}
	n := in.Installments
	if n == 0 {
		n = 1
	}
	if n < 1 || n > MaxInstallments || int64(n) > in.AmountCents || in.IntervalDays < 0 || in.IntervalDays > 366 {
		return nil, ErrInstallmentsInvalid
	}
	start := in.DueDate
	if start.IsZero() {
		start = today
	}
	note := strings.TrimSpace(in.Note)
	if len(note) > 200 {
		note = note[:200]
	}
	var planID *uuid.UUID
	if n > 1 {
		id := uuid.New()
		planID = &id
	}
	share := in.AmountCents / int64(n)
	rem := in.AmountCents - share*int64(n)
	out := make([]Payment, n)
	for i := 0; i < n; i++ {
		var due time.Time
		if in.IntervalDays > 0 {
			due = start.AddDate(0, 0, i*in.IntervalDays)
		} else {
			due = addMonthsClamped(start.Time, i)
		}
		amount := share
		if i == 0 {
			amount += rem
		}
		paid := !due.After(today.Time)
		if in.Paid != nil && n == 1 {
			paid = *in.Paid
		} else if in.Paid != nil && i == 0 {
			paid = *in.Paid
		}
		out[i] = Payment{
			ID: uuid.New(), PurchaseID: purchaseID, UserID: userID,
			AccountID: in.AccountID, MethodID: in.MethodID,
			AmountCents: amount, DueDate: utils.Date{Time: due}, Paid: paid,
			PlanID: planID, InstallmentIndex: i + 1, InstallmentCount: n, Note: note,
			Channel: in.Channel,
		}
	}
	if n == 1 {
		out[0].BaseAmountCents = in.BaseAmountCents
	}
	return out, nil
}

// addMonthsClamped adds m months, clamping the day to the target month's end
// (31 Jan + 1 month = 28/29 Feb instead of overflowing into March).
func addMonthsClamped(t time.Time, m int) time.Time {
	y, mo, d := t.Date()
	first := time.Date(y, mo+time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	if d > last {
		d = last
	}
	return time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, time.UTC)
}

// Reimbursement is money a person owes the user for a purchase.
type Reimbursement struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	PurchaseID  uuid.UUID  `json:"purchaseId" db:"purchase_id"`
	UserID      uuid.UUID  `json:"userId" db:"user_id"`
	Debtor      string     `json:"debtor" db:"debtor"`
	AmountCents int64      `json:"amountCents" db:"amount_cents"`
	ExpectedAt  utils.Date `json:"expectedAt" db:"expected_at" swaggertype:"string" format:"date"`
	ReceivedAt  utils.Date `json:"receivedAt" db:"received_at" swaggertype:"string" format:"date"`
	Note        string     `json:"note" db:"note"`
	// ItemID: the article of the purchase the debt is for (nil = the whole order).
	ItemID *uuid.UUID `json:"itemId,omitempty" db:"item_id"`
	// Quantity: units of the article owed (nil = the whole article / order).
	Quantity  *int      `json:"quantity,omitempty" db:"quantity"`
	CreatedAt time.Time `json:"createdAt" db:"created_at"`

	// Purchase context, filled only by the cross-purchase listing.
	PurchaseLabel    string `json:"purchaseLabel,omitempty" db:"purchase_label"`
	PurchaseCurrency string `json:"purchaseCurrency,omitempty" db:"purchase_currency"`
}

// ReimbursementInput creates or replaces a reimbursement. On update, an empty
// receivedAt marks it pending again.
type ReimbursementInput struct {
	Debtor      string     `json:"debtor"`
	AmountCents int64      `json:"amountCents"`
	ExpectedAt  utils.Date `json:"expectedAt" swaggertype:"string" format:"date"`
	ReceivedAt  utils.Date `json:"receivedAt" swaggertype:"string" format:"date"`
	Note        string     `json:"note"`
	// ItemID targets one article of the purchase (nil = the whole order).
	ItemID *uuid.UUID `json:"itemId"`
	// Quantity: units of the article owed (nil = whole).
	Quantity *int `json:"quantity"`
}

// Normalize trims and validates the input.
func (in *ReimbursementInput) Normalize() error {
	in.Debtor = strings.TrimSpace(in.Debtor)
	in.Note = strings.TrimSpace(in.Note)
	if in.Debtor == "" || len(in.Debtor) > 100 {
		return ErrDebtorRequired
	}
	if in.AmountCents <= 0 || in.AmountCents > MaxAmountCents {
		return ErrAmountInvalid
	}
	if in.Quantity != nil && (*in.Quantity < 1 || *in.Quantity > 100000) {
		return ErrQuantityInvalid
	}
	if len(in.Note) > 200 {
		in.Note = in.Note[:200]
	}
	return nil
}

// ReimbursementPatch marks a reimbursement received (date) or pending (null).
type ReimbursementPatch struct {
	Received   bool       `json:"received"`
	ReceivedAt utils.Date `json:"receivedAt" swaggertype:"string" format:"date"`
}

// Repository is the persistence contract, always scoped to a user.
type Repository interface {
	ListAccounts(userID uuid.UUID) ([]Account, error)
	CreateAccount(userID uuid.UUID, in AccountInput) (Account, error)
	UpdateAccount(userID, id uuid.UUID, in AccountInput) (Account, error)
	DeleteAccount(userID, id uuid.UUID) error
	GetAccount(userID, id uuid.UUID) (Account, error)
	// SetAccountLogo records (or clears, with key "") the logo and returns the previous key.
	SetAccountLogo(userID, id uuid.UUID, key, mimeType string) (string, error)

	ListPayments(userID, purchaseID uuid.UUID) ([]Payment, error)
	CreatePayments(userID, purchaseID uuid.UUID, rows []Payment) error
	PatchPayment(userID, id uuid.UUID, patch PaymentPatch) error
	// ReplacePayment replaces payment id of the purchase — or, when it belongs to
	// a plan, every instalment of that plan — by rows (a single payment or a new
	// plan built by PaymentInput.BuildPayments).
	ReplacePayment(userID, purchaseID, id uuid.UUID, rows []Payment) error
	// DeletePayment removes a payment; with wholePlan, every instalment of its plan.
	DeletePayment(userID, id uuid.UUID, wholePlan bool) error

	ListReimbursements(userID, purchaseID uuid.UUID) ([]Reimbursement, error)
	// ListPendingReimbursements lists every not-yet-received reimbursement of the user.
	ListPendingReimbursements(userID uuid.UUID) ([]Reimbursement, error)
	CreateReimbursement(userID, purchaseID uuid.UUID, in ReimbursementInput) (Reimbursement, error)
	PatchReimbursement(userID, id uuid.UUID, patch ReimbursementPatch) error
	// UpdateReimbursement replaces every field of a reimbursement of the purchase.
	UpdateReimbursement(userID, purchaseID, id uuid.UUID, in ReimbursementInput) (Reimbursement, error)
	DeleteReimbursement(userID, id uuid.UUID) error
}

var (
	_mu   sync.RWMutex
	_repo Repository
)

// R returns the global repository.
func R() Repository {
	_mu.RLock()
	defer _mu.RUnlock()
	return _repo
}

// ReplaceGlobals sets the global repository and returns a restore func.
func ReplaceGlobals(r Repository) func() {
	_mu.Lock()
	defer _mu.Unlock()
	prev := _repo
	_repo = r
	return func() { ReplaceGlobals(prev) }
}
