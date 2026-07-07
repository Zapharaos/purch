package fx_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/fx"
	"github.com/Zapharaos/purch-backend/internal/fx/mocks"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"go.uber.org/mock/gomock"
)

func date() utils.Date { return utils.NewDate(2020, time.January, 2) }

func TestConvertCents(t *testing.T) {
	cases := []struct {
		cents int64
		rate  float64
		want  int64
	}{
		{1000, 1, 1000},       // identity
		{1000, 0.8912, 891},   // 891.2 -> 891
		{1000, 0.8915, 892},   // 891.5 -> 892 (half away from zero)
		{-1000, 0.8915, -892}, // symmetric for negatives
		{0, 1.5, 0},
	}
	for _, c := range cases {
		if got := fx.ConvertCents(c.cents, c.rate); got != c.want {
			t.Errorf("ConvertCents(%d, %v) = %d, want %d", c.cents, c.rate, got, c.want)
		}
	}
}

func TestRateOn_SameCurrency(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	prov := mocks.NewMockRateProvider(ctrl)
	// No cache or provider calls expected: from==to short-circuits to 1.
	svc := fx.NewService(repo, prov, true, "EUR", "frankfurter")

	rate, ok, err := svc.RateOn(date(), "EUR", "eur")
	if err != nil || !ok || rate != 1 {
		t.Fatalf("RateOn same currency = (%v, %v, %v), want (1, true, nil)", rate, ok, err)
	}
}

func TestRateOn_CacheHit(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	prov := mocks.NewMockRateProvider(ctrl)
	repo.EXPECT().Get(date(), "USD", "EUR").Return(0.89, true, nil)
	// Provider must NOT be called on a cache hit.
	svc := fx.NewService(repo, prov, true, "EUR", "frankfurter")

	rate, ok, err := svc.RateOn(date(), "usd", "eur")
	if err != nil || !ok || rate != 0.89 {
		t.Fatalf("RateOn cache hit = (%v, %v, %v), want (0.89, true, nil)", rate, ok, err)
	}
}

func TestRateOn_ProviderFallbackCaches(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	prov := mocks.NewMockRateProvider(ctrl)
	repo.EXPECT().Get(date(), "USD", "EUR").Return(0.0, false, nil)
	prov.EXPECT().RateOn(date(), "USD", "EUR").Return(0.9012, nil)
	repo.EXPECT().Upsert(date(), "USD", "EUR", 0.9012, "frankfurter").Return(nil)
	svc := fx.NewService(repo, prov, true, "EUR", "frankfurter")

	rate, ok, err := svc.RateOn(date(), "USD", "EUR")
	if err != nil || !ok || rate != 0.9012 {
		t.Fatalf("RateOn provider fallback = (%v, %v, %v), want (0.9012, true, nil)", rate, ok, err)
	}
}

func TestRateOn_ProviderErrorIsSoft(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	prov := mocks.NewMockRateProvider(ctrl)
	repo.EXPECT().Get(date(), "XYZ", "EUR").Return(0.0, false, nil)
	prov.EXPECT().RateOn(date(), "XYZ", "EUR").Return(0.0, errors.New("unsupported"))
	// No Upsert on failure.
	svc := fx.NewService(repo, prov, true, "EUR", "frankfurter")

	rate, ok, err := svc.RateOn(date(), "XYZ", "EUR")
	if err != nil {
		t.Fatalf("RateOn provider error should be soft (err=nil), got %v", err)
	}
	if ok || rate != 0 {
		t.Fatalf("RateOn provider error = (%v, %v), want (0, false)", rate, ok)
	}
}

func TestRateOn_CacheReadErrorIsHard(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepository(ctrl)
	prov := mocks.NewMockRateProvider(ctrl)
	repo.EXPECT().Get(date(), "USD", "EUR").Return(0.0, false, errors.New("db down"))
	svc := fx.NewService(repo, prov, true, "EUR", "frankfurter")

	_, ok, err := svc.RateOn(date(), "USD", "EUR")
	if err == nil {
		t.Fatal("RateOn cache-read error should be hard (err != nil)")
	}
	if ok {
		t.Fatal("RateOn cache-read error should return ok=false")
	}
}
