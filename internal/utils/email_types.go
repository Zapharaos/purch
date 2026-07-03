package utils

// Email category constants — high-level groupings used for the stats drill-down.
const (
	EmailCategoryClient     = "client"     // advisor→client automated triggers
	EmailCategoryBilling    = "billing"    // subscription lifecycle
	EmailCategoryAuth       = "auth"       // login / account security
	EmailCategoryPortal     = "portal"     // portal security alerts to advisor
	EmailCategoryDataRights = "datarights" // RGPD data rights requests + Art. 18 limitation
	EmailCategoryOps        = "ops"        // platform-level / batch emails (legal, secmon, contact, price changes)
	EmailCategoryMarketing  = "marketing"  // non-transactional advisor comms (newsletter, product tips) — opt-out-able
)

// AllEmailCategories lists every defined category in display order.
var AllEmailCategories = []string{
	EmailCategoryClient,
	EmailCategoryBilling,
	EmailCategoryAuth,
	EmailCategoryPortal,
	EmailCategoryDataRights,
	EmailCategoryOps,
	EmailCategoryMarketing,
}

// EmailTypeToCategory maps every email_type value to its category.
// Client trigger types use their raw string values to avoid importing the emails
// package (which would create a circular dependency through clients/statuses/utils).
var EmailTypeToCategory = map[string]string{
	// client — advisor↔client interactions + portal lifecycle
	"new_client":           EmailCategoryClient,
	"new_appointment":      EmailCategoryClient,
	"appointment_updated":  EmailCategoryClient,
	"new_document":         EmailCategoryClient,
	"portal_access":        EmailCategoryClient,
	"document_finalized":   EmailCategoryClient,
	EmailTypePortalExpired: EmailCategoryClient,
	// auth — advisor account security (login)
	EmailTypeOTP:           EmailCategoryAuth,
	EmailTypeAccountLocked: EmailCategoryAuth,
	EmailTypeNewIPLogin:    EmailCategoryAuth,
	// portal — client portal session security alerts
	EmailTypePortalGeoBlocked: EmailCategoryPortal,
	EmailTypePortalNewIP:      EmailCategoryPortal,
	// billing — individual subscription events per advisor
	EmailTypeBillingPaymentReceived:       EmailCategoryBilling,
	EmailTypeBillingPaymentFailed:         EmailCategoryBilling,
	EmailTypeBillingTrialEnding:           EmailCategoryBilling,
	EmailTypeBillingCancellation:          EmailCategoryBilling,
	EmailTypeBillingDowngradeScheduled:    EmailCategoryBilling,
	EmailTypeBillingReactivated:           EmailCategoryBilling,
	EmailTypeBillingPlanSuspended:         EmailCategoryBilling,
	EmailTypeBillingIntervalSwitched:      EmailCategoryBilling,
	EmailTypeBillingCancellationRequested: EmailCategoryBilling,
	EmailTypeBillingGracePeriodReminder:   EmailCategoryBilling,
	EmailTypeBillingAppTrialEnding:        EmailCategoryBilling,
	EmailTypeBillingTrialExpired:          EmailCategoryBilling,
	// datarights — RGPD Art. 15/17/18/20/21 + limitation (Art. 18)
	EmailTypeDataRightsRequestReceived: EmailCategoryDataRights,
	EmailTypeDataRightsResolved:        EmailCategoryDataRights,
	EmailTypeDataRightsAdvisorResolved: EmailCategoryDataRights,
	EmailTypeDataRightsAccessReady:     EmailCategoryDataRights,
	EmailTypeDataRightsAccessPortal:    EmailCategoryDataRights,
	EmailTypeLimitationApplied:         EmailCategoryDataRights,
	EmailTypeLimitationLifted:          EmailCategoryDataRights,
	// ops — platform-level/batch emails not triggered by a single user action
	EmailTypeBillingPriceChange:  EmailCategoryOps,
	EmailTypeLegalTermsUpdate:    EmailCategoryOps,
	EmailTypeDataRightsDPONotify: EmailCategoryOps,
	EmailTypeSecmonAdminAlert:    EmailCategoryOps,
	EmailTypeLeadsDailyRecap:     EmailCategoryOps,
	EmailTypeWaitlistConfirm:     EmailCategoryOps,
	EmailTypeWaitlistRelease:     EmailCategoryOps,
	// marketing — non-transactional advisor comms (opt-out-able, Art. 21)
	EmailTypeProductNews: EmailCategoryMarketing,
}

// refusableIncomingEmailTypes is the set of advisor-received email types the advisor
// may opt out of. Membership is the single source of truth for: the opt-out guard
// (users.IsIncomingEmailEnabled), the unsubscribe link (emails.UnsubscribeURLForUser)
// and the POST /unsubscribe/user guard.
//
// Every email Zensus sends an advisor today is transactional / security / legal
// (Art. 6(1)(b) or legal obligation) and is therefore NOT listed here — those are
// always delivered. Only genuinely optional communications belong in this set; add a
// type here when introducing one so it automatically respects the opt-out and carries
// an unsubscribe link, as required by the CNIL for non-transactional email.
var refusableIncomingEmailTypes = map[string]struct{}{
	EmailTypeProductNews: {},
}

// IsIncomingEmailRefusable reports whether an advisor may opt out of the given
// email type. False for every transactional/legal/security type.
func IsIncomingEmailRefusable(emailType string) bool {
	_, ok := refusableIncomingEmailTypes[emailType]
	return ok
}

// AllRefusableIncomingEmailTypes returns the refusable advisor email types, e.g. for
// rendering the advisor's notification-preferences page. Order is not guaranteed.
func AllRefusableIncomingEmailTypes() []string {
	types := make([]string, 0, len(refusableIncomingEmailTypes))
	for t := range refusableIncomingEmailTypes {
		types = append(types, t)
	}
	return types
}

// Email type constants for all system email categories tracked in email_logs.
// Defined in utils (rather than emails) so packages that cannot import emails
// due to circular dependencies (auth/otp, utils itself) can still reference them.
// Keep values stable — they are stored as-is in the email_logs.email_type column.
const (
	// Auth
	EmailTypeOTP           = "otp"
	EmailTypeAccountLocked = "account_locked"
	EmailTypeNewIPLogin    = "new_ip_login"

	// Portal security (advisor receives)
	EmailTypePortalGeoBlocked = "portal_geo_blocked"
	EmailTypePortalExpired    = "portal_expired"
	EmailTypePortalNewIP      = "portal_new_ip"

	// Billing (advisor receives)
	EmailTypeBillingPaymentReceived       = "billing_payment_received"
	EmailTypeBillingPaymentFailed         = "billing_payment_failed"
	EmailTypeBillingTrialEnding           = "billing_trial_ending"
	EmailTypeBillingCancellation          = "billing_cancellation"
	EmailTypeBillingDowngradeScheduled    = "billing_downgrade_scheduled"
	EmailTypeBillingReactivated           = "billing_reactivated"
	EmailTypeBillingPlanSuspended         = "billing_plan_suspended"
	EmailTypeBillingPriceChange           = "billing_price_change"
	EmailTypeBillingIntervalSwitched      = "billing_interval_switched"
	EmailTypeBillingCancellationRequested = "billing_cancellation_requested"
	EmailTypeBillingGracePeriodReminder   = "billing_grace_period_reminder"
	EmailTypeBillingAppTrialEnding        = "billing_app_trial_ending"
	EmailTypeBillingTrialExpired          = "billing_trial_expired"

	// Data rights
	EmailTypeDataRightsDPONotify       = "datarights_dpo_notify"
	EmailTypeDataRightsRequestReceived = "datarights_request_received"
	EmailTypeDataRightsResolved        = "datarights_resolved"
	EmailTypeDataRightsAdvisorResolved = "datarights_advisor_resolved"
	EmailTypeDataRightsAccessReady     = "datarights_access_ready"
	EmailTypeDataRightsAccessPortal    = "datarights_access_portal"

	// Legal
	EmailTypeLegalTermsUpdate = "legal_terms_update"

	// RGPD limitation (Art. 18)
	EmailTypeLimitationApplied = "limitation_applied"
	EmailTypeLimitationLifted  = "limitation_lifted"

	// Platform internal
	EmailTypeSecmonAdminAlert = "secmon_admin_alert"
	EmailTypeLeadsDailyRecap  = "leads_daily_recap"

	// Pre-launch growth (beta) — Zensus is the data controller
	EmailTypeWaitlistConfirm = "waitlist_confirm"
	EmailTypeWaitlistRelease = "waitlist_release"

	// Marketing (advisor receives) — non-transactional, opt-out-able (Art. 21).
	// Reserved for the upcoming product newsletter / tips; no mailer sends it yet,
	// but the opt-out machinery is fully wired so the future mailer just has to send
	// with this type via emails.SendAdvisorEmail.
	EmailTypeProductNews = "product_news"
)
