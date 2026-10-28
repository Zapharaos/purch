import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Tag } from 'primeng/tag';

import {
  PurchasesSubscription,
  PurchasesSubscriptionCommitmentCurrency,
  SubscriptionsService,
} from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { StatCardsSkeletonComponent } from '@shared/components/stat-cards-skeleton/stat-cards-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';

@Component({
  selector: 'app-subscriptions-list',
  imports: [StatCardsSkeletonComponent, LocalDatePipe, RouterLink, TranslatePipe, MoneyPipe, ButtonModule, Tag],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subscriptions-list.component.html',
})
export class SubscriptionsListComponent implements OnInit {
  private readonly api = inject(SubscriptionsService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  protected readonly subscriptions = signal<PurchasesSubscription[]>([]);
  protected readonly commitment = signal<PurchasesSubscriptionCommitmentCurrency[]>([]);
  protected readonly loading = signal(true);

  ngOnInit(): void {
    this.reload();
  }

  /** i18n key for "every month" / "every 3 weeks" (one phrase per unit: French gender agreement). */
  protected intervalKey(unit: string | undefined, count: number | undefined): string {
    const u = unit && ['day', 'week', 'month', 'year'].includes(unit) ? unit : 'month';
    return `subscriptions.interval.${u}.${(count ?? 1) > 1 ? 'many' : 'one'}`;
  }

  private reload(): void {
    this.loading.set(true);
    this.api.listSubscriptions().subscribe({
      next: (subs) => {
        this.subscriptions.set(subs);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
    this.api.getSubscriptionCommitment().subscribe({
      next: (c) => this.commitment.set(c.byCurrency ?? []),
      error: () => {},
    });
  }

  protected edit(s: PurchasesSubscription): void {
    if (s.id) {
      void this.router.navigate(['/app/subscriptions', s.id, 'edit']);
    }
  }

  protected generate(s: PurchasesSubscription): void {
    if (!s.id) {
      return;
    }
    this.api.generateSubscription(s.id).subscribe({
      next: (res) => {
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('subscriptions.generated', { count: res.generated ?? 0 }),
        });
        this.reload();
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected remove(s: PurchasesSubscription): void {
    this.confirmation.confirm({
      header: this.translate.instant('subscriptions.deleteConfirmHeader'),
      message: this.translate.instant('subscriptions.deleteConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => {
        if (!s.id) {
          return;
        }
        this.api.deleteSubscription(s.id).subscribe({
          next: () => {
            this.toast('subscriptions.deleted');
            this.reload();
          },
          error: (err: ApiError) => this.error(err),
        });
      },
    });
  }

  private toast(key: string): void {
    this.messages.add({
      severity: 'success',
      summary: this.translate.instant('toast.success'),
      detail: this.translate.instant(key),
    });
  }
  private error(err: ApiError): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: apiErrorMessage(this.translate, err),
    });
  }
}
