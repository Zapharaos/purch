package router

import (
	"github.com/Zapharaos/purch-backend/internal/handlers"
	"github.com/go-chi/chi/v5"
)

func (router *Router) buildAdmin() func(r chi.Router) {
	return func(r chi.Router) {
		r.Route("/security", func(r chi.Router) {
			r.Group(router.buildAdminSecurity())
		})

		r.Route("/users", func(r chi.Router) {
			r.Group(router.buildAdminUsers())
		})

		r.Route("/references", func(r chi.Router) {
			r.Group(router.buildAdminSharedReferences())
		})

		// Settings changed at runtime
		r.Route("/settings", func(r chi.Router) {
			r.Get("/sso", handlers.GetSSOSettings)
			r.Put("/sso", handlers.UpdateSSOSettings)
			r.Put("/signup", handlers.UpdateSignupSettings)
		})
	}
}

// buildAdminSharedReferences exposes the full CRUD over the application-wide shared
// reference catalog (brands, platforms, brokers, payment methods). Guarded by the
// admin.references.* permissions in the handlers.
func (router *Router) buildAdminSharedReferences() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/{kind}", handlers.AdminListSharedReferences)
		r.Post("/{kind}", handlers.AdminCreateSharedReference)
		r.Get("/{kind}/{id}", handlers.AdminGetSharedReference)
		r.Put("/{kind}/{id}", handlers.AdminUpdateSharedReference)
		r.Delete("/{kind}/{id}", handlers.AdminDeleteSharedReference)
		r.Post("/{kind}/{id}/merge", handlers.AdminMergeSharedReferences)
		// Logo management (bypasses the lock) and the lock toggle itself.
		r.Post("/{kind}/{id}/logo", handlers.AdminUploadSharedReferenceLogo)
		r.Delete("/{kind}/{id}/logo", handlers.AdminDeleteSharedReferenceLogo)
		r.Put("/{kind}/{id}/lock", handlers.AdminSetSharedReferenceLocked)
	}
}

func (router *Router) buildAdminSecurity() func(r chi.Router) {
	return func(r chi.Router) {
		// Permission
		r.Route("/permission", func(r chi.Router) {
			r.Group(router.buildAdminSecurityPermission())
		})

		// Role
		r.Route("/role", func(r chi.Router) {
			r.Group(router.buildAdminSecurityRole())
		})

		// Security audit trail (suspicious logins, event history, country stats).
		r.Route("/audit", func(r chi.Router) {
			r.Get("/suspicious-logins", handlers.ListSuspiciousLoginsAdmin)
			r.Get("/events", handlers.ListAuthEventsAdmin)
			r.Get("/logins-by-country", handlers.GetLoginCountryStatsAdmin)
			r.Get("/assistant-changes", handlers.ListAssistantChangesAdmin)
		})
	}
}

func (router *Router) buildAdminSecurityPermission() func(r chi.Router) {
	return func(r chi.Router) {
		r.Post("/", handlers.CreatePermission)
		r.Get("/", handlers.ListPermissions)

		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", handlers.GetPermission)
			r.Put("/", handlers.UpdatePermission)
			r.Delete("/", handlers.DeletePermission)
		})
	}
}

func (router *Router) buildAdminSecurityRole() func(r chi.Router) {
	return func(r chi.Router) {
		r.Post("/", handlers.CreateRole)
		r.Get("/", handlers.ListRoles)
		r.Get("/count", handlers.GetRolesCount)

		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", handlers.GetRole)
			r.Put("/", handlers.UpdateRole)
			r.Delete("/", handlers.DeleteRole)

			// Permissions
			r.Route("/permission", func(r chi.Router) {
				r.Get("/", handlers.GetRolePermissions)
				r.Put("/", handlers.SetRolePermissions)
			})

			// Users
			r.Route("/user", func(r chi.Router) {
				r.Get("/", handlers.ListUsersForRole)
				r.Put("/", handlers.AddUsersToRole)
				r.Delete("/", handlers.RemoveUsersFromRole)
			})
		})
	}
}

func (router *Router) buildAdminUsers() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/", handlers.ListUsers)
		r.Get("/count", handlers.GetUsersCount)
		r.Get("/search", handlers.SearchUsers)

		// User specific
		r.Route("/{id}", func(r chi.Router) {
			r.Group(router.buildAdminSpecificUser())
		})
	}
}

func (router *Router) buildAdminSpecificUser() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/", handlers.GetUser)
		r.Put("/", handlers.UpdateUser)
		r.Delete("/", handlers.DeleteUser)

		r.Put("/block", handlers.BlockUser)
		r.Delete("/block", handlers.UnblockUser)

		// Password reset
		r.Put("/password", handlers.ResetUserPassword)

		// Two-factor authentication (lost device: there is no recovery by email)
		r.Get("/2fa", handlers.GetAdminUserTwoFactor)
		r.Delete("/2fa", handlers.DisableAdminUserTwoFactor)

		// Roles
		r.Route("/roles", func(r chi.Router) {
			r.Get("/", handlers.GetUserRoles)
			r.Put("/", handlers.SetUserRoles)
		})

		// Sessions
		r.Route("/sessions", func(r chi.Router) {
			r.Get("/", handlers.GetAdminUserSessions)
			r.Delete("/", handlers.RevokeAdminUserSessions)
			r.Delete("/{jti}", handlers.RevokeAdminUserSession)
		})
	}
}
