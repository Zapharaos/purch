package router

import (
	"github.com/Zapharaos/purch-backend/internal/handlers"
	"github.com/go-chi/chi/v5"
)

func (router *Router) buildUser() func(r chi.Router) {
	return func(r chi.Router) {
		r.Route("/me", func(r chi.Router) {
			r.Group(router.buildUserAccount())
		})
	}
}

// buildUserAccount contains profile, security and session management routes for
// the authenticated user.
func (router *Router) buildUserAccount() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/", handlers.GetUserSelf)
		r.Put("/", handlers.UpdateUserSelf)
		r.Delete("/", handlers.DeleteUserSelf)
		r.Post("/logout", handlers.LogoutUser)

		// Change password (authenticated).
		r.Put("/password", handlers.ChangePassword)

		r.Route("/sessions", func(r chi.Router) {
			r.Get("/", handlers.GetUserSessions)
			r.Delete("/{jti}", handlers.RevokeUserSession)
		})
	}
}
