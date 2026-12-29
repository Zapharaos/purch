import { NotebooksAmounts, NotebooksEntryDetail, NotebooksTotals } from '@core/api';

/** Default accent of a notebook without color. */
export const NOTEBOOK_DEFAULT_COLOR = '#10b981';

/** Status of a notebook entry: in the current build, or in the project history. */
export type EntryStatus = 'in_use' | 'replaced' | 'sold' | 'lost' | 'returned' | 'refunded';
export const ENTRY_STATUSES: readonly EntryStatus[] = ['in_use', 'replaced', 'sold', 'lost', 'returned', 'refunded'];

/** Badge classes per status. */
export const ENTRY_STATUS_TONE: Record<EntryStatus, string> = {
  in_use: 'bg-green-500/10 text-green-600 dark:text-green-400',
  replaced: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
  sold: 'bg-sky-500/10 text-sky-600 dark:text-sky-400',
  lost: 'bg-red-500/10 text-red-600 dark:text-red-400',
  returned: 'bg-violet-500/10 text-violet-600 dark:text-violet-400',
  refunded: 'bg-teal-500/10 text-teal-600 dark:text-teal-400',
};

/**
 * The amounts to headline for a set of entries: the base-currency total whenever
 * every entry has one (amounts are shown in the base currency everywhere, even
 * for a single foreign currency), else the single currency. Null when several
 * currencies cannot be summed (see `byCurrency`).
 */
export function headlineAmounts(t: NotebooksTotals | undefined | null): NotebooksAmounts | null {
  if (!t) {
    return null;
  }
  if (t.base && !t.baseMissing) {
    return t.base;
  }
  const byCurrency = t.byCurrency ?? [];
  return byCurrency.length === 1 ? byCurrency[0] : null;
}

/**
 * Sums entry amounts client-side (filtered views). Uses the base projection when
 * entries mix currencies and all have one; null when they cannot be summed.
 */
export function sumAmounts(all: NotebooksEntryDetail[]): NotebooksAmounts | null {
  // Entries out of the totals still count for a cashback kept after a full refund.
  const entries = all
    .map((e) => (excludedFromTotals(e) ? keptGainEntry(e) : e))
    .filter((e): e is NotebooksEntryDetail => e != null);
  if (!entries.length) {
    return null;
  }
  // Base-currency projection first (like the rest of the app); fall back to the
  // raw amounts only when some entry has no projection but all share a currency.
  let source: (NotebooksAmounts | undefined)[] = entries.map((e) => e.baseAmounts);
  if (source.some((a) => !a) || new Set(source.map((a) => a!.currency)).size !== 1) {
    if (new Set(entries.map((e) => e.amounts?.currency)).size !== 1) {
      return null;
    }
    source = entries.map((e) => e.amounts);
  }
  const out: NotebooksAmounts = {
    currency: source[0]?.currency,
    retailCents: 0,
    priceCents: 0,
    cashbackCents: 0,
    refundedCents: 0,
    resaleProceedsCents: 0,
    finalCostCents: 0,
    netCostCents: 0,
  };
  for (const a of source) {
    out.retailCents! += a?.retailCents ?? 0;
    out.priceCents! += a?.priceCents ?? 0;
    out.cashbackCents! += a?.cashbackCents ?? 0;
    out.refundedCents! += a?.refundedCents ?? 0;
    out.resaleProceedsCents! += a?.resaleProceedsCents ?? 0;
    out.finalCostCents! += a?.finalCostCents ?? 0;
    out.netCostCents! += a?.netCostCents ?? 0;
  }
  return out;
}

/**
 * Refunded / returned entries, refunded / cancelled purchases and entries refunded
 * in full cost nothing (as on the server).
 */
export function excludedFromTotals(e: NotebooksEntryDetail): boolean {
  const a = e.amounts;
  if ((a?.priceCents ?? 0) > 0 && (a?.refundedCents ?? 0) >= (a?.priceCents ?? 0)) {
    return true;
  }
  return e.status === 'refunded' || e.status === 'returned' || e.purchaseStatus === 'refunded' || e.purchaseStatus === 'cancelled';
}

/** Share of the budget already spent, 0–100+ (null without budget or spend). */
export function budgetPercent(budgetCents?: number, spentCents?: number): number | null {
  if (!budgetCents || spentCents == null) {
    return null;
  }
  return Math.round((spentCents / budgetCents) * 100);
}

/** What an excluded entry still earns: a negative final cost, as a cashback-only amount. */
function keptGain(a: NotebooksAmounts | undefined): NotebooksAmounts | undefined {
  const fc = a?.finalCostCents ?? 0;
  if (!a || fc >= 0) {
    return undefined;
  }
  return {
    currency: a.currency, retailCents: 0, priceCents: 0, cashbackCents: -fc, refundedCents: 0,
    resaleProceedsCents: 0, finalCostCents: fc, netCostCents: fc,
  };
}

function keptGainEntry(e: NotebooksEntryDetail): NotebooksEntryDetail | null {
  const amounts = keptGain(e.amounts);
  return amounts ? { ...e, amounts, baseAmounts: keptGain(e.baseAmounts) } : null;
}
