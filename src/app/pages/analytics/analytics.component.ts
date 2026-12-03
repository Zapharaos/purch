import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { DateFormatService } from '@core/i18n/date-format.service';
import { FormControl, FormsModule, ReactiveFormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { debounceTime, distinctUntilChanged } from 'rxjs/operators';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { DatePicker } from 'primeng/datepicker';
import { Drawer } from 'primeng/drawer';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { MultiSelect } from 'primeng/multiselect';
import { Select } from 'primeng/select';
import { UIChart } from 'primeng/chart';

import {
  PurchasesBreakdownBucket,
  PurchasesConcentration,
  PurchasesConcentrationSlice,
  PurchasesCurrencyStats,
  PurchasesStats,
} from '@core/api';
import { PurchaseFacade, PurchaseQuery } from '@core/purchases';
import { ThemeService } from '@core/theme/theme.service';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { StatCardsSkeletonComponent } from '@shared/components/stat-cards-skeleton/stat-cards-skeleton.component';
import { formatMoney, localeForLang } from '@shared/money/money';
import { MoneyPipe } from '@shared/money/money.pipe';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { VocabService } from '@shared/vocab/vocab.service';

/** Number of top entries kept per concentration (Pareto) dimension. */
const TOP_N = 6;

/** `view` value for "every currency, converted into the base currency". */
const BASE_VIEW = 'base';

interface Bar {
  label: string;
  value: number;
}

interface ParetoPoint {
  label: string;
  value: number;
  cumPct: number;
}

type ConcentrationDim = 'broker' | 'brand' | 'category';

/** Quick date ranges; `custom` means dates picked by hand, `all` means no bound. */
type PeriodPreset = 'all' | 'thisMonth' | 'last3Months' | 'last12Months' | 'yearToDate' | 'custom';
const PERIOD_PRESETS: PeriodPreset[] = ['all', 'thisMonth', 'last3Months', 'last12Months', 'yearToDate'];

/** [from, to] for a preset, relative to today (both inclusive), or null for no bound. */
function presetRange(preset: PeriodPreset, today = new Date()): [Date, Date] | null {
  const y = today.getFullYear();
  const m = today.getMonth();
  const end = new Date(y, m, today.getDate());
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

/**
 * Spending analytics. Charts are rendered with PrimeNG `p-chart` (Chart.js),
 * themed from the Aura CSS variables so they follow the light/dark toggle.
 */
@Component({
  selector: 'app-analytics',
  imports: [
    ReferenceLogoComponent,
    ListSkeletonComponent,
    StatCardsSkeletonComponent,
    FormsModule,
    ReactiveFormsModule,
    TranslatePipe,
    MoneyPipe,
    ButtonModule,
    Checkbox,
    DatePicker,
    Drawer,
    InputNumber,
    InputText,
    MultiSelect,
    Select,
    UIChart,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './analytics.component.html',
  styles: [
    `
      /* Canonical Chart.js responsive container: absolutely fill a positioned,
         fixed-height wrapper so the canvas size never feeds back into layout. */
      :host ::ng-deep p-chart {
        display: block;
        /* PrimeNG sets position:relative inline, so override with !important. */
        position: absolute !important;
        inset: 0;
      }
      :host ::ng-deep p-chart canvas {
        display: block;
      }
    `,
  ],
})
export class AnalyticsComponent implements OnInit {
  protected readonly dateFormat = inject(DateFormatService);
  private readonly facade = inject(PurchaseFacade);
  private readonly theme = inject(ThemeService);
  private readonly translate = inject(TranslateService);
  protected readonly vocab = inject(VocabService);
  protected readonly refs = inject(ReferenceStore);

  protected readonly loading = signal(true);
  private readonly previous = signal<PurchasesStats | null>(null);
  protected readonly period = signal<PeriodPreset>('all');
  protected readonly periodOptions = computed(() => {
    const opts: PeriodPreset[] = this.period() === 'custom' ? [...PERIOD_PRESETS, 'custom'] : PERIOD_PRESETS;
    return opts.map((value) => ({ value, label: this.translate.instant('analytics.period.' + value) }));
  });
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
      const { convertedCount, missingCount: _missing, ...totals } = s.base;
      return { ...totals, count: convertedCount };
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
      const { convertedCount, missingCount: _missing, ...totals } = p.base;
      return { ...totals, count: convertedCount };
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

  private readonly concentrations = signal<Record<ConcentrationDim, PurchasesConcentration | null>>({
    broker: null,
    brand: null,
    category: null,
  });
  protected readonly concentrationDim = signal<ConcentrationDim>('broker');
  protected readonly concentrationDims: ConcentrationDim[] = ['broker', 'brand', 'category'];

  // ── Filters (same contract as the purchases list) ───────────────────────────
  protected readonly showFilters = signal(false);
  protected readonly search = new FormControl('', { nonNullable: true });
  protected statusFilter: string[] = [];
  protected cashbackStatusFilter: string[] = [];
  protected categoryFilter: string[] = [];
  protected tagFilter: string[] = [];
  protected brandFilter: string | null = null;
  protected platformFilter: string | null = null;
  protected brokerFilter: string | null = null;
  protected dateFrom: Date | null = null;
  protected dateTo: Date | null = null;
  protected minPrice: number | null = null;
  protected maxPrice: number | null = null;
  protected refundedOnly = false;

  ngOnInit(): void {
    this.refs.load();
    this.load();
    this.search.valueChanges
      .pipe(debounceTime(300), distinctUntilChanged())
      .subscribe(() => this.applyFilters());
  }

  protected applyFilters(): void {
    this.load();
  }

  /** Picks a quick range: sets both dates (or clears them for `all`) and reloads. */
  protected setPeriod(preset: PeriodPreset): void {
    this.period.set(preset);
    const range = presetRange(preset);
    if (preset !== 'custom') {
      [this.dateFrom, this.dateTo] = range ?? [null, null];
      this.applyFilters();
    }
  }

  /** A date edited by hand no longer matches a preset. */
  protected onDateChange(): void {
    this.period.set(this.dateFrom || this.dateTo ? 'custom' : 'all');
    this.applyFilters();
  }

  protected clearFilters(): void {
    this.statusFilter = [];
    this.cashbackStatusFilter = [];
    this.categoryFilter = [];
    this.tagFilter = [];
    this.brandFilter = null;
    this.platformFilter = null;
    this.brokerFilter = null;
    this.dateFrom = null;
    this.dateTo = null;
    this.minPrice = null;
    this.maxPrice = null;
    this.refundedOnly = false;
    this.period.set('all');
    this.search.setValue('');
    this.applyFilters();
  }

  /** Number of advanced filters currently applied (for the Filters button badge). */
  protected activeFilterCount(): number {
    return (
      this.categoryFilter.length +
      this.tagFilter.length +
      (this.brandFilter ? 1 : 0) +
      (this.platformFilter ? 1 : 0) +
      (this.brokerFilter ? 1 : 0) +
      (this.dateFrom ? 1 : 0) +
      (this.dateTo ? 1 : 0) +
      (this.minPrice != null ? 1 : 0) +
      (this.maxPrice != null ? 1 : 0) +
      (this.refundedOnly ? 1 : 0)
    );
  }

  private toDate(d: Date | null): string | undefined {
    if (!d) {
      return undefined;
    }
    // Local YYYY-MM-DD (the API expects a calendar date, not a UTC instant).
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  }

  /** Builds the shared filter object driving every analytics call on the page. */
  private query(): PurchaseQuery {
    return {
      q: this.search.value.trim() || undefined,
      status: this.statusFilter,
      cashbackStatus: this.cashbackStatusFilter,
      categoryIds: this.categoryFilter,
      tagIds: this.tagFilter,
      brandId: this.brandFilter ?? undefined,
      platformId: this.platformFilter ?? undefined,
      brokerId: this.brokerFilter ?? undefined,
      dateFrom: this.toDate(this.dateFrom),
      dateTo: this.toDate(this.dateTo),
      minPrice: this.minPrice != null ? Math.round(this.minPrice * 100) : undefined,
      maxPrice: this.maxPrice != null ? Math.round(this.maxPrice * 100) : undefined,
      refunded: this.refundedOnly || undefined,
    };
  }

  protected load(): void {
    this.failed.set(false);
    this.loading.set(true);
    const q = this.query();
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

  // ── Theme palette (reactive to the light/dark toggle) ───────────────────────
  private readonly palette = computed(() => {
    this.theme.isDark(); // establish reactive dependency on the theme
    const cs = getComputedStyle(document.documentElement);
    const read = (name: string, fallback: string) => cs.getPropertyValue(name).trim() || fallback;
    const primary = read('--p-primary-color', '#10b981');
    return {
      primary,
      bar: this.withAlpha(primary, 'cc'),
      barSoft: this.withAlpha(primary, 'b3'),
      text: read('--p-text-color', '#334155'),
      muted: read('--p-text-muted-color', '#94a3b8'),
      grid: read('--p-content-border-color', 'rgba(148,163,184,0.25)'),
    };
  });

  /** Append an alpha byte to a `#rrggbb` colour; leaves other formats untouched. */
  private withAlpha(color: string, alphaHex: string): string {
    return /^#[0-9a-fA-F]{6}$/.test(color) ? color + alphaHex : color;
  }

  private money(cents: number, currency = this.currency()): string {
    const lang = this.translate.currentLang ?? this.translate.getDefaultLang();
    return formatMoney(cents, currency, localeForLang(lang));
  }

  // ── Bar datasets ────────────────────────────────────────────────────────────
  private bars(buckets: PurchasesBreakdownBucket[], labelPrefix?: string): Bar[] {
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
      };
    });
  }

  private readonly brandBars = computed(() => this.bars(this.byBrand()));
  private readonly platformBars = computed(() => this.bars(this.byPlatform()));
  private readonly categoryBars = computed(() => this.bars(this.byCategory()));
  private readonly cashbackBars = computed(() => this.bars(this.byCashback(), 'vocab.cashbackStatus.'));
  private readonly monthBars = computed(() => this.bars(this.byMonth()));

  private readonly histogramBars = computed<Bar[]>(() =>
    this.histogram().map((b) => ({ label: b.label || b.key || '—', value: b.count ?? 0 })),
  );

  /** `{ labels, datasets }` for a money bar chart, tagged for the empty check. */
  private moneyBarData(bars: Bar[]) {
    const p = this.palette();
    return {
      empty: !bars.some((b) => b.value > 0),
      labels: bars.map((b) => b.label),
      datasets: [
        {
          label: this.translate.instant('analytics.chart.spend'),
          data: bars.map((b) => b.value),
          backgroundColor: p.bar,
          borderRadius: 6,
          maxBarThickness: 44,
        },
      ],
    };
  }

  protected readonly monthData = computed(() => this.moneyBarData(this.monthBars()));
  protected readonly brandData = computed(() => this.moneyBarData(this.brandBars()));
  protected readonly platformData = computed(() => this.moneyBarData(this.platformBars()));
  protected readonly categoryData = computed(() => this.moneyBarData(this.categoryBars()));
  protected readonly cashbackData = computed(() => this.moneyBarData(this.cashbackBars()));

  /** The four horizontal breakdown charts, driven from the template. */
  protected readonly breakdowns = computed(() => [
    { title: 'analytics.byBrand', data: this.brandData() },
    { title: 'analytics.byPlatform', data: this.platformData() },
    { title: 'analytics.byCategory', data: this.categoryData() },
    { title: 'analytics.byCashbackStatus', data: this.cashbackData() },
  ]);

  protected readonly histogramData = computed(() => {
    const p = this.palette();
    const bars = this.histogramBars();
    return {
      empty: !bars.length,
      labels: bars.map((b) => b.label),
      datasets: [
        {
          label: this.translate.instant('analytics.chart.count'),
          data: bars.map((b) => b.value),
          backgroundColor: p.barSoft,
          borderRadius: 6,
        },
      ],
    };
  });

  // ── Chart options ───────────────────────────────────────────────────────────
  /** Base bar options; `horizontal` swaps the value axis and money-formats it. */
  private moneyBarOptions(horizontal: boolean) {
    const p = this.palette();
    const valueTick = { color: p.muted, callback: (v: unknown) => this.money(Number(v)) };
    const labelTick = { color: p.muted, autoSkip: false as const };
    return {
      indexAxis: horizontal ? ('y' as const) : ('x' as const),
      maintainAspectRatio: false,
      animation: false as const,
      plugins: {
        legend: { display: false },
        tooltip: {
          callbacks: {
            label: (ctx: { parsed: { x: number; y: number } }) =>
              this.money(horizontal ? ctx.parsed.x : ctx.parsed.y),
          },
        },
      },
      scales: {
        x: {
          ticks: horizontal ? valueTick : labelTick,
          grid: { color: horizontal ? p.grid : 'transparent' },
        },
        y: {
          ticks: horizontal ? labelTick : valueTick,
          grid: { color: horizontal ? 'transparent' : p.grid },
        },
      },
    };
  }

  protected readonly verticalMoneyOptions = computed(() => this.moneyBarOptions(false));
  protected readonly horizontalMoneyOptions = computed(() => this.moneyBarOptions(true));

  protected readonly histogramOptions = computed(() => {
    const p = this.palette();
    return {
      maintainAspectRatio: false,
      animation: false as const,
      plugins: { legend: { display: false } },
      scales: {
        x: { ticks: { color: p.muted }, grid: { color: 'transparent' } },
        y: { ticks: { color: p.muted, precision: 0 }, grid: { color: p.grid }, beginAtZero: true },
      },
    };
  });

  // ── Concentration (Pareto) ──────────────────────────────────────────────────
  protected setConcentrationDim(dim: ConcentrationDim): void {
    this.concentrationDim.set(dim);
  }

  /** Base view: the base-currency ranking; otherwise the selected currency's own. */
  private readonly paretoEntry = computed(() => {
    const conc = this.concentrations()[this.concentrationDim()];
    return this.isBaseView()
      ? (conc?.base ?? conc?.byCurrency?.[0])
      : (conc?.byCurrency ?? []).find((c) => c.currency === this.currency());
  });

  /** Currency of the Pareto amounts. */
  protected readonly concentrationCurrency = computed(() => this.paretoEntry()?.currency);

  /** Base view without a base ranking (FX off): the chart shows one currency only. */
  protected readonly paretoFallback = computed(
    () => this.isBaseView() && !this.concentrations()[this.concentrationDim()]?.base && !!this.paretoEntry(),
  );

  private readonly paretoPoints = computed<ParetoPoint[]>(() => {
    const entry = this.paretoEntry();
    const slices: PurchasesConcentrationSlice[] = entry?.slices ?? [];
    const total = entry?.totalSpentCents ?? 0;
    if (!slices.length || total <= 0) {
      return [];
    }
    let cum = 0;
    return slices.map((s) => {
      cum += s.totalSpentCents ?? 0;
      return {
        label: s.others ? this.translate.instant('analytics.concentration.others') : s.label || s.key || '—',
        value: s.totalSpentCents ?? 0,
        cumPct: Math.round((cum / total) * 100),
      };
    });
  });

  protected readonly hasPareto = computed(() => this.paretoPoints().length > 0);

  protected readonly paretoData = computed(() => {
    const p = this.palette();
    const pts = this.paretoPoints();
    return {
      labels: pts.map((x) => x.label),
      datasets: [
        {
          type: 'bar' as const,
          label: this.translate.instant('analytics.chart.spend'),
          data: pts.map((x) => x.value),
          backgroundColor: p.bar,
          borderRadius: 6,
          yAxisID: 'y',
          order: 2,
        },
        {
          type: 'line' as const,
          label: this.translate.instant('analytics.concentration.cumulative'),
          data: pts.map((x) => x.cumPct),
          borderColor: p.primary,
          backgroundColor: p.primary,
          tension: 0.35,
          pointRadius: 3,
          fill: false,
          yAxisID: 'y1',
          order: 1,
        },
      ],
    };
  });

  protected readonly paretoOptions = computed(() => {
    const p = this.palette();
    return {
      maintainAspectRatio: false,
      animation: false as const,
      interaction: { intersect: false, mode: 'index' as const },
      plugins: {
        legend: { labels: { color: p.text } },
        tooltip: {
          callbacks: {
            label: (ctx: { dataset: { yAxisID?: string }; parsed: { y: number } }) =>
              ctx.dataset.yAxisID === 'y1' ? `${ctx.parsed.y}%` : this.money(ctx.parsed.y, this.concentrationCurrency()),
          },
        },
      },
      scales: {
        x: { ticks: { color: p.muted }, grid: { color: 'transparent' } },
        y: {
          position: 'left' as const,
          beginAtZero: true,
          ticks: { color: p.muted, callback: (v: unknown) => this.money(Number(v), this.concentrationCurrency()) },
          grid: { color: p.grid },
        },
        y1: {
          position: 'right' as const,
          min: 0,
          max: 100,
          ticks: { color: p.muted, callback: (v: unknown) => `${v}%` },
          grid: { drawOnChartArea: false },
        },
      },
    };
  });
}
