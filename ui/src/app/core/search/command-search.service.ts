import { inject, Injectable } from '@angular/core';
import { forkJoin, Observable, of } from 'rxjs';
import { catchError, map } from 'rxjs/operators';

import {
  NotebooksService,
  NotebooksSummary,
  PaymentsReimbursement,
  PaymentsService,
  PurchasesListResult,
  PurchasesService,
  PurchasesSubscription,
  SubscriptionsService,
  WishlistsService,
  WishlistsWishlist,
} from '@core/api';
import { listArgs } from '@core/purchases';

import { scoreText } from './command-match';

/** The kind of data entity a remote result points at (also its section header). */
export type RemoteKind = 'purchase' | 'subscription' | 'notebook' | 'wishlist' | 'debt';

/** A single data-entity match, shaped for the palette (label + where to go). */
export interface RemoteResult {
  /** Unique across sources, e.g. `purchase:<uuid>` (used as track/dedupe key). */
  id: string;
  kind: RemoteKind;
  icon: string;
  label: string;
  /** Secondary line (e.g. the order number). */
  subtitle?: string;
  route: string;
}

/** Display order of the remote sections, under the static command groups. */
export const REMOTE_KIND_ORDER: readonly RemoteKind[] = [
  'purchase',
  'subscription',
  'notebook',
  'wishlist',
  'debt',
];

/** i18n header key for each remote section. */
export const REMOTE_KIND_LABEL: Record<RemoteKind, string> = {
  purchase: 'cmd.remote.purchase',
  subscription: 'cmd.remote.subscription',
  notebook: 'cmd.remote.notebook',
  wishlist: 'cmd.remote.wishlist',
  debt: 'cmd.remote.debt',
};

/** Per-source cap so the palette stays scannable. */
const LIMIT = 6;
/** Below this length a query is too broad to hit the backend. */
const MIN_QUERY = 2;

/**
 * Fetches data-entity matches for the command palette by reusing the existing
 * list endpoints. Purchases support server-side `q`; subscriptions have no `q`,
 * so they're listed once and label-filtered client-side (they're few).
 *
 * Each source degrades independently — one failing call never sinks the others.
 * Mirrors flav-ui's `CommandSearchService`.
 */
@Injectable({ providedIn: 'root' })
export class CommandSearchService {
  private readonly purchases = inject(PurchasesService);
  private readonly subscriptions = inject(SubscriptionsService);
  private readonly notebooks = inject(NotebooksService);
  private readonly wishlists = inject(WishlistsService);
  private readonly payments = inject(PaymentsService);

  search(query: string): Observable<RemoteResult[]> {
    const q = query.trim();
    if (q.length < MIN_QUERY) {
      return of([]);
    }
    return forkJoin({
      purchases: this.purchases
        .listPurchases(...listArgs({ q, limit: LIMIT }))
        .pipe(catchError(() => of<PurchasesListResult>({}))),
      subscriptions: this.subscriptions
        .listSubscriptions()
        .pipe(catchError(() => of<PurchasesSubscription[]>([]))),
      notebooks: this.notebooks
        .listNotebooks()
        .pipe(catchError(() => of<NotebooksSummary[]>([]))),
      wishlists: this.wishlists
        .listWishlists()
        .pipe(catchError(() => of<WishlistsWishlist[]>([]))),
      debts: this.payments
        .listPendingReimbursements()
        .pipe(catchError(() => of<PaymentsReimbursement[]>([]))),
    }).pipe(
      map(({ purchases, subscriptions, notebooks, wishlists, debts }) => [
        ...(purchases.items ?? []).map(
          (p): RemoteResult => ({
            id: `purchase:${p.id}`,
            kind: 'purchase',
            icon: 'pi pi-shopping-bag',
            label: p.label || p.orderNumber || '—',
            subtitle: p.label ? p.orderNumber : undefined,
            route: `/app/purchases/${p.id}`,
          }),
        ),
        ...topByLabel(subscriptions, q).map(
          (s): RemoteResult => ({
            id: `subscription:${s.id}`,
            kind: 'subscription',
            icon: 'pi pi-sync',
            label: s.label || '—',
            route: `/app/subscriptions/${s.id}`,
          }),
        ),
        ...topBy(notebooks, q, (n) => `${n.name ?? ''} ${n.description ?? ''}`).map(
          (n): RemoteResult => ({
            id: `notebook:${n.id}`,
            kind: 'notebook',
            icon: 'pi pi-book',
            label: n.name || '—',
            subtitle: n.description || undefined,
            route: `/app/notebooks/${n.id}`,
          }),
        ),
        ...topBy(wishlists, q, (w) => `${w.name ?? ''} ${w.description ?? ''}`).map(
          (w): RemoteResult => ({
            id: `wishlist:${w.id}`,
            kind: 'wishlist',
            icon: 'pi pi-heart',
            label: w.name || '—',
            subtitle: w.description || undefined,
            route: `/app/wishlists/${w.id}`,
          }),
        ),
        ...debtResults(debts, q),
      ]),
    );
  }
}

/** One result per matching debtor (plus matching purchase labels), opening the filtered debts page. */
function debtResults(rows: PaymentsReimbursement[], query: string): RemoteResult[] {
  const byDebtor = new Map<string, { debtor: string; count: number; score: number }>();
  for (const r of rows) {
    const debtor = (r.debtor ?? '').trim();
    if (!debtor) {
      continue;
    }
    const score = scoreText(query, `${debtor} ${r.purchaseLabel ?? ''}`);
    if (!score) {
      continue;
    }
    const key = debtor.toLowerCase();
    const cur = byDebtor.get(key) ?? { debtor, count: 0, score: 0 };
    cur.count++;
    cur.score = Math.max(cur.score, score);
    byDebtor.set(key, cur);
  }
  return [...byDebtor.values()]
    .sort((a, b) => b.score - a.score)
    .slice(0, LIMIT)
    .map((d) => ({
      id: `debt:${d.debtor.toLowerCase()}`,
      kind: 'debt' as const,
      icon: 'pi pi-wallet',
      label: d.debtor,
      subtitle: `× ${d.count}`,
      route: `/app/debts?q=${encodeURIComponent(d.debtor)}`,
    }));
}

/** Rank items by a computed haystack and keep the best few. */
function topBy<T>(items: T[], query: string, text: (item: T) => string, limit = LIMIT): T[] {
  return items
    .map((item) => ({ item, score: scoreText(query, text(item)) }))
    .filter((x) => x.score > 0)
    .sort((a, b) => b.score - a.score)
    .slice(0, limit)
    .map((x) => x.item);
}

/** Rank label-bearing items against the query and keep the best few. */
function topByLabel<T extends { label?: string }>(items: T[], query: string, limit = LIMIT): T[] {
  return items
    .map((item) => ({ item, score: scoreText(query, item.label ?? '') }))
    .filter((x) => x.score > 0)
    .sort((a, b) => b.score - a.score)
    .slice(0, limit)
    .map((x) => x.item);
}
