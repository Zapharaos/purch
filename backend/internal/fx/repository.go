package fx

//go:generate go tool mockgen -source=repository.go -destination=mocks/mock_repository.go -package=mocks

import "github.com/Zapharaos/purch-backend/internal/utils"

// Repository is the persistence contract for the local exchange-rate cache
// (the exchange_rates table). Rates are keyed by (date, from, to); rate is the
// value of 1 unit of `from` expressed in `to` on that date.
type Repository interface {
	// Get returns the cached rate for the exact (date, from, to) triplet.
	Get(date utils.Date, from, to string) (rate float64, found bool, err error)
	// Upsert stores (or refreshes) the rate for (date, from, to).
	Upsert(date utils.Date, from, to string, rate float64, source string) error
}

// RateProvider fetches a rate from an external source (e.g. Frankfurter / ECB).
// Implementations perform network I/O and must not be called inside a DB transaction.
type RateProvider interface {
	// RateOn returns the rate (units of `to` per 1 unit of `from`) on the given date.
	// Providers that do not publish on the requested day (weekends/holidays) return
	// the most recent prior working day's rate.
	RateOn(date utils.Date, from, to string) (rate float64, err error)
}
