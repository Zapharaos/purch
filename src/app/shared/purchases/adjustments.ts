import { PurchasesPurchaseAdjustment, PurchasesPurchaseItem } from '@core/api';

/** Minimal shape of an item for price maths (saved item or form row). */
export interface PriceItem {
  id?: string | null;
  quantity?: number | null;
  unitPriceCents?: number | null;
  retailUnitPriceCents?: number | null;
}

/** Minimal shape of an adjustment (saved or typed in the form). */
export interface PriceAdjustment {
  itemId?: string | null;
  type?: string;
  amountCents?: number | null;
  percent?: number | null;
  taxIncluded?: boolean;
}

export const itemSubtotal = (it: PriceItem): number => (it.quantity ?? 1) * (it.unitPriceCents ?? 0);

/**
 * Cents value of an adjustment: its fixed amount, or its percent of its base
 * (the targeted item's subtotal, or the items subtotal). Mirrors the backend.
 */
export function adjustmentCents(adj: PriceAdjustment, items: PriceItem[]): number {
  if (adj.amountCents != null) {
    return adj.amountCents;
  }
  if (adj.percent == null) {
    return 0;
  }
  const scope = adj.itemId ? items.filter((it) => it.id === adj.itemId) : items;
  const base = scope.reduce((n, it) => n + itemSubtotal(it), 0);
  return Math.round((base * adj.percent) / 100);
}

/** Effect of an adjustment on the price (shipping/tax add, discounts subtract). */
export function signedAdjustmentCents(adj: PriceAdjustment, items: PriceItem[]): number {
  const v = adjustmentCents(adj, items);
  switch (adj.type) {
    case 'shipping':
      return v;
    case 'tax':
      return adj.taxIncluded ? 0 : v;
    case 'discount':
    case 'gift_card':
      return -v;
  }
  return 0;
}

/**
 * Price and retail derived from the breakdown, as the backend computes them:
 * price = Σ(qty × unit) + shipping + added tax − discounts − gift cards;
 * retail = Σ(qty × retail unit).
 */
export function breakdownTotals(items: PriceItem[], adjustments: PriceAdjustment[]): { price: number; retail: number } {
  const subtotal = items.reduce((n, it) => n + itemSubtotal(it), 0);
  const retail = items.reduce((n, it) => n + (it.quantity ?? 1) * (it.retailUnitPriceCents ?? 0), 0);
  const adj = adjustments.reduce((n, a) => n + signedAdjustmentCents(a, items), 0);
  return { price: subtotal + adj, retail };
}

/** Total shipping of a purchase (purchase-level and per item). */
export function shippingCents(
  items: PurchasesPurchaseItem[],
  adjustments: PurchasesPurchaseAdjustment[],
  itemId?: string,
): number {
  return adjustments
    .filter((a) => a.type === 'shipping' && (itemId === undefined || a.itemId === itemId))
    .reduce((n, a) => n + adjustmentCents(a, items), 0);
}
