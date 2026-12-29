package purchases

import "testing"

func TestFillMissingMonths(t *testing.T) {
	b := Breakdown{Buckets: []BreakdownBucket{
		{Key: "2026-01", Count: 2},
		{Key: "2026-04", Count: 1},
		{Key: ""},
	}}
	fillMissingMonths(&b)

	want := []string{"2026-01", "2026-02", "2026-03", "2026-04", ""}
	if len(b.Buckets) != len(want) {
		t.Fatalf("got %d buckets, want %d", len(b.Buckets), len(want))
	}
	for i, k := range want {
		if b.Buckets[i].Key != k {
			t.Errorf("bucket %d: key %q, want %q", i, b.Buckets[i].Key, k)
		}
	}
	if b.Buckets[1].Count != 0 || b.Buckets[1].ByCurrency == nil {
		t.Errorf("filled bucket should be empty with non-nil ByCurrency")
	}
	if b.Buckets[3].Count != 1 {
		t.Errorf("existing bucket lost its data")
	}
}

func TestFillMissingMonthsAcrossYear(t *testing.T) {
	b := Breakdown{Buckets: []BreakdownBucket{{Key: "2025-11"}, {Key: "2026-02"}}}
	fillMissingMonths(&b)
	if len(b.Buckets) != 4 || b.Buckets[2].Key != "2026-01" {
		t.Fatalf("unexpected buckets: %+v", b.Buckets)
	}
}

func TestAverage(t *testing.T) {
	for _, c := range []struct{ total, count, want int64 }{
		{1000, 3, 333}, {1001, 2, 501}, {0, 0, 0}, {500, 0, 0}, {-1001, 2, -501},
	} {
		if got := average(c.total, c.count); got != c.want {
			t.Errorf("average(%d, %d) = %d, want %d", c.total, c.count, got, c.want)
		}
	}
}
