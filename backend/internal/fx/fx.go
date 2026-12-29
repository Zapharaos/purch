// Package fx provides foreign-exchange conversion for multi-currency analytics.
//
// Purchases are stored in their own currency (integer cents + a 3-letter code). To
// produce a single unified analytics total, each monetary amount is converted into
// a per-user BASE currency at the FX rate of the amount's OWN event date, then that
// converted value is FROZEN. History is never reconverted at the current rate — this
// mirrors standard accounting (a foreign-currency transaction is booked at the spot
// rate on its transaction date and that historical cost does not change).
//
// Rates come from the European Central Bank via the free, keyless Frankfurter API
// and are cached locally in the exchange_rates table (see Repository).
package fx

import (
	"math"
	"strings"
	"sync"

	"github.com/Zapharaos/purch-backend/internal/utils"
)

// Service resolves FX rates (cache-first, provider on miss) for converting amounts
// into a base currency. Implementations may hit the network on a cache miss, so
// callers MUST resolve rates BEFORE opening a database transaction.
type Service interface {
	// RateOn returns the rate to multiply an amount expressed in `from` by to obtain
	// the equivalent amount in `to`, on the given date. from==to returns (1, true, nil).
	//
	// ok=false (with err=nil) means the rate could not be resolved — an unsupported
	// currency or a provider outage — and the caller should store a NULL rate and mark
	// the row fx_missing rather than fabricating a value. A non-nil err signals an
	// infrastructure failure (e.g. the cache read failed) and should abort the write.
	RateOn(date utils.Date, from, to string) (rate float64, ok bool, err error)

	// Enabled reports whether FX conversion is switched on (fx.enabled).
	Enabled() bool

	// DefaultBaseCurrency returns the fallback base currency (fx.default_base_currency)
	// used when a user has no base_currency set.
	DefaultBaseCurrency() string
}

// ConvertCents converts an integer-cents amount using rate (units of the target
// currency per 1 unit of the source), rounding half away from zero to whole cents.
// This is the single rounding path shared by the write, backfill and re-projection
// code so every base amount is computed identically.
func ConvertCents(cents int64, rate float64) int64 {
	return int64(math.Round(float64(cents) * rate))
}

// NormalizeCurrency upper-cases and trims a currency code so lookups and comparisons
// are case-insensitive.
func NormalizeCurrency(c string) string {
	return strings.ToUpper(strings.TrimSpace(c))
}

var (
	_globalServiceMu sync.RWMutex
	_globalService   Service
)

// S returns the global FX service singleton (nil until ReplaceGlobals is called).
func S() Service {
	_globalServiceMu.RLock()
	defer _globalServiceMu.RUnlock()
	return _globalService
}

// ReplaceGlobals sets the global FX service singleton and returns a restore func.
func ReplaceGlobals(s Service) func() {
	_globalServiceMu.Lock()
	defer _globalServiceMu.Unlock()
	prev := _globalService
	_globalService = s
	return func() { ReplaceGlobals(prev) }
}
