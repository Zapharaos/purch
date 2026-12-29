package fx

import (
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/jmoiron/sqlx"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// service is the default Service implementation: it resolves rates cache-first and
// falls back to the external provider on a miss, caching the result.
type service struct {
	repo        Repository
	provider    RateProvider
	enabled     bool
	defaultBase string
	source      string
}

// NewService builds a Service from its collaborators (used directly in tests).
func NewService(repo Repository, provider RateProvider, enabled bool, defaultBase, source string) Service {
	base := NormalizeCurrency(defaultBase)
	if base == "" {
		base = "EUR"
	}
	if source == "" {
		source = "frankfurter"
	}
	return &service{
		repo:        repo,
		provider:    provider,
		enabled:     enabled,
		defaultBase: base,
		source:      source,
	}
}

// NewServiceFromConfig wires a Service from viper config and the shared DB handle.
func NewServiceFromConfig(conn *sqlx.DB) Service {
	timeout := time.Duration(viper.GetInt("fx.request_timeout_seconds")) * time.Second
	provider := NewFrankfurterProvider(viper.GetString("fx.base_url"), viper.GetString("fx.api_key"), timeout)
	return NewService(
		NewPostgresRepository(conn),
		provider,
		viper.GetBool("fx.enabled"),
		viper.GetString("fx.default_base_currency"),
		viper.GetString("fx.provider"),
	)
}

func (s *service) Enabled() bool { return s.enabled }

func (s *service) DefaultBaseCurrency() string { return s.defaultBase }

// RateOn resolves the rate cache-first, then via the provider (caching the result).
// Provider failures are soft (ok=false, err=nil); only cache-read failures are hard.
func (s *service) RateOn(date utils.Date, from, to string) (float64, bool, error) {
	from = NormalizeCurrency(from)
	to = NormalizeCurrency(to)
	if from == to {
		return 1, true, nil
	}
	if from == "" || to == "" {
		return 0, false, nil
	}

	rate, found, err := s.repo.Get(date, from, to)
	if err != nil {
		return 0, false, err
	}
	if found {
		return rate, true, nil
	}

	rate, err = s.provider.RateOn(date, from, to)
	if err != nil {
		zap.L().Warn("fx: could not resolve rate; marking amount fx_missing",
			zap.String("from", from), zap.String("to", to),
			zap.String("date", date.Time.Format(utils.DateLayout)), zap.Error(err))
		return 0, false, nil
	}
	if rate <= 0 {
		return 0, false, nil
	}

	if err := s.repo.Upsert(date, from, to, rate, s.source); err != nil {
		// Non-fatal: we still have a usable rate this call; just log the cache miss.
		zap.L().Warn("fx: failed to cache resolved rate", zap.Error(err))
	}
	return rate, true, nil
}
