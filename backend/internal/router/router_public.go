package router

import (
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httprate"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

func (router *Router) buildPublic(auth *auth.Auth) func(r chi.Router) {
	return func(r chi.Router) {
		// Health
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

		// Public wishlists, reached through their share link (no account).
		// Rate-limited per IP: tokens are unguessable, this only blunts abuse.
		r.Route("/public/wishlists/{token}", func(r chi.Router) {
			r.With(httprate.LimitByIP(60, time.Minute)).Get("/", handlers.GetPublicWishlist)
			r.With(httprate.LimitByIP(300, time.Minute)).Get("/images/{kind}/{refId}", handlers.GetPublicWishlistImage)
			r.With(httprate.LimitByIP(10, time.Minute)).Post("/items/{itemId}/reserve", handlers.ReserveWishlistItem)
			r.With(httprate.LimitByIP(10, time.Minute)).Delete("/items/{itemId}/reserve", handlers.ReleaseWishlistItem)
		})

		// Favicons of sites linked from wishlists (only already-stored ones).
		r.With(httprate.LimitByIP(300, time.Minute)).Get("/public/favicons/{domain}", handlers.GetLinkFavicon)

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
		r.With(httprate.LimitByIP(10, time.Minute)).Post("/token", auth.GetToken)

		// User registration (can be disabled via auth.registration.enabled).
		// Rate-limited per IP to prevent mass account creation.
		if viper.GetBool("auth.registration.enabled") {
			r.With(httprate.LimitByIP(5, time.Hour)).Post("/register", handlers.RegisterUser)
			zap.L().Info("User registration enabled")
		} else {
			zap.L().Warn("User registration is disabled (auth.registration.enabled=false).")
		}

		// SSO (OIDC) — backend-driven Authorization Code + PKCE.
		if sso.Enabled() {
			r.Route("/sso", func(r chi.Router) {
				r.With(httprate.LimitByIP(20, time.Minute)).Get("/{provider}/login", auth.SSOLogin)
				r.With(httprate.LimitByIP(20, time.Minute)).Get("/{provider}/callback", auth.SSOCallback)
				r.With(httprate.LimitByIP(20, time.Minute)).Post("/exchange", auth.SSOExchange)
			})
			zap.L().Info("SSO login enabled")
		}
	}
}
