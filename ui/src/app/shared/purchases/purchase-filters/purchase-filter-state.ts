import { PurchaseQuery } from '@core/purchases';
import { toCalendarDate, today } from '@shared/utils/calendar-date';

/**
 * Editable state of the purchase filters shared by the purchases list and the
 * analytics page. Prices are in main units (as typed); dates are local dates.
 * The last four fields only exist on the list (see PurchaseFiltersComponent
 * `listExtras`).
 */
export interface PurchaseFilterState {
  search: string;
  status: string[];
  cashbackStatus: string[];
  categoryIds: string[];
  tagIds: string[];
  brandId: string | null;
  platformId: string | null;
  brokerId: string | null;
  dateFrom: Date | null;
  dateTo: Date | null;
  minPrice: number | null;
  maxPrice: number | null;
  refunded: boolean;
  kind: 'standard' | 'subscription' | null;
  paymentMethodIds: string[];
  paymentAccountIds: string[];
  paymentChannels: string[];
  currencies: string[];
  /** true: with, false: without, null: either. */
  hasDocument: boolean | null;
  hasResale: boolean | null;
  hasDebt: boolean | null;
  // List only.
  notebookIds: string[];
  refundOverdue: boolean;
  warrantyActive: boolean;
  returnOpen: boolean;
}

export function emptyFilterState(): PurchaseFilterState {
  return {
    search: '',
    status: [],
    cashbackStatus: [],
    categoryIds: [],
    tagIds: [],
    brandId: null,
    platformId: null,
    brokerId: null,
    dateFrom: null,
    dateTo: null,
    minPrice: null,
    maxPrice: null,
    refunded: false,
    kind: null,
    paymentMethodIds: [],
    paymentAccountIds: [],
    paymentChannels: [],
    currencies: [],
    hasDocument: null,
    hasResale: null,
    hasDebt: null,
    notebookIds: [],
    refundOverdue: false,
    warrantyActive: false,
    returnOpen: false,
  };
}

/** Number of filters set in the advanced drawer (for the Filters button badge). */
export function advancedFilterCount(s: PurchaseFilterState): number {
  return (
    s.categoryIds.length +
    s.tagIds.length +
    s.notebookIds.length +
    (s.brandId ? 1 : 0) +
    (s.platformId ? 1 : 0) +
    (s.brokerId ? 1 : 0) +
    (s.dateFrom ? 1 : 0) +
    (s.dateTo ? 1 : 0) +
    (s.minPrice != null ? 1 : 0) +
    (s.maxPrice != null ? 1 : 0) +
    (s.refunded ? 1 : 0) +
    s.paymentMethodIds.length +
    s.paymentAccountIds.length +
    s.paymentChannels.length +
    s.currencies.length +
    (s.hasDocument != null ? 1 : 0) +
    (s.hasResale != null ? 1 : 0) +
    (s.hasDebt != null ? 1 : 0) +
    (s.refundOverdue ? 1 : 0) +
    (s.warrantyActive ? 1 : 0) +
    (s.returnOpen ? 1 : 0)
  );
}

/** Local YYYY-MM-DD (the API expects a calendar date, not a UTC instant). */
function calendarDate(d: Date | null): string | undefined {
  return d ? toCalendarDate(d) : undefined;
}

const cents = (v: number | null) => (v != null ? Math.round(v * 100) : undefined);

/** The API query for a filter state (without sort or pagination). */
export function filterStateToQuery(s: PurchaseFilterState): PurchaseQuery {
  const now = toCalendarDate(today());
  return {
    q: s.search.trim() || undefined,
    status: s.status,
    cashbackStatus: s.cashbackStatus,
    categoryIds: s.categoryIds,
    tagIds: s.tagIds,
    notebookIds: s.notebookIds,
    brandId: s.brandId ?? undefined,
    platformId: s.platformId ?? undefined,
    brokerId: s.brokerId ?? undefined,
    dateFrom: calendarDate(s.dateFrom),
    dateTo: calendarDate(s.dateTo),
    minPrice: cents(s.minPrice),
    maxPrice: cents(s.maxPrice),
    refunded: s.refunded || undefined,
    kind: s.kind ?? undefined,
    paymentMethodIds: s.paymentMethodIds,
    paymentAccountIds: s.paymentAccountIds,
    paymentChannels: s.paymentChannels,
    currencies: s.currencies,
    hasDocument: s.hasDocument ?? undefined,
    hasResale: s.hasResale ?? undefined,
    hasDebt: s.hasDebt ?? undefined,
    refundOverdue: s.refundOverdue || undefined,
    warrantyUntilFrom: s.warrantyActive ? now : undefined,
    returnDeadlineFrom: s.returnOpen ? now : undefined,
  };
}
