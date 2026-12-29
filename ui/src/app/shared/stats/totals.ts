import { PurchasesBaseStats, PurchasesCurrencyStats, PurchasesStats } from '@core/api';

/**
 * Base-currency totals reshaped as CurrencyStats: `count` is the number of
 * converted purchases (the ones the totals actually cover).
 */
export function baseAsCurrencyStats(base: PurchasesBaseStats): PurchasesCurrencyStats {
  const { convertedCount, missingCount: _missing, ...totals } = base;
  return { ...totals, count: convertedCount };
}

/**
 * The totals to show when one figure per stat is needed: the base-currency
 * projection when FX is available, otherwise the currency with the most spend.
 */
export function primaryTotals(stats: PurchasesStats | null | undefined): PurchasesCurrencyStats | null {
  if (!stats) {
    return null;
  }
  if (stats.base) {
    return baseAsCurrencyStats(stats.base);
  }
  const byCurrency = [...(stats.byCurrency ?? [])].sort((a, b) => (b.totalSpentCents ?? 0) - (a.totalSpentCents ?? 0));
  return byCurrency[0] ?? null;
}
