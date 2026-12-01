import { inject, Injectable, signal } from '@angular/core';
import { map, Observable, shareReplay } from 'rxjs';

import { PaymentsAccount, PaymentsService } from '@core/api';

/**
 * Caches the user's banks & cards (shared by the purchase detail page and the
 * references page). Call {@link load} once, {@link load}(true) after a mutation.
 */
@Injectable({ providedIn: 'root' })
export class PaymentAccountStore {
  private readonly api = inject(PaymentsService);
  readonly accounts = signal<PaymentsAccount[]>([]);
  private loaded = false;
  /** Object URLs of logos, keyed by `id@updatedAt` (one fetch per version). */
  private readonly logos = new Map<string, Observable<string>>();

  /** Object URL of an account's logo (fetched with auth, cached per version). */
  logoUrl(id: string, version: string | undefined): Observable<string> {
    const key = `${id}@${version ?? ''}`;
    let obs = this.logos.get(key);
    if (!obs) {
      obs = this.api.getPaymentAccountLogo(id).pipe(
        map((blob) => URL.createObjectURL(blob)),
        shareReplay(1),
      );
      this.logos.set(key, obs);
    }
    return obs;
  }

  /** The account whose logo represents `a`: itself, or its bank for a card without logo. */
  logoOwner(a: PaymentsAccount | undefined): PaymentsAccount | undefined {
    if (!a || a.hasLogo || !a.parentId) {
      return a;
    }
    const bank = this.accounts().find((b) => b.id === a.parentId);
    return bank?.hasLogo ? { ...bank, kind: a.kind } : a;
  }

  load(force = false): void {
    if (this.loaded && !force) {
      return;
    }
    this.loaded = true;
    this.api.listPaymentAccounts().subscribe({
      next: (list) => this.accounts.set(list ?? []),
      error: () => (this.loaded = false),
    });
  }
}

/** "Boursorama · Visa ••1234" style label for an account. */
export function accountLabel(a: PaymentsAccount | undefined, all: PaymentsAccount[]): string {
  if (!a) {
    return '';
  }
  const name = a.name ?? '';
  if (a.kind === 'bank') {
    return name;
  }
  const bank = a.parentId ? all.find((b) => b.id === a.parentId)?.name : '';
  const card = a.last4 ? `${name} ••${a.last4}` : name;
  return bank ? `${bank} · ${card}` : card;
}
