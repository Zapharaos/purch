import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { DatePicker } from 'primeng/datepicker';
import { Select } from 'primeng/select';

import { PurchasesBreakdownBucket, PurchasesConcentration, PurchasesCurrencyStats, PurchasesStats } from '@core/api';
import { DateFormatService } from '@core/i18n/date-format.service';
import { PurchaseFacade } from '@core/purchases';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { StatCardsSkeletonComponent } from '@shared/components/stat-cards-skeleton/stat-cards-skeleton.component';
import { MoneyPipe } from '@shared/money/money.pipe';
import { PurchaseFiltersComponent } from '@shared/purchases/purchase-filters/purchase-filters.component';
import {
  emptyFilterState,
  filterStateToQuery,
  PurchaseFilterState,
} from '@shared/purchases/purchase-filters/purchase-filter-state';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { baseAsCurrencyStats } from '@shared/stats/totals';
import { VocabService } from '@shared/vocab/vocab.service';

import { Bar } from './charts/chart-theme.service';
import { HistogramChartComponent } from './charts/histogram-chart.component';
import { MoneyBarChartComponent } from './charts/money-bar-chart.component';
import { ConcentrationDim, ParetoChartComponent } from './charts/pareto-chart.component';

/** Number of top entries kept per concentration (Pareto) dimension. */
const TOP_N = 6;

/** `view` value for "every currency, converted into the base currency". */
const BASE_VIEW = 'base';


/**
 * Quick date ranges: fixed presets, a calendar year (`year:2025`), `custom`
 * (dates picked by hand) or `all` (no bound).
 */
type PeriodPreset = 'all' | 'thisMonth' | 'last3Months' | 'last12Months' | 'yearToDate' | 'custom' | `year:${number}`;
const PERIOD_PRESETS: PeriodPreset[] = ['all', 'thisMonth', 'last3Months', 'last12Months', 'yearToDate'];
/** Calendar years offered, counting back from the current one. */
const YEAR_COUNT = 6;

/** [from, to] for a preset, relative to today (both inclusive), or null for no bound. */
function presetRange(preset: PeriodPreset, today = new Date()): [Date, Date] | null {
  const y = today.getFullYear();
  const m = today.getMonth();
  const end = new Date(y, m, today.getDate());
  if (preset.startsWith('year:')) {
    const year = Number(preset.slice(5));
    return [new Date(year, 0, 1), new Date(year, 11, 31)];
  }
  switch (preset) {
    case 'thisMonth':
      return [new Date(y, m, 1), end];
    case 'last3Months':
      return [new Date(y, m - 2, 1), end];
    case 'last12Months':
      return [new Date(y, m - 11, 1), end];
    case 'yearToDate':
      return [new Date(y, 0, 1), end];
    default:
      return null;
  }
}

/** Card keys that get a "vs previous period" delta. */
type DeltaKey = 'count' | 'totalSpentCents' | 'netCostCents' | 'savingsCents' | 'averageCents';

import { localeForLang } from '@shared/money/money';
/**
 * Spending analytics. Charts are rendered with PrimeNG `p-chart` (Chart.js),
 * themed from the Aura CSS variables so they follow the light/dark toggle.
 */
@Component({
  selector: 'app-analytics',
  imports: [
    ListSkeletonComponent,
    StatCardsSkeletonComponent,
    PurchaseFiltersComponent,
    MoneyBarChartComponent,
    HistogramChartComponent,
    ParetoChartComponent,
    FormsModule,
    TranslatePipe,
    MoneyPipe,
    ButtonModule,
    Select,
    DatePicker,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './analytics.component.html',
})
export class AnalyticsComponent implements OnInit {
  private readonly facade = inject(PurchaseFacade);
  private readonly translate = inject(TranslateService);
  private readonly vocab = inject(VocabService);
  private readonly refs = inject(ReferenceStore);

  protected readonly loading = signal(true);
  private readonly previous = signal<PurchasesStats | null>(null);
  protected readonly period = signal<PeriodPreset>('all');
  protected readonly periodOptions = computed(() => {
    const label = (value: PeriodPreset) => ({ value, label: this.translate.instant('analytics.period.' + value) });
    const year = new Date().getFullYear();
    const years = Array.from({ length: YEAR_COUNT }, (_, i) => {
      const y = year - i;
      return { value: `year:${y}` as PeriodPreset, label: String(y) };
    });
    return [...PERIOD_PRESETS.map(label), ...years, label('custom')];
  });
  /** [from, to] of the custom range picker, mirrored from the filter dates. */
  protected readonly customRange = computed<Date[] | null>(() => {
    const f = this.filters();
    return f.dateFrom || f.dateTo ? ([f.dateFrom, f.dateTo].filter(Boolean) as Date[]) : null;
  });
  protected readonly dateFormat = inject(DateFormatService);
  protected readonly failed = signal(false);
  private readonly stats = signal<PurchasesStats | null>(null);

  /**
   * What the page displays: BASE_VIEW = every purchase converted into the user's
   * base currency (when the backend FX projection is available), or one ISO code
   * to look at a single currency's raw amounts.
   */
  protected readonly view = signal<string>(BASE_VIEW);
  protected readonly isBaseView = computed(() => this.view() === BASE_VIEW && !!this.stats()?.base);

  /** Currencies present in the current result set, biggest spend first. */
  private readonly currencies = computed(() =>
    [...(this.stats()?.byCurrency ?? [])].sort((a, b) => (b.totalSpentCents ?? 0) - (a.totalSpentCents ?? 0)),
  );

  protected readonly viewOptions = computed(() => {
    const s = this.stats();
    const options = this.currencies().map((c) => ({ value: c.currency ?? '', label: c.currency ?? '' }));
    if (s?.base) {
      options.unshift({
        value: BASE_VIEW,
        label: this.translate.instant('analytics.currency.all', { currency: s.base.currency }),
      });
    }
    return options;
  });

  /** Aggregate cards: the base-currency totals, or the selected currency's own totals. */
  protected readonly agg = computed<PurchasesCurrencyStats | null>(() => {
    const s = this.stats();
    if (this.isBaseView() && s?.base) {
      return baseAsCurrencyStats(s.base);
    }
    return this.currencies().find((c) => c.currency === this.view()) ?? this.currencies()[0] ?? null;
  });

  /** Same projection as `agg`, over the previous period (null without date range). */
  private readonly previousAgg = computed<PurchasesCurrencyStats | null>(() => {
    const p = this.previous();
    if (!p) {
      return null;
    }
    if (this.isBaseView()) {
      if (!p.base) {
        return null;
      }
      return baseAsCurrencyStats(p.base);
    }
    return (p.byCurrency ?? []).find((c) => c.currency === this.view()) ?? null;
  });

  /**
   * Change vs the previous period, in % (rounded), or null when there is nothing
   * to compare with. `good` tells whether the change is favourable, for colouring.
   */
  protected delta(key: DeltaKey): { pct: number; good: boolean } | null {
    const prev = this.previousAgg()?.[key] ?? 0;
    const cur = this.agg()?.[key] ?? 0;
    if (!this.previous() || prev === 0) {
      return null;
    }
    const pct = Math.round(((cur - prev) / Math.abs(prev)) * 100);
    const higherIsBetter = key === 'savingsCents';
    return { pct, good: pct === 0 || (pct > 0) === higherIsBetter };
  }

  /** Currency of every amount shown on the page. */
  protected readonly currency = computed(() => this.agg()?.currency);
  /** Purchases that could not be converted (no FX rate yet): left out of the base view. */
  protected readonly missingCount = computed(() => (this.isBaseView() ? (this.stats()?.base?.missingCount ?? 0) : 0));


  protected readonly byMonth = signal<PurchasesBreakdownBucket[]>([]);
  protected readonly byBrand = signal<PurchasesBreakdownBucket[]>([]);
  protected readonly byPlatform = signal<PurchasesBreakdownBucket[]>([]);
  protected readonly byCategory = signal<PurchasesBreakdownBucket[]>([]);
  protected readonly byCashback = signal<PurchasesBreakdownBucket[]>([]);
  protected readonly histogram = signal<PurchasesBreakdownBucket[]>([]);

  protected readonly concentrations = signal<Record<ConcentrationDim, PurchasesConcentration | null>>({
    broker: null,
    brand: null,
    category: null,
  });

  /** One filter state drives every chart on the page (same contract as the purchases list). */
  protected readonly filters = signal<PurchaseFilterState>(emptyFilterState());

  ngOnInit(): void {
    this.refs.load();
    this.load();
  }

  /** Picks a quick range: sets both dates (or clears them for `all`) and reloads. */
  protected setPeriod(preset: PeriodPreset): void {
    this.period.set(preset);
    if (preset !== 'custom') {
      const [dateFrom, dateTo] = presetRange(preset) ?? [null, null];
      this.filters.update((f) => ({ ...f, dateFrom, dateTo }));
      this.load();
    }
  }

  /** Custom range picked inline: applied once both ends are chosen (or cleared). */
  protected setCustomRange(range: (Date | null)[] | null): void {
    const [dateFrom, dateTo] = range ?? [null, null];
    if (dateFrom && !dateTo) {
      return; // first click of the range: wait for the second one
    }
    this.filters.update((f) => ({ ...f, dateFrom: dateFrom ?? null, dateTo: dateTo ?? null }));
    this.load();
  }

  /** A date edited by hand no longer matches a preset. */
  protected onDatesEdited(): void {
    const f = this.filters();
    this.period.set(f.dateFrom || f.dateTo ? 'custom' : 'all');
  }

  /** Filters changed: a cleared state also resets the period. */
  protected onFiltersChanged(): void {
    const f = this.filters();
    if (!f.dateFrom && !f.dateTo) {
      this.period.set('all');
    }
    this.load();
  }

  protected load(): void {
    this.failed.set(false);
    this.loading.set(true);
    const q = filterStateToQuery(this.filters());
    this.facade.analytics(q, TOP_N).subscribe({
      next: (r) => {
        const stats = r.stats ?? {};
        this.stats.set(stats);
        this.previous.set(r.previous ?? null);
        // Keep a single-currency view only while that currency is still in the results.
        const view = this.view();
        if (view !== BASE_VIEW && !(stats.byCurrency ?? []).some((c) => c.currency === view)) {
          this.view.set(BASE_VIEW);
        }
        this.byMonth.set(r.byMonth?.buckets ?? []);
        this.byBrand.set(r.byBrand?.buckets ?? []);
        this.byPlatform.set(r.byPlatform?.buckets ?? []);
        this.byCategory.set(r.byCategory?.buckets ?? []);
        this.byCashback.set(r.byCashbackStatus?.buckets ?? []);
        this.histogram.set(r.histogram?.buckets ?? []);
        this.concentrations.set({
          broker: r.concentrationByBroker ?? null,
          brand: r.concentrationByBrand ?? null,
          category: r.concentrationByCategory ?? null,
        });
        this.loading.set(false);
      },
      error: () => {
        this.failed.set(true);
        this.loading.set(false);
      },
    });
  }

  // ── Chart bars ──────────────────────────────────────────────────────────────
  private bars(buckets: PurchasesBreakdownBucket[], labelPrefix?: string, unknownAsBucket = false): Bar[] {
    const cur = this.currency();
    const base = this.isBaseView();
    return buckets.map((b) => {
      // A bucket without the selected currency contributes 0 (never another currency's amount).
      const entry = base ? b.base : (b.byCurrency ?? []).find((c) => c.currency === cur);
      return {
        label: labelPrefix
          ? this.vocab.label(labelPrefix, b.key) || b.label || b.key || '—'
          : b.label || b.key || '—',
        value: entry?.totalSpentCents ?? 0,
        unknown: !unknownAsBucket && !b.key,
      };
    });
  }

  /** Months as "août 24" on the axis, "août 2024" in the tooltip. */
  protected readonly monthBars = computed(() => {
    const locale = localeForLang(this.translate.currentLang ?? this.translate.getDefaultLang());
    const short = new Intl.DateTimeFormat(locale, { month: 'short', year: '2-digit' });
    const long = new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' });
    return this.bars(this.byMonth(), undefined, true).map((b) => {
      const [y, m] = b.label.split('-').map(Number);
      if (!y || !m) {
        return b;
      }
      const d = new Date(y, m - 1, 1);
      return { ...b, label: short.format(d), title: long.format(d) };
    });
  });

  /** The four horizontal breakdown charts, driven from the template. */
  protected readonly breakdowns = computed(() => [
    { title: 'analytics.byBrand', bars: this.bars(this.byBrand()) },
    { title: 'analytics.byPlatform', bars: this.bars(this.byPlatform()) },
    { title: 'analytics.byCategory', bars: this.bars(this.byCategory()) },
    { title: 'analytics.byCashbackStatus', bars: this.bars(this.byCashback(), 'vocab.cashbackStatus.', true) },
  ]);

  protected readonly histogramBars = computed<Bar[]>(() =>
    this.histogram().map((b) => ({ label: b.label || b.key || '—', value: b.count ?? 0 })),
  );
}
