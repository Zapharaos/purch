import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { DateFormatService } from '@core/i18n/date-format.service';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { Tag } from 'primeng/tag';
import { forkJoin, of } from 'rxjs';
import { catchError } from 'rxjs/operators';

import {
  DashboardService,
  HandlersDashboardResponse,
  NotificationsNotification,
  NotificationsService,
  PurchasesCurrencyStats,
  PurchasesPurchaseWithRelations,
  PurchasesStats,
} from '@core/api';
import { AuthService } from '@core/auth';
import { LanguageService } from '@core/i18n/language.service';
import { NotificationBadgeService } from '@core/notifications';
import { notificationView } from '@pages/notifications/notification-view';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { StatCardsSkeletonComponent } from '@shared/components/stat-cards-skeleton/stat-cards-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { formatPercent, localeForLang } from '@shared/money/money';
import { MoneyPipe } from '@shared/money/money.pipe';
import { VocabService } from '@shared/vocab/vocab.service';

type Totals = Pick<PurchasesCurrencyStats, 'count' | 'totalSpentCents' | 'totalCashbackCents' | 'currency'>;

/** One "needs attention" group on the dashboard. */
interface ActionGroup {
  key: 'overdueRefunds' | 'returnsClosingSoon' | 'warrantiesExpiring' | 'awaitingDelivery' | 'pendingCashback';
  icon: string;
  tone: string;
  items: PurchasesPurchaseWithRelations[];
  total: number;
  /** Query params of the matching filtered purchases list. */
  queryParams: Record<string, string | undefined>;
}

/**
 * Home screen: this month's spend vs last month, pending cashback, purchases that
 * need attention (overdue refunds, awaiting delivery, oldest pending cashbacks),
 * unread reminders, upcoming subscriptions and recent purchases — one API call
 * (GET /user/dashboard) plus the latest unread notifications.
 */
@Component({
  selector: 'app-dashboard',
  imports: [
    RouterLink,
    TranslatePipe,
    ButtonModule,
    Tag,
    ListSkeletonComponent,
    StatCardsSkeletonComponent,
    LocalDatePipe,
    MoneyPipe,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './dashboard.component.html',
})
export class DashboardComponent implements OnInit {
  private readonly dateFormatSvc = inject(DateFormatService);
  private readonly dashboardApi = inject(DashboardService);
  private readonly notificationsApi = inject(NotificationsService);
  private readonly badge = inject(NotificationBadgeService);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  protected readonly lang = inject(LanguageService).current;
  protected readonly vocab = inject(VocabService);

  protected readonly loading = signal(true);
  protected readonly failed = signal(false);
  protected readonly data = signal<HandlersDashboardResponse | null>(null);
  private readonly latestUnread = signal<NotificationsNotification[]>([]);

  protected readonly firstName = computed(() => this.auth.currentUser()?.firstName ?? '');

  /** Totals in the base currency when the FX projection is available, else the main currency. */
  private totals(stats: PurchasesStats | undefined): Totals | null {
    if (!stats) {
      return null;
    }
    if (stats.base) {
      return { ...stats.base, count: stats.base.convertedCount };
    }
    const byCurrency = [...(stats.byCurrency ?? [])].sort((a, b) => (b.totalSpentCents ?? 0) - (a.totalSpentCents ?? 0));
    return byCurrency[0] ?? null;
  }

  protected readonly thisMonth = computed(() => this.totals(this.data()?.thisMonth));
  protected readonly lastMonth = computed(() => this.totals(this.data()?.lastMonth));
  protected readonly pendingCashback = computed(() => this.totals(this.data()?.pendingCashback));
  protected readonly currency = computed(
    () => this.thisMonth()?.currency || this.data()?.baseCurrency || 'EUR',
  );

  /** Month-over-month change of the spend, as a signed localized percentage (null without a baseline). */
  protected readonly spendDelta = computed(() => {
    const now = this.thisMonth()?.totalSpentCents ?? 0;
    const before = this.lastMonth()?.totalSpentCents ?? 0;
    if (!before) {
      return null;
    }
    const pct = ((now - before) / before) * 100;
    return { up: pct > 0, label: (pct > 0 ? '+' : '') + formatPercent(pct, localeForLang(this.lang())) };
  });

  protected readonly hasPurchases = computed(() => (this.data()?.recentPurchases ?? []).length > 0);

  protected readonly actionGroups = computed<ActionGroup[]>(() => {
    const d = this.data();
    if (!d) {
      return [];
    }
    return [
      {
        key: 'overdueRefunds',
        icon: 'pi pi-clock',
        tone: 'bg-red-500/10 text-red-600 dark:text-red-400',
        items: d.overdueRefunds?.items ?? [],
        total: d.overdueRefunds?.total ?? 0,
        queryParams: { refundOverdue: 'true' },
      },
      {
        key: 'returnsClosingSoon',
        icon: 'pi pi-replay',
        tone: 'bg-red-500/10 text-red-600 dark:text-red-400',
        items: d.returnsClosingSoon?.items ?? [],
        total: d.returnsClosingSoon?.total ?? 0,
        queryParams: { returnOpen: 'true', sort: 'returnDeadline:asc' },
      },
      {
        key: 'warrantiesExpiring',
        icon: 'pi pi-shield',
        tone: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
        items: d.warrantiesExpiring?.items ?? [],
        total: d.warrantiesExpiring?.total ?? 0,
        queryParams: { warrantyActive: 'true', sort: 'warrantyUntil:asc' },
      },
      {
        key: 'awaitingDelivery',
        icon: 'pi pi-truck',
        tone: 'bg-primary-500/10 text-primary-600 dark:text-primary-400',
        items: d.awaitingDelivery?.items ?? [],
        total: d.awaitingDelivery?.total ?? 0,
        queryParams: { status: 'ordered,paid' },
      },
      {
        key: 'pendingCashback',
        icon: 'pi pi-wallet',
        tone: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
        items: d.pendingCashbackItems?.items ?? [],
        total: d.pendingCashbackItems?.total ?? 0,
        queryParams: { cashbackStatus: 'expected,waiting' },
      },
    ];
  });

  protected readonly nothingToDo = computed(() => this.actionGroups().every((g) => g.total === 0));

  protected readonly notifications = computed(() => {
    const lang = this.lang();
    return this.latestUnread().map((n) => ({ n, view: notificationView(n, lang, this.dateFormatSvc.resolve('mediumDate')) }));
  });

  ngOnInit(): void {
    forkJoin({
      dashboard: this.dashboardApi.getDashboard(),
      unread: this.notificationsApi.listNotifications(true, 4, 0).pipe(catchError(() => of(null))),
    }).subscribe({
      next: ({ dashboard, unread }) => {
        this.data.set(dashboard);
        this.latestUnread.set(unread?.items ?? []);
        if (unread) {
          this.badge.set(unread.unread ?? 0);
        }
        this.loading.set(false);
      },
      error: () => {
        this.failed.set(true);
        this.loading.set(false);
      },
    });
  }

  protected openPurchase(p: PurchasesPurchaseWithRelations): void {
    if (p.id) {
      void this.router.navigate(['/app/purchases', p.id]);
    }
  }

  protected openNotification(n: NotificationsNotification, link: unknown[] | null): void {
    if (n.id && !n.readAt) {
      this.notificationsApi.markNotificationRead(n.id).subscribe({ next: () => this.badge.refresh(), error: () => undefined });
    }
    if (link) {
      void this.router.navigate(link);
    }
  }
}
