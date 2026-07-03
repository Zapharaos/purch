package utils

import (
	"fmt"
	"time"
)

// Duration format constants similar to time format constants
const (
	// DurationHHMM formats duration as "HH:MM" (e.g., "02:30")
	DurationHHMM = "HH:MM"

	// DurationHHMMSS formats duration as "HH:MM:SS" (e.g., "02:30:45")
	DurationHHMMSS = "HH:MM:SS"

	// DurationHoursMinutes formats duration as "02h 03m"
	DurationHoursMinutes = "HHh MMm"

	// DurationHoursMinutesSeconds formats duration as "2h 30m 45s"
	DurationHoursMinutesSeconds = "Hh Mm Ss"

	// DurationCompact formats duration as "2h30m" (no spaces)
	DurationCompact = "HhMm"

	// DurationCompactSeconds formats duration as "2h30m45s" (no spaces)
	DurationCompactSeconds = "HhMmSs"

	// DurationDecimalHours formats duration as decimal hours (e.g., "2.50")
	DurationDecimalHours = "D.DD"

	// DurationTotalMinutes formats duration as total minutes (e.g., "150")
	DurationTotalMinutes = "MMM"
)

// FormatDuration formats a duration according to the specified format string.
// This function provides time.Time.Format()-like functionality for durations.
func FormatDuration(d time.Duration, format string) string {
	// Handle negative durations
	negative := d < 0
	if negative {
		d = -d
	}

	// Extract components
	totalSeconds := int(d.Seconds())
	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60

	var result string

	switch format {
	case DurationHHMM:
		result = fmt.Sprintf("%02d:%02d", hours, minutes)
	case DurationHHMMSS:
		result = fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
	case DurationHoursMinutes:
		if hours > 0 && minutes > 0 {
			result = fmt.Sprintf("%02dh %02dm", hours, minutes)
		} else if hours > 0 {
			result = fmt.Sprintf("%02dh", hours)
		} else {
			result = fmt.Sprintf("%02dm", minutes)
		}
	case DurationHoursMinutesSeconds:
		parts := []string{}
		if hours > 0 {
			parts = append(parts, fmt.Sprintf("%dh", hours))
		}
		if minutes > 0 {
			parts = append(parts, fmt.Sprintf("%dm", minutes))
		}
		if seconds > 0 || len(parts) == 0 {
			parts = append(parts, fmt.Sprintf("%ds", seconds))
		}
		result = fmt.Sprintf("%s", joinStrings(parts, " "))
	case DurationCompact:
		if hours > 0 && minutes > 0 {
			result = fmt.Sprintf("%dh%dm", hours, minutes)
		} else if hours > 0 {
			result = fmt.Sprintf("%dh", hours)
		} else {
			result = fmt.Sprintf("%dm", minutes)
		}
	case DurationCompactSeconds:
		parts := []string{}
		if hours > 0 {
			parts = append(parts, fmt.Sprintf("%dh", hours))
		}
		if minutes > 0 {
			parts = append(parts, fmt.Sprintf("%dm", minutes))
		}
		if seconds > 0 || len(parts) == 0 {
			parts = append(parts, fmt.Sprintf("%ds", seconds))
		}
		result = joinStrings(parts, "")
	case DurationDecimalHours:
		decimalHours := d.Hours()
		result = fmt.Sprintf("%.2f", decimalHours)
	case DurationTotalMinutes:
		totalMinutes := int(d.Minutes())
		result = fmt.Sprintf("%d", totalMinutes)
	default:
		// Fallback to HH:MM format for unknown formats
		result = fmt.Sprintf("%02d:%02d", hours, minutes)
	}

	// Add negative sign if needed
	if negative {
		result = "-" + result
	}

	return result
}

// ParseDurationFormat attempts to parse a duration from a formatted string.
// This is useful for the reverse operation of FormatDuration.
func ParseDurationFormat(s string, format string) (time.Duration, error) {
	// This is a basic implementation - you can expand it based on your needs
	switch format {
	case DurationHHMM:
		var hours, minutes int
		n, err := fmt.Sscanf(s, "%d:%d", &hours, &minutes)
		if err != nil || n != 2 {
			return 0, fmt.Errorf("invalid duration format: %s", s)
		}
		return time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute, nil
	case DurationHHMMSS:
		var hours, minutes, seconds int
		n, err := fmt.Sscanf(s, "%d:%d:%d", &hours, &minutes, &seconds)
		if err != nil || n != 3 {
			return 0, fmt.Errorf("invalid duration format: %s", s)
		}
		return time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute + time.Duration(seconds)*time.Second, nil
	case DurationDecimalHours:
		var hours float64
		n, err := fmt.Sscanf(s, "%f", &hours)
		if err != nil || n != 1 {
			return 0, fmt.Errorf("invalid duration format: %s", s)
		}
		return time.Duration(hours * float64(time.Hour)), nil
	case DurationTotalMinutes:
		var minutes int
		n, err := fmt.Sscanf(s, "%d", &minutes)
		if err != nil || n != 1 {
			return 0, fmt.Errorf("invalid duration format: %s", s)
		}
		return time.Duration(minutes) * time.Minute, nil
	default:
		return 0, fmt.Errorf("unsupported duration format: %s", format)
	}
}

// Helper function to join strings
func joinStrings(parts []string, separator string) string {
	if len(parts) == 0 {
		return ""
	}
	if len(parts) == 1 {
		return parts[0]
	}

	result := parts[0]
	for _, part := range parts[1:] {
		result += separator + part
	}
	return result
}
