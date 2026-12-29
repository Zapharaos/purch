package router

import (
	"time"

	"github.com/Zapharaos/purch-backend/internal/handlers"
	"github.com/go-chi/chi/v5"
)

func (router *Router) buildUser() func(r chi.Router) {
	return func(r chi.Router) {
		r.Route("/me", func(r chi.Router) {
			r.Group(router.buildUserAccount())
		})
		// Any authenticated user may fetch another user's avatar so it can be shown
		// next to their name.
		r.Get("/users/{id}/avatar", handlers.DownloadUserAvatar)

		// Home screen: spend, pending cashback, purchases needing attention,
		// upcoming subscriptions and the unread-notification count in one call.
		r.Get("/dashboard", handlers.GetDashboard)

		// Document library (every attachment, searchable by its text) and the
		// document inbox: drafts read from uploaded invoices / forwarded e-mails.
		r.Get("/documents", handlers.ListDocuments)
		r.Route("/drafts", func(r chi.Router) {
			r.Get("/", handlers.ListDrafts)
			r.Post("/", handlers.CreateDraft)
			r.Route("/{id}", func(r chi.Router) {
				r.Get("/", handlers.GetDraft)
				r.Delete("/", handlers.DeleteDraft)
				r.Get("/file", handlers.DownloadDraftFile)
				r.Post("/retry", handlers.RetryDraft)
				r.Post("/complete", handlers.CompleteDraft)
			})
		})

		// In-app notifications (reminders produced by the background job).
		r.Route("/notifications", func(r chi.Router) {
			r.Get("/", handlers.ListNotifications)
			// Static routes registered before the "/{id}" param route.
			r.Get("/unread-count", handlers.CountUnreadNotifications)
			r.Post("/read-all", handlers.MarkAllNotificationsRead)
			r.Route("/{id}", func(r chi.Router) {
				r.Post("/read", handlers.MarkNotificationRead)
				r.Delete("/", handlers.DeleteNotification)
			})
		})
		r.Route("/purchases", func(r chi.Router) {
			r.Group(router.buildPurchases())
		})

		// Households: users supervising their purchases together (shared purchases
		// are read-only for the other members).
		r.Route("/households", func(r chi.Router) {
			r.Get("/", handlers.ListHouseholds)
			r.Post("/", handlers.CreateHousehold)
			r.Route("/{householdId}", func(r chi.Router) {
				r.Get("/", handlers.GetHousehold)
				r.Put("/", handlers.RenameHousehold)
				r.Delete("/", handlers.DeleteHousehold)
				r.Post("/leave", handlers.LeaveHousehold)
				r.Put("/preferences", handlers.SetHouseholdPreferences)
				r.Delete("/members/{userId}", handlers.RemoveHouseholdMember)
				r.Put("/members/{userId}/role", handlers.SetHouseholdMemberRole)
				r.Post("/invitations", handlers.InviteToHousehold)
				r.Delete("/invitations/{id}", handlers.CancelHouseholdInvitation)
				r.Get("/summary", handlers.GetHouseholdSummary)
				r.Get("/purchases", handlers.ListHouseholdPurchases)
				r.Get("/purchases/{purchaseId}", handlers.GetHouseholdPurchase)
				r.Get("/purchases/{purchaseId}/attachments/{attachmentId}", handlers.DownloadHouseholdAttachment)
			})
		})
		r.Route("/household-invitations", func(r chi.Router) {
			r.Get("/", handlers.ListMyHouseholdInvitations)
			r.Post("/{id}/accept", handlers.AcceptHouseholdInvitation)
			r.Post("/{id}/decline", handlers.DeclineHouseholdInvitation)
		})
		r.Route("/references", func(r chi.Router) {
			r.Group(router.buildReferences())
		})
		r.Route("/shared-references", func(r chi.Router) {
			r.Group(router.buildSharedReferences())
		})
		r.Route("/subscriptions", func(r chi.Router) {
			r.Group(router.buildSubscriptions())
		})
		// Notebooks: per-project mini ledgers (sections + entries) over purchases.
		r.Route("/notebooks", func(r chi.Router) {
			r.Group(router.buildNotebooks())
		})
		// Wishlists: private or shared by link (see the public routes).
		r.Route("/wishlists", func(r chi.Router) {
			r.Group(router.buildWishlists())
		})
		r.Route("/payment-accounts", func(r chi.Router) {
			r.Get("/", handlers.ListPaymentAccounts)
			r.Post("/", handlers.CreatePaymentAccount)
			r.Put("/{id}", handlers.UpdatePaymentAccount)
			r.Delete("/{id}", handlers.DeletePaymentAccount)
			r.Get("/{id}/logo", handlers.GetPaymentAccountLogo)
			r.Post("/{id}/logo", handlers.UploadPaymentAccountLogo)
			r.Delete("/{id}/logo", handlers.DeletePaymentAccountLogo)
		})
		r.Get("/reimbursements/pending", handlers.ListPendingReimbursements)
		r.Route("/mcp/tokens", func(r chi.Router) {
			r.Get("/", handlers.ListMCPTokens)
			r.Post("/", handlers.CreateMCPToken)
			r.Delete("/{id}", handlers.RevokeMCPToken)
			r.Get("/{id}/activity", handlers.ListMCPTokenActivity)
		})
	}
}

// buildSubscriptions contains the CRUD + manual-generate routes for the
// authenticated user's recurring purchase templates.
func (router *Router) buildSubscriptions() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/", handlers.ListSubscriptions)
		r.Post("/", handlers.CreateSubscription)
		// Static route registered before the "/{id}" param route.
		r.Get("/commitment", handlers.GetSubscriptionCommitment)
		r.Get("/overview", handlers.GetSubscriptionOverview)
		r.Post("/preview", handlers.PreviewSubscription)
		r.Get("/suggestions", handlers.ListSubscriptionSuggestions)
		r.Post("/suggestions/convert", handlers.ConvertSubscriptionSuggestion)
		r.Get("/{id}", handlers.GetSubscription)
		r.Put("/{id}", handlers.UpdateSubscription)
		r.Delete("/{id}", handlers.DeleteSubscription)
		r.Post("/{id}/generate", handlers.GenerateSubscriptionNow)
		r.Post("/{id}/catch-up", handlers.CatchUpSubscription)
		r.Post("/{id}/pause", handlers.PauseSubscription)
		r.Post("/{id}/resume", handlers.ResumeSubscription)
		r.Post("/{id}/cancel", handlers.CancelSubscription)
		r.Get("/{id}/stats", handlers.GetSubscriptionStats)
		r.Get("/{id}/notebooks", handlers.GetSubscriptionNotebooks)
		r.Get("/{id}/versions", handlers.ListSubscriptionVersions)
		r.Post("/{id}/versions", handlers.CreateSubscriptionVersion)
		r.Post("/{id}/versions/preview", handlers.PreviewSubscriptionVersion)
		r.Put("/{id}/versions/{vid}", handlers.UpdateSubscriptionVersion)
		r.Delete("/{id}/versions/{vid}", handlers.DeleteSubscriptionVersion)
	}
}

// buildWishlists contains the wishlist CRUD plus its sections, items, images,
// share link, link previews and purchase links.
func (router *Router) buildWishlists() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/", handlers.ListWishlists)
		r.Post("/", handlers.CreateWishlist)
		// Fetches third-party pages server-side: rate-limited per IP.
		r.With(limitByIP(20, time.Minute)).Post("/link-preview", handlers.PreviewWishlistLink)
		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", handlers.GetWishlist)
			r.Put("/", handlers.UpdateWishlist)
			r.Delete("/", handlers.DeleteWishlist)
			r.Post("/share/regenerate", handlers.RegenerateWishlistShareToken)
			r.Post("/sections", handlers.CreateWishlistSection)
			// Static routes registered before the param routes.
			r.Put("/sections/order", handlers.ReorderWishlistSections)
			r.Put("/sections/{sectionId}", handlers.UpdateWishlistSection)
			r.Delete("/sections/{sectionId}", handlers.DeleteWishlistSection)
			r.Post("/items", handlers.CreateWishlistItem)
			r.Put("/items/order", handlers.ReorderWishlistItems)
			r.Post("/items/from-purchase", handlers.AddWishlistItemFromPurchase)
			r.Put("/items/{itemId}", handlers.UpdateWishlistItem)
			r.Delete("/items/{itemId}", handlers.DeleteWishlistItem)
			r.Post("/items/{itemId}/purchase", handlers.PurchaseWishlistItem)
			r.Get("/images/{kind}/{refId}", handlers.GetWishlistImage)
			r.Post("/images/{kind}/{refId}", handlers.UploadWishlistImage)
			r.Delete("/images/{kind}/{refId}", handlers.DeleteWishlistImage)
		})
	}
}

// buildNotebooks contains the notebook CRUD plus its sections and entries.
func (router *Router) buildNotebooks() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/", handlers.ListNotebooks)
		r.Post("/", handlers.CreateNotebook)
		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", handlers.GetNotebook)
			r.Put("/", handlers.UpdateNotebook)
			r.Delete("/", handlers.DeleteNotebook)
			r.Get("/image", handlers.GetNotebookImage)
			r.Post("/image", handlers.UploadNotebookImage)
			r.Delete("/image", handlers.DeleteNotebookImage)
			r.Post("/sections", handlers.CreateNotebookSection)
			// Static route registered before the "/{sectionId}" param route.
			r.Put("/sections/order", handlers.ReorderNotebookSections)
			r.Put("/sections/{sectionId}", handlers.UpdateNotebookSection)
			r.Delete("/sections/{sectionId}", handlers.DeleteNotebookSection)
			r.Post("/entries", handlers.AddNotebookEntries)
			r.Patch("/entries/{entryId}", handlers.UpdateNotebookEntry)
			r.Post("/entries/{entryId}/split", handlers.SplitNotebookEntry)
			r.Delete("/entries/{entryId}", handlers.DeleteNotebookEntry)
		})
	}
}

// buildPurchases contains the CRUD, listing and stats routes for the
// authenticated user's purchases. All routes are scoped to the current user.
func (router *Router) buildPurchases() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/", handlers.ListPurchases)
		r.Post("/", handlers.CreatePurchase)
		// Static routes registered before the "/{id}" param route.
		r.Get("/export", handlers.ExportPurchases)
		r.Get("/export/columns", handlers.ListExportColumns)
		r.Post("/import", handlers.ImportPurchases)
		r.Get("/import/template", handlers.GetPurchaseImportTemplate)
		r.Route("/stats", func(r chi.Router) {
			r.Get("/", handlers.GetPurchaseStats)
			r.Get("/by-month", handlers.GetPurchaseStatsByMonth)
			r.Get("/by-broker", handlers.GetPurchaseStatsByBroker)
			r.Get("/by-brand", handlers.GetPurchaseStatsByBrand)
			r.Get("/by-platform", handlers.GetPurchaseStatsByPlatform)
			r.Get("/by-category", handlers.GetPurchaseStatsByCategory)
			r.Get("/by-cashback-status", handlers.GetPurchaseStatsByCashbackStatus)
			r.Get("/histogram", handlers.GetPurchaseStatsHistogram)
			r.Get("/analytics", handlers.GetPurchaseAnalytics)
			r.Route("/concentration", func(r chi.Router) {
				r.Get("/by-broker", handlers.GetPurchaseConcentrationByBroker)
				r.Get("/by-brand", handlers.GetPurchaseConcentrationByBrand)
				r.Get("/by-category", handlers.GetPurchaseConcentrationByCategory)
			})
		})
		r.Get("/{id}", handlers.GetPurchase)
		r.Patch("/{id}", handlers.PatchPurchase)
		r.Delete("/{id}", handlers.DeletePurchase)

		// Households this purchase is shared with (owner only).
		r.Get("/{id}/households", handlers.GetPurchaseHouseholds)
		// Notebooks this purchase (or one of its items) is filed in.
		r.Get("/{id}/notebooks", handlers.GetPurchaseNotebooks)
		r.Put("/{id}/households", handlers.SetPurchaseHouseholds)
		r.Route("/{id}/attachments", func(r chi.Router) {
			r.Get("/", handlers.ListAttachments)
			r.Post("/", handlers.UploadAttachment)
			r.Get("/{attachmentId}", handlers.DownloadAttachment)
			r.Patch("/{attachmentId}", handlers.PatchAttachment)
			r.Delete("/{attachmentId}", handlers.DeleteAttachment)
		})

		r.Route("/{id}/refunds", func(r chi.Router) {
			r.Get("/", handlers.ListRefunds)
			r.Post("/", handlers.AddRefund)
			r.Put("/{refundId}", handlers.UpdateRefund)
			r.Delete("/{refundId}", handlers.DeleteRefund)
		})

		r.Route("/{id}/resales", func(r chi.Router) {
			r.Get("/", handlers.ListResales)
			r.Post("/", handlers.AddResale)
			r.Put("/{resaleId}", handlers.UpdateResale)
			r.Delete("/{resaleId}", handlers.DeleteResale)
		})

		r.Route("/{id}/payments", func(r chi.Router) {
			r.Get("/", handlers.ListPurchasePayments)
			r.Post("/", handlers.AddPurchasePayment)
			r.Put("/{paymentId}", handlers.ReplacePurchasePayment)
			r.Patch("/{paymentId}", handlers.PatchPurchasePayment)
			r.Delete("/{paymentId}", handlers.DeletePurchasePayment)
		})

		r.Route("/{id}/reimbursements", func(r chi.Router) {
			r.Get("/", handlers.ListPurchaseReimbursements)
			r.Post("/", handlers.AddPurchaseReimbursement)
			r.Put("/{reimbursementId}", handlers.UpdatePurchaseReimbursement)
			r.Patch("/{reimbursementId}", handlers.PatchPurchaseReimbursement)
			r.Delete("/{reimbursementId}", handlers.DeletePurchaseReimbursement)
		})
	}
}

// buildReferences contains CRUD routes for the private, user-scoped references
// (categories, tags) used to annotate purchases.
func (router *Router) buildReferences() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/{kind}", handlers.ListReferences)
		r.Post("/{kind}", handlers.CreateReference)
		r.Put("/{kind}/{id}", handlers.UpdateReference)
		r.Delete("/{kind}/{id}", handlers.DeleteReference)
	}
}

// buildSharedReferences exposes the application-wide shared catalog (brands,
// platforms, brokers, payment methods) to any authenticated user: listing for
// autocomplete and find-or-create (crowd-source). Full CRUD lives under /admin.
func (router *Router) buildSharedReferences() func(r chi.Router) {
	return func(r chi.Router) {
		r.Get("/{kind}", handlers.ListSharedReferences)
		r.Post("/{kind}", handlers.ResolveSharedReference)
		// Logo: any authenticated user may provide one (once, if unlocked) and read it.
		r.Get("/{kind}/{id}/logo", handlers.GetSharedReferenceLogo)
		r.Post("/{kind}/{id}/logo", handlers.UploadSharedReferenceLogo)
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

		// Personal inbound address for forwarding invoices / order e-mails.
		r.Get("/inbox", handlers.GetInbox)
		r.Post("/inbox/rotate", handlers.RotateInbox)

		// Profile picture (avatar): single-image, a new upload replaces the previous.
		r.Route("/avatar", func(r chi.Router) {
			r.Get("/", handlers.DownloadAvatar)
			r.Post("/", handlers.UploadAvatar)
			r.Delete("/", handlers.DeleteAvatar)
		})

		// Change password (authenticated).
		r.Put("/password", handlers.ChangePassword)
		r.Put("/email", handlers.ChangeEmail)

		// Two-factor authentication (authenticator app + recovery codes).
		r.Route("/2fa", func(r chi.Router) {
			r.Get("/", handlers.GetTwoFactorStatus)
			r.Post("/setup", handlers.BeginTwoFactorSetup)
			r.Post("/setup/confirm", handlers.ConfirmTwoFactorSetup)
			r.Post("/disable", handlers.DisableTwoFactor)
			r.Post("/recovery-codes", handlers.RegenerateRecoveryCodes)
		})
		r.Route("/sessions", func(r chi.Router) {
			r.Get("/", handlers.GetUserSessions)
			r.Delete("/{jti}", handlers.RevokeUserSession)
		})
	}
}
