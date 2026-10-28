package purchaseimport

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Field is an importable purchase field. Its value is also the column key of the
// export and of the import template.
type Field string

const (
	FieldPurchasedAt      Field = "purchasedAt"
	FieldLabel            Field = "label"
	FieldStatus           Field = "status"
	FieldBrand            Field = "brand"
	FieldPlatform         Field = "platform"
	FieldBroker           Field = "broker"
	FieldCategory         Field = "category"
	FieldTags             Field = "tags"
	FieldPaymentMethods   Field = "paymentMethods"
	FieldCurrency         Field = "currency"
	FieldPrice            Field = "price"
	FieldRetailPrice      Field = "retailPrice"
	FieldCashback         Field = "cashback"
	FieldCashbackStatus   Field = "cashbackStatus"
	FieldRefunded         Field = "refunded"
	FieldOrderNumber      Field = "orderNumber"
	FieldLink             Field = "link"
	FieldNote             Field = "note"
	FieldExpectedRefundAt Field = "expectedRefundAt"
	FieldReturnDeadline   Field = "returnDeadline"
	FieldWarrantyUntil    Field = "warrantyUntil"
)

// Fields lists the importable fields in template order. Derived export columns
// (final cost, margins, ROI, resale proceeds, created at) are not importable and
// are ignored if present.
var Fields = []Field{
	FieldPurchasedAt, FieldLabel, FieldStatus, FieldBrand, FieldPlatform, FieldBroker,
	FieldCategory, FieldTags, FieldPaymentMethods, FieldCurrency, FieldPrice,
	FieldRetailPrice, FieldCashback, FieldCashbackStatus, FieldRefunded, FieldOrderNumber,
	FieldLink, FieldNote, FieldExpectedRefundAt, FieldReturnDeadline, FieldWarrantyUntil,
}

// RequiredFields must be mapped for the file to be importable at all.
var RequiredFields = []Field{FieldPurchasedAt, FieldLabel, FieldPrice}

// aliases are extra header spellings per field, on top of the field key itself:
// the export's English and French labels plus common synonyms. Compared after
// normalizeHeader (case, accents, punctuation and spacing ignored).
var aliases = map[Field][]string{
	FieldPurchasedAt:      {"Purchase date", "Date d'achat", "date", "purchased at", "order date", "date de commande"},
	FieldLabel:            {"Label", "Libellé", "Purchase", "Achat", "name", "nom", "article", "produit", "product", "item", "description"},
	FieldStatus:           {"Status", "Statut", "état"},
	FieldBrand:            {"Brand", "Marque"},
	FieldPlatform:         {"Platform", "Plateforme", "shop", "store", "boutique", "marchand", "merchant", "site", "vendeur"},
	FieldBroker:           {"Broker", "Intermédiaire", "Cashbacker", "cashback site", "site de cashback"},
	FieldCategory:         {"Category", "Catégorie"},
	FieldTags:             {"Tags", "Étiquettes"},
	FieldPaymentMethods:   {"Payment methods", "Moyens de paiement", "payment method", "moyen de paiement", "paiement"},
	FieldCurrency:         {"Currency", "Devise"},
	FieldPrice:            {"Price", "Prix", "amount", "montant", "total", "prix payé", "price paid"},
	FieldRetailPrice:      {"Retail price", "Prix retail", "prix public", "msrp"},
	FieldCashback:         {"Cashback", "cashback amount", "montant cashback"},
	FieldCashbackStatus:   {"Cashback status", "Statut cashback"},
	FieldRefunded:         {"Refunded", "Remboursé", "montant remboursé", "refund"},
	FieldOrderNumber:      {"Order no.", "N° commande", "order number", "numéro de commande", "commande", "order id", "référence"},
	FieldLink:             {"Link", "Lien", "url"},
	FieldNote:             {"Note", "Notes", "commentaire", "comment"},
	FieldExpectedRefundAt: {"Expected refund date", "Remb. prévu le", "remboursement prévu", "expected refund"},
	FieldReturnDeadline:   {"Return deadline", "Retour possible jusqu’au", "date limite de retour", "retour jusqu'au", "return by"},
	FieldWarrantyUntil:    {"Warranty until", "Garantie jusqu’au", "fin de garantie", "warranty end", "garantie"},
}

// headerIndex maps every normalized spelling to its field.
var headerIndex = func() map[string]Field {
	idx := make(map[string]Field)
	for _, f := range Fields {
		idx[normalizeHeader(string(f))] = f
		for _, a := range aliases[f] {
			idx[normalizeHeader(a)] = f
		}
	}
	return idx
}()

// ColumnMapping is the result of matching a file's headers to purchase fields.
type ColumnMapping struct {
	// ByIndex maps a column index to its field (unmapped columns are absent).
	ByIndex map[int]Field
	// Columns describes every header for display: the field it maps to, or "".
	Columns []MappedColumn `json:"columns"`
	// Missing lists required fields with no matching column.
	Missing []Field `json:"missing"`
}

// MappedColumn is one header of the uploaded file and the field it maps to.
type MappedColumn struct {
	Header string `json:"header"`
	Field  Field  `json:"field,omitempty"`
}

// MapColumns matches headers to fields. The first column matching a field wins;
// later duplicates are ignored.
func MapColumns(headers []string) ColumnMapping {
	m := ColumnMapping{ByIndex: make(map[int]Field), Columns: []MappedColumn{}, Missing: []Field{}}
	seen := make(map[Field]bool)
	for i, h := range headers {
		f, ok := headerIndex[normalizeHeader(h)]
		col := MappedColumn{Header: strings.TrimSpace(h)}
		if ok && !seen[f] {
			seen[f] = true
			m.ByIndex[i] = f
			col.Field = f
		}
		m.Columns = append(m.Columns, col)
	}
	for _, f := range RequiredFields {
		if !seen[f] {
			m.Missing = append(m.Missing, f)
		}
	}
	return m
}

// normalizeHeader lowercases, strips accents and keeps only letters and digits, so
// "Date d'achat", "date_d_achat" and "DATE D’ACHAT" all compare equal.
func normalizeHeader(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	stripped, _, err := transform.String(t, s)
	if err != nil {
		stripped = s
	}
	var b strings.Builder
	for _, r := range strings.ToLower(stripped) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
