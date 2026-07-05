package purchases

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/utils"
)

func TestAdvanceDate(t *testing.T) {
	cases := []struct {
		name       string
		start      utils.Date
		unit       string
		count      int
		wantY      int
		wantM      int
		wantD      int
	}{
		{"day", utils.NewDate(2026, 1, 1), IntervalDay, 1, 2026, 1, 2},
		{"week", utils.NewDate(2026, 1, 1), IntervalWeek, 1, 2026, 1, 8},
		{"month", utils.NewDate(2026, 1, 15), IntervalMonth, 1, 2026, 2, 15},
		{"quarter", utils.NewDate(2026, 1, 15), IntervalMonth, 3, 2026, 4, 15},
		{"year", utils.NewDate(2026, 1, 15), IntervalYear, 1, 2027, 1, 15},
		// Jan 31 + 1 month overflows into March (time.AddDate normalization).
		{"month-overflow", utils.NewDate(2026, 1, 31), IntervalMonth, 1, 2026, 3, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := advanceDate(c.start, c.unit, c.count)
			y, m, d := got.Time.Date()
			if y != c.wantY || int(m) != c.wantM || d != c.wantD {
				t.Fatalf("advanceDate(%s, %s, %d) = %04d-%02d-%02d, want %04d-%02d-%02d",
					c.start.Time.Format(utils.DateLayout), c.unit, c.count, y, int(m), d, c.wantY, c.wantM, c.wantD)
			}
		})
	}
}

func TestDateNotAfter(t *testing.T) {
	a := utils.NewDate(2026, 3, 10)
	if !dateNotAfter(a, utils.NewDate(2026, 3, 10)) {
		t.Fatal("equal dates should satisfy dateNotAfter")
	}
	if !dateNotAfter(a, utils.NewDate(2026, 3, 11)) {
		t.Fatal("earlier date should be <= later")
	}
	if dateNotAfter(a, utils.NewDate(2026, 3, 9)) {
		t.Fatal("later date should not be <= earlier")
	}
}
