package router

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/audit"
	"github.com/Zapharaos/purch-backend/internal/auth"
	"github.com/Zapharaos/purch-backend/internal/handlers"
	mcpapi "github.com/Zapharaos/purch-backend/internal/mcp"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/httputils"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

type Router struct {
	Router  *chi.Mux
	handler *handlers.Handler
}

func New(auth *auth.Auth) *Router {
	r := chi.NewRouter()

	// A good base middleware stack
	r.Use(middleware.RequestID)
	r.Use(httputils.ResolveClientIP(viper.GetInt("server.trusted_proxies")))
	r.Use(middleware.Recoverer)

	r.Use(zapChiLogger(zap.L(), "router"))

	// Set a timeout value on the request context (ctx), that will signal
	// through ctx.Done() that the request has timed out and further
	// processing should be stopped.
	r.Use(middleware.Timeout(60 * time.Second))

	// Apply CORS middleware only if enabled in config
	if viper.GetBool("cors.enabled") {
		r.Use(cors.Handler(cors.Options{
			AllowedOrigins:   viper.GetStringSlice("cors.allowed_origins"),
			AllowedMethods:   viper.GetStringSlice("cors.allowed_methods"),
			AllowedHeaders:   viper.GetStringSlice("cors.allowed_headers"),
			ExposedHeaders:   []string{"Link"},
			AllowCredentials: viper.GetBool("cors.allow_credentials"),
			MaxAge:           viper.GetInt("cors.max_age"),
		}))
		zap.L().Info("CORS enabled with origins", zap.Strings("allowed_origins", viper.GetStringSlice("cors.allowed_origins")))
	} else {
		zap.L().Info("CORS disabled")
	}

	router := &Router{
		Router:  r,
		handler: handlers.NewHandler(),
	}

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(limitBody)
		sameOrigin := crossOriginProtection().Handler

		// Public routes
		r.With(sameOrigin).Group(router.buildPublic(auth))

		// MCP endpoint — authenticated via MCP tokens (not the JWT middleware),
		// body-size-capped and rate-limited per client IP and per token to protect against a runaway
		// or compromised agent.
		mcpHandler := mcpapi.NewHandler()
		r.With(mcpapi.RateLimiter(), mcpapi.LimitBody, mcpapi.Middleware).Handle("/mcp", mcpHandler)

		// All other authenticated routes: JWT in the session cookie or the Authorization header.
		r.Group(func(r chi.Router) {
			r.Use(sameOrigin)
			r.Use(auth.Middleware)
			r.Use(audit.Middleware)

			r.Route("/admin", func(r chi.Router) {
				r.Group(router.buildAdmin())
			})

			r.Route("/user", func(r chi.Router) {
				r.Group(router.buildUser())
			})
		})

	})

	return router
}

// crossOriginProtection refuses the writes another site makes with the session cookie of a visitor.
// The address of the app is trusted by name: a reverse proxy may change the Host it is compared to.
func crossOriginProtection() *http.CrossOriginProtection {
	protection := http.NewCrossOriginProtection()
	origins := []string{}
	if u, err := url.Parse(utils.BaseURL("")); err == nil && u.Host != "" {
		origins = append(origins, u.Scheme+"://"+u.Host)
	}
	if viper.GetBool("cors.enabled") {
		origins = append(origins, viper.GetStringSlice("cors.allowed_origins")...)
	}
	for _, origin := range origins {
		// go-chi/cors accepts wildcards, this one never matches them.
		if err := protection.AddTrustedOrigin(origin); err != nil || strings.Contains(origin, "*") {
			zap.L().Warn("This origin can only read: list it in full to let it write", zap.String("origin", origin), zap.Error(err))
		}
	}
	return protection
}

// maxBodyBytes is plenty for any JSON body of the API.
const maxBodyBytes = 1 << 20

// uploads are the ends of the paths that take files.
var uploads = []string{"/mcp", "/attachments", "/avatar", "/drafts", "/image", "/import", "/logo"}

// limitBody caps the request bodies: the login reads one before knowing who sends it. The MCP
// endpoint and the uploads take files, so they set their own limit, after authentication.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSuffix(r.URL.Path, "/")
		isUpload := func(end string) bool { return strings.HasSuffix(path, end) }
		if !slices.ContainsFunc(uploads, isUpload) && !strings.Contains(path, "/wishlists/images/") {
			r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

// PrintAllRoutes prints all routes to the console
func (router *Router) PrintAllRoutes() {
	walkFunc := func(method string, route string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		fmt.Printf("%s %s\n", method, route)
		return nil
	}

	if err := chi.Walk(router.Router, walkFunc); err != nil {
		fmt.Printf("Logging err: %s\n", err.Error())
	}
}
