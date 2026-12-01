// Package notifications is a small, self-contained domain for user-facing in-app
// notifications (reminders about purchases, subscriptions and account security).
// It is intentionally decoupled from auth events (a security/audit log) and never
// sends emails — delivery is in-app only, read via the HTTP API.
//
//go:generate go tool mockgen -source=notification.go -destination=mocks/mock_repository.go -package=mocks
package notifications

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Notification types. Every type is produced by the reminders job (see
// GenerateReminders), which is idempotent thanks to a per-user dedupe key.
const (
	// TypeRefundOverdue: a purchase's expected refund date has passed while the
	// purchase is still not refunded, closed or cancelled.
	TypeRefundOverdue = "refund_overdue"
	// TypeCashbackPending: a cashback has been expected or waiting for longer than
	// the configured number of days since the purchase.
	TypeCashbackPending = "cashback_pending"
	// TypeSubscriptionUpcoming: an active subscription will generate its next
	// purchase within its own remindDaysBefore (0 disables it).
	TypeSubscriptionUpcoming = "subscription_upcoming"
	// TypeSubscriptionTrialEnding: an active subscription's trial ends within its
	// remindDaysBefore window (paid occurrences start afterwards).
	TypeSubscriptionTrialEnding = "subscription_trial_ending"
	// TypeSubscriptionGenerated: a subscription has just generated a purchase.
	TypeSubscriptionGenerated = "subscription_generated"
	// TypeLoginSuspicious: the user's account was signed into from an unusual country.
	TypeLoginSuspicious = "login_suspicious"
	// TypeReturnDeadline: the last day to return a purchase is coming up.
	TypeReturnDeadline = "return_deadline"
	// TypeWarrantyExpiring: a purchase's warranty ends soon.
	TypeWarrantyExpiring = "warranty_expiring"
	// TypeDraftReady: a document received by e-mail has been read and waits for review.
	TypeDraftReady = "draft_ready"
	// TypeHouseholdInvited: the user was invited to join a household (event, not a
	// reminder: emitted directly by the invitation handler).
	TypeHouseholdInvited = "household_invited"
	// TypeHouseholdJoined: someone accepted an invitation to one of the user's households.
	TypeHouseholdJoined = "household_joined"
)

// ErrNotFound is returned when a notification does not exist or is not owned by the
// acting user.
var ErrNotFound = errors.New("notification-not-found")

// Notification is a single in-app notification addressed to a recipient (UserID).
// Data carries type-specific values used to render the message (dates, amounts,
// country…); PurchaseLabel / SubscriptionLabel are resolved by joins at read time.
type Notification struct {
	ID             uuid.UUID       `json:"id" db:"id"`
	UserID         uuid.UUID       `json:"userId" db:"user_id"`
	Type           string          `json:"type" db:"type"`
	PurchaseID     *uuid.UUID      `json:"purchaseId,omitempty" db:"purchase_id"`
	SubscriptionID *uuid.UUID      `json:"subscriptionId,omitempty" db:"subscription_id"`
	Data           json.RawMessage `json:"data" db:"data" swaggertype:"object"`
	ReadAt         *time.Time      `json:"readAt,omitempty" db:"read_at"`
	CreatedAt      time.Time       `json:"createdAt" db:"created_at"`

	// Resolved at read time (joins); empty when the referenced row is absent.
	PurchaseLabel     string `json:"purchaseLabel,omitempty" db:"purchase_label"`
	SubscriptionLabel string `json:"subscriptionLabel,omitempty" db:"subscription_label"`
}

// ListResult is a page of notifications together with the total and unread counts, so
// a client can render both the list and an unread badge from one response.
type ListResult struct {
	Items  []Notification `json:"items"`
	Total  int64          `json:"total"`
	Unread int64          `json:"unread"`
	Limit  uint64         `json:"limit"`
	Offset uint64         `json:"offset"`
}

// ReminderSettings tunes the reminders job (see the notifications section of the
// configuration).
type ReminderSettings struct {
	// Today is the current calendar day in the configured timezone.
	Today time.Time
	// CashbackPendingDays: a cashback still expected/waiting this many days after
	// the purchase triggers a reminder.
	CashbackPendingDays int
	// SubscriptionUpcomingDays: an active subscription whose next occurrence falls
	// within this many days triggers a reminder.
	SubscriptionUpcomingDays int
	// ReturnDeadlineDays: a purchase whose return deadline falls within this many
	// days (and that is not settled) triggers a reminder.
	ReturnDeadlineDays int
	// WarrantyExpiringDays: a purchase whose warranty ends within this many days
	// triggers a reminder.
	WarrantyExpiringDays int
	// LookbackDays bounds how far back "event" notifications (generated purchases,
	// suspicious logins) are picked up, so enabling the feature does not flood an
	// inbox with history.
	LookbackDays int
	// RetentionDays: read notifications older than this are purged (0 disables).
	RetentionDays int
}

// Repository is the persistence contract for notifications. Every user-facing method
// is scoped to the recipient (userID): a user only ever reads or mutates their own
// notifications.
type Repository interface {
	// List returns a page of the user's notifications (newest first) with the total
	// and unread counts. When onlyUnread is true, only unread items are returned (the
	// counts still describe the full inbox).
	List(userID uuid.UUID, onlyUnread bool, limit, offset uint64) (ListResult, error)
	// CountUnread returns the number of unread notifications for the user.
	CountUnread(userID uuid.UUID) (int64, error)
	// MarkRead marks one notification read. Returns ErrNotFound if it does not exist
	// or belongs to another user.
	MarkRead(userID, id uuid.UUID) error
	// MarkAllRead marks every unread notification of the user read (no-op if none).
	MarkAllRead(userID uuid.UUID) error
	// Delete removes a notification. Returns ErrNotFound if absent or not owned.
	Delete(userID, id uuid.UUID) error

	// GenerateReminders creates the reminder notifications that are due for every
	// user and returns how many were created. Idempotent: a reminder already
	// emitted (same dedupe key) is never duplicated, even after being read/deleted.
	GenerateReminders(settings ReminderSettings) (int64, error)
	// PurgeRead deletes read notifications older than the given number of days.
	PurgeRead(olderThanDays int) (int64, error)
	// Create emits one event notification. dedupeKey makes it idempotent (a second
	// call with the same key for the same user is a no-op).
	Create(userID uuid.UUID, ntype string, data any, dedupeKey string) error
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
