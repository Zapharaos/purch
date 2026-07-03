package utils

import (
	"regexp"
	"strings"
)

// MatchPermission checks if the given permission matches the pattern,
// supporting wildcards (*) in the pattern using regular expressions.
func MatchPermission(pattern, permission string) bool {
	if pattern == "*" {
		return true
	}

	// Escape special characters in the pattern
	pattern = regexp.QuoteMeta(pattern)

	// Replace wildcard (*) with a regex-friendly wildcard (.*)
	pattern = strings.ReplaceAll(pattern, "\\*", ".*")

	// Compile the regular expression
	re := regexp.MustCompile("^" + pattern + "$")

	// Check if the permission matches the compiled regex
	return re.MatchString(permission)
}
