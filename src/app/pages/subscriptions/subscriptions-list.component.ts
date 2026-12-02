import { PurchaseLogoComponent } from '@shared/components/purchase-logo/purchase-logo.component';
import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { SelectButton } from 'primeng/selectbutton';
import { Tag } from 'primeng/tag';

import {
  PurchasesSubscription,
  PurchasesSubscriptionCommitmentCurrency,
  SubscriptionsService,
} from '@core/api';
import { StatCardsSkeletonComponent } from '@shared/components/stat-cards-skeleton/stat-cards-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';
import { FxMoneyComponent } from '@shared/money/fx-money.component';

import {
  intervalKey,
  statusSeverity,
  SubscriptionActionsService,
  SubscriptionStatus,
  subscriptionStatus,
} from './subscription-actions.service';
import { SubscriptionSuggestionsComponent } from './subscription-suggestions.component';
import { SubscriptionsOverviewComponent } from './subscriptions-overview.component';

type SubscriptionTab = 'list' | 'overview' | 'suggestions';
type StatusFilter = SubscriptionStatus | 'all';
const STATUS_FILTERS: StatusFilter[] = ['active', 'paused', 'cancelled', 'all'];

@Component({
  selector: 'app-subscriptions-list',
  imports: [
    PurchaseLogoComponent,
    StatCardsSkeletonComponent,
    LocalDatePipe,
    RouterLink,
    FormsModule,
    TranslatePipe,
    MoneyPipe, FxMoneyComponent,
    ButtonModule,
    SelectButton,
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
  private readonly route = inject(ActivatedRoute);
  protected readonly actions = inject(SubscriptionActionsService);

  protected readonly subscriptions = signal<PurchasesSubscription[]>([]);
  protected readonly commitment = signal<PurchasesSubscriptionCommitmentCurrency[]>([]);
  protected readonly loading = signal(true);
  protected readonly tab = signal<SubscriptionTab>('list');
  protected readonly tabs: SubscriptionTab[] = ['list', 'overview', 'suggestions'];

  /** Status filter, kept in the `status` query param (default: active). */
  protected readonly statusFilter = toSignal(
    this.route.queryParamMap.pipe(map((q) => this.parseFilter(q.get('status')))),
    { initialValue: this.parseFilter(this.route.snapshot.queryParamMap.get('status')) },
  );
  protected readonly statusFilters = STATUS_FILTERS;
  protected readonly filtered = computed(() => {
    const f = this.statusFilter();
    return f === 'all' ? this.subscriptions() : this.subscriptions().filter((s) => subscriptionStatus(s) === f);
  });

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

  protected setFilter(f: StatusFilter | null): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { status: !f || f === 'active' ? null : f },
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }

  private parseFilter(v: string | null): StatusFilter {
    return STATUS_FILTERS.includes(v as StatusFilter) ? (v as StatusFilter) : 'active';
  }
}
