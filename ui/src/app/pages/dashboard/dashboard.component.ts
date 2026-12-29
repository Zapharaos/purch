import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { DateFormatService } from '@core/i18n/date-format.service';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { Tag } from 'primeng/tag';
import { UIChart } from 'primeng/chart';
import { forkJoin, of } from 'rxjs';
import { catchError } from 'rxjs/operators';

import {
  DashboardService,
  HandlersDashboardResponse,
  NotificationsNotification,
  NotificationsService,
  PurchasesCurrencyStats,
  PurchasesPurchaseWithRelations,
  PurchasesBreakdownBucket,
} from '@core/api';
import { AuthService } from '@core/auth';
import { ThemeService } from '@core/theme/theme.service';
import { LanguageService } from '@core/i18n/language.service';
import { NotificationBadgeService } from '@core/notifications';
import { notificationView } from '@pages/notifications/notification-view';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { StatCardsSkeletonComponent } from '@shared/components/stat-cards-skeleton/stat-cards-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { formatMoney, formatPercent, localeForLang } from '@shared/money/money';
import { MoneyPipe } from '@shared/money/money.pipe';
import { FxMoneyComponent } from '@shared/money/fx-money.component';
import { VocabService } from '@shared/vocab/vocab.service';
import { PURCHASE_LIST_LINKS } from '@shared/purchases/list-filters';
import { primaryTotals } from '@shared/stats/totals';

type Totals = Pick<PurchasesCurrencyStats, 'count' | 'totalSpentCents' | 'totalCashbackCents' | 'currency'>;

/** One "needs attention" group on the dashboard. */
interface ActionGroup {
  key: 'overdueRefunds' | 'returnsClosingSoon' | 'warrantiesExpiring' | 'awaitingDelivery' | 'pendingCashback';
  icon: string;
  tone: string;
  items: PurchasesPurchaseWithRelations[];
  total: number;
  /** Query params of the matching filtered purchases list. */
  queryParams: Readonly<Record<string, string>>;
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
    UIChart,
    ListSkeletonComponent,
    StatCardsSkeletonComponent,
    LocalDatePipe,
    MoneyPipe, FxMoneyComponent,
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
  private readonly theme = inject(ThemeService);
  private readonly translate = inject(TranslateService);
  protected readonly lang = inject(LanguageService).current;
  protected readonly vocab = inject(VocabService);
  protected readonly links = PURCHASE_LIST_LINKS;

  protected readonly loading = signal(true);
  protected readonly failed = signal(false);
  protected readonly data = signal<HandlersDashboardResponse | null>(null);
  private readonly latestUnread = signal<NotificationsNotification[]>([]);

  protected readonly firstName = computed(() => this.auth.currentUser()?.firstName ?? '');

  /** Totals in the base currency when the FX projection is available, else the main currency. */
  private totals(stats: Parameters<typeof primaryTotals>[0]): Totals | null {
    return primaryTotals(stats);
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

  // ── Charts ──────────────────────────────────────────────────────────────────
  private readonly palette = computed(() => {
    this.theme.isDark(); // re-read the CSS variables on theme toggle
    const cs = getComputedStyle(document.documentElement);
    const read = (name: string, fallback: string) => cs.getPropertyValue(name).trim() || fallback;
    return {
      primary: read('--p-primary-color', '#10b981'),
      muted: read('--p-text-muted-color', '#94a3b8'),
      // Category slices: emerald shades, then a neutral grey for "others".
      slices: ['#047857', '#059669', '#10b981', '#34d399', '#6ee7b7', '#a7f3d0'],
      others: read('--p-content-border-color', '#cbd5e1'),
    };
  });

  private money(cents: number): string {
    return formatMoney(cents, this.currency(), localeForLang(this.lang()));
  }

  /** Spend of a bucket in the dashboard currency (base when available). */
  private bucketSpend(b: PurchasesBreakdownBucket | undefined): number {
    if (!b) {
      return 0;
    }
    if (b.base) {
      return b.base.totalSpentCents ?? 0;
    }
    return (b.byCurrency ?? []).find((c) => c.currency === this.currency())?.totalSpentCents ?? 0;
  }

  /** The last 12 months (oldest first), zero-filled where the API has no bucket. */
  private readonly trendPoints = computed(() => {
    const buckets = new Map((this.data()?.spendTrend?.buckets ?? []).map((b) => [b.key ?? '', b]));
    const lang = this.lang();
    const now = new Date();
    return Array.from({ length: 12 }, (_, i) => {
      const d = new Date(now.getFullYear(), now.getMonth() - 11 + i, 1);
      const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
      return {
        label: d.toLocaleDateString(localeForLang(lang), { month: 'short', year: '2-digit' }),
        value: this.bucketSpend(buckets.get(key)),
      };
    });
  });

  protected readonly hasTrend = computed(() => this.trendPoints().some((p) => p.value > 0));

  protected readonly trendData = computed(() => {
    const p = this.palette();
    const pts = this.trendPoints();
    return {
      labels: pts.map((x) => x.label),
      datasets: [
        {
          data: pts.map((x) => x.value / 100),
          borderColor: p.primary,
          backgroundColor: p.primary + '22',
          fill: true,
          tension: 0.35,
          pointRadius: 0,
          pointHoverRadius: 4,
          borderWidth: 2,
        },
      ],
    };
  });

  protected readonly trendOptions = computed(() => {
    const p = this.palette();
    return {
      maintainAspectRatio: false,
      plugins: {
        legend: { display: false },
        tooltip: { callbacks: { label: (ctx: { parsed: { y: number } }) => this.money(Math.round(ctx.parsed.y * 100)) } },
      },
      scales: {
        x: { ticks: { color: p.muted, maxRotation: 0, autoSkip: true, maxTicksLimit: 6 }, grid: { display: false } },
        y: { display: false, beginAtZero: true },
      },
    };
  });

  /** This month's category split: base ranking, else the dashboard currency's. */
  protected readonly categorySlices = computed(() => {
    const conc = this.data()?.thisMonthByCategory;
    const entry = conc?.base ?? (conc?.byCurrency ?? []).find((c) => c.currency === this.currency());
    return (entry?.slices ?? []).filter((s) => (s.totalSpentCents ?? 0) > 0);
  });

  protected readonly categoryData = computed(() => {
    const p = this.palette();
    const slices = this.categorySlices();
    return {
      labels: slices.map((s) => (s.others ? this.translate.instant('analytics.concentration.others') : s.label || '—')),
      datasets: [
        {
          data: slices.map((s) => (s.totalSpentCents ?? 0) / 100),
          backgroundColor: slices.map((s, i) => (s.others ? p.others : p.slices[i % p.slices.length])),
          borderWidth: 0,
        },
      ],
    };
  });

  protected readonly categoryOptions = computed(() => ({
    maintainAspectRatio: false,
    cutout: '68%',
    plugins: {
      legend: { display: false },
      tooltip: { callbacks: { label: (ctx: { label: string; parsed: number }) => `${ctx.label}: ${this.money(Math.round(ctx.parsed * 100))}` } },
    },
  }));

  /** Legend rows next to the doughnut, with the same colours. */
  protected readonly categoryLegend = computed(() => {
    const data = this.categoryData();
    const colors = data.datasets[0].backgroundColor;
    return this.categorySlices().map((s, i) => ({
      label: data.labels[i],
      color: colors[i],
      cents: s.totalSpentCents ?? 0,
      share: formatPercent(Math.round(s.share ?? 0), localeForLang(this.lang())),
    }));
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
        queryParams: PURCHASE_LIST_LINKS.overdueRefunds,
      },
      {
        key: 'returnsClosingSoon',
        icon: 'pi pi-replay',
        tone: 'bg-red-500/10 text-red-600 dark:text-red-400',
        items: d.returnsClosingSoon?.items ?? [],
        total: d.returnsClosingSoon?.total ?? 0,
        queryParams: PURCHASE_LIST_LINKS.returnsClosingSoon,
      },
      {
        key: 'warrantiesExpiring',
        icon: 'pi pi-shield',
        tone: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
        items: d.warrantiesExpiring?.items ?? [],
        total: d.warrantiesExpiring?.total ?? 0,
        queryParams: PURCHASE_LIST_LINKS.warrantiesExpiring,
      },
      {
        key: 'awaitingDelivery',
        icon: 'pi pi-truck',
        tone: 'bg-primary-500/10 text-primary-600 dark:text-primary-400',
        items: d.awaitingDelivery?.items ?? [],
        total: d.awaitingDelivery?.total ?? 0,
        queryParams: PURCHASE_LIST_LINKS.awaitingDelivery,
      },
      {
        key: 'pendingCashback',
        icon: 'pi pi-wallet',
        tone: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
        items: d.pendingCashbackItems?.items ?? [],
        total: d.pendingCashbackItems?.total ?? 0,
        queryParams: PURCHASE_LIST_LINKS.pendingCashback,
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

  protected openNotification(n: NotificationsNotification, link: unknown[] | null): void {
    if (n.id && !n.readAt) {
      this.notificationsApi.markNotificationRead(n.id).subscribe({ next: () => this.badge.refresh(), error: () => undefined });
    }
    if (link) {
      void this.router.navigate(link);
    }
  }
}
