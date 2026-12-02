import { PurchasesPurchaseItem, PurchasesPurchaseWithRelations } from '@core/api';

/**
 * A purchase created without articles keeps one implicit item named after it.
 * It carries no information of its own, so the UI hides it ("no articles").
 */
export function isImplicitItem(p: PurchasesPurchaseWithRelations, it: PurchasesPurchaseItem): boolean {
  return (
    (p.items?.length ?? 0) === 1 &&
    (!it.label || it.label === p.label) &&
    (it.quantity ?? 1) === 1 &&
    !it.link &&
    !it.brandId &&
    !it.note &&
    !it.status &&
    it.cashbackCents == null &&
    !it.cashbackStatus &&
    !it.deliveryDate &&
    !it.returnDeadline &&
    !it.warrantyUntil &&
    !it.expectedRefundAt &&
    !(p.adjustments ?? []).some((a) => a.itemId === it.id)
  );
}

/** The articles worth showing: none when the purchase only has its implicit item. */
export function visibleItems(p: PurchasesPurchaseWithRelations | null | undefined): PurchasesPurchaseItem[] {
  const items = p?.items ?? [];
  return items.length === 1 && isImplicitItem(p!, items[0]) ? [] : items;
}
