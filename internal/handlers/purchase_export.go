package handlers

import (
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	spit "github.com/Zapharaos/go-spit"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// export granularity modes.
const (
	exportModePurchases = "purchases" // one row per purchase (relations flattened)
	exportModeItems     = "items"     // one row per item (purchase context repeated)
)

// commaDecimalLangs is the set of primary languages that conventionally write
// decimals with a comma and therefore expect ';' as the CSV list separator (so a
// localised Excel opens the file with columns and numbers parsed correctly).
var commaDecimalLangs = map[string]struct{}{
	"fr": {}, "de": {}, "es": {}, "it": {}, "pt": {}, "nl": {}, "pl": {},
	"ru": {}, "sv": {}, "da": {}, "fi": {}, "nb": {}, "no": {}, "cs": {},
	"hu": {}, "tr": {}, "el": {}, "ro": {}, "sk": {}, "uk": {}, "ca": {},
}

// numFormatter renders a numeric value into the cell type appropriate for the
// output: a native float64 (for XLSX and dot-decimal CSV, so it stays numeric) or
// a fixed 2-decimal string (for CSV, with '.' or ',' as the decimal mark).
type numFormatter func(float64) interface{}

// ExportPurchases godoc
//
//	@ID				ExportPurchases
//	@Summary		Export purchases
//	@Description	Exports the authenticated user's purchases as a downloadable file. Accepts the same filters as the list endpoint; pagination is ignored and the whole filtered set is exported (capped at 50000 rows). mode=purchases (default) yields one row per purchase with relations flattened; mode=items yields one row per article with the purchase context repeated. For CSV, the list separator and decimal mark default to the request's Accept-Language and can be overridden with ?sep.
//	@Tags			Purchases
//	@Produce		text/csv
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		Bearer
//	@Param			format		query		string	false	"export format: csv (default) or xlsx"
//	@Param			mode		query		string	false	"row granularity: purchases (default) or items"
//	@Param			sep			query		string	false	"CSV separator override: ',' or ';' (defaults from Accept-Language)"
//	@Param			status		query		string	false	"comma-separated statuses"
//	@Param			cashbackStatus	query		string	false	"comma-separated cashback statuses (none, expected, waiting, paid, rejected)"
//	@Param			categoryIds	query		string	false	"comma-separated category reference ids"
//	@Param			tagIds		query		string	false	"comma-separated tag reference ids"
//	@Param			brandId		query		string	false	"brand reference id"
//	@Param			platformId	query		string	false	"platform reference id"
//	@Param			brokerId	query		string	false	"broker reference id"
//	@Param			dateFrom	query		string	false	"purchased_at from (YYYY-MM-DD)"
//	@Param			dateTo		query		string	false	"purchased_at to (YYYY-MM-DD)"
//	@Param			minPrice	query		integer	false	"minimum price in cents"
//	@Param			maxPrice	query		integer	false	"maximum price in cents"
//	@Param			refunded	query		boolean	false	"filter by refunded (refunded_cents > 0)"
//	@Param			q			query		string	false	"free-text search (see list endpoint)"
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

	// Resolve CSV separator + decimal mark (irrelevant for XLSX, which stays numeric).
	sep, decimalComma, ok := resolveCSVSeparator(r)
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

	var columns spit.Columns
	var data spit.DataSlice
	if mode == exportModeItems {
		columns, data = purchaseItemExportColumns(), purchaseItemExportRows(rows, names, num)
	} else {
		columns, data = purchaseExportColumns(), purchaseExportRows(rows, names, num)
	}

	table := spit.NewTable(data, columns, true)
	filename := "purchases_" + time.Now().Format(utils.DateLayout)
	params := spit.FileWriteParams{Filename: filename, UseTempFile: true}

	var result *spit.FileWriteResult
	var contentType string
	switch format {
	case spit.FormatXSLX:
		result, err = spit.ExportXLSX(spit.NewSpreadsheetExcelize("Achats", table), params)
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
	w.Header().Set("Content-Disposition", "attachment; filename=\""+result.Filename+"\"")
	if _, err := io.Copy(w, file); err != nil {
		// Headers are already committed; we can only log a truncated response.
		zap.L().Warn("cannot stream export file", zap.String("path", result.Filepath), zap.Error(err))
	}
}

// resolveCSVSeparator picks the CSV list separator and decimal style. An explicit
// ?sep=','|';' wins; otherwise the default is derived from the request's
// Accept-Language (comma-decimal locales get ';' + comma decimals). The bool
// reports validity of an explicit override.
func resolveCSVSeparator(r *http.Request) (sep string, decimalComma bool, ok bool) {
	switch strings.TrimSpace(r.URL.Query().Get("sep")) {
	case "":
		// No override: fall through to Accept-Language.
	case ",":
		return ",", false, true
	case ";":
		return ";", true, true
	default:
		return "", false, false
	}
	if localeUsesCommaDecimal(r.Header.Get("Accept-Language")) {
		return ";", true, true
	}
	return ",", false, true
}

// localeUsesCommaDecimal reports whether the primary language of an Accept-Language
// header conventionally writes decimals with a comma.
func localeUsesCommaDecimal(acceptLanguage string) bool {
	// Take the first language tag ("fr-FR,fr;q=0.9,en;q=0.8" -> "fr-FR" -> "fr").
	primary := acceptLanguage
	if i := strings.IndexAny(primary, ",;"); i >= 0 {
		primary = primary[:i]
	}
	primary = strings.TrimSpace(primary)
	if i := strings.Index(primary, "-"); i >= 0 {
		primary = primary[:i]
	}
	_, ok := commaDecimalLangs[strings.ToLower(primary)]
	return ok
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

// purchaseExportColumns defines the one-row-per-purchase layout.
func purchaseExportColumns() spit.Columns {
	return spit.Columns{
		spit.NewColumn("purchasedAt", "Date d'achat"),
		spit.NewColumn("label", "Libellé"),
		spit.NewColumn("status", "Statut"),
		spit.NewColumn("brand", "Marque"),
		spit.NewColumn("platform", "Plateforme"),
		spit.NewColumn("broker", "Intermédiaire"),
		spit.NewColumn("category", "Catégorie"),
		spit.NewColumn("tags", "Tags"),
		spit.NewColumn("paymentMethods", "Moyens de paiement"),
		spit.NewColumn("currency", "Devise"),
		spit.NewColumn("price", "Prix"),
		spit.NewColumn("retailPrice", "Prix retail"),
		spit.NewColumn("cashback", "Cashback"),
		spit.NewColumn("cashbackStatus", "Statut cashback"),
		spit.NewColumn("refunded", "Remboursé"),
		spit.NewColumn("resaleProceeds", "Produit revente (net)"),
		spit.NewColumn("finalCost", "Coût final"),
		spit.NewColumn("margin", "Marge potentielle"),
		spit.NewColumn("roi", "ROI % (potentiel)"),
		spit.NewColumn("realizedMargin", "Marge réalisée"),
		spit.NewColumn("realizedRoi", "ROI % (réalisé)"),
		spit.NewColumn("orderNumber", "N° commande"),
		spit.NewColumn("link", "Lien"),
		spit.NewColumn("note", "Note"),
		spit.NewColumn("expectedRefundAt", "Remb. prévu le"),
		spit.NewColumn("createdAt", "Créé le"),
	}
}

// purchaseExportRows flattens each purchase (plus its relations) into a single
// export row: references are rendered by name, multi-valued relations are joined,
// and every cents amount is converted to a decimal amount in its currency unit.
func purchaseExportRows(list []purchases.PurchaseWithRelations, names map[uuid.UUID]string, num numFormatter) spit.DataSlice {
	data := make(spit.DataSlice, 0, len(list))
	for i := range list {
		p := list[i]
		data = append(data, spit.Data{
			"purchasedAt":      exportDate(p.PurchasedAt),
			"label":            p.Label,
			"status":           p.Status,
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
			"cashbackStatus":   p.CashbackStatus,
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
			"createdAt":        p.CreatedAt.Format(utils.DateLayout),
		})
	}
	return data
}

// purchaseItemExportColumns defines the one-row-per-item layout: purchase context
// columns (repeated for each item) followed by item-level detail.
func purchaseItemExportColumns() spit.Columns {
	return spit.Columns{
		spit.NewColumn("purchasedAt", "Date d'achat"),
		spit.NewColumn("purchaseLabel", "Achat"),
		spit.NewColumn("status", "Statut"),
		spit.NewColumn("brand", "Marque"),
		spit.NewColumn("platform", "Plateforme"),
		spit.NewColumn("broker", "Intermédiaire"),
		spit.NewColumn("category", "Catégorie"),
		spit.NewColumn("tags", "Tags"),
		spit.NewColumn("currency", "Devise"),
		spit.NewColumn("itemLabel", "Article"),
		spit.NewColumn("quantity", "Quantité"),
		spit.NewColumn("unitPrice", "Prix unitaire"),
		spit.NewColumn("retailUnitPrice", "Prix retail unitaire"),
		spit.NewColumn("lineTotal", "Total ligne"),
		spit.NewColumn("orderNumber", "N° commande"),
		spit.NewColumn("note", "Note"),
	}
}

// purchaseItemExportRows expands each purchase into one row per item, repeating the
// purchase context on every row. A purchase with no item still yields one row so it
// is not silently dropped.
func purchaseItemExportRows(list []purchases.PurchaseWithRelations, names map[uuid.UUID]string, num numFormatter) spit.DataSlice {
	data := make(spit.DataSlice, 0, len(list))
	for i := range list {
		p := list[i]
		context := spit.Data{
			"purchasedAt":   exportDate(p.PurchasedAt),
			"purchaseLabel": p.Label,
			"status":        p.Status,
			"brand":         refName(names, p.BrandID),
			"platform":      refName(names, p.PlatformID),
			"broker":        refName(names, p.BrokerID),
			"category":      refName(names, p.CategoryID),
			"tags":          joinTagNames(p.Tags),
			"currency":      p.Currency,
			"orderNumber":   p.OrderNumber,
			"note":          p.Note,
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
