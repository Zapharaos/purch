import { PurchaseLogoComponent } from '@shared/components/purchase-logo/purchase-logo.component';
import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { Tag } from 'primeng/tag';

import {
  PurchasesSubscription,
  PurchasesSubscriptionCommitmentCurrency,
  SubscriptionsService,
} from '@core/api';
import { StatCardsSkeletonComponent } from '@shared/components/stat-cards-skeleton/stat-cards-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';

import {
  intervalKey,
  statusSeverity,
  SubscriptionActionsService,
  subscriptionStatus,
} from './subscription-actions.service';
import { SubscriptionSuggestionsComponent } from './subscription-suggestions.component';
import { SubscriptionsOverviewComponent } from './subscriptions-overview.component';

type SubscriptionTab = 'list' | 'overview' | 'suggestions';

@Component({
  selector: 'app-subscriptions-list',
  imports: [
    PurchaseLogoComponent,
    StatCardsSkeletonComponent,
    LocalDatePipe,
    RouterLink,
    TranslatePipe,
    MoneyPipe,
    ButtonModule,
    Tag,
    SubscriptionsOverviewComponent,
    SubscriptionSuggestionsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subscriptions-list.component.html',
})
export class SubscriptionsListComponent implements OnInit {
  private readonly api = inject(SubscriptionsService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  protected readonly actions = inject(SubscriptionActionsService);

  protected readonly subscriptions = signal<PurchasesSubscription[]>([]);
  protected readonly commitment = signal<PurchasesSubscriptionCommitmentCurrency[]>([]);
  protected readonly loading = signal(true);
  protected readonly tab = signal<SubscriptionTab>('list');
  protected readonly tabs: SubscriptionTab[] = ['list', 'overview', 'suggestions'];

  protected readonly status = subscriptionStatus;
  protected readonly severity = statusSeverity;
  protected readonly intervalKey = intervalKey;

  ngOnInit(): void {
    this.reload();
  }

  protected reload(): void {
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

  protected open(s: PurchasesSubscription): void {
    if (s.id) {
      void this.router.navigate(['/app/subscriptions', s.id]);
    }
  }
}
