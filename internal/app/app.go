package app

import (
	"os"
	"time"

	"github.com/Zapharaos/lingo"
	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/database"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// RecoverPanic is a function that recovers from a panic and logs the error.
func RecoverPanic() {
	if r := recover(); r != nil {
		zap.L().Error("Unhandled panic occurred", zap.Any("panic", r))
		panic(r)
	}
}

// CleanResources is a function that closes all app resources including databases.
func CleanResources() {
	database.DB().CloseAll()
}

// Init initializes the application.
func Init(version, buildDate string) {
	initBootstrapLogger()
	initializeConfig()
	initLogger(viper.GetBool("logger.production"))

	// Route go-spit (file export) logs through the global zap logger.
	initSpitLogger()

	zap.L().Info("Starting Purch API", zap.String("version", version), zap.String("build_date", buildDate))

	// Initialize utilities
	utils.RunInitWithTime(utils.InitDate, "Initializing Date")
	utils.RunInitWithTime(utils.InitLocale, "Initializing Locale")
	utils.RunInitWithTime(initTranslations, "Initializing Translations")
	utils.RunInitWithTime(database.DB().GeoIP().Init, "Initializing GeoIP")
	utils.RunInitWithTime(sso.Init, "Initializing SSO")
	utils.RunInitWithTime(initStorage, "Initializing Storage")

	// Initialize Postgres and repositories
	utils.RunInitWithTime(func() {
		_ = InitPostgres()
	}, "Initializing Postgres")

	// Start Postgres health monitoring
	database.StartHealthMonitoring("Postgres", 30*time.Second, database.DB().Postgres(), func() {
		if InitPostgres() {
			utils.RunInitWithTime(initPostgresRepositories, "Initializing Postgres Repositories")
		}
	})

	if database.DB().Postgres().IsHealthy() {
		utils.RunInitWithTime(initPostgresRepositories, "Initializing Postgres Repositories")
		utils.RunInitWithTime(createSuperUser, "Create Postgres superuser")
	}

	// Initialize Redis
	utils.RunInitWithTime(func() {
		_ = InitRedis()
	}, "Initializing Redis")

	// Start Redis health monitoring
	database.StartHealthMonitoring("Redis", 30*time.Second, database.DB().Redis(), func() {
		InitRedis()
	})
}

// initStorage wires the global file storage backend. Only a local disk backend
// is available today; the base directory is created if missing.
func initStorage() {
	basePath := viper.GetString("storage.attachments_path")
	if basePath == "" {
		basePath = "data/attachments"
	}
	if err := os.MkdirAll(basePath, 0o750); err != nil {
		zap.L().Error("Failed to create attachments storage directory", zap.String("path", basePath), zap.Error(err))
	}
	storage.ReplaceGlobals(storage.NewLocalStorage(basePath))
	zap.L().Info("Storage initialized (local disk)", zap.String("path", basePath))
}

func initTranslations() {
	// Load translations configuration variables
	translationsPath := viper.GetString("translations.config_path")
	filePrefixes := viper.GetStringSlice("translations.file_prefixes")

	// Initialize the translation service
	localizerService, err := lingo.NewI18n(utils.GetLocale(), translationsPath, filePrefixes...)
	if err != nil {
		zap.L().Fatal("Failed to initialize translation service", zap.Error(err))
		return
	}

	// Replace the global translation service instance
	lingo.SetLocalizerService(localizerService)
}
