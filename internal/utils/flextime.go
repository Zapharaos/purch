package utils

import (
	"encoding/json"
	"fmt"
	"time"
)

// FlexTime is a time.Time that accepts both wall-clock strings (no offset) and
// RFC 3339 strings (with Z or ±hh:mm offset) when unmarshalling from JSON.
//
// Accepted formats:
//
//	"2006-01-02T15:04:05"         → wall-clock, no offset  (HasOffset = false)
//	"2006-01-02T15:04:05Z"        → UTC                    (HasOffset = true)
//	"2006-01-02T15:04:05+01:00"   → with offset            (HasOffset = true)
//
// When HasOffset is false the backend should call LocalizeToUserTZ on the
// embedded Time to stamp it with the user's IANA timezone.
// When HasOffset is true the backend should strip the offset (read only the
// wall-clock part) and then call LocalizeToUserTZ — the offset the client
// attached is ignored in favour of the server-side IANA timezone.
type FlexTime struct {
	time.Time
	// HasOffset is true when the original JSON string contained Z or ±hh:mm.
	HasOffset bool
}

// wallLayouts are tried in order for strings that have no timezone suffix.
var wallLayouts = []string{
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04",
	"2006-01-02",
}

// offsetLayouts are tried for strings that carry a timezone suffix.
var offsetLayouts = []string{
	time.RFC3339,
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02 15:04:05Z07:00",
}

func (f *FlexTime) UnmarshalJSON(data []byte) error {
	// Try the nested object shape: {"hasOffset": false, "time.Time": "2026-03-10T16:52:11"}
	var raw struct {
		HasOffset bool   `json:"hasOffset"`
		TimeStr   string `json:"time.Time"`
	}
	if err := json.Unmarshal(data, &raw); err == nil && raw.TimeStr != "" {
		f.HasOffset = raw.HasOffset
		// Parse as local/wall-clock (no timezone suffix)
		t, err := time.ParseInLocation("2006-01-02T15:04:05", raw.TimeStr, time.UTC)
		if err != nil {
			return fmt.Errorf("executedAt time.Time: cannot parse %q: %w", raw.TimeStr, err)
		}
		f.Time = t
		return nil
	}

	// Fallback: plain string (RFC 3339 or local format)
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("executedAt: unexpected format")
	}
	// Try RFC 3339 first
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		// Try local format
		t, err = time.ParseInLocation("2006-01-02T15:04:05", s, time.UTC)
		if err != nil {
			return fmt.Errorf("executedAt: cannot parse %q — accepted formats: \"2006-01-02T15:04:05\" (local) or RFC 3339", s)
		}
	}
	f.HasOffset = true // plain string with Z = already UTC
	f.Time = t
	return nil
}

// MarshalJSON serialises FlexTime as a standard RFC 3339 string.
func (f FlexTime) MarshalJSON() ([]byte, error) {
	return []byte(`"` + f.Time.Format(time.RFC3339) + `"`), nil
}
