package fx_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/fx"
	"github.com/Zapharaos/purch-backend/internal/utils"
)

func TestFrankfurterProvider_RateOn(t *testing.T) {
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		// Frankfurter returns the actual working day used (here the requested date).
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"amount":1.0,"base":"USD","date":"2020-01-02","rates":{"EUR":0.8912}}`))
	}))
	defer srv.Close()

	p := fx.NewFrankfurterProvider(srv.URL+"/v1", "", 5*time.Second)
	rate, err := p.RateOn(utils.NewDate(2020, time.January, 2), "USD", "EUR")
	if err != nil {
		t.Fatalf("RateOn returned error: %v", err)
	}
	if rate != 0.8912 {
		t.Fatalf("rate = %v, want 0.8912", rate)
	}
	if !strings.HasSuffix(gotPath, "/2020-01-02") {
		t.Errorf("request path = %q, want it to end with /2020-01-02", gotPath)
	}
	if !strings.Contains(gotQuery, "base=USD") || !strings.Contains(gotQuery, "symbols=EUR") {
		t.Errorf("request query = %q, want base=USD & symbols=EUR", gotQuery)
	}
}

func TestFrankfurterProvider_MissingRate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"amount":1.0,"base":"USD","date":"2020-01-02","rates":{}}`))
	}))
	defer srv.Close()

	p := fx.NewFrankfurterProvider(srv.URL, "", 5*time.Second)
	if _, err := p.RateOn(utils.NewDate(2020, time.January, 2), "USD", "EUR"); err == nil {
		t.Fatal("expected an error when the provider returns no rate for the target currency")
	}
}
