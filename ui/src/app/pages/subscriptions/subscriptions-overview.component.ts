import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { UIChart } from 'primeng/chart';

import { PurchasesSubscriptionOverview, SubscriptionsService } from '@core/api';
import { ThemeService } from '@core/theme/theme.service';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { formatMoney, localeForLang } from '@shared/money/money';
import { MoneyPipe } from '@shared/money/money.pipe';
import { FxMoneyComponent } from '@shared/money/fx-money.component';

import { CHART_HOST_STYLES, readChartPalette } from './subscription-chart';

@Component({
  selector: 'app-subscriptions-overview',
  imports: [RouterLink, TranslatePipe, LocalDatePipe, MoneyPipe, FxMoneyComponent, UIChart],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subscriptions-overview.component.html',
  styles: [CHART_HOST_STYLES],
})
export class SubscriptionsOverviewComponent implements OnInit {
  private readonly api = inject(SubscriptionsService);
  private readonly translate = inject(TranslateService);
  private readonly theme = inject(ThemeService);

  protected readonly data = signal<PurchasesSubscriptionOverview | null>(null);
  protected readonly loading = signal(true);

  /** Most frequent currency in the monthly totals (the chart shows one currency). */
  private readonly currency = computed(() => {
    const counts = new Map<string, number>();
    for (const m of this.data()?.monthlyTotals ?? []) {
      counts.set(m.currency ?? 'EUR', (counts.get(m.currency ?? 'EUR') ?? 0) + (m.cents ?? 0));
    }
    return [...counts.entries()].sort((a, b) => b[1] - a[1])[0]?.[0] ?? 'EUR';
  });

  /** Upcoming payments grouped by date. */
  protected readonly upcomingByDate = computed(() => {
    const groups = new Map<string, NonNullable<PurchasesSubscriptionOverview['upcoming']>>();
    for (const u of this.data()?.upcoming ?? []) {
      const d = u.date ?? '';
      groups.set(d, [...(groups.get(d) ?? []), u]);
    }
    return [...groups.entries()].sort((a, b) => a[0].localeCompare(b[0])).map(([date, items]) => ({ date, items }));
  });

  protected readonly totalsData = computed(() => {
    const cur = this.currency();
    const byMonth = new Map<string, number>();
    for (const m of this.data()?.monthlyTotals ?? []) {
      if ((m.currency ?? 'EUR') === cur && m.month) {
        byMonth.set(m.month, (byMonth.get(m.month) ?? 0) + (m.cents ?? 0));
      }
    }
    // Always show the last 24 months, filling gaps with 0.
    const labels: string[] = [];
    const now = new Date();
    for (let i = 23; i >= 0; i--) {
      const d = new Date(now.getFullYear(), now.getMonth() - i, 1);
      labels.push(`${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`);
    }
    const p = this.palette();
    return {
      labels,
      datasets: [
        {
          label: this.translate.instant('subscriptions.overview.monthlyTotals'),
          data: labels.map((l) => (byMonth.get(l) ?? 0) / 100),
          backgroundColor: p.bar,
          borderRadius: 4,
        },
      ],
    };
  });

  private readonly palette = computed(() => {
    this.theme.isDark();
    return readChartPalette();
  });

  protected readonly totalsOptions = computed(() => {
    const p = this.palette();
    const cur = this.currency();
    return {
      maintainAspectRatio: false,
      animation: false as const,
      plugins: {
        legend: { display: false },
        tooltip: { callbacks: { label: (ctx: { parsed: { y: number } }) => this.money(ctx.parsed.y * 100, cur) } },
      },
      scales: {
        x: { ticks: { color: p.muted }, grid: { color: 'transparent' } },
        y: {
          beginAtZero: true,
          ticks: { color: p.muted, callback: (v: unknown) => this.money(Number(v) * 100, cur) },
          grid: { color: p.grid },
        },
      },
    };
  });

  ngOnInit(): void {
    this.api.getSubscriptionOverview().subscribe({
      next: (d) => {
        this.data.set(d);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
  }

  private money(cents: number, currency: string): string {
    const lang = this.translate.currentLang ?? this.translate.getDefaultLang();
    return formatMoney(cents, currency, localeForLang(lang));
  }
}
