package handlers

import (
	"net/http/httptest"
	"testing"
)

func TestParseDashboardOptions(t *testing.T) {
	o, err := parseDashboardOptions(httptest.NewRequest("GET", "/dashboard", nil))
	if err != nil || o != (dashboardOptions{5, 30, 14, 60}) {
		t.Fatalf("defaults: %+v, %v", o, err)
	}

	o, err = parseDashboardOptions(httptest.NewRequest("GET", "/dashboard?limit=10&returnDays=7&warrantyDays=90&upcomingDays=45", nil))
	if err != nil || o != (dashboardOptions{10, 45, 7, 90}) {
		t.Fatalf("overrides: %+v, %v", o, err)
	}

	for _, q := range []string{"limit=0", "limit=21", "returnDays=abc", "warrantyDays=366", "upcomingDays=-1"} {
		if _, err := parseDashboardOptions(httptest.NewRequest("GET", "/dashboard?"+q, nil)); err == nil {
			t.Errorf("%s: expected an error", q)
		}
	}
}
