package handlers

import (
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	spit "github.com/Zapharaos/go-spit"
	lingo "github.com/Zapharaos/lingo"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"golang.org/x/text/language"
)

// export granularity modes.
const (
	exportModePurchases = "purchases" // one row per purchase (relations flattened)
	exportModeItems     = "items"     // one row per item (purchase context repeated)
)

// exportLangs is the set of locales the export can be negotiated to; it mirrors the
// translation files shipped in config/translations. The first entry is the fallback
// the matcher returns when the request expresses no usable preference.
var exportLangs = []language.Tag{language.English, language.French}

var exportLangMatcher = language.NewMatcher(exportLangs)

// commaDecimalLangs is the set of base languages that conventionally write decimals
// with a comma and therefore expect ';' as the CSV list separator (so a localised
// Excel opens the file with columns and numbers parsed correctly).
var commaDecimalLangs = map[string]struct{}{
	"fr": {}, "de": {}, "es": {}, "it": {}, "pt": {}, "nl": {}, "pl": {},
	"ru": {}, "sv": {}, "da": {}, "fi": {}, "nb": {}, "no": {}, "cs": {},
	"hu": {}, "tr": {}, "el": {}, "ro": {}, "sk": {}, "uk": {}, "ca": {},
}

// numFormatter renders a numeric value into the cell type appropriate for the
// output: a native float64 (for XLSX and dot-decimal CSV, so it stays numeric) or
// a fixed 2-decimal string (for CSV, with '.' or ',' as the decimal mark).
type numFormatter func(float64) interface{}

// exportColumn binds an export field (the data key) to its i18n message id and a
// built-in fallback label used when no localizer is available.
type exportColumn struct {
	name     string // data key, must match the keys produced by the row builders
	id       string // i18n message id
	fallback string // default (English) label
}

// purchaseColumns is the one-row-per-purchase layout.
var purchaseColumns = []exportColumn{
	{"purchasedAt", "export.col.purchasedAt", "Purchase date"},
	{"label", "export.col.label", "Label"},
	{"kind", "export.col.kind", "Type"},
	{"status", "export.col.status", "Status"},
	{"brand", "export.col.brand", "Brand"},
	{"platform", "export.col.platform", "Platform"},
	{"broker", "export.col.broker", "Broker"},
	{"category", "export.col.category", "Category"},
	{"tags", "export.col.tags", "Tags"},
	{"paymentMethods", "export.col.paymentMethods", "Payment methods"},
	{"currency", "export.col.currency", "Currency"},
	{"price", "export.col.price", "Price"},
	{"retailPrice", "export.col.retailPrice", "Retail price"},
	{"cashback", "export.col.cashback", "Cashback"},
	{"cashbackStatus", "export.col.cashbackStatus", "Cashback status"},
	{"refunded", "export.col.refunded", "Refunded"},
	{"resaleProceeds", "export.col.resaleProceeds", "Resale proceeds (net)"},
	{"finalCost", "export.col.finalCost", "Final cost"},
	{"margin", "export.col.margin", "Potential margin"},
	{"roi", "export.col.roi", "ROI % (potential)"},
	{"realizedMargin", "export.col.realizedMargin", "Realized margin"},
	{"realizedRoi", "export.col.realizedRoi", "ROI % (realized)"},
	{"orderNumber", "export.col.orderNumber", "Order no."},
	{"link", "export.col.link", "Link"},
	{"note", "export.col.note", "Note"},
	{"expectedRefundAt", "export.col.expectedRefundAt", "Expected refund date"},
	{"returnDeadline", "export.col.returnDeadline", "Return deadline"},
	{"warrantyUntil", "export.col.warrantyUntil", "Warranty until"},
	{"createdAt", "export.col.createdAt", "Created at"},
}

// itemColumns is the one-row-per-item layout: purchase context (repeated on each
// row) followed by item-level detail.
var itemColumns = []exportColumn{
	{"purchasedAt", "export.col.purchasedAt", "Purchase date"},
	{"purchase", "export.col.purchase", "Purchase"},
	{"kind", "export.col.kind", "Type"},
	{"status", "export.col.status", "Status"},
	{"brand", "export.col.brand", "Brand"},
	{"platform", "export.col.platform", "Platform"},
	{"broker", "export.col.broker", "Broker"},
	{"category", "export.col.category", "Category"},
	{"tags", "export.col.tags", "Tags"},
	{"currency", "export.col.currency", "Currency"},
	{"itemLabel", "export.col.itemLabel", "Item"},
	{"quantity", "export.col.quantity", "Quantity"},
	{"unitPrice", "export.col.unitPrice", "Unit price"},
	{"retailUnitPrice", "export.col.retailUnitPrice", "Retail unit price"},
	{"lineTotal", "export.col.lineTotal", "Line total"},
	{"orderNumber", "export.col.orderNumber", "Order no."},
	{"note", "export.col.note", "Note"},
}

// ExportPurchases godoc
//
//	@ID				ExportPurchases
//	@Summary		Export purchases
//	@Description	Exports the authenticated user's purchases as a downloadable file. Accepts the same filters as the list endpoint; pagination is ignored and the whole filtered set is exported (capped at 50000 rows). mode=purchases (default) yields one row per purchase with relations flattened; mode=items yields one row per article with the purchase context repeated. Column labels are localized (?lang or Accept-Language); for CSV the list separator and decimal mark follow the same locale and can be overridden with ?sep.
//	@Tags			Purchases
//	@Produce		text/csv
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Produce		text/html
//	@Security		Bearer
//	@Param			format		query		string	false	"export format: csv (default), xlsx or html"
//	@Param			columns		query		string	false	"comma-separated column keys to include, in this order (see GET /purchases/export/columns); default: every column of the mode"
//	@Param			mode		query		string	false	"row granularity: purchases (default) or items"
//	@Param			lang		query		string	false	"language for column labels and CSV locale (e.g. en, fr); defaults from Accept-Language"
//	@Param			sep			query		string	false	"CSV separator override: ',' or ';' (defaults from the negotiated locale)"
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			notebookIds	query		string	false	"comma-separated notebook ids (purchases filed in any of them)"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search (see list endpoint)"
//	@Param			kind				query		string	false	"purchase kind"	Enums(standard, subscription)
//	@Param			paymentMethodIds	query		string	false	"comma-separated payment method ids (purchase methods or a payment's method)"
//	@Param			paymentAccountIds	query		string	false	"comma-separated payment account ids (a bank matches its cards)"
//	@Param			paymentChannels		query		string	false	"comma-separated payment channels (card, direct_debit, transfer, wallet, cash, other)"
//	@Param			currencies			query		string	false	"comma-separated ISO currency codes"
//	@Param			hasDocument			query		boolean	false	"with (true) or without (false) a document (attachment other than a picture)"
//	@Param			hasResale			query		boolean	false	"with (true) or without (false) a resale"
//	@Param			hasDebt				query		boolean	false	"with (true) or without (false) money still owed by someone"
//	@Param			refundOverdue		query		boolean	false	"only purchases whose expected refund date has passed and that are not settled yet"
//	@Param			returnDeadlineFrom	query		string	false	"return deadline from (YYYY-MM-DD)"
//	@Param			returnDeadlineTo	query		string	false	"return deadline to (YYYY-MM-DD)"
//	@Param			warrantyUntilFrom	query		string	false	"warranty end from (YYYY-MM-DD)"
//	@Param			warrantyUntilTo		query		string	false	"warranty end to (YYYY-MM-DD)"
//	@Param			sortBy		query		string	false	"sort field: purchasedAt, createdAt, priceCents, cashbackCents, status"
//	@Param			sortDir		query		string	false	"asc or desc"
//	@Success		200	{file}		binary					"exported file"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/export [get]
func ExportPurchases(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	format := spit.FormatCSV
	switch strings.ToLower(r.URL.Query().Get("format")) {
	case "", "csv":
		format = spit.FormatCSV
	case "xlsx":
		format = spit.FormatXSLX
	case "html":
		format = spit.FormatHTML
	default:
		render.BadRequest(w, r, nil)
		return
	}

	mode := strings.ToLower(r.URL.Query().Get("mode"))
	switch mode {
	case "", exportModePurchases:
		mode = exportModePurchases
	case exportModeItems:
		mode = exportModeItems
	default:
		render.BadRequest(w, r, nil)
		return
	}

	layout := purchaseColumns
	if mode == exportModeItems {
		layout = itemColumns
	}
	layout, ok = selectColumns(layout, r.URL.Query().Get("columns"))
	if !ok {
		render.BadRequest(w, r, nil)
		return
	}

	// One negotiated locale drives both the labels and (for CSV) the separator.
	lang := negotiateExportLanguage(r)
	tr := newExportTranslator(lang)

	sep, decimalComma, ok := resolveCSVSeparator(r, lang)
	if !ok {
		render.BadRequest(w, r, nil)
		return
	}
	num := numberFormatter(format, decimalComma)

	filter, err := parseListFilter(r)
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}

	rows, names, err := purchases.R().ListForExport(userID, filter)
	if err != nil {
		render.Error(w, r, err, "Export purchases")
		return
	}

	var data spit.DataSlice
	if mode == exportModeItems {
		data = purchaseItemExportRows(rows, names, num, tr)
	} else {
		data = purchaseExportRows(rows, names, num, tr)
	}
	columns := buildColumns(layout, tr)

	table := spit.NewTable(data, columns, true)
	filename := "purchases_" + time.Now().Format(utils.DateLayout)
	params := spit.FileWriteParams{Filename: filename, UseTempFile: true}

	var result *spit.FileWriteResult
	var contentType string
	switch format {
	case spit.FormatHTML:
		result, err = spit.ExportHTML(table, spit.HTMLOptions{
			Title: tr.T("export.sheet.purchases", "Purchases"),
			Lang:  lang.String(),
			Theme: spit.HTMLThemeDefault,
		}, params)
		contentType = "text/html; charset=utf-8"
	case spit.FormatXSLX:
		sheet := tr.T("export.sheet.purchases", "Purchases")
		result, err = spit.ExportXLSX(spit.NewSpreadsheetExcelize(sheet, table), params)
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	default:
		result, err = spit.ExportCSV(sep, table, params)
		contentType = "text/csv; charset=utf-8"
	}
	if err != nil {
		render.Error(w, r, err, "Export purchases")
		return
	}
	defer func() {
		if rmErr := result.RemoveFile(); rmErr != nil {
			zap.L().Warn("cannot remove export temp file", zap.String("path", result.Filepath), zap.Error(rmErr))
		}
	}()

	file, err := os.Open(result.Filepath)
	if err != nil {
		render.Error(w, r, err, "Export purchases")
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(result.Filename))
	if _, err := io.Copy(w, file); err != nil {
		// Headers are already committed; we can only log a truncated response.
		zap.L().Warn("cannot stream export file", zap.String("path", result.Filepath), zap.Error(err))
	}
}

// negotiateExportLanguage resolves the export locale from an explicit ?lang query
// override and the Accept-Language header, matched against the supported set.
func negotiateExportLanguage(r *http.Request) language.Tag {
	override := strings.TrimSpace(r.URL.Query().Get("lang"))
	tag, _ := language.MatchStrings(exportLangMatcher, override, r.Header.Get("Accept-Language"))
	return tag
}

// exportTranslator resolves i18n labels for a request's locale, falling back to a
// built-in default when no localizer is registered or a key is missing.
type exportTranslator struct {
	svc lingo.LocalizerService
	loc interface{}
}

// newExportTranslator builds a translator for tag. When no localizer service is
// registered (e.g. i18n failed to initialize) it returns a translator that always
// yields the fallback label.
func newExportTranslator(tag language.Tag) exportTranslator {
	svc := lingo.GetLocalizerService()
	if svc == nil {
		return exportTranslator{}
	}
	loc, _, err := svc.GetLocalizer(tag)
	if err != nil {
		return exportTranslator{}
	}
	return exportTranslator{svc: svc, loc: loc}
}

// T returns the localized label for id, or fallback when it cannot be resolved.
func (t exportTranslator) T(id, fallback string) string {
	if t.svc == nil {
		return fallback
	}
	s, ok, err := t.svc.Translate(t.loc, lingo.NewMessage(id))
	if !ok || err != nil || s == "" {
		return fallback
	}
	return s
}

// buildColumns turns the export column definitions into localized go-spit columns.
func buildColumns(cols []exportColumn, tr exportTranslator) spit.Columns {
	out := make(spit.Columns, len(cols))
	for i, c := range cols {
		out[i] = spit.NewColumn(c.name, tr.T(c.id, c.fallback))
	}
	return out
}

// resolveCSVSeparator picks the CSV list separator and decimal style. An explicit
// ?sep=','|';' wins; otherwise the default follows the negotiated locale (comma-
// decimal languages get ';' + comma decimals). The bool reports validity of an
// explicit override.
func resolveCSVSeparator(r *http.Request, lang language.Tag) (sep string, decimalComma bool, ok bool) {
	switch strings.TrimSpace(r.URL.Query().Get("sep")) {
	case "":
		// No override: fall through to the locale default.
	case ",":
		return ",", false, true
	case ";":
		return ";", true, true
	default:
		return "", false, false
	}
	base, _ := lang.Base()
	if _, isComma := commaDecimalLangs[base.String()]; isComma {
		return ";", true, true
	}
	return ",", false, true
}

// numberFormatter returns the numeric cell formatter for the chosen output. XLSX
// (and dot-decimal CSV) keep native float64 so numbers stay numeric; comma-decimal
// CSV emits a fixed 2-decimal string with a comma mark.
func numberFormatter(format spit.Format, decimalComma bool) numFormatter {
	if format != spit.FormatXSLX && decimalComma {
		return func(v float64) interface{} {
			return strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1)
		}
	}
	return func(v float64) interface{} { return v }
}

// purchaseExportRows flattens each purchase (plus its relations) into a single
// export row: references are rendered by name, multi-valued relations are joined,
// and every cents amount is converted to a decimal amount in its currency unit.
func purchaseExportRows(list []purchases.PurchaseWithRelations, names map[uuid.UUID]string, num numFormatter, tr exportTranslator) spit.DataSlice {
	data := make(spit.DataSlice, 0, len(list))
	for i := range list {
		p := list[i]
		data = append(data, spit.Data{
			"purchasedAt":      exportDate(p.PurchasedAt),
			"label":            p.Label,
			"kind":             exportKind(p.Purchase, tr),
			"status":           tr.T("export.value.status."+p.Status, p.Status),
			"brand":            refName(names, p.BrandID),
			"platform":         refName(names, p.PlatformID),
			"broker":           refName(names, p.BrokerID),
			"category":         refName(names, p.CategoryID),
			"tags":             joinTagNames(p.Tags),
			"paymentMethods":   joinSharedNames(p.PaymentMethods),
			"currency":         p.Currency,
			"price":            num(cents(p.PriceCents)),
			"retailPrice":      num(cents(p.RetailPriceCents)),
			"cashback":         num(cents(p.CashbackCents)),
			"cashbackStatus":   tr.T("export.value.cashbackStatus."+p.CashbackStatus, p.CashbackStatus),
			"refunded":         num(cents(p.RefundedCents)),
			"resaleProceeds":   num(cents(p.ResaleProceedsCents)),
			"finalCost":        num(cents(p.FinalCostCents)),
			"margin":           num(cents(p.MarginCents)),
			"roi":              num(p.ROI),
			"realizedMargin":   num(cents(p.RealizedMarginCents)),
			"realizedRoi":      num(p.RealizedROI),
			"orderNumber":      p.OrderNumber,
			"link":             p.Link,
			"note":             p.Note,
			"expectedRefundAt": exportDate(p.ExpectedRefundAt),
			"returnDeadline":   exportDate(p.ReturnDeadline),
			"warrantyUntil":    exportDate(p.WarrantyUntil),
			"createdAt":        p.CreatedAt.Format(utils.DateLayout),
		})
	}
	return data
}

// purchaseItemExportRows expands each purchase into one row per item, repeating the
// purchase context on every row. A purchase with no item still yields one row so it
// is not silently dropped.
func purchaseItemExportRows(list []purchases.PurchaseWithRelations, names map[uuid.UUID]string, num numFormatter, tr exportTranslator) spit.DataSlice {
	data := make(spit.DataSlice, 0, len(list))
	for i := range list {
		p := list[i]
		context := spit.Data{
			"purchasedAt": exportDate(p.PurchasedAt),
			"purchase":    p.Label,
			"kind":        exportKind(p.Purchase, tr),
			"status":      tr.T("export.value.status."+p.Status, p.Status),
			"brand":       refName(names, p.BrandID),
			"platform":    refName(names, p.PlatformID),
			"broker":      refName(names, p.BrokerID),
			"category":    refName(names, p.CategoryID),
			"tags":        joinTagNames(p.Tags),
			"currency":    p.Currency,
			"orderNumber": p.OrderNumber,
			"note":        p.Note,
		}
		if len(p.Items) == 0 {
			data = append(data, context)
			continue
		}
		for _, it := range p.Items {
			row := make(spit.Data, len(context)+5)
			for k, v := range context {
				row[k] = v
			}
			row["itemLabel"] = it.Label
			row["quantity"] = it.Quantity
			row["unitPrice"] = num(cents(it.UnitPriceCents))
			row["retailUnitPrice"] = num(cents(it.RetailUnitPriceCents))
			row["lineTotal"] = num(cents(int64(it.Quantity) * it.UnitPriceCents))
			data = append(data, row)
		}
	}
	return data
}

// exportKind labels a purchase as standard or generated by a subscription.
func exportKind(p purchases.Purchase, tr exportTranslator) string {
	if p.SubscriptionID != nil {
		return tr.T("export.value.kind.subscription", "Subscription")
	}
	return tr.T("export.value.kind.standard", "Purchase")
}

// selectColumns keeps the requested columns (comma-separated keys) of a layout,
// in the requested order. An empty request keeps the whole layout; an unknown
// key or an empty selection is invalid.
func selectColumns(layout []exportColumn, raw string) ([]exportColumn, bool) {
	keys := splitList(raw)
	if len(keys) == 0 {
		return layout, true
	}
	byName := make(map[string]exportColumn, len(layout))
	for _, c := range layout {
		byName[c.name] = c
	}
	out := make([]exportColumn, 0, len(keys))
	seen := map[string]bool{}
	for _, k := range keys {
		c, ok := byName[k]
		if !ok {
			return nil, false
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, c)
		}
	}
	return out, true
}

// ExportColumn is one column the export can include.
type ExportColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// ExportColumns lists the columns of each export mode.
type ExportColumns struct {
	Purchases []ExportColumn `json:"purchases"`
	Items     []ExportColumn `json:"items"`
}

// ListExportColumns godoc
//
//	@ID				ListExportColumns
//	@Summary		List the export columns
//	@Description	The columns each export mode can include (keys for the export's columns parameter), with labels localized like the export (?lang or Accept-Language).
//	@Tags			Purchases
//	@Produce		json
//	@Security		Bearer
//	@Param			lang	query		string	false	"language for the labels (e.g. en, fr)"
//	@Success		200		{object}	handlers.ExportColumns
//	@Failure		401		{string}	string	"Unauthorized"
//	@Router			/api/v1/user/purchases/export/columns [get]
func ListExportColumns(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserIDFromContext(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	tr := newExportTranslator(negotiateExportLanguage(r))
	list := func(cols []exportColumn) []ExportColumn {
		out := make([]ExportColumn, len(cols))
		for i, c := range cols {
			out[i] = ExportColumn{Key: c.name, Label: tr.T(c.id, c.fallback)}
		}
		return out
	}
	render.JSON(w, r, ExportColumns{Purchases: list(purchaseColumns), Items: list(itemColumns)})
}

// cents converts an integer cents amount to a decimal amount in currency units.
func cents(v int64) float64 { return float64(v) / 100 }

// exportDate renders a Date as "YYYY-MM-DD", or an empty string when unset.
func exportDate(d utils.Date) string {
	if d.IsZero() {
		return ""
	}
	return d.Time.Format(utils.DateLayout)
}

// refName resolves a nullable reference id to its name, or "" when nil/unknown.
func refName(names map[uuid.UUID]string, id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return names[*id]
}

// joinTagNames renders a purchase's tags as a comma-separated list of names.
func joinTagNames(tags []purchases.Reference) string {
	parts := make([]string, 0, len(tags))
	for _, t := range tags {
		parts = append(parts, t.Name)
	}
	return strings.Join(parts, ", ")
}

// joinSharedNames renders shared references (payment methods) as a comma-separated
// list of names.
func joinSharedNames(refs []purchases.SharedReference) string {
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		parts = append(parts, ref.Name)
	}
	return strings.Join(parts, ", ")
}
