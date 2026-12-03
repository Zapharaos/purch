package purchases

import "testing"

func bucket(key string, eur, usd, base int64) BreakdownBucket {
	b := BreakdownBucket{Key: key, Label: "L" + key}
	if eur > 0 {
		b.ByCurrency = append(b.ByCurrency, CurrencyStats{Currency: "EUR", Count: 1, TotalSpentCents: eur})
	}
	if usd > 0 {
		b.ByCurrency = append(b.ByCurrency, CurrencyStats{Currency: "USD", Count: 1, TotalSpentCents: usd})
	}
	b.Base = &BaseStats{Currency: "EUR", ConvertedCount: int64(len(b.ByCurrency)), TotalSpentCents: base}
	return b
}

func TestConcentrationFromBreakdown(t *testing.T) {
	b := Breakdown{Dimension: "brand", Buckets: []BreakdownBucket{
		bucket("a", 100, 0, 100),
		bucket("b", 300, 0, 300),
		bucket("c", 50, 1000, 950),
		bucket("d", 50, 0, 50),
	}}
	c := ConcentrationFromBreakdown(b, 2)

	if c.Dimension != "brand" || c.TopN != 2 || len(c.ByCurrency) != 2 {
		t.Fatalf("unexpected header: %+v", c)
	}
	eur := c.ByCurrency[0]
	if eur.Currency != "EUR" || eur.TotalSpentCents != 500 || len(eur.Slices) != 3 {
		t.Fatalf("EUR: %+v", eur)
	}
	if eur.Slices[0].Key != "b" || eur.Slices[1].Key != "a" {
		t.Errorf("EUR ranking: %+v", eur.Slices)
	}
	if o := eur.Slices[2]; !o.Others || o.TotalSpentCents != 100 || o.Count != 2 || o.Share != 20 {
		t.Errorf("EUR others: %+v", o)
	}

	if c.Base == nil {
		t.Fatal("base view missing")
	}
	if c.Base.TotalSpentCents != 1400 || c.Base.Slices[0].Key != "c" || c.Base.Slices[1].Key != "b" {
		t.Errorf("base ranking: %+v", c.Base)
	}
}

func TestConcentrationFromBreakdownWithoutBase(t *testing.T) {
	c := ConcentrationFromBreakdown(Breakdown{Buckets: []BreakdownBucket{
		{Key: "a", ByCurrency: []CurrencyStats{{Currency: "EUR", Count: 1, TotalSpentCents: 10}}},
	}}, 0)
	if c.Base != nil || c.TopN != 5 || len(c.ByCurrency[0].Slices) != 1 {
		t.Fatalf("unexpected: %+v", c)
	}
}
