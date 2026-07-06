import { inject, Injectable } from '@angular/core';
import { HttpResponse } from '@angular/common/http';
import { Observable } from 'rxjs';

import {
  PurchasesConcentration,
  PurchasesListResult,
  PurchasesService,
  PurchasesStats,
} from '@core/api';

import { exportArgs, listArgs, PurchaseQuery, statsArgs } from './purchase-query';

export type ExportFormat = 'csv' | 'xlsx';
export type ExportMode = 'purchases' | 'items';

const EXPORT_ACCEPT = {
  csv: 'text/csv',
  xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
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

  concentrationByBrand(topN?: number): Observable<PurchasesConcentration> {
    return this.purchases.getPurchaseConcentrationByBrand(topN);
  }

  concentrationByBroker(topN?: number): Observable<PurchasesConcentration> {
    return this.purchases.getPurchaseConcentrationByBroker(topN);
  }

  concentrationByCategory(topN?: number): Observable<PurchasesConcentration> {
    return this.purchases.getPurchaseConcentrationByCategory(topN);
  }

  /**
   * Downloads the filtered set as a CSV/XLSX blob (full response so callers can
   * read the Content-Disposition filename).
   */
  export(
    q: PurchaseQuery,
    format: ExportFormat,
    mode: ExportMode = 'purchases',
    lang?: string,
  ): Observable<HttpResponse<Blob>> {
    return this.purchases.exportPurchases(...exportArgs(q, format, mode, lang), 'response', false, {
      httpHeaderAccept: EXPORT_ACCEPT[format],
    });
  }
}
