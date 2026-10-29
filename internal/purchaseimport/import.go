package purchaseimport

import (
	"fmt"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// Options tunes an import run.
type Options struct {
	// DryRun parses and validates without creating anything (preview).
	DryRun bool
	// SkipDuplicates leaves out rows that look like an existing purchase (same
	// order number, or same label + date + price) or an earlier row of the file.
	SkipDuplicates bool
	// DefaultCurrency applies to rows without a currency (the user's base currency).
	DefaultCurrency string
}

// RowError is a problem on one cell (Field) or on the whole row (Field empty).
// Code is a stable machine-readable identifier the client translates.
type RowError struct {
	Field Field  `json:"field,omitempty"`
	Code  string `json:"code"`
}

// Row is the outcome for one data row of the file.
type Row struct {
	// Line is the 1-based line number in the file (the header is line 1).
	Line        int        `json:"line"`
	Label       string     `json:"label"`
	PurchasedAt string     `json:"purchasedAt,omitempty"`
	Currency    string     `json:"currency,omitempty"`
	PriceCents  int64      `json:"priceCents"`
	Status      string     `json:"status,omitempty"`
	Platform    string     `json:"platform,omitempty"`
	Errors      []RowError `json:"errors"`
	// Duplicate: matches an existing purchase or an earlier row of the file.
	Duplicate bool `json:"duplicate"`
	// Created: the purchase was created (never true on a dry run).
	Created    bool       `json:"created"`
	PurchaseID *uuid.UUID `json:"purchaseId,omitempty"`

	input purchases.PurchaseInput
	refs  rowRefs
}

// rowRefs are the reference names of a row, resolved to ids only when importing.
type rowRefs struct {
	brand, platform, broker, category string
	tags, paymentMethods              []string
}

// Result summarizes an import run (or its preview).
type Result struct {
	DryRun     bool          `json:"dryRun"`
	Mapping    ColumnMapping `json:"mapping"`
	TotalRows  int           `json:"totalRows"`
	ValidRows  int           `json:"validRows"`
	ErrorRows  int           `json:"errorRows"`
	Duplicates int           `json:"duplicates"`
	Created    int           `json:"created"`
	// NewReferences lists, per kind (brand, platform, broker, payment_method,
	// category, tag), the names that do not exist yet and will be created.
	NewReferences map[string][]string `json:"newReferences"`
	Rows          []Row               `json:"rows"`
}

// Run parses, validates and (unless DryRun) imports the sheet for userID. A file
// missing a required column yields a Result with Mapping.Missing set and no rows.
func Run(userID uuid.UUID, sheet Sheet, opts Options) (Result, error) {
	mapping := MapColumns(sheet.Headers)
	res := Result{DryRun: opts.DryRun, Mapping: mapping, NewReferences: map[string][]string{}, Rows: []Row{}}
	if len(mapping.Missing) > 0 {
		return res, nil
	}
	if opts.DefaultCurrency == "" {
		opts.DefaultCurrency = "EUR"
	}

	rows := make([]Row, 0, len(sheet.Rows))
	for i, cells := range sheet.Rows {
		rows = append(rows, buildRow(i+2, cells, mapping, opts.DefaultCurrency))
	}

	if err := flagDuplicates(userID, rows); err != nil {
		return res, err
	}
	newRefs, err := newReferences(userID, rows, opts.SkipDuplicates)
	if err != nil {
		return res, err
	}
	res.NewReferences = newRefs

	cache := refCache{}
	for i := range rows {
		r := &rows[i]
		skip := len(r.Errors) > 0 || (r.Duplicate && opts.SkipDuplicates)
		if !skip && !opts.DryRun {
			if id, err := createRow(userID, r, cache); err != nil {
				r.Errors = append(r.Errors, RowError{Code: errorCode(err)})
			} else {
				r.Created, r.PurchaseID = true, &id
			}
		}
		res.TotalRows++
		switch {
		case len(r.Errors) > 0:
			res.ErrorRows++
		case r.Duplicate && opts.SkipDuplicates:
			res.Duplicates++
		default:
			res.ValidRows++
		}
		if r.Duplicate && !opts.SkipDuplicates {
			res.Duplicates++
		}
		if r.Created {
			res.Created++
		}
	}
	res.Rows = rows
	return res, nil
}

// buildRow parses one data row into a purchase input, collecting cell errors.
func buildRow(line int, cells []string, m ColumnMapping, defaultCurrency string) Row {
	values := make(map[Field]string, len(m.ByIndex))
	for idx, f := range m.ByIndex {
		if idx < len(cells) {
			values[f] = strings.TrimSpace(cells[idx])
		}
	}
	r := Row{Line: line, Errors: []RowError{}}
	fail := func(f Field, code string) { r.Errors = append(r.Errors, RowError{Field: f, Code: code}) }

	in := purchases.PurchaseInput{
		Label:       values[FieldLabel],
		OrderNumber: values[FieldOrderNumber],
		Link:        values[FieldLink],
		Note:        values[FieldNote],
		Currency:    strings.ToUpper(values[FieldCurrency]),
	}
	if in.Label == "" {
		fail(FieldLabel, "required")
	}
	if in.Currency == "" {
		in.Currency = strings.ToUpper(defaultCurrency)
	}
	if len(in.Currency) != 3 {
		fail(FieldCurrency, "invalid")
	}

	dates := []struct {
		f   Field
		dst *utils.Date
	}{
		{FieldPurchasedAt, &in.PurchasedAt},
		{FieldExpectedRefundAt, &in.ExpectedRefundAt},
		{FieldReturnDeadline, &in.ReturnDeadline},
		{FieldWarrantyUntil, &in.WarrantyUntil},
	}
	for _, d := range dates {
		v, err := parseDate(values[d.f])
		if err != nil {
			fail(d.f, "invalid-date")
			continue
		}
		*d.dst = v
	}
	if values[FieldPurchasedAt] == "" {
		fail(FieldPurchasedAt, "required")
	}

	amounts := []struct {
		f   Field
		dst *int64
	}{
		{FieldPrice, &in.PriceCents},
		{FieldRetailPrice, &in.RetailPriceCents},
		{FieldCashback, &in.CashbackCents},
		{FieldRefunded, &in.RefundedCents},
	}
	for _, a := range amounts {
		v, err := parseCents(values[a.f])
		if err != nil {
			fail(a.f, "invalid-amount")
			continue
		}
		if v < 0 {
			fail(a.f, "negative-amount")
			continue
		}
		*a.dst = v
	}
	if values[FieldPrice] == "" {
		fail(FieldPrice, "required")
	}

	var ok bool
	if in.Status, ok = parseEnum(values[FieldStatus], purchases.StatusOrdered, statusAliases); !ok {
		fail(FieldStatus, "invalid")
	}
	defaultCashback := purchases.CashbackNone
	if in.CashbackCents > 0 {
		defaultCashback = purchases.CashbackExpected
	}
	if in.CashbackStatus, ok = parseEnum(values[FieldCashbackStatus], defaultCashback, cashbackStatusAliases); !ok {
		fail(FieldCashbackStatus, "invalid")
	}

	r.refs = rowRefs{
		brand:          values[FieldBrand],
		platform:       values[FieldPlatform],
		broker:         values[FieldBroker],
		category:       values[FieldCategory],
		tags:           splitList(values[FieldTags]),
		paymentMethods: splitList(values[FieldPaymentMethods]),
	}

	in.Normalize()
	if len(r.Errors) == 0 {
		if valid, err := in.IsValid(); !valid {
			r.Errors = append(r.Errors, RowError{Code: errorCode(err)})
		}
	}

	r.input = in
	r.Label, r.Currency, r.PriceCents, r.Status, r.Platform = in.Label, in.Currency, in.PriceCents, in.Status, r.refs.platform
	if !in.PurchasedAt.IsZero() {
		r.PurchasedAt = in.PurchasedAt.Format(utils.DateLayout)
	}
	return r
}

// dupKeys are the two ways a row can match an existing purchase.
func dupKeys(label, orderNumber string, date utils.Date, priceCents int64) (order, content string) {
	if o := strings.ToLower(strings.TrimSpace(orderNumber)); o != "" {
		order = o
	}
	content = fmt.Sprintf("%s|%s|%d", strings.ToLower(strings.TrimSpace(label)), date.Format(utils.DateLayout), priceCents)
	return order, content
}

// flagDuplicates marks rows matching an existing purchase of the user, or an
// earlier row of the same file.
func flagDuplicates(userID uuid.UUID, rows []Row) error {
	existing, _, err := purchases.R().ListForExport(userID, purchases.ListFilter{})
	if err != nil {
		return err
	}
	orders, contents := map[string]bool{}, map[string]bool{}
	for _, p := range existing {
		o, c := dupKeys(p.Label, p.OrderNumber, p.PurchasedAt, p.PriceCents)
		if o != "" {
			orders[o] = true
		}
		contents[c] = true
	}
	for i := range rows {
		r := &rows[i]
		o, c := dupKeys(r.input.Label, r.input.OrderNumber, r.input.PurchasedAt, r.input.PriceCents)
		if (o != "" && orders[o]) || contents[c] {
			r.Duplicate = true
		}
		if o != "" {
			orders[o] = true
		}
		contents[c] = true
	}
	return nil
}

// newReferences lists the reference names the import would create, per kind.
func newReferences(userID uuid.UUID, rows []Row, skipDuplicates bool) (map[string][]string, error) {
	known := map[string]map[string]bool{}
	for _, kind := range []string{purchases.KindBrand, purchases.KindPlatform, purchases.KindBroker, purchases.KindPaymentMethod} {
		refs, err := purchases.R().ListSharedReferences(kind)
		if err != nil {
			return nil, err
		}
		known[kind] = map[string]bool{}
		for _, ref := range refs {
			known[kind][strings.ToLower(ref.Name)] = true
		}
	}
	for _, kind := range []string{purchases.KindCategory, purchases.KindTag} {
		refs, err := purchases.R().ListReferences(userID, kind)
		if err != nil {
			return nil, err
		}
		known[kind] = map[string]bool{}
		for _, ref := range refs {
			known[kind][strings.ToLower(ref.Name)] = true
		}
	}

	out := map[string][]string{}
	add := func(kind, name string) {
		key := strings.ToLower(name)
		if name == "" || known[kind][key] {
			return
		}
		known[kind][key] = true
		out[kind] = append(out[kind], name)
	}
	for _, r := range rows {
		if len(r.Errors) > 0 || (r.Duplicate && skipDuplicates) {
			continue
		}
		add(purchases.KindBrand, r.refs.brand)
		add(purchases.KindPlatform, r.refs.platform)
		add(purchases.KindBroker, r.refs.broker)
		add(purchases.KindCategory, r.refs.category)
		for _, t := range r.refs.tags {
			add(purchases.KindTag, t)
		}
		for _, pm := range r.refs.paymentMethods {
			add(purchases.KindPaymentMethod, pm)
		}
	}
	return out, nil
}

// refCache memoizes name → id resolutions across rows ("kind|lowercased name").
type refCache map[string]uuid.UUID

func (c refCache) resolve(kind, name string, shared bool, userID uuid.UUID) (*uuid.UUID, error) {
	if name == "" {
		return nil, nil
	}
	key := kind + "|" + strings.ToLower(name)
	if id, ok := c[key]; ok {
		return &id, nil
	}
	var id uuid.UUID
	var err error
	if shared {
		id, err = purchases.R().ResolveSharedReference(kind, name)
	} else {
		id, err = purchases.R().ResolveReference(userID, kind, name)
	}
	if err != nil {
		return nil, err
	}
	c[key] = id
	return &id, nil
}

// createRow resolves the row's references (find-or-create) and creates the purchase.
func createRow(userID uuid.UUID, r *Row, cache refCache) (uuid.UUID, error) {
	in := r.input
	var err error
	if in.BrandID, err = cache.resolve(purchases.KindBrand, r.refs.brand, true, userID); err != nil {
		return uuid.Nil, err
	}
	if in.PlatformID, err = cache.resolve(purchases.KindPlatform, r.refs.platform, true, userID); err != nil {
		return uuid.Nil, err
	}
	if in.BrokerID, err = cache.resolve(purchases.KindBroker, r.refs.broker, true, userID); err != nil {
		return uuid.Nil, err
	}
	if in.CategoryID, err = cache.resolve(purchases.KindCategory, r.refs.category, false, userID); err != nil {
		return uuid.Nil, err
	}
	for _, t := range r.refs.tags {
		id, err := cache.resolve(purchases.KindTag, t, false, userID)
		if err != nil {
			return uuid.Nil, err
		}
		in.TagIDs = append(in.TagIDs, *id)
	}
	for _, pm := range r.refs.paymentMethods {
		id, err := cache.resolve(purchases.KindPaymentMethod, pm, true, userID)
		if err != nil {
			return uuid.Nil, err
		}
		in.PaymentMethodIDs = append(in.PaymentMethodIDs, *id)
	}
	return purchases.R().Create(userID, in)
}

// errorCode turns an error into a stable code for the client: domain errors
// ("purchase-…", "reference-…") already are one; anything else (database, I/O) is
// logged and reported as "import-failed" so internals never leak to the client.
func errorCode(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "purchase-") || strings.HasPrefix(msg, "reference-") {
		return msg
	}
	zap.L().Warn("purchase import: row failed", zap.Error(err))
	return "import-failed"
}
