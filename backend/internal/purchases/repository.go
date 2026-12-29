package purchases

//go:generate go tool mockgen -source=repository.go -destination=mocks/mock_repository.go -package=mocks

import (
	"sync"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
)

// Repository is the persistence contract for purchases and their references. All
// methods are scoped to a userID: a user can only ever read or mutate its own rows.
type Repository interface {
	// --- Purchases ---

	Create(userID uuid.UUID, input PurchaseInput) (uuid.UUID, error)
	Get(userID, id uuid.UUID) (PurchaseWithRelations, bool, error)
	List(userID uuid.UUID, filter ListFilter) ([]PurchaseWithRelations, int64, error)
	// ListForExport returns every purchase matching the filter, ignoring
	// pagination (limit/offset) and capped at MaxExportRows, together with an
	// id→name map resolving the single-valued references (brand, platform,
	// broker, category) so exporters can render human-readable labels. Tags and
	// payment methods are already resolved on each PurchaseWithRelations.
	ListForExport(userID uuid.UUID, filter ListFilter) ([]PurchaseWithRelations, map[uuid.UUID]string, error)
	Patch(userID, id uuid.UUID, patch PurchasePatch) error
	// Delete soft-deletes a purchase (sets deleted_at). Returns ErrNotFound if
	// the purchase does not exist, is already deleted, or belongs to another user.
	Delete(userID, id uuid.UUID) error
	Stats(userID uuid.UUID, filter ListFilter) (Stats, error)
	// Breakdown groups the filtered purchases along a single dimension (month,
	// broker, brand, platform, cashback status), returning per-currency totals per
	// bucket. Same filters as List/Stats apply.
	Breakdown(userID uuid.UUID, filter ListFilter, dim BreakdownDimension) (Breakdown, error)
	// AmountHistogram groups the filtered purchases into fixed price tiers (per
	// currency), giving the distribution profile of purchase amounts.
	AmountHistogram(userID uuid.UUID, filter ListFilter) (Breakdown, error)
	// Concentration returns a per-currency Pareto view (top-N + remainder) of spend
	// along a reference dimension (broker or brand).
	Concentration(userID uuid.UUID, filter ListFilter, dim BreakdownDimension, topN int) (Concentration, error)

	// --- Private references (categories, tags) ---

	CreateReference(userID uuid.UUID, ref Reference) (uuid.UUID, error)
	ListReferences(userID uuid.UUID, kind string) ([]Reference, error)
	UpdateReference(userID uuid.UUID, ref Reference) error
	DeleteReference(userID, id uuid.UUID) error
	// ResolveReference returns the id of the user's reference of the given kind and
	// name (case-insensitive), creating it if it does not exist yet. Used to accept
	// references by name (e.g. from the MCP tools).
	ResolveReference(userID uuid.UUID, kind, name string) (uuid.UUID, error)

	// --- Shared references (brands, platforms, brokers, payment methods) ---
	//
	// Application-wide catalog, not user-scoped. Any user may find-or-create via
	// ResolveSharedReference; full CRUD is admin-only.

	ListSharedReferences(kind string) ([]SharedReference, error)
	CreateSharedReference(ref SharedReference) (uuid.UUID, error)
	UpdateSharedReference(ref SharedReference) error
	DeleteSharedReference(id uuid.UUID) error
	// ResolveSharedReference returns the id of the shared reference of the given
	// kind and name (case-insensitive), creating it in the global catalog if it
	// does not exist yet.
	ResolveSharedReference(kind, name string) (uuid.UUID, error)

	// --- Shared references: admin observability & manipulation ---

	// GetSharedReference returns a single shared reference by id.
	GetSharedReference(id uuid.UUID) (SharedReference, bool, error)
	// SharedReferenceUsage counts the purchases and subscriptions referencing the
	// given shared reference (in any role).
	SharedReferenceUsage(id uuid.UUID) (SharedReferenceUsage, error)
	// ListSharedReferencesWithUsage lists a kind's shared references, each with its
	// usage counts (admin catalog view).
	ListSharedReferencesWithUsage(kind string) ([]SharedReferenceWithUsage, error)
	// MergeSharedReferences repoints every purchase/subscription reference from
	// sourceID onto targetID (both must share the same kind), then deletes the now
	// orphaned source. Used to deduplicate the crowd-sourced catalog.
	MergeSharedReferences(sourceID, targetID uuid.UUID) error

	// SetSharedReferenceLogo records the metadata of an uploaded logo.
	SetSharedReferenceLogo(id uuid.UUID, storageKey, mimeType string, sizeBytes int64) error
	// ClearSharedReferenceLogo blanks the logo columns and returns the previous
	// storage key so the caller can delete the underlying blob.
	ClearSharedReferenceLogo(id uuid.UUID) (string, error)
	// SetSharedReferenceLocked toggles the admin lock that freezes user mutations.
	SetSharedReferenceLocked(id uuid.UUID, locked bool) error

	// --- Attachments ---

	// CreateAttachment inserts attachment metadata, but only if the parent
	// purchase exists, is not deleted and belongs to att.UserID. Returns
	// ErrNotFound otherwise.
	CreateAttachment(att Attachment) error
	ListAttachments(userID, purchaseID uuid.UUID) ([]Attachment, error)
	GetAttachment(userID, id uuid.UUID) (Attachment, bool, error)
	// PatchAttachment changes the type / label of a document (ErrAttachmentNotFound).
	PatchAttachment(userID, id uuid.UUID, patch AttachmentPatch) (Attachment, error)
	// DeleteAttachment removes the metadata row and returns the deleted record so
	// the caller can delete the underlying blob. Returns ErrAttachmentNotFound if
	// no matching attachment exists.
	DeleteAttachment(userID, id uuid.UUID) (Attachment, error)

	// SetAttachmentText records the outcome of background text extraction
	// (extracted content + status). Not user-scoped: driven by the worker.
	SetAttachmentText(id uuid.UUID, text, status, errMsg string) error
	// ListPendingAttachments returns attachments still awaiting extraction, used
	// by the worker's startup backfill.
	ListPendingAttachments(limit uint64) ([]Attachment, error)

	// --- Refunds (per-purchase / per-item, possibly partial) ---

	// CreateRefund records a refund and refreshes the purchase's cached
	// refunded_cents. Returns ErrNotFound if the purchase is not owned by the
	// user, or ErrRefundItemInvalid if the item does not belong to the purchase.
	CreateRefund(refund PurchaseRefund) error
	// ListRefunds returns the refunds of a purchase owned by the user.
	ListRefunds(userID, purchaseID uuid.UUID) ([]PurchaseRefund, error)
	// DeleteRefund removes a refund (scoped to the user) and refreshes the cached
	// refunded_cents. Returns the affected purchase id, or ErrRefundNotFound.
	DeleteRefund(userID, refundID uuid.UUID) (uuid.UUID, error)
	// UpdateRefund replaces a refund's amount, date, item, quantity and note and
	// refreshes the cached refunded_cents. ErrRefundNotFound when the refund is
	// not the user's (or not on refund.PurchaseID), ErrRefundItemInvalid when the
	// item does not belong to the purchase.
	UpdateRefund(refund PurchaseRefund) error

	// --- Resales (per-purchase / per-item sale events) ---

	// CreateResale records a resale and refreshes the purchase's cached
	// resale_proceeds_cents (Σ amount − commission − fees). Returns ErrNotFound if
	// the purchase is not owned by the user, or ErrResaleItemInvalid if the item
	// does not belong to the purchase.
	CreateResale(resale PurchaseResale) error
	// ListResales returns the resales of a purchase owned by the user.
	ListResales(userID, purchaseID uuid.UUID) ([]PurchaseResale, error)
	// DeleteResale removes a resale (scoped to the user) and refreshes the cached
	// resale_proceeds_cents. Returns the affected purchase id, or ErrResaleNotFound.
	DeleteResale(userID, resaleID uuid.UUID) (uuid.UUID, error)
	// UpdateResale replaces a resale's amounts, date, buyer, note, quantity and
	// covered items and refreshes the cached resale_proceeds_cents.
	// ErrResaleNotFound / ErrResaleItemInvalid as for UpdateRefund.
	UpdateResale(resale PurchaseResale) error

	// --- Subscriptions (recurring purchase templates) ---

	CreateSubscription(userID uuid.UUID, in SubscriptionInput) (uuid.UUID, error)
	GetSubscription(userID, id uuid.UUID) (Subscription, bool, error)
	ListSubscriptions(userID uuid.UUID) ([]Subscription, error)
	UpcomingSubscriptions(userID uuid.UUID, from, to utils.Date, limit int) ([]Subscription, error)
	UpdateSubscription(userID, id uuid.UUID, in SubscriptionInput) error
	DeleteSubscription(userID, id uuid.UUID, deletePurchases bool) error
	// GenerateDueSubscriptions creates purchases for all due occurrences across all
	// users (called by the background job). Returns the number of purchases created.
	GenerateDueSubscriptions() (int, error)
	// GenerateSubscription generates the due occurrences of one subscription (manual
	// trigger). Returns the number of purchases created.
	GenerateSubscription(userID, id uuid.UUID) (int, error)
	// SubscriptionCommitment projects the user's active subscriptions into a
	// monthly recurring commitment, split by currency.
	SubscriptionCommitment(userID uuid.UUID) (SubscriptionCommitment, error)
	// GenerateNextSubscription generates the next occurrence now (even if in the
	// future). ErrSubscriptionInactive when the subscription is not active.
	GenerateNextSubscription(userID, id uuid.UUID) (GenerateResult, error)
	// Subscription versions (price/plan history). Create/Update/Delete recompute
	// the unlocked generated purchases when apply is set.
	ListSubscriptionVersions(userID, subID uuid.UUID) ([]SubscriptionVersion, error)
	CreateSubscriptionVersion(userID, subID uuid.UUID, in SubscriptionVersionInput) (SubscriptionVersion, error)
	UpdateSubscriptionVersion(userID, subID, versionID uuid.UUID, in SubscriptionVersionInput) (SubscriptionVersion, error)
	DeleteSubscriptionVersion(userID, subID, versionID uuid.UUID, apply bool) error
	PreviewSubscriptionVersion(userID, subID uuid.UUID, in SubscriptionVersionPreviewInput) (SubscriptionVersionPreview, error)
	// Lifecycle (zero date = today).
	PauseSubscription(userID, id uuid.UUID, date utils.Date) error
	ResumeSubscription(userID, id uuid.UUID, date utils.Date) error
	CancelSubscription(userID, id uuid.UUID, date utils.Date, reason string) error
	SubscriptionStats(userID, id uuid.UUID) (SubscriptionStats, error)
	SubscriptionOverview(userID uuid.UUID) (SubscriptionOverview, error)
	SubscriptionSuggestions(userID uuid.UUID) ([]SubscriptionSuggestion, error)
	ConvertSuggestion(userID uuid.UUID, in ConvertSuggestionInput) (uuid.UUID, error)

	// --- FX (multi-currency base projection) ---

	// ReprojectUser recomputes the frozen base-currency projection of every purchase
	// owned by the user (and each purchase's refunds/resales), against the user's
	// current base currency. Used after a base-currency change; best-effort per row.
	ReprojectUser(userID uuid.UUID) error
	// BackfillFX projects up to limit purchases that have never been projected
	// (base_currency IS NULL), converting each amount at the historical rate of its own
	// event date. Returns the number processed. Used by the startup backfill.
	BackfillFX(limit int) (int, error)
	// RefreshFXEstimates re-projects recent (or rate-missing) purchases whose base
	// price is still an estimate, so a future-dated occurrence estimated at today's
	// rate gets its own day's rate once published. Manual values are never touched.
	RefreshFXEstimates() (int, error)
}

var (
	_globalRepositoryMu sync.RWMutex
	_globalRepository   Repository
)

// R is used to access the global repository singleton
func R() Repository {
	_globalRepositoryMu.RLock()
	defer _globalRepositoryMu.RUnlock()

	repository := _globalRepository
	return repository
}

// ReplaceGlobals affect a new repository to the global repository singleton
func ReplaceGlobals(repository Repository) func() {
	_globalRepositoryMu.Lock()
	defer _globalRepositoryMu.Unlock()

	prev := _globalRepository
	_globalRepository = repository
	return func() { ReplaceGlobals(prev) }
}
