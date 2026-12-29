package router

import (
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/audit"
	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/database"
	"github.com/Zapharaos/purch-backend/internal/handlers"
	"github.com/Zapharaos/purch-backend/internal/utils/httputils"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httprate"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

func (router *Router) buildPublic(auth *auth.Auth) func(r chi.Router) {
	return func(r chi.Router) {
		// Health: nothing works without the database
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			if !database.DB().Postgres().IsHealthy() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		})

		// Public wishlists, reached through their share link (no account).
		// Rate-limited per IP: tokens are unguessable, this only blunts abuse.
		r.Route("/public/wishlists/{token}", func(r chi.Router) {
			r.With(limitByIP(60, time.Minute)).Get("/", handlers.GetPublicWishlist)
			r.With(limitByIP(300, time.Minute)).Get("/images/{kind}/{refId}", handlers.GetPublicWishlistImage)
			r.With(limitByIP(10, time.Minute)).Post("/items/{itemId}/reserve", handlers.ReserveWishlistItem)
			r.With(limitByIP(10, time.Minute)).Delete("/items/{itemId}/reserve", handlers.ReleaseWishlistItem)
		})

		// Favicons of sites linked from wishlists (only already-stored ones).
		r.With(limitByIP(300, time.Minute)).Get("/public/favicons/{domain}", handlers.GetLinkFavicon)

		// Auth (token, registration)
		r.Route("/auth", func(r chi.Router) {
			r.Group(router.buildPublicAuth(auth))
		})
	}
}

func (router *Router) buildPublicAuth(auth *auth.Auth) func(r chi.Router) {
	return func(r chi.Router) {
		// Authenticate with email + password → JWT.
		// Rate-limited per IP to blunt credential-stuffing and brute-force
		// attempts (the per-account soft-lock is a second, complementary layer).
		r.With(loginRateLimit()).Post("/token", auth.GetToken)
		r.With(loginRateLimit()).Post("/token/2fa", auth.GetTokenTwoFactor)

		// What the login and register pages offer.
		r.Get("/config", handlers.GetAuthConfig)

		// User registration (can be disabled via auth.registration.enabled).
		// Rate-limited per IP to prevent mass account creation.
		if viper.GetBool("auth.registration.enabled") {
			r.With(limitByIP(5, time.Hour), audit.Middleware).Post("/register", handlers.RegisterUser)
			zap.L().Info("User registration enabled")
		} else {
			zap.L().Warn("User registration is disabled (auth.registration.enabled=false).")
		}

		// SSO (OIDC) — backend-driven Authorization Code + PKCE. Always mounted: the
		// administrators can enable a provider at runtime.
		r.Route("/sso", func(r chi.Router) {
			r.With(limitByIP(20, time.Minute)).Get("/{provider}/login", auth.SSOLogin)
			r.With(limitByIP(20, time.Minute)).Get("/{provider}/callback", auth.SSOCallback)
			r.With(limitByIP(20, time.Minute)).Post("/exchange", auth.SSOExchange)
		})
	}
}

// loginRateLimit is the per-IP login limit set by rate_limit.auth in the config.
func loginRateLimit() func(http.Handler) http.Handler {
	requests := viper.GetInt("rate_limit.auth.max_requests")
	if requests <= 0 {
		requests = 10
	}
	window := viper.GetDuration("rate_limit.auth.window")
	if window <= 0 {
		window = time.Minute
	}
	return limitByIP(requests, window)
}

// limitByIP limits requests per client IP, unless rate_limit.enabled is false.
func limitByIP(requests int, window time.Duration) func(http.Handler) http.Handler {
	if viper.IsSet("rate_limit.enabled") && !viper.GetBool("rate_limit.enabled") {
		return func(next http.Handler) http.Handler { return next }
	}
	return httprate.LimitBy(requests, window, httputils.RateLimitKey)
}
