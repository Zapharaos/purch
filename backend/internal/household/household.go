// Package household manages households — sets of users who supervise their
// purchases together. It is a port of flav's family groups: a user may belong to
// several households (multi-membership) and appears at most once in each.
//
// Sharing is per purchase (purchase_household_shares). Members get read access to
// the purchases shared with a household they belong to; only the purchase owner
// edits it. A member's ShareNewPurchases flag auto-shares every purchase they
// create afterwards (database trigger, so every creation path is covered).
//
//go:generate go tool mockgen -source=household.go -destination=mocks/mock_repository.go -package=mocks
package household

import (
	"errors"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/utils/dbutils"
	"github.com/google/uuid"
)

// Member roles. The owner is the creator and cannot be demoted.
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
)

var (
	ErrNotFound                 = errors.New("household-not-found")
	ErrAlreadyMember            = errors.New("household-already-member")
	ErrNotMember                = errors.New("household-not-a-member")
	ErrForbidden                = errors.New("household-forbidden")
	ErrInvitationNotFound       = errors.New("household-invitation-not-found")
	ErrInvitationExpired        = errors.New("household-invitation-expired")
	ErrInvitationUsed           = errors.New("household-invitation-already-used")
	ErrInvitationAlreadyPending = errors.New("household-invitation-already-pending")
	ErrLastAdmin                = errors.New("household-last-admin-cannot-leave")
	ErrCannotRemoveSelf         = errors.New("household-cannot-remove-self-use-leave")
)

// IsPrivileged reports whether a role may manage members and invitations.
func IsPrivileged(role string) bool { return role == RoleOwner || role == RoleAdmin }

// Household is a named group of users sharing purchases.
type Household struct {
	ID   uuid.UUID `json:"id" db:"id"`
	Name string    `json:"name" db:"name"`
	dbutils.ModelTimes
}

// Member is a user belonging to a household.
type Member struct {
	ID                uuid.UUID  `json:"id" db:"id"`
	HouseholdID       uuid.UUID  `json:"householdId" db:"household_id"`
	UserID            uuid.UUID  `json:"userId" db:"user_id"`
	Role              string     `json:"role" db:"role"`
	ShareNewPurchases bool       `json:"shareNewPurchases" db:"share_new_purchases"`
	InvitedByID       *uuid.UUID `json:"invitedById,omitempty" db:"invited_by_id"`
	JoinedAt          time.Time  `json:"joinedAt" db:"joined_at"`

	// Resolved by JOIN at read time.
	UserEmail string `json:"userEmail" db:"user_email"`
	UserName  string `json:"userName" db:"user_name"`
}

// Invitation is a pending invite from an admin to a registered user.
type Invitation struct {
	ID            uuid.UUID  `json:"id" db:"id"`
	HouseholdID   uuid.UUID  `json:"householdId" db:"household_id"`
	InvitedByID   *uuid.UUID `json:"invitedById,omitempty" db:"invited_by_id"`
	InvitedUserID uuid.UUID  `json:"invitedUserId" db:"invited_user_id"`
	AcceptedAt    *time.Time `json:"acceptedAt,omitempty" db:"accepted_at"`
	DeclinedAt    *time.Time `json:"declinedAt,omitempty" db:"declined_at"`
	ExpiresAt     time.Time  `json:"expiresAt" db:"expires_at"`
	CreatedAt     time.Time  `json:"createdAt" db:"created_at"`

	// Resolved by JOIN at read time.
	InvitedUserEmail string `json:"invitedUserEmail" db:"invited_user_email"`
	InvitedUserName  string `json:"invitedUserName" db:"invited_user_name"`
	InvitedByName    string `json:"invitedByName" db:"invited_by_name"`
	HouseholdName    string `json:"householdName" db:"household_name"`
}

// Detail is a household with its members, pending invitations and the caller's role.
type Detail struct {
	Household
	MyRole             string       `json:"myRole"`
	Members            []Member     `json:"members"`
	PendingInvitations []Invitation `json:"pendingInvitations"`
}

// Ref names a household (embedded in purchase payloads).
type Ref struct {
	ID   uuid.UUID `json:"id" db:"id"`
	Name string    `json:"name" db:"name"`
}

// SharedPurchase is one row of a household's purchase feed.
type SharedPurchase struct {
	ID              uuid.UUID  `json:"id" db:"id"`
	OwnerID         uuid.UUID  `json:"ownerId" db:"owner_id"`
	OwnerName       string     `json:"ownerName" db:"owner_name"`
	Label           string     `json:"label" db:"label"`
	Status          string     `json:"status" db:"status"`
	Currency        string     `json:"currency" db:"currency"`
	PriceCents      int64      `json:"priceCents" db:"price_cents"`
	CashbackCents   int64      `json:"cashbackCents" db:"cashback_cents"`
	RefundedCents   int64      `json:"refundedCents" db:"refunded_cents"`
	PurchasedAt     utils.Date `json:"purchasedAt" db:"purchased_at" swaggertype:"string" format:"date"`
	ReturnDeadline  utils.Date `json:"returnDeadline" db:"return_deadline" swaggertype:"string" format:"date"`
	WarrantyUntil   utils.Date `json:"warrantyUntil" db:"warranty_until" swaggertype:"string" format:"date"`
	BrandName       string     `json:"brandName" db:"brand_name"`
	PlatformName    string     `json:"platformName" db:"platform_name"`
	CategoryName    string     `json:"categoryName" db:"category_name"`
	AttachmentCount int        `json:"attachmentCount" db:"attachment_count"`
}

// PurchaseFilter narrows a household's purchase feed.
type PurchaseFilter struct {
	Query   string
	OwnerID *uuid.UUID
	From    *time.Time
	To      *time.Time
	Limit   uint64
	Offset  uint64
}

// PurchasePage is a page of the household feed.
type PurchasePage struct {
	Items  []SharedPurchase `json:"items"`
	Total  int64            `json:"total"`
	Limit  uint64           `json:"limit"`
	Offset uint64           `json:"offset"`
}

// MemberTotal sums one member's shared purchases in one currency.
type MemberTotal struct {
	UserID        uuid.UUID `json:"userId" db:"user_id"`
	UserName      string    `json:"userName" db:"user_name"`
	Currency      string    `json:"currency" db:"currency"`
	Count         int64     `json:"count" db:"count"`
	PriceCents    int64     `json:"priceCents" db:"price_cents"`
	CashbackCents int64     `json:"cashbackCents" db:"cashback_cents"`
	RefundedCents int64     `json:"refundedCents" db:"refunded_cents"`
}

// Summary totals a household's shared purchases over a period, per member and currency.
type Summary struct {
	Members []MemberTotal `json:"members"`
}

// Repository is the persistence contract for households.
type Repository interface {
	// Create makes a household with creatorID as its owner.
	Create(creatorID uuid.UUID, name string) (uuid.UUID, error)
	// Rename renames the household (admin/owner only).
	Rename(householdID, actorID uuid.UUID, name string) error
	// Delete disbands the household (owner only). Shares, members and invitations cascade.
	Delete(householdID, actorID uuid.UUID) error

	// Role returns the caller's role in the household; found=false when not a member.
	Role(userID, householdID uuid.UUID) (string, bool, error)
	// ListMine returns the detail of every household the user belongs to.
	ListMine(userID uuid.UUID) ([]Detail, error)
	// Get returns one household the user belongs to; found=false otherwise.
	Get(userID, householdID uuid.UUID) (Detail, bool, error)
	// ListRefs names the households the user belongs to.
	ListRefs(userID uuid.UUID) ([]Ref, error)
	// ListMembers returns the members of a household.
	ListMembers(householdID uuid.UUID) ([]Member, error)
	// RemoveMember removes a member (admin/owner only, not self, never the owner);
	// the removed member's shares with the household are dropped.
	RemoveMember(householdID, actorID, targetID uuid.UUID) error
	// Leave removes the caller (dropping their shares). Returns ErrLastAdmin when the
	// caller is the last owner/admin and other members remain; deletes the household
	// when it becomes empty.
	Leave(householdID, userID uuid.UUID) error
	// SetRole promotes/demotes a member to admin or member (admin/owner only).
	SetRole(householdID, actorID, targetID uuid.UUID, role string) error
	// SetShareNewPurchases updates the caller's auto-share preference.
	SetShareNewPurchases(householdID, userID uuid.UUID, share bool) error

	// CreateInvitation invites a registered user. ErrInvitationAlreadyPending when a
	// live invitation exists; expired pending rows are purged first.
	CreateInvitation(householdID, inviterID, invitedUserID uuid.UUID, expiresAt time.Time) (uuid.UUID, error)
	// GetInvitation returns an invitation with resolved display fields.
	GetInvitation(id uuid.UUID) (Invitation, bool, error)
	// ListMyInvitations lists the live invitations addressed to the user.
	ListMyInvitations(userID uuid.UUID) ([]Invitation, error)
	// AcceptInvitation joins the household (caller must be the invitee).
	AcceptInvitation(invitationID, userID uuid.UUID) (uuid.UUID, error)
	// DeclineInvitation declines it (caller must be the invitee).
	DeclineInvitation(invitationID, userID uuid.UUID) error
	// CancelInvitation deletes a pending invitation (admin/owner only).
	CancelInvitation(householdID, actorID, invitationID uuid.UUID) error

	// PurchaseHouseholds names the households a purchase owned by ownerID is shared with.
	PurchaseHouseholds(ownerID, purchaseID uuid.UUID) ([]Ref, error)
	// SetPurchaseHouseholds replaces the households a purchase is shared with. Only
	// households the owner belongs to are accepted (ErrNotMember otherwise).
	SetPurchaseHouseholds(ownerID, purchaseID uuid.UUID, householdIDs []uuid.UUID) error
	// SharedPurchaseOwner returns the owner of a purchase shared with a household the
	// viewer belongs to; found=false when the viewer has no access through it.
	SharedPurchaseOwner(viewerID, householdID, purchaseID uuid.UUID) (uuid.UUID, bool, error)
	// SharedPurchase returns one row of the household feed; found=false when the
	// purchase is not (or no longer) shared with the household.
	SharedPurchase(householdID, purchaseID uuid.UUID) (SharedPurchase, bool, error)
	// ListPurchases pages the purchases shared with the household.
	ListPurchases(householdID uuid.UUID, filter PurchaseFilter) (PurchasePage, error)
	// Summary totals the shared purchases per member and currency over a period.
	Summary(householdID uuid.UUID, from, to *time.Time) (Summary, error)
}

var (
	_globalRepositoryMu sync.RWMutex
	_globalRepository   Repository
)

// R accesses the global repository singleton.
func R() Repository {
	_globalRepositoryMu.RLock()
	defer _globalRepositoryMu.RUnlock()
	return _globalRepository
}

// ReplaceGlobals sets the global repository singleton and returns a restore func.
func ReplaceGlobals(repository Repository) func() {
	_globalRepositoryMu.Lock()
	defer _globalRepositoryMu.Unlock()
	prev := _globalRepository
	_globalRepository = repository
	return func() { ReplaceGlobals(prev) }
}
