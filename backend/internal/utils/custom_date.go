package utils

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"
)

// DateLayout is the JSON layout used for the Date type ("YYYY-MM-DD").
const DateLayout = "2006-01-02"

// Date is a wrapper around time.Time that marshals/unmarshals as "YYYY-MM-DD"
// (without time-of-day information). It implements json, sql/driver and
// sql.Scanner interfaces so it can be used in API DTOs and database models
// for plain DATE columns.
type Date struct {
	time.Time
}

// NewDate returns a Date built from the given year/month/day in UTC.
func NewDate(year int, month time.Month, day int) Date {
	return Date{Time: time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

// IsZero reports whether the underlying time is the zero value.
func (d Date) IsZero() bool {
	return d.Time.IsZero()
}

// MarshalJSON implements json.Marshaler. Outputs "YYYY-MM-DD" or null when zero.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.Time.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + d.Time.Format(DateLayout) + `"`), nil
}

// UnmarshalJSON implements json.Unmarshaler. Accepts "YYYY-MM-DD" or
// the full RFC3339 format (for backward compatibility).
func (d *Date) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "" || s == "null" {
		d.Time = time.Time{}
		return nil
	}
	// Try the date-only layout first
	t, err := time.Parse(DateLayout, s)
	if err != nil {
		// Fallback to RFC3339 (e.g. "2000-01-03T00:00:00Z")
		t, err = time.Parse(time.RFC3339, s)
		if err != nil {
			return fmt.Errorf("invalid date %q (expected %q or RFC3339)", s, DateLayout)
		}
	}
	d.Time = t
	return nil
}

// Value implements driver.Valuer for database storage.
func (d Date) Value() (driver.Value, error) {
	if d.Time.IsZero() {
		return nil, nil
	}
	return d.Time, nil
}

// Scan implements sql.Scanner for reading from the database.
func (d *Date) Scan(src interface{}) error {
	if src == nil {
		d.Time = time.Time{}
		return nil
	}
	switch v := src.(type) {
	case time.Time:
		d.Time = v
		return nil
	case []byte:
		t, err := time.Parse(DateLayout, string(v))
		if err != nil {
			return err
		}
		d.Time = t
		return nil
	case string:
		t, err := time.Parse(DateLayout, v)
		if err != nil {
			return err
		}
		d.Time = t
		return nil
	default:
		return fmt.Errorf("unsupported Scan type %T for Date", src)
	}
}
