/**
 * Object form of the shared purchase-listing filters. The facade translates this
 * into the (many) positional query arguments of the generated client — the list,
 * stats and export endpoints all accept the same filter set. Mirrors flav-ui's
 * `recipe-query.ts`.
 */
export interface PurchaseQuery {
  q?: string;
  status?: string[];
  cashbackStatus?: string[];
  categoryIds?: string[];
  tagIds?: string[];
  /** Purchases filed (whole or by item) in any of these notebooks. */
  notebookIds?: string[];
  brandId?: string;
  platformId?: string;
  brokerId?: string;
  dateFrom?: string;
  dateTo?: string;
  minPrice?: number;
  maxPrice?: number;
  refunded?: boolean;
  /** List only: expected refund date passed and purchase not settled yet. */
  refundOverdue?: boolean;
  /** List only: after-sales deadline windows (YYYY-MM-DD, inclusive). */
  returnDeadlineFrom?: string;
  returnDeadlineTo?: string;
  warrantyUntilFrom?: string;
  warrantyUntilTo?: string;
  sortBy?: string;
  sortDir?: string;
  limit?: number;
  offset?: number;
}

const csv = (a?: string[]): string | undefined => (a && a.length ? a.join(',') : undefined);

/** The 14 filter arguments shared by the list, stats and export endpoints. */
function filterArgs(q: PurchaseQuery) {
  return [
    csv(q.status),
    csv(q.cashbackStatus),
    csv(q.categoryIds),
    csv(q.tagIds),
    csv(q.notebookIds),
    q.brandId,
    q.platformId,
    q.brokerId,
    q.dateFrom,
    q.dateTo,
    q.minPrice,
    q.maxPrice,
    q.refunded,
    q.q,
  ] as const;
}

/**
 * Full argument tuple for the list endpoint (filters + sort + pagination). The list
 * alone also takes `refundOverdue` and the after-sales deadline windows, right
 * after `refunded`.
 */
export function listArgs(q: PurchaseQuery) {
  const [status, cashbackStatus, categoryIds, tagIds, notebookIds, brandId, platformId, brokerId, dateFrom, dateTo, minPrice, maxPrice, refunded, search] =
    filterArgs(q);
  return [
    status,
    cashbackStatus,
    categoryIds,
    tagIds,
    notebookIds,
    brandId,
    platformId,
    brokerId,
    dateFrom,
    dateTo,
    minPrice,
    maxPrice,
    refunded,
    q.refundOverdue,
    q.returnDeadlineFrom,
    q.returnDeadlineTo,
    q.warrantyUntilFrom,
    q.warrantyUntilTo,
    search,
    q.sortBy,
    q.sortDir,
    q.limit,
    q.offset,
  ] as const;
}

/** Argument tuple for the stats endpoint (filters only). */
export function statsArgs(q: PurchaseQuery) {
  return filterArgs(q);
}

/**
 * Argument tuple for the breakdown & histogram endpoints (`stats/by-*`,
 * `stats/histogram`). They accept exactly the same filter set as the stats
 * endpoint (pagination & sort ignored), in the same order.
 */
export function breakdownArgs(q: PurchaseQuery) {
  return filterArgs(q);
}

/**
 * Argument tuple for the concentration endpoints (`stats/concentration/by-*`):
 * `topN` first, then the shared filters. `topN` adds to the filters, it does not
 * replace them.
 */
export function concentrationArgs(q: PurchaseQuery, topN?: number) {
  return [topN, ...filterArgs(q)] as const;
}

/**
 * Argument tuple for the export endpoint (format/mode/lang/sep, then filters +
 * sort; pagination is ignored server-side).
 */
export function exportArgs(
  q: PurchaseQuery,
  format: string,
  mode: string,
  lang?: string,
  sep?: string,
) {
  return [format, mode, lang, sep, ...filterArgs(q), q.sortBy, q.sortDir] as const;
}
