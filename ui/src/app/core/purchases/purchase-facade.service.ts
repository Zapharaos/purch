import { inject, Injectable } from '@angular/core';
import { HttpResponse } from '@angular/common/http';
import { Observable } from 'rxjs';

import {
  PurchasesAnalytics,
  PurchasesBreakdown,
  PurchasesConcentration,
  PurchasesListResult,
  PurchasesService,
  PurchasesStats,
} from '@core/api';

import {
  breakdownArgs,
  concentrationArgs,
  exportArgs,
  listArgs,
  PurchaseQuery,
  statsArgs,
} from './purchase-query';

export type ExportFormat = 'csv' | 'xlsx' | 'html';
export type ExportMode = 'purchases' | 'items';

const EXPORT_ACCEPT = {
  csv: 'text/csv',
  xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  html: 'text/html',
} as const;

/**
 * Thin facade converting the object-form {@link PurchaseQuery} into the positional
 * query arguments of the generated purchase endpoints (list, stats, export).
 * Mirrors flav-ui's `RecipeFacade`.
 */
@Injectable({ providedIn: 'root' })
export class PurchaseFacade {
  private readonly purchases = inject(PurchasesService);

  list(q: PurchaseQuery): Observable<PurchasesListResult> {
    return this.purchases.listPurchases(...listArgs(q));
  }

  stats(q: PurchaseQuery): Observable<PurchasesStats> {
    return this.purchases.getPurchaseStats(...statsArgs(q));
  }

  // ── Breakdowns & histogram (same filter set as stats) ──────────────────────
  statsByMonth(q: PurchaseQuery): Observable<PurchasesBreakdown> {
    return this.purchases.getPurchaseStatsByMonth(...breakdownArgs(q));
  }

  statsByBrand(q: PurchaseQuery): Observable<PurchasesBreakdown> {
    return this.purchases.getPurchaseStatsByBrand(...breakdownArgs(q));
  }

  statsByPlatform(q: PurchaseQuery): Observable<PurchasesBreakdown> {
    return this.purchases.getPurchaseStatsByPlatform(...breakdownArgs(q));
  }

  statsByCategory(q: PurchaseQuery): Observable<PurchasesBreakdown> {
    return this.purchases.getPurchaseStatsByCategory(...breakdownArgs(q));
  }

  statsByCashbackStatus(q: PurchaseQuery): Observable<PurchasesBreakdown> {
    return this.purchases.getPurchaseStatsByCashbackStatus(...breakdownArgs(q));
  }

  statsHistogram(q: PurchaseQuery): Observable<PurchasesBreakdown> {
    return this.purchases.getPurchaseStatsHistogram(...breakdownArgs(q));
  }

  /** Every analytics chart for one filter set, in a single request. */
  analytics(q: PurchaseQuery, topN?: number): Observable<PurchasesAnalytics> {
    // Same parameters as the concentration endpoints: topN, then the filters.
    return this.purchases.getPurchaseAnalytics(...concentrationArgs(q, topN));
  }

  // ── Concentration (Pareto): filters + topN ─────────────────────────────────
  concentrationByBrand(q: PurchaseQuery, topN?: number): Observable<PurchasesConcentration> {
    return this.purchases.getPurchaseConcentrationByBrand(...concentrationArgs(q, topN));
  }

  concentrationByBroker(q: PurchaseQuery, topN?: number): Observable<PurchasesConcentration> {
    return this.purchases.getPurchaseConcentrationByBroker(...concentrationArgs(q, topN));
  }

  concentrationByCategory(q: PurchaseQuery, topN?: number): Observable<PurchasesConcentration> {
    return this.purchases.getPurchaseConcentrationByCategory(...concentrationArgs(q, topN));
  }

  /**
   * Downloads the filtered set as a CSV/XLSX blob (full response so callers can
   * read the Content-Disposition filename).
   */
  export(
    q: PurchaseQuery,
    o: { format: ExportFormat; mode: ExportMode; lang?: string; sep?: string; columns?: string[] },
  ): Observable<HttpResponse<Blob>> {
    return this.purchases.exportPurchases(...exportArgs(q, o), 'response', false, {
      httpHeaderAccept: EXPORT_ACCEPT[o.format],
    });
  }
}
