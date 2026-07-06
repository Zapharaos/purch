import { inject, Injectable, signal } from '@angular/core';
import { forkJoin, Observable, tap } from 'rxjs';

import {
  PurchasesReference,
  PurchasesSharedReference,
  ReferencesService,
} from '@core/api';
import { PrivateReferenceKind, SharedReferenceKind } from '@shared/vocab/vocab';

/**
 * Lazily loads and caches the user's reference lists (private categories/tags and
 * the shared brand/platform/broker/payment_method catalogues) so filters and forms
 * across the app share a single source of truth. Call {@link load} once (e.g. in a
 * page's `ngOnInit`) and read the signals; call {@link reload} after a mutation.
 */
@Injectable({ providedIn: 'root' })
export class ReferenceStore {
  private readonly api = inject(ReferencesService);

  readonly categories = signal<PurchasesReference[]>([]);
  readonly tags = signal<PurchasesReference[]>([]);
  readonly brands = signal<PurchasesSharedReference[]>([]);
  readonly platforms = signal<PurchasesSharedReference[]>([]);
  readonly brokers = signal<PurchasesSharedReference[]>([]);
  readonly paymentMethods = signal<PurchasesSharedReference[]>([]);

  private loaded = false;

  /** Load every reference list once. Subsequent calls are no-ops unless `force`. */
  load(force = false): void {
    if (this.loaded && !force) {
      return;
    }
    this.loaded = true;
    forkJoin({
      categories: this.api.listReferences('category'),
      tags: this.api.listReferences('tag'),
      brands: this.api.listSharedReferences('brand'),
      platforms: this.api.listSharedReferences('platform'),
      brokers: this.api.listSharedReferences('broker'),
      paymentMethods: this.api.listSharedReferences('payment_method'),
    }).subscribe({
      next: (r) => {
        this.categories.set(r.categories);
        this.tags.set(r.tags);
        this.brands.set(r.brands);
        this.platforms.set(r.platforms);
        this.brokers.set(r.brokers);
        this.paymentMethods.set(r.paymentMethods);
      },
      error: () => {},
    });
  }

  private privateSignal(kind: PrivateReferenceKind) {
    return kind === 'category' ? this.categories : this.tags;
  }

  private sharedSignal(kind: SharedReferenceKind) {
    switch (kind) {
      case 'brand':
        return this.brands;
      case 'platform':
        return this.platforms;
      case 'broker':
        return this.brokers;
      case 'payment_method':
        return this.paymentMethods;
    }
  }

  reloadPrivate(kind: PrivateReferenceKind): Observable<PurchasesReference[]> {
    return this.api.listReferences(kind).pipe(tap((refs) => this.privateSignal(kind).set(refs)));
  }

  reloadShared(kind: SharedReferenceKind): Observable<PurchasesSharedReference[]> {
    return this.api
      .listSharedReferences(kind)
      .pipe(tap((refs) => this.sharedSignal(kind).set(refs)));
  }
}
