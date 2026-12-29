package handlers

import (
	"testing"
	"time"

	"github.com/spf13/viper"
)

func TestResolveTokenExpiry(t *testing.T) {
	viper.SetConfigFile("../../config/config.yaml")
	t.Cleanup(viper.Reset)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	days := func(n int) *int { return &n }
	for name, tc := range map[string]struct {
		requested *int
		want      int // 0 = never expires
	}{
		"omitted":  {nil, 90},
		"explicit": {days(7), 7},
		"never":    {days(0), 0},
		"too long": {days(1000), 365},
	} {
		got := resolveTokenExpiry(tc.requested)
		if tc.want == 0 {
			if got != nil {
				t.Errorf("%s: expires at %v, want never", name, got)
			}
			continue
		}
		if got == nil || got.Sub(time.Now().AddDate(0, 0, tc.want)).Abs() > time.Minute {
			t.Errorf("%s: expires at %v, want in %d days", name, got, tc.want)
		}
	}
}
