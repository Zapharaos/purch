package app

import (
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/twofactor"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/database"
	"github.com/Zapharaos/purch-backend/internal/documents"
	"github.com/Zapharaos/purch-backend/internal/fx"
	"github.com/Zapharaos/purch-backend/internal/household"
	"github.com/Zapharaos/purch-backend/internal/notebooks"
	"github.com/Zapharaos/purch-backend/internal/notifications"
	"github.com/Zapharaos/purch-backend/internal/payments"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/settings"
	"github.com/Zapharaos/purch-backend/internal/wishlists"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/Zapharaos/purch-backend/migrations/seeds"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// InitPostgres init the postgres database.
func InitPostgres() bool {
	tz := viper.GetString("timezone")
	if tz != "" {
		// we want to check if the timezone is valid
		_, err := time.LoadLocation(tz)
		if err != nil {
			zap.L().Warn("Error loading timezone, not using selected timezone in the database", zap.String("timezone", tz), zap.Error(err))
			tz = ""
		} else {
			zap.L().Info("Using timezone for database connection", zap.String("timezone", tz))
		}
	}

	// Connect to Postgres
	postgres := database.NewPostgresDB(database.NewSqlDatabase(database.SqlCredentials{
		Host:     viper.GetString("postgres.hostname"),
		Port:     viper.GetString("postgres.port"),
		User:     viper.GetString("postgres.username"),
		Password: viper.GetString("postgres.password"),
		DbName:   viper.GetString("postgres.dbname"),
		TimeZone: tz,
		SslMode:  viper.GetString("postgres.sslmode"),
	}))

	// Verify connection
	if !postgres.IsHealthy() {
		return false
	}

	database.DB().SetPostgres(postgres)

	// Migrate the database
	if viper.GetBool("postgres.migrate_on_startup") {
		zap.L().Info("Migrating database")
		if err := migrations.Migrate(postgres.DB.DB); err != nil {
			zap.L().Fatal("Error migrating database", zap.Error(err))
		}
	} else {
		zap.L().Info("Skipping database migration")
	}

	// Seed the database with initial data
	if viper.GetBool("postgres.seed_on_startup") {
		zap.L().Info("Seeding database with initial data")
		if err := seeds.Seed(postgres.DB.DB); err != nil {
			zap.L().Fatal("Error seeding database", zap.Error(err))
		}
	} else {
		zap.L().Info("Skipping database seeding")
	}

	return true
}

// initPostgresRepositories initializes the repositories. (postgres)
func initPostgresRepositories() {
	db := database.DB().Postgres().DB

	// Auth
	permissions.ReplaceGlobals(permissions.NewPostgresRepository(db))
	roles.ReplaceGlobals(roles.NewPostgresRepository(db))
	users.ReplaceGlobals(users.NewPostgresRepository(db))
	events.ReplaceGlobals(events.NewPostgresRepository(db))
	twofactor.ReplaceGlobals(twofactor.NewPostgresRepository(db))
	settings.ReplaceGlobals(settings.NewPostgresRepository(db))
	mcptokens.ReplaceGlobals(mcptokens.NewPostgresRepository(db))

	// FX rate service (must be set before the purchases repo, which reads fx.S() on
	// every write to snapshot the base-currency projection).
	fx.ReplaceGlobals(fx.NewServiceFromConfig(db))

	// Purchases
	purchases.ReplaceGlobals(purchases.NewPostgresRepository(db))

	// Document library + inbox (drafts from invoices / forwarded e-mails)
	documents.ReplaceGlobals(documents.NewPostgresRepository(db))

	// In-app notifications (reminders)
	notifications.ReplaceGlobals(notifications.NewPostgresRepository(db))

	// Households (shared purchase supervision)
	household.ReplaceGlobals(household.NewPostgresRepository(db))

	// Notebooks (per-project mini ledgers of purchases)
	notebooks.ReplaceGlobals(notebooks.NewPostgresRepository(db))

	// Wishlists (private or shared by link, with gift reservations)
	wishlists.ReplaceGlobals(wishlists.NewPostgresRepository(db))
	// Payment details (banks/cards, instalments, reimbursements owed by people)
	payments.ReplaceGlobals(payments.NewPostgresRepository(db))
}

func createSuperUser() {
	if viper.GetBool("auth.superuser.create_on_startup") {
		zap.L().Info("Creating superuser if there is no user yet")

		username := viper.GetString("auth.superuser.username")

		// Check if the username is provided
		if username == "" {
			zap.L().Error("Superuser username is not set in configuration (auth.superuser.username). Please set it to create a superuser.")
			return
		}

		// Only on an empty instance: looking for the username would bring the default
		// credentials back once the administrator has changed their email.
		count, err := users.R().GetCount()
		if err != nil {
			zap.L().Error("Error counting users", zap.Error(err))
			return
		}
		if count > 0 {
			zap.L().Info("Users already exist, skipping superuser creation")
			return
		}

		pwd := viper.GetString("auth.superuser.password")

		user := users.UserFormRegister{
			User: users.User{
				Email:     username,
				FirstName: username,
				LastName:  username,
			},
			Passwords: users.Passwords{
				Password: users.Password(pwd),
			},
		}

		// We must find the super_admin role
		superAdminRole, found, err := roles.R().GetByName("super_admin")
		if err != nil {
			zap.L().Error("Error retrieving super_admin role, normally this role should be added by the seed."+
				"Please check your seed configuration (auth.superuser.create_on_startup) or create the role manually.",
				zap.Error(err))
			return
		} else if !found {
			zap.L().Error("super_admin role not found, please check your seed configuration (auth.superuser.create_on_startup) or create the role manually.")
			return
		}

		userId, err := users.R().Create(user)
		if err != nil {
			zap.L().Error("Error creating superuser", zap.Error(err))
		} else {
			zap.L().Info("Superuser created successfully", zap.String("username", username))
		}

		// Assign the super_admin role to the user
		if err = users.R().SetUserRoles(userId, []uuid.UUID{superAdminRole.Id}); err != nil {
			zap.L().Error("Error assigning super_admin role to superuser", zap.Error(err))
		}

	} else {
		zap.L().Info("Skipping superuser creation")
	}
}

// InitRedis init the redis database.
func InitRedis() bool {
	// Connect to Redis
	redis := database.NewRedisDB()

	// Verify connection
	if redis.IsHealthy() {
		database.DB().SetRedis(redis)
		return true
	}
	return false
}
