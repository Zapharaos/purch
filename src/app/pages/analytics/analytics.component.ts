import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { TranslatePipe } from '@ngx-translate/core';
import { forkJoin } from 'rxjs';
import { ProgressSpinner } from 'primeng/progressspinner';

import {
  PurchasesBreakdownBucket,
  PurchasesConcentration,
  PurchasesConcentrationSlice,
  PurchasesCurrencyStats,
  PurchasesService,
} from '@core/api';
import { PurchaseFacade } from '@core/purchases';
import { MoneyPipe } from '@shared/money/money.pipe';
import { VocabService } from '@shared/vocab/vocab.service';

interface Bar {
  label: string;
  value: number;
  pct: number;
}

interface ParetoPoint {
  label: string;
  value: number;
  barPct: number;
  cumPct: number;
  x: number;
  y: number;
}

type ConcentrationDim = 'broker' | 'brand' | 'category';

@Component({
  selector: 'app-analytics',
  imports: [TranslatePipe, MoneyPipe, ProgressSpinner],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './analytics.component.html',
})
export class AnalyticsComponent implements OnInit {
  private readonly api = inject(PurchasesService);
  private readonly facade = inject(PurchaseFacade);
  protected readonly vocab = inject(VocabService);

  protected readonly loading = signal(true);
  protected readonly agg = signal<PurchasesCurrencyStats | null>(null);
  protected readonly currency = signal<string | undefined>(undefined);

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

  ngOnInit(): void {
    forkJoin({
      stats: this.facade.stats({}),
      byMonth: this.api.getPurchaseStatsByMonth(),
      byBrand: this.api.getPurchaseStatsByBrand(),
      byPlatform: this.api.getPurchaseStatsByPlatform(),
      byCategory: this.api.getPurchaseStatsByCategory(),
      byCashback: this.api.getPurchaseStatsByCashbackStatus(),
      histogram: this.api.getPurchaseStatsHistogram(),
      cBroker: this.api.getPurchaseConcentrationByBroker(6),
      cBrand: this.api.getPurchaseConcentrationByBrand(6),
      cCategory: this.api.getPurchaseConcentrationByCategory(6),
    }).subscribe({
      next: (r) => {
        // Pick the currency with the highest total spend as the display currency.
        const currencies = r.stats.byCurrency ?? [];
        const primary = [...currencies].sort(
          (a, b) => (b.totalSpentCents ?? 0) - (a.totalSpentCents ?? 0),
        )[0];
        this.agg.set(primary ?? null);
        this.currency.set(primary?.currency);
        this.byMonth.set(r.byMonth.buckets ?? []);
        this.byBrand.set(r.byBrand.buckets ?? []);
        this.byPlatform.set(r.byPlatform.buckets ?? []);
        this.byCategory.set(r.byCategory.buckets ?? []);
        this.byCashback.set(r.byCashback.buckets ?? []);
        this.histogram.set(r.histogram.buckets ?? []);
        this.concentrations.set({ broker: r.cBroker, brand: r.cBrand, category: r.cCategory });
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
  }

  /** Spend for the display currency within a breakdown bucket. */
  private bucketValue(b: PurchasesBreakdownBucket): number {
    const cur = this.currency();
    const entry = (b.byCurrency ?? []).find((c) => c.currency === cur) ?? b.byCurrency?.[0];
    return entry?.totalSpentCents ?? 0;
  }

  private bars(buckets: PurchasesBreakdownBucket[], labelPrefix?: string): Bar[] {
    const rows = buckets.map((b) => ({
      label: labelPrefix ? this.vocab.label(labelPrefix, b.key) || b.label || b.key || '—' : b.label || b.key || '—',
      value: this.bucketValue(b),
    }));
    const max = Math.max(1, ...rows.map((r) => r.value));
    return rows.map((r) => ({ ...r, pct: Math.round((r.value / max) * 100) }));
  }

  readonly brandBars = computed(() => this.bars(this.byBrand()));
  readonly platformBars = computed(() => this.bars(this.byPlatform()));
  readonly categoryBars = computed(() => this.bars(this.byCategory()));
  readonly cashbackBars = computed(() => this.bars(this.byCashback(), 'vocab.cashbackStatus.'));
  readonly monthBars = computed(() => this.bars(this.byMonth()));

  /** Histogram: bar height as a share of the busiest price bucket (by count). */
  readonly histogramBars = computed<Bar[]>(() => {
    const buckets = this.histogram();
    const max = Math.max(1, ...buckets.map((b) => b.count ?? 0));
    return buckets.map((b) => ({
      label: b.label || b.key || '—',
      value: b.count ?? 0,
      pct: Math.round(((b.count ?? 0) / max) * 100),
    }));
  });

  protected setConcentrationDim(dim: ConcentrationDim): void {
    this.concentrationDim.set(dim);
  }

  private concentrationSlices(): { slices: PurchasesConcentrationSlice[]; total: number } {
    const conc = this.concentrations()[this.concentrationDim()];
    const cur = this.currency();
    const entry = (conc?.byCurrency ?? []).find((c) => c.currency === cur) ?? conc?.byCurrency?.[0];
    return { slices: entry?.slices ?? [], total: entry?.totalSpentCents ?? 0 };
  }

  /** Pareto points: descending bars with a cumulative-share polyline overlay. */
  readonly paretoPoints = computed<ParetoPoint[]>(() => {
    const { slices, total } = this.concentrationSlices();
    if (!slices.length || total <= 0) {
      return [];
    }
    const max = Math.max(1, ...slices.map((s) => s.totalSpentCents ?? 0));
    const n = slices.length;
    let cum = 0;
    return slices.map((s, i) => {
      const value = s.totalSpentCents ?? 0;
      cum += value;
      const cumPct = Math.round((cum / total) * 100);
      return {
        label: s.label || s.key || '—',
        value,
        barPct: Math.round((value / max) * 100),
        cumPct,
        // Point coordinates for the cumulative polyline (viewBox 0 0 100 100).
        x: n === 1 ? 50 : (i / (n - 1)) * 100,
        y: 100 - cumPct,
      };
    });
  });

  readonly paretoPolyline = computed(() =>
    this.paretoPoints()
      .map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`)
      .join(' '),
  );

  protected hasBars(bars: Bar[]): boolean {
    return bars.some((b) => b.value > 0);
  }
}
