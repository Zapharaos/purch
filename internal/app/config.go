package app

import (
	"log"
	"os"
	"sort"
	"strings"

	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// devDefaults maps each sensitive config key to its insecure placeholder value.
var devDefaults = map[string]string{
	"auth.jwt_signing_key": "dev-auth-key-CHANGE-THIS-IN-PRODUCTION",
	"mcp.token_secret":     "dev-mcp-key-CHANGE-THIS-IN-PRODUCTION",
}

// isProductionEnv reports whether the app runs in production. APP_ENV=prod is the
// canonical signal — it is the OS env var that selects config.prod.yaml in the
// first place — so we key off it directly. The viper app.env value is only a
// secondary source that exists once that file is actually merged; relying on it
// alone would silently downgrade a mis-mounted/absent config.prod.yaml to dev
// secrets (letting the app boot with the public default HMAC key).
func isProductionEnv() bool {
	return os.Getenv("APP_ENV") == "prod" || viper.GetString("app.env") == "production"
}

// weakCredentials maps credentials that have a well-known development value to
// that value. They need not be long random keys, but must never keep it in
// production: the superuser is created at startup with its password, and the
// database is reachable by every container of the stack.
var weakCredentials = map[string]string{
	"auth.superuser.password": "admin",
	"postgres.password":       "postgres",
}

// minCredentialLength is the minimum length of a production credential.
const minCredentialLength = 12

// insecureProductionSettings returns the config keys whose value is unsafe in
// production: a placeholder or short signing secret, or a default credential.
// The superuser password only matters when the superuser is created at startup.
func insecureProductionSettings() []string {
	var keys []string
	for key, placeholder := range devDefaults {
		secret := viper.GetString(key)
		if secret == "" || secret == placeholder || len(secret) < 32 {
			keys = append(keys, key)
		}
	}
	for key, def := range weakCredentials {
		if key == "auth.superuser.password" && !viper.GetBool("auth.superuser.create_on_startup") {
			continue
		}
		value := viper.GetString(key)
		if value == def || len(value) < minCredentialLength {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// validateSecrets checks that sensitive secrets have been replaced with real values.
// In production the app fatals on any weak secret; in development it only warns.
func validateSecrets() {
	if isProductionEnv() {
		if keys := insecureProductionSettings(); len(keys) > 0 {
			zap.L().Fatal("Insecure secret detected in production mode — please set a strong value via the corresponding PURCH_ environment variable",
				zap.Strings("config_keys", keys))
		}
		return
	}
	for key, placeholder := range devDefaults {
		secret := viper.GetString(key)
		if secret == "" || secret == placeholder {
			zap.L().Warn("Using default development secret — INSECURE for production",
				zap.String("config_key", key))
		}
	}
}

const (
	configPath = "config"
	configName = "config"
	envPrefix  = "PURCH"
)

// initializeConfig initialize viper configuration
func initializeConfig() {
	// Load base config (default configuration)
	viper.SetConfigName(configName)
	viper.AddConfigPath(configPath)
	viper.SetConfigType("yaml")

	err := viper.ReadInConfig()
	if err != nil {
		log.Fatalf("Cannot read viper configuration: %s", err)
	}

	// Load production-specific config only if APP_ENV=prod
	env := os.Getenv("APP_ENV")
	if env == "prod" {
		envConfigName := configName + ".prod"
		viper.SetConfigName(envConfigName)
		viper.AddConfigPath(configPath)
		viper.SetConfigType("yaml")

		// Merge production config (non-fatal if not found)
		if err := viper.MergeInConfig(); err != nil {
			if _, ok := err.(viper.ConfigFileNotFoundError); ok {
				log.Printf("Production config file %s.yaml not found, using base config only", envConfigName)
			} else {
				log.Printf("Error reading production config %s.yaml: %s", envConfigName, err)
			}
		} else {
			log.Printf("Loaded production config: %s.yaml", envConfigName)
		}
	} else {
		log.Printf("Using default config.yaml (APP_ENV=%s)", env)
	}

	// Initialize environment variables configuration
	viper.SetEnvPrefix(envPrefix)

	// Replace dots in config keys with underscores for environment variables
	// This allows overriding nested config values with environment variables
	// E.g., logger.production becomes PURCH_LOGGER_PRODUCTION
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	// Enable automatic environment variable binding
	viper.AutomaticEnv()

	// Bind all keys in config to environment variables
	bindEnvs(viper.AllSettings())

	viperDebugFlag := viper.AllSettings()
	delete(viperDebugFlag, "test") // Remove golang standard test flags for cleaner debug

	validateSecrets()
}

// bindEnvs recursively binds each configuration key to its corresponding environment variable
func bindEnvs(settings map[string]interface{}, parentKey ...string) {
	for key, val := range settings {
		// Create the key path
		combinedKey := key
		if len(parentKey) > 0 {
			combinedKey = strings.Join(append(parentKey, key), ".")
		}

		// Bind the combined key to an environment variable
		if err := viper.BindEnv(combinedKey); err != nil {
			zap.L().Error("Failed to bind env var", zap.String("key", combinedKey), zap.Error(err))
		}

		// If this key contains a nested map, recursively bind its keys too
		if nested, ok := val.(map[string]interface{}); ok {
			bindEnvs(nested, append(parentKey, key)...)
		}
	}
}
