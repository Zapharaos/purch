/**
 * Status groups used to deep-link into the filtered purchases list. They mirror
 * the backend groups (purchases.AwaitingDeliveryStatuses,
 * purchases.PendingCashbackStatuses): keep them in sync.
 */
export const AWAITING_DELIVERY_STATUSES = ['ordered', 'paid'] as const;
export const PENDING_CASHBACK_STATUSES = ['expected', 'waiting'] as const;

/** Query params of the purchases list for each dashboard shortcut. */
export const PURCHASE_LIST_LINKS = {
  awaitingDelivery: { status: AWAITING_DELIVERY_STATUSES.join(',') },
  pendingCashback: { cashbackStatus: PENDING_CASHBACK_STATUSES.join(',') },
  overdueRefunds: { refundOverdue: 'true' },
  returnsClosingSoon: { returnOpen: 'true', sort: 'returnDeadline:asc' },
  warrantiesExpiring: { warrantyActive: 'true', sort: 'warrantyUntil:asc' },
} as const;
