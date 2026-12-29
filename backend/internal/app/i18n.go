package app

import (
	lingo "github.com/Zapharaos/lingo"
	"github.com/spf13/viper"
	"go.uber.org/zap"
	"golang.org/x/text/language"
)

// i18n defaults. Translation files live in a directory as "<prefix>.<locale>.yaml"
// (see config/translations/messages.en.yaml). The prefix groups the app's message
// catalogue; add more locale files to support more languages.
const (
	defaultTranslationsPath = "config/translations"
	translationsPrefix      = "messages"
)

// initI18n loads the translation catalogue and registers the global lingo
// localizer used by the HTTP handlers (e.g. the purchase export labels). Failure
// is non-fatal: handlers fall back to their built-in default labels when no
// localizer is available, so a misconfigured catalogue never breaks a request.
func initI18n() {
	path := viper.GetString("i18n.translations_path")
	if path == "" {
		path = defaultTranslationsPath
	}

	defaultLang := language.English
	if s := viper.GetString("i18n.default_language"); s != "" {
		if tag, err := language.Parse(s); err == nil {
			defaultLang = tag
		} else {
			zap.L().Warn("invalid i18n.default_language, falling back to English", zap.String("value", s), zap.Error(err))
		}
	}

	service, err := lingo.NewI18n(defaultLang, path, translationsPrefix)
	if err != nil {
		zap.L().Error("i18n init failed; exports will use default labels",
			zap.String("path", path), zap.Error(err))
		return
	}
	lingo.SetLocalizerService(service)
	zap.L().Info("i18n initialized", zap.String("path", path), zap.String("default_language", defaultLang.String()))
}
