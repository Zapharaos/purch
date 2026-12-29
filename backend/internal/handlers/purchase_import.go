package handlers

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	spit "github.com/Zapharaos/go-spit"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/purchaseimport"
	"go.uber.org/zap"
)

// ImportPurchases godoc
//
//	@ID				ImportPurchases
//	@Summary		Import purchases from a spreadsheet
//	@Description	Imports purchases from a CSV or XLSX file (multipart field "file", max 5 MB / 2000 rows). Columns are matched by field key or by the export's localized labels (an export can be re-imported as is); purchasedAt, label and price are required. Brand / platform / broker / payment-method names are found or created in the shared catalog, category / tag names in your references. With dryRun=true nothing is created: the response previews every row (parsed values, errors, duplicates) and the references that would be created. Rows matching an existing purchase (same order number, or same label + date + price) are skipped unless skipDuplicates=false.
//	@Tags			Purchases
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			file			formData	file	true	"CSV or XLSX file"
//	@Param			dryRun			query		boolean	false	"preview only, create nothing (default false)"
//	@Param			skipDuplicates	query		boolean	false	"skip rows that look like existing purchases (default true)"
//	@Success		200	{object}	purchaseimport.Result	"import result (or preview)"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		413	{object}	render.ErrorResponse	"Payload Too Large"
//	@Failure		415	{object}	render.ErrorResponse	"Unsupported Media Type"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/import [post]
func ImportPurchases(w http.ResponseWriter, r *http.Request) {
	user, ok := GetUserFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	opts := purchaseimport.Options{SkipDuplicates: true, DefaultCurrency: user.BaseCurrency}
	q := r.URL.Query()
	for _, p := range []struct {
		name string
		dst  *bool
	}{{"dryRun", &opts.DryRun}, {"skipDuplicates", &opts.SkipDuplicates}} {
		if v := q.Get(p.name); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				render.BadRequest(w, r, errors.New("invalid "+p.name))
				return
			}
			*p.dst = b
		}
	}

	// Leave headroom for the multipart envelope; the exact cap is checked below.
	r.Body = http.MaxBytesReader(w, r.Body, purchaseimport.MaxFileBytes+1<<20)
	if err := r.ParseMultipartForm(purchaseimport.MaxFileBytes + 1<<20); err != nil {
		render.TooLarge(w, r, errors.New("file too large or invalid multipart form"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		render.BadRequest(w, r, errors.New("missing file field"))
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, purchaseimport.MaxFileBytes+1))
	if err != nil {
		render.Error(w, r, err, "Import purchases")
		return
	}
	if len(data) > purchaseimport.MaxFileBytes {
		render.TooLarge(w, r, errors.New("file too large"))
		return
	}

	sheet, err := purchaseimport.Read(r.Context(), data, header.Filename)
	if err != nil {
		switch {
		case r.Context().Err() != nil: // too many imports at once: the timeout middleware answers
		case errors.Is(err, purchaseimport.ErrUnsupportedFormat):
			render.UnsupportedMediaType(w, r, err)
		case errors.Is(err, purchaseimport.ErrEmptyFile),
			errors.Is(err, purchaseimport.ErrTooManyRows),
			errors.Is(err, purchaseimport.ErrNotUTF8):
			render.BadRequest(w, r, err)
		default:
			// A malformed CSV/XLSX: report it as a client error with a stable message.
			zap.L().Debug("purchase import: unreadable file", zap.Error(err))
			render.BadRequest(w, r, errors.New("import-unreadable-file"))
		}
		return
	}

	result, err := purchaseimport.Run(user.ID, sheet, opts)
	if err != nil {
		render.Error(w, r, err, "Import purchases")
		return
	}
	render.JSON(w, r, result)
}

// GetPurchaseImportTemplate godoc
//
//	@ID				GetPurchaseImportTemplate
//	@Summary		Download the purchase import template
//	@Description	Returns an empty spreadsheet with every importable column (localized headers, one example row) to fill in and upload to the import endpoint. CSV follows the same locale rules as the export (';' and decimal comma for French).
//	@Tags			Purchases
//	@Produce		text/csv
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Security		Bearer
//	@Param			format	query		string	false	"csv (default) or xlsx"
//	@Param			lang	query		string	false	"language for the headers and CSV locale (e.g. en, fr); defaults from Accept-Language"
//	@Success		200	{file}		binary					"template file"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/purchases/import/template [get]
func GetPurchaseImportTemplate(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserIDFromContext(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	format := spit.FormatCSV
	switch strings.ToLower(r.URL.Query().Get("format")) {
	case "", "csv":
	case "xlsx":
		format = spit.FormatXSLX
	default:
		render.BadRequest(w, r, nil)
		return
	}

	lang := negotiateExportLanguage(r)
	tr := newExportTranslator(lang)
	sep, decimalComma, ok := resolveCSVSeparator(r, lang)
	if !ok {
		render.BadRequest(w, r, nil)
		return
	}
	num := numberFormatter(format, decimalComma)

	// Same column keys and labels as the export, restricted to importable fields.
	labels := make(map[string]exportColumn, len(purchaseColumns))
	for _, c := range purchaseColumns {
		labels[c.name] = c
	}
	cols := make([]exportColumn, 0, len(purchaseimport.Fields))
	for _, f := range purchaseimport.Fields {
		if c, ok := labels[string(f)]; ok {
			cols = append(cols, c)
		}
	}

	example := spit.Data{
		"purchasedAt":    "2026-01-15",
		"label":          tr.T("import.example.label", "Wireless headphones"),
		"status":         "received",
		"brand":          "Sony",
		"platform":       "Amazon",
		"broker":         "iGraal",
		"category":       tr.T("import.example.category", "High-tech"),
		"tags":           tr.T("import.example.tags", "Gift, Black Friday"),
		"paymentMethods": tr.T("import.example.paymentMethod", "Credit card"),
		"currency":       "EUR",
		"price":          num(279),
		"retailPrice":    num(349),
		"cashback":       num(14),
		"cashbackStatus": "expected",
		"refunded":       num(0),
		"orderNumber":    "402-1234567-1234567",
		"link":           "https://www.example.com/order/402-1234567",
		"note":           "",
		"returnDeadline": "2026-02-14",
		"warrantyUntil":  "2028-01-15",
	}
	table := spit.NewTable(spit.DataSlice{example}, buildColumns(cols, tr), true)
	params := spit.FileWriteParams{Filename: tr.T("import.template.filename", "purchases_import_template"), UseTempFile: true}

	var result *spit.FileWriteResult
	var contentType string
	var err error
	switch format {
	case spit.FormatXSLX:
		result, err = spit.ExportXLSX(spit.NewSpreadsheetExcelize(tr.T("export.sheet.purchases", "Purchases"), table), params)
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	default:
		result, err = spit.ExportCSV(sep, table, params)
		contentType = "text/csv; charset=utf-8"
	}
	if err != nil {
		render.Error(w, r, err, "Import template")
		return
	}
	defer func() {
		if rmErr := result.RemoveFile(); rmErr != nil {
			zap.L().Warn("cannot remove template temp file", zap.String("path", result.Filepath), zap.Error(rmErr))
		}
	}()

	f, err := os.Open(result.Filepath)
	if err != nil {
		render.Error(w, r, err, "Import template")
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(result.Filename))
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition")
	if _, err := io.Copy(w, f); err != nil {
		zap.L().Warn("cannot stream template file", zap.String("path", result.Filepath), zap.Error(err))
	}
}
