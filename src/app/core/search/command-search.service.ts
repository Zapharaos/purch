import { inject, Injectable } from '@angular/core';
import { forkJoin, Observable, of } from 'rxjs';
import { catchError, map } from 'rxjs/operators';

import {
  PurchasesListResult,
  PurchasesService,
  PurchasesSubscription,
  SubscriptionsService,
} from '@core/api';

import { scoreText } from './command-match';

/** The kind of data entity a remote result points at (also its section header). */
export type RemoteKind = 'purchase' | 'subscription';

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
export const REMOTE_KIND_ORDER: readonly RemoteKind[] = ['purchase', 'subscription'];

/** i18n header key for each remote section. */
export const REMOTE_KIND_LABEL: Record<RemoteKind, string> = {
  purchase: 'cmd.remote.purchase',
  subscription: 'cmd.remote.subscription',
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

  search(query: string): Observable<RemoteResult[]> {
    const q = query.trim();
    if (q.length < MIN_QUERY) {
      return of([]);
    }
    // listPurchases takes 12 filter args before `q`; only `q` and `limit` matter here.
    const u = undefined;
    return forkJoin({
      purchases: this.purchases
        .listPurchases(u, u, u, u, u, u, u, u, u, u, u, u, q, u, u, LIMIT)
        .pipe(catchError(() => of<PurchasesListResult>({}))),
      subscriptions: this.subscriptions
        .listSubscriptions()
        .pipe(catchError(() => of<PurchasesSubscription[]>([]))),
    }).pipe(
      map(({ purchases, subscriptions }) => [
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
            route: `/app/subscriptions/${s.id}/edit`,
          }),
        ),
      ]),
    );
  }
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
