/**
 * Controlled vocabularies mirrored from the purch backend (single source of truth
 * is the Go enums / swagger). Used for selects, tags and label translation. i18n
 * keys live under `vocab.*` in the translation files. Mirrors flav-ui's `vocab.ts`.
 */

/** Purchase lifecycle status. */
export const PURCHASE_STATUSES = [
  'ordered',
  'paid',
  'received',
  'cashback_requested',
  'refunded',
  'closed',
  'cancelled',
  'disputed',
] as const;

/** Cashback lifecycle status. */
export const CASHBACK_STATUSES = ['none', 'expected', 'waiting', 'paid', 'rejected'] as const;

/**
 * Item adjustment types. shipping/tax add to the cost, discount/gift_card subtract;
 * a tax marked `taxIncluded` is informative only.
 */
export const ADJUSTMENT_TYPES = ['shipping', 'tax', 'discount', 'gift_card'] as const;

/** Private (per-user) reference kinds. */
export const PRIVATE_REFERENCE_KINDS = ['category', 'tag'] as const;

/** Shared (global catalogue) reference kinds, with logos. */
export const SHARED_REFERENCE_KINDS = ['brand', 'platform', 'broker', 'payment_method'] as const;

/** Recurrence units for subscriptions. */
export const INTERVAL_UNITS = ['day', 'week', 'month', 'year'] as const;

/** Sort fields accepted by the purchase list endpoint. */
export const PURCHASE_SORT_FIELDS = [
  'purchasedAt',
  'createdAt',
  'priceCents',
  'cashbackCents',
  'status',
] as const;

export type PurchaseStatus = (typeof PURCHASE_STATUSES)[number];
export type CashbackStatus = (typeof CASHBACK_STATUSES)[number];
export type AdjustmentType = (typeof ADJUSTMENT_TYPES)[number];
export type PrivateReferenceKind = (typeof PRIVATE_REFERENCE_KINDS)[number];
export type SharedReferenceKind = (typeof SHARED_REFERENCE_KINDS)[number];
export type IntervalUnit = (typeof INTERVAL_UNITS)[number];

/** PrimeNG Tag `severity` union. */
export type TagSeverity = 'success' | 'info' | 'warn' | 'danger' | 'secondary' | 'contrast';

/** PrimeNG Tag severity per purchase status. */
export const PURCHASE_STATUS_SEVERITY: Record<string, TagSeverity> = {
  ordered: 'secondary',
  paid: 'info',
  received: 'success',
  cashback_requested: 'warn',
  refunded: 'contrast',
  closed: 'secondary',
  cancelled: 'danger',
  disputed: 'danger',
};

/** PrimeNG Tag severity per cashback status. */
export const CASHBACK_STATUS_SEVERITY: Record<string, TagSeverity> = {
  none: 'secondary',
  expected: 'info',
  waiting: 'warn',
  paid: 'success',
  rejected: 'danger',
};
