package app

import (
	"os"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/database"
	"github.com/Zapharaos/purch-backend/internal/documents"
	"github.com/Zapharaos/purch-backend/internal/fx"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/Zapharaos/purch-backend/internal/mailin"
	"github.com/Zapharaos/purch-backend/internal/notifications"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/Zapharaos/purch-backend/internal/textextract"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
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

	// Load translation catalogue for localized outputs (e.g. exports).
	initI18n()

	zap.L().Info("Starting Purch API", zap.String("version", version), zap.String("build_date", buildDate))

	// Initialize utilities
	utils.RunInitWithTime(utils.InitDate, "Initializing Date")
	utils.RunInitWithTime(database.DB().GeoIP().Init, "Initializing GeoIP")
	utils.RunInitWithTime(sso.Init, "Initializing SSO")
	utils.RunInitWithTime(initStorage, "Initializing Storage")

	// Initialize Postgres and repositories
	utils.RunInitWithTime(func() {
		_ = InitPostgres()
	}, "Initializing Postgres")

	// Start Postgres health monitoring
	database.StartHealthMonitoring("Postgres", 30*time.Second, func() bool { return database.DB().Postgres().IsHealthy() }, func() {
		if InitPostgres() {
			onPostgresReady()
		}
	})

	if database.DB().Postgres().IsHealthy() {
		onPostgresReady()
	}

	// Initialize the ephemeral key-value store (JWT revocation, SSO flow state,
	// login throttle). In-memory by default; Redis when redis.enabled is true.
	utils.RunInitWithTime(initKVStore, "Initializing key-value store")
}

// onPostgresReady runs at startup, or later when Postgres was not up yet, and after each reconnection.
func onPostgresReady() {
	utils.RunInitWithTime(initPostgresRepositories, "Initializing Postgres Repositories")
	utils.RunInitWithTime(createSuperUser, "Create Postgres superuser")
	jobsOnce.Do(startJobs)
}

var jobsOnce sync.Once

// startJobs launches the background jobs, which need the database.
func startJobs() {
	startJanitor()

	// Background extraction of text from uploaded documents for search.
	if viper.GetBool("documents.extract_text") {
		textextract.Start()
	}

	// Background generation of purchases from due subscriptions.
	if viper.GetBool("subscriptions.enabled") {
		startSubscriptionGenerator()
	}

	// In-app reminders (overdue refunds, pending cashbacks, subscriptions, …).
	if viper.GetBool("notifications.enabled") {
		startReminders()
	}

	// Document inbox: read uploaded / e-mailed documents into purchase drafts,
	// and poll the inbound mailbox when one is configured.
	documents.Start()
	mailin.Start()

	// Multi-currency: backfill any un-projected purchases, then keep the current
	// day's rates warm for the currency pairs in use.
	if viper.GetBool("fx.enabled") {
		startFXBackfill()
		startExchangeRateRefresher()
	}
}

// runEvery launches a background job that runs at once, then at each interval. A panic only ends
// the current run.
func runEvery(name string, interval time.Duration, run func()) {
	go func() {
		utils.Safely(name, run)
		for range time.Tick(interval) {
			utils.Safely(name, run)
		}
	}()
}

// initKVStore selects the key-value backend. When redis.enabled is false (the
// lightweight default) an in-process store is used — no external dependency, but
// state is lost on restart and not shared across replicas. When true, Redis is
// used (required for multi-instance deployments) with health-monitored reconnects.
func initKVStore() {
	if !viper.GetBool("redis.enabled") {
		kvstore.ReplaceGlobals(kvstore.NewMemoryStore())
		zap.L().Info("Key-value store: in-memory (redis.enabled=false)")
		return
	}

	if InitRedis() {
		zap.L().Info("Key-value store: Redis")
	} else {
		zap.L().Warn("redis.enabled=true but Redis is unreachable — retrying in the background; reads fail open until it connects")
	}

	// The Redis-backed store resolves the current client lazily, so it transparently
	// picks up reconnections performed by the health monitor.
	kvstore.ReplaceGlobals(kvstore.NewRedisStore(func() *redis.Client {
		return database.DB().Redis().Client
	}))

	database.StartHealthMonitoring("Redis", 30*time.Second, func() bool { return database.DB().Redis().IsHealthy() }, func() {
		InitRedis()
	})
}

// cleanups are the retention rules. Sessions are kept 30 days after their expiry, the audit trail
// until its expires_at (1 year), the changes of AI assistants 1 year, and a plain IP address 7 days
// (its hash stays).
var cleanups = map[string]string{
	"expired sessions":         `DELETE FROM user_sessions WHERE expires_at < NOW() - INTERVAL '30 days'`,
	"session IPs":              `UPDATE user_sessions SET ip_raw = NULL WHERE ip_raw IS NOT NULL AND created_at < NOW() - INTERVAL '7 days'`,
	"audit events":             `DELETE FROM auth_events WHERE expires_at < NOW()`,
	"audit IPs":                `UPDATE auth_events SET ip_raw = NULL WHERE ip_raw IS NOT NULL AND occurred_at < NOW() - INTERVAL '7 days'`,
	"changes of AI assistants": `DELETE FROM mcp_token_actions WHERE occurred_at < NOW() - INTERVAL '1 year'`,
}

// cleanUp applies every retention rule: one that fails does not stop the others.
func cleanUp(db *sqlx.DB) {
	for what, query := range cleanups {
		result, err := db.Exec(query)
		if err != nil {
			zap.L().Warn("janitor: cleanup failed", zap.String("what", what), zap.Error(err))
			continue
		}
		if n, _ := result.RowsAffected(); n > 0 {
			zap.L().Info("janitor: cleaned up", zap.String("what", what), zap.Int64("count", n))
		}
	}
}

// startJanitor launches a background goroutine that applies the retention rules once a day. The
// first pass runs immediately, so the tables are cleaned on every restart.
func startJanitor() {
	run := func() {
		if db := database.DB().Postgres(); db.DB != nil {
			cleanUp(db.DB)
		}
	}

	runEvery("janitor", 24*time.Hour, run)
}

// startSubscriptionGenerator launches a background goroutine that generates
// purchases from due subscriptions. It runs once immediately (backfilling any
// occurrences missed while the server was down) and then daily.
// startReminders launches a background goroutine that emits due reminder
// notifications (idempotent, see notifications.GenerateReminders) and purges old
// read ones. It runs once immediately and then every notifications.interval_minutes.
func startReminders() {
	positive := func(key string, def int) int {
		if v := viper.GetInt(key); v > 0 {
			return v
		}
		return def
	}
	interval := time.Duration(positive("notifications.interval_minutes", 60)) * time.Minute
	retention := viper.GetInt("notifications.retention_days")
	if !viper.IsSet("notifications.retention_days") {
		retention = 90
	}

	run := func() {
		now := utils.GetNowTZ()
		n, err := notifications.R().GenerateReminders(notifications.ReminderSettings{
			Today:                    time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
			CashbackPendingDays:      positive("notifications.cashback_pending_days", 60),
			SubscriptionUpcomingDays: positive("notifications.subscription_upcoming_days", 3),
			ReturnDeadlineDays:       positive("notifications.return_deadline_days", 3),
			WarrantyExpiringDays:     positive("notifications.warranty_expiring_days", 30),
			LookbackDays:             positive("notifications.lookback_days", 7),
		})
		if err != nil {
			zap.L().Warn("reminders: run failed", zap.Error(err))
			return
		}
		if n > 0 {
			zap.L().Info("reminders: notifications created", zap.Int64("count", n))
		}
		if purged, err := notifications.R().PurgeRead(retention); err != nil {
			zap.L().Warn("reminders: purge failed", zap.Error(err))
		} else if purged > 0 {
			zap.L().Info("reminders: old notifications purged", zap.Int64("count", purged))
		}
	}

	// A document forwarded by e-mail is notified as soon as it has been read.
	documents.OnRead = func(d documents.Draft) {
		if d.Source == documents.SourceEmail {
			run()
		}
	}

	runEvery("reminders", interval, run)
}

func startSubscriptionGenerator() {
	run := func() {
		n, err := purchases.R().GenerateDueSubscriptions()
		if err != nil {
			zap.L().Warn("subscription generator: run failed", zap.Error(err))
			return
		}
		if n > 0 {
			zap.L().Info("subscription generator: generated purchases", zap.Int("count", n))
		}
	}

	runEvery("subscription generator", 24*time.Hour, run)
}

// startFXBackfill projects, in the background, any purchases that have never been
// converted into their user's base currency (base_currency IS NULL) — e.g. rows that
// predate this feature. Runs once at startup in batches until the backlog is drained.
func startFXBackfill() {
	go utils.Safely("fx backfill", func() {
		const batch = 500
		total := 0
		for {
			n, err := purchases.R().BackfillFX(batch)
			if err != nil {
				zap.L().Warn("fx backfill: run failed", zap.Error(err))
				return
			}
			total += n
			if n < batch {
				break
			}
		}
		if total > 0 {
			zap.L().Info("fx backfill: projected purchases into base currency", zap.Int("count", total))
		}
	})
}

// startExchangeRateRefresher keeps the current day's rates warm for the currency
// pairs actually in use (purchase currency -> the owner's base currency). It runs
// once immediately and then on the configured interval. Historical dates are fetched
// lazily on demand at write time; this only avoids a first-hit latency for same-day
// purchases.
func startExchangeRateRefresher() {
	interval := time.Duration(viper.GetInt("fx.refresh_interval_hours")) * time.Hour
	if interval <= 0 {
		interval = 24 * time.Hour
	}
	run := func() {
		svc := fx.S()
		if svc == nil || !svc.Enabled() {
			return
		}
		db := database.DB().Postgres()
		if db.DB == nil {
			return
		}
		// Read at once: looking a rate up takes a second connection, and may wait for the provider.
		var pairs []struct {
			From string `db:"currency"`
			To   string `db:"base_currency"`
		}
		err := db.DB.Select(&pairs,
			`SELECT DISTINCT p.currency, u.base_currency
			   FROM purchases p JOIN users u ON u.id = p.user_id
			  WHERE p.deleted_at IS NULL AND p.currency <> u.base_currency`)
		if err != nil {
			zap.L().Warn("fx refresher: could not list currency pairs", zap.Error(err))
			return
		}
		now := utils.GetNowTZ()
		today := utils.NewDate(now.Year(), now.Month(), now.Day())
		warmed := 0
		for _, pair := range pairs {
			if _, ok, _ := svc.RateOn(today, pair.From, pair.To); ok {
				warmed++
			}
		}
		if warmed > 0 {
			zap.L().Info("fx refresher: warmed current-day rates", zap.Int("pairs", warmed))
		}
		if n, err := purchases.R().RefreshFXEstimates(); err != nil {
			zap.L().Warn("fx refresher: could not refresh estimates", zap.Error(err))
		} else if n > 0 {
			zap.L().Debug("fx refresher: refreshed base-currency estimates", zap.Int("count", n))
		}
	}

	runEvery("fx refresher", interval, run)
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
