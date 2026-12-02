import { WishlistsDetail, WishlistsPublicItem, WishlistsPublicWishlist, WishlistsSection } from '@core/api';

/** Where the images of a rendered wishlist come from. */
export type WishlistImageSource =
  | { kind: 'owner'; wishlistId: string; version: number }
  | { kind: 'public'; token: string };

/** What the shared wishlist view renders, from a public or an owner wishlist. */
export interface WishlistViewModel {
  name: string;
  description: string;
  ownerName: string;
  themeColor: string;
  eventDate?: string;
  hasCover: boolean;
  ended: boolean;
  sections: WishlistsSection[];
  items: WishlistsPublicItem[];
  tags: string[];
}

export function fromPublic(w: WishlistsPublicWishlist): WishlistViewModel {
  return {
    name: w.name ?? '',
    description: w.description ?? '',
    ownerName: w.ownerName ?? '',
    themeColor: w.themeColor ?? '',
    eventDate: w.eventDate ?? undefined,
    hasCover: !!w.hasCover,
    ended: !!w.ended,
    sections: w.sections ?? [],
    items: w.items ?? [],
    tags: w.tags ?? [],
  };
}

/**
 * The owner's wishlist as a visitor would see it. Reservations are unknown in
 * surprise mode, so items show as available unless bought.
 */
export function fromDetail(d: WishlistsDetail, ownerName: string): WishlistViewModel {
  return {
    name: d.name ?? '',
    description: d.description ?? '',
    ownerName,
    themeColor: d.themeColor ?? '',
    eventDate: d.eventDate ?? undefined,
    hasCover: !!d.hasCover,
    ended: !!d.ended,
    sections: d.sections ?? [],
    items: (d.items ?? []).map((it) => {
      const reservedQty = (it.contributions ?? []).reduce((sum, c) => sum + (c.quantity ?? 0), 0);
      return {
        ...it,
        reservedQty,
        contributors: it.contributions?.length ?? 0,
        reservedBy: d.showReservations ? (it.contributions ?? []).map((c) => c.name ?? '').filter(Boolean) : [],
        full: !!it.purchasedAt || (!it.groupGift && reservedQty >= (it.quantity ?? 1)),
      };
    }),
    tags: d.tags ?? [],
  };
}

/** Days until the event (negative once passed), or null without a date. */
export function daysUntil(date: string | undefined | null): number | null {
  if (!date) {
    return null;
  }
  const [y, m, d] = date.slice(0, 10).split('-').map(Number);
  const event = Date.UTC(y, m - 1, d);
  const now = new Date();
  const today = Date.UTC(now.getFullYear(), now.getMonth(), now.getDate());
  return Math.round((event - today) / 86_400_000);
}

/** Items grouped by section (in section order), then the unsectioned ones. */
export function groupBySection<T extends { sectionId?: string }>(
  sections: WishlistsSection[],
  items: T[],
): { section: WishlistsSection | null; items: T[] }[] {
  const known = new Set(sections.map((s) => s.id));
  const groups: { section: WishlistsSection | null; items: T[] }[] = sections.map((s) => ({
    section: s,
    items: items.filter((it) => it.sectionId === s.id),
  }));
  const loose = items.filter((it) => !it.sectionId || !known.has(it.sectionId));
  if (loose.length || !sections.length) {
    groups.push({ section: null, items: loose });
  }
  return groups;
}
