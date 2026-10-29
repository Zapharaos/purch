package purchaseimport

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
)

var (
	errInvalidAmount = errors.New("invalid amount")
	errInvalidDate   = errors.New("invalid date")
)

// parseCents reads a money amount written in any common style — "1149.99",
// "1149,99", "1 149,99 €", "1,149.99", "$1,149.99", "-5" — and returns integer
// cents. When both '.' and ',' appear, the last one is the decimal mark; a lone
// ',' is a decimal mark unless it groups exactly three digits ("1,149").
func parseCents(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r == '.', r == ',', r == '-':
			b.WriteRune(r)
		case r == ' ', r == ' ', r == ' ', r == '\'':
			// thousands separators (incl. NBSP / narrow NBSP / Swiss apostrophe)
		default:
			// currency symbols and codes are ignored ("€", "EUR", "$")
		}
	}
	s = b.String()
	if s == "" || s == "-" {
		return 0, errInvalidAmount
	}

	lastDot, lastComma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case lastDot >= 0 && lastComma >= 0:
		if lastComma > lastDot { // 1.149,99
			s = strings.ReplaceAll(s, ".", "")
			s = strings.Replace(s, ",", ".", 1)
		} else { // 1,149.99
			s = strings.ReplaceAll(s, ",", "")
		}
	case lastComma >= 0:
		if strings.Count(s, ",") == 1 && len(s)-lastComma-1 == 3 && lastComma > 0 {
			s = strings.Replace(s, ",", "", 1) // 1,149 (thousands)
		} else {
			s = strings.Replace(s, ",", ".", 1) // 1149,99
		}
	case strings.Count(s, ".") > 1: // 1.149.000
		s = strings.ReplaceAll(s, ".", "")
	}

	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, errInvalidAmount
	}
	return int64(math.Round(v * 100)), nil
}

// dateLayouts are tried in order; day-first variants come before month-first ones
// (European spreadsheets) — an unambiguous ISO date always wins.
var dateLayouts = []string{
	"2006-01-02", "2006/01/02", "02/01/2006", "2/1/2006", "02-01-2006", "02.01.2006",
	"2.1.2006", "02/01/06", "2006-01-02T15:04:05Z07:00", "2006-01-02 15:04:05",
}

// excelEpoch is day 0 of Excel's 1900 date system (accounting for its 1900 leap
// year bug, serial 60 = 1900-02-29 never existed; modern dates are unaffected).
var excelEpoch = time.Date(1899, time.December, 30, 0, 0, 0, 0, time.UTC)

// parseDate reads a calendar date: the layouts above, or an Excel serial number
// (XLSX cells read raw). Empty input yields the zero Date.
func parseDate(raw string) (utils.Date, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return utils.Date{}, nil
	}
	if serial, err := strconv.ParseFloat(s, 64); err == nil {
		// Plausible serials only (1950–2100), so a bare year or amount is rejected.
		if serial >= 18264 && serial <= 73051 {
			t := excelEpoch.AddDate(0, 0, int(serial))
			return utils.NewDate(t.Year(), t.Month(), t.Day()), nil
		}
		return utils.Date{}, errInvalidDate
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return utils.NewDate(t.Year(), t.Month(), t.Day()), nil
		}
	}
	return utils.Date{}, errInvalidDate
}

// statusAliases accept the API values and the French / English labels of the UI.
var statusAliases = map[string]string{
	"ordered": purchases.StatusOrdered, "commande": purchases.StatusOrdered, "commandee": purchases.StatusOrdered,
	"paid": purchases.StatusPaid, "paye": purchases.StatusPaid, "payee": purchases.StatusPaid,
	"received": purchases.StatusReceived, "recu": purchases.StatusReceived, "recue": purchases.StatusReceived, "livre": purchases.StatusReceived, "delivered": purchases.StatusReceived,
	"cashbackrequested": purchases.StatusCashbackRequested, "cashbackdemande": purchases.StatusCashbackRequested,
	"refunded": purchases.StatusRefunded, "rembourse": purchases.StatusRefunded, "remboursee": purchases.StatusRefunded,
	"closed": purchases.StatusClosed, "cloture": purchases.StatusClosed, "cloturee": purchases.StatusClosed, "termine": purchases.StatusClosed,
	"cancelled": purchases.StatusCancelled, "canceled": purchases.StatusCancelled, "annule": purchases.StatusCancelled, "annulee": purchases.StatusCancelled,
	"disputed": purchases.StatusDisputed, "litige": purchases.StatusDisputed, "dispute": purchases.StatusDisputed,
}

var cashbackStatusAliases = map[string]string{
	"none": purchases.CashbackNone, "aucun": purchases.CashbackNone, "non": purchases.CashbackNone, "": purchases.CashbackNone,
	"expected": purchases.CashbackExpected, "attendu": purchases.CashbackExpected, "prevu": purchases.CashbackExpected,
	"waiting": purchases.CashbackWaiting, "enattente": purchases.CashbackWaiting, "pending": purchases.CashbackWaiting,
	"paid": purchases.CashbackPaid, "verse": purchases.CashbackPaid, "paye": purchases.CashbackPaid, "recu": purchases.CashbackPaid,
	"rejected": purchases.CashbackRejected, "refuse": purchases.CashbackRejected, "rejete": purchases.CashbackRejected,
}

// parseEnum maps a cell to an allowed value via aliases (normalized like headers).
// Empty input yields def.
func parseEnum(raw, def string, values map[string]string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return def, true
	}
	v, ok := values[normalizeHeader(raw)]
	return v, ok
}

// splitList splits a multi-valued cell ("a, b", "a; b", "a | b") into trimmed,
// de-duplicated (case-insensitive) names.
func splitList(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == '|' })
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[strings.ToLower(p)] {
			continue
		}
		seen[strings.ToLower(p)] = true
		out = append(out, p)
	}
	return out
}
