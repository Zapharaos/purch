package utils

import (
	"strings"

	"github.com/spf13/viper"
)

// BaseURL builds a full frontend URL by joining app.base_url with path.
// path may be supplied with or without a leading slash (e.g. "/terms" or "terms").
// Query strings attached to path are preserved as-is.
func BaseURL(path string) string {
	base := strings.TrimRight(viper.GetString("app.base_url"), "/")
	if path == "" {
		return base
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return base + path
}
