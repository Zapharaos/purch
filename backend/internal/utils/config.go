package utils

import (
	"os"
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

// IsProduction reports whether the app is running in production. It treats the
// OS APP_ENV=prod signal (which also selects config.prod) as canonical, and also
// honours a config-provided app.env=production. Either source is enough, so
// production hardening still triggers when the app runs purely from PURCH_* env vars
// without a config.prod file present.
func IsProduction() bool {
	return os.Getenv("APP_ENV") == "prod" || viper.GetString("app.env") == "production"
}
