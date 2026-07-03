package utils

import (
	"time"

	"github.com/spf13/viper"
	"go.uber.org/zap"
)

var timeLocation *time.Location

func InitDate() {
	tz := viper.GetString("timezone")
	if tz != "" {
		loc, err := time.LoadLocation(tz)
		if err != nil {
			zap.L().Error("Failed to load timezone, falling back to UTC", zap.String("timezone", tz), zap.Error(err))
			return
		}
		timeLocation = loc
		zap.L().Info("Timezone loaded", zap.String("timezone", tz))
	} else {
		zap.L().Warn("No timezone provided")
	}
}

func GetNowTZ() time.Time {
	if timeLocation == nil {
		return time.Now()
	}
	return time.Now().In(timeLocation)
}

func GetTZ() *time.Location {
	if timeLocation == nil {
		return time.UTC
	}
	return timeLocation
}

// ConvertToServerTZ converts a time from UTC to the server's timezone
func ConvertToServerTZ(t time.Time) time.Time {
	if timeLocation == nil {
		return t
	}
	return t.In(timeLocation)
}

// LoadUserLocation returns the *time.Location for an IANA timezone string.
// Falls back to UTC on any error.
func LoadUserLocation(iana string) *time.Location {
	if iana == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(iana)
	if err != nil {
		zap.L().Warn("Invalid user timezone, falling back to UTC", zap.String("timezone", iana), zap.Error(err))
		return time.UTC
	}
	return loc
}

// NowInUserTZ returns the current time expressed in the user's IANA timezone.
func NowInUserTZ(iana string) time.Time {
	return time.Now().In(LoadUserLocation(iana))
}

// LocalizeToUserTZ reinterprets the wall-clock values of t (year, month, day,
// hour, minute, second, nanosecond) in the user's IANA timezone, discarding
// the original timezone offset that the JSON decoder attached.
//
// Use this when a client sends a naive datetime (e.g. "2026-03-10T09:30:00"
// parsed as UTC by Go's JSON decoder) and you want to treat it as if the user
// entered 09:30 in their own local timezone.
//
// The returned time.Time has the correct UTC offset permanently embedded:
// even if the user later changes their timezone preference, the stored instant
// in the database is immutable and will always reflect the original wall-clock
// intent. This is the correct behaviour for financial timestamps.
func LocalizeToUserTZ(t time.Time, iana string) time.Time {
	loc := LoadUserLocation(iana)
	y, mo, d := t.Date()
	h, min, s := t.Clock()
	ns := t.Nanosecond()
	return time.Date(y, mo, d, h, min, s, ns, loc)
}
