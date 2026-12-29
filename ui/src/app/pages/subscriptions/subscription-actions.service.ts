import { inject, Injectable } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { Observable, tap } from 'rxjs';

import { PurchasesSubscription, SubscriptionsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { formatPercent, localeForLang } from '@shared/money/money';

export type SubscriptionStatus = 'active' | 'paused' | 'cancelled';

/** Effective status, falling back to the legacy `active` flag for older payloads. */
export function subscriptionStatus(s: PurchasesSubscription | null | undefined): SubscriptionStatus {
  const st = s?.status;
  if (st === 'active' || st === 'paused' || st === 'cancelled') {
    return st;
  }
  return s?.active === false ? 'paused' : 'active';
}

export function statusSeverity(status: SubscriptionStatus): 'success' | 'warn' | 'secondary' {
  return status === 'active' ? 'success' : status === 'paused' ? 'warn' : 'secondary';
}

/** i18n key for "every month" / "every 3 weeks" (one phrase per unit: French gender agreement). */
export function intervalKey(unit: string | undefined, count: number | undefined): string {
  const u = unit && ['day', 'week', 'month', 'year'].includes(unit) ? unit : 'month';
  return `subscriptions.interval.${u}.${(count ?? 1) > 1 ? 'many' : 'one'}`;
}

/**
 * Lifecycle actions shared by the list and the detail page: every call shows a
 * toast (success or translated error) and returns the observable so the caller
 * can reload once it completes.
 */
@Injectable({ providedIn: 'root' })
export class SubscriptionActionsService {
  private readonly api = inject(SubscriptionsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  /** "+20 %" style signed percent, localized. */
  signedPercent(p: number | undefined | null): string {
    const lang = this.translate.currentLang ?? this.translate.getDefaultLang();
    const s = formatPercent(Math.abs(p ?? 0), localeForLang(lang));
    return (p ?? 0) > 0 ? `+${s}` : (p ?? 0) < 0 ? `−${s}` : s;
  }

  generate(id: string, done: () => void): void {
    this.api.generateSubscription(id).subscribe({
      next: (res) => {
        const n = res.generated ?? 0;
        if (n > 0) {
          this.ok('subscriptions.generatedNext', { count: n });
        } else {
          this.info('subscriptions.nothingToGenerate');
        }
        done();
      },
      error: (err: ApiError) => {
        if (err.status === 409) {
          this.messages.add({
            severity: 'warn',
            summary: this.translate.instant('toast.error'),
            detail: this.translate.instant('subscriptions.generateInactive'),
          });
        } else {
          this.error(err);
        }
      },
    });
  }

  catchUp(id: string, done: () => void): void {
    this.api.catchUpSubscription(id).subscribe({
      next: (res) => {
        const n = res.generated ?? 0;
        if (n > 0) {
          this.ok('subscriptions.caughtUp', { count: n });
        } else {
          this.info('subscriptions.nothingToGenerate');
        }
        done();
      },
      error: (err: ApiError) => {
        if (err.status === 409) {
          this.messages.add({
            severity: 'warn',
            summary: this.translate.instant('toast.error'),
            detail: this.translate.instant('subscriptions.generateInactive'),
          });
        } else {
          this.error(err);
        }
      },
    });
  }

  pause(id: string): Observable<PurchasesSubscription> {
    return this.api.pauseSubscription(id).pipe(tap({ next: () => this.ok('subscriptions.paused'), error: (e: ApiError) => this.error(e) }));
  }

  resume(id: string): Observable<PurchasesSubscription> {
    return this.api
      .resumeSubscription(id, {})
      .pipe(tap({ next: () => this.ok('subscriptions.resumed'), error: (e: ApiError) => this.error(e) }));
  }

  cancel(id: string, reason: string, date?: string): Observable<PurchasesSubscription> {
    return this.api
      .cancelSubscription(id, { reason, date })
      .pipe(tap({ next: () => this.ok('subscriptions.cancelled'), error: (e: ApiError) => this.error(e) }));
  }

  ok(key: string, params?: object): void {
    this.messages.add({
      severity: 'success',
      summary: this.translate.instant('toast.success'),
      detail: this.translate.instant(key, params),
    });
  }

  info(key: string): void {
    this.messages.add({ severity: 'info', summary: this.translate.instant(key) });
  }

  error(err: ApiError): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: apiErrorMessage(this.translate, err),
    });
  }
}
