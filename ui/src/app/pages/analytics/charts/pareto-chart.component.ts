import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { UIChart } from 'primeng/chart';

import { PurchasesConcentration } from '@core/api';

import { ChartThemeService } from './chart-theme.service';

export type ConcentrationDim = 'broker' | 'brand' | 'category';

interface ParetoPoint {
  label: string;
  value: number;
  cumPct: number;
}

const DIM_LABEL: Record<ConcentrationDim, string> = {
  broker: 'analytics.concentration.byBroker',
  brand: 'analytics.concentration.byBrand',
  category: 'analytics.concentration.byCategory',
};

/**
 * Spending concentration (Pareto): top references by spend as bars plus the
 * cumulative share as a line, switchable between broker, brand and category.
 */
@Component({
  selector: 'app-pareto-chart',
  imports: [TranslatePipe, UIChart],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pareto-chart.component.html',
  styles: [
    `
      /* Chart.js responsive container: absolutely fill the fixed-height wrapper. */
      :host ::ng-deep p-chart {
        display: block;
        position: absolute !important;
        inset: 0;
      }
      :host ::ng-deep p-chart canvas {
        display: block;
      }
    `,
  ],
})
export class ParetoChartComponent {
  private readonly chart = inject(ChartThemeService);
  private readonly translate = inject(TranslateService);

  readonly concentrations = input.required<Record<ConcentrationDim, PurchasesConcentration | null>>();
  /** Every currency converted into the base currency. */
  readonly baseView = input(false);
  /** The selected currency, outside the base view. */
  readonly currency = input<string>();

  protected readonly dims: ConcentrationDim[] = ['broker', 'brand', 'category'];
  protected readonly dimLabel = DIM_LABEL;
  protected readonly dim = signal<ConcentrationDim>('broker');

  private readonly current = computed(() => this.concentrations()[this.dim()]);

  /** Base view: the base-currency ranking; otherwise the selected currency's own. */
  private readonly entry = computed(() => {
    const conc = this.current();
    return this.baseView()
      ? (conc?.base ?? conc?.byCurrency?.[0])
      : (conc?.byCurrency ?? []).find((c) => c.currency === this.currency());
  });

  protected readonly entryCurrency = computed(() => this.entry()?.currency);

  /** Base view without a base ranking (FX off): the chart shows one currency only. */
  protected readonly fallback = computed(() => this.baseView() && !this.current()?.base && !!this.entry());

  /**
   * Spend with no reference for the dimension (no cashbacker, no brand…). It is
   * not a "reference" to rank: kept out of the chart so it does not crush the
   * real ones, and reported as a note.
   */
  protected readonly unknownCents = computed(() =>
    (this.entry()?.slices ?? []).filter((s) => isUnknown(s)).reduce((n, s) => n + (s.totalSpentCents ?? 0), 0),
  );
  protected readonly unknownLabel = computed(() => this.chart.money(this.unknownCents(), this.entryCurrency()));

  protected readonly points = computed<ParetoPoint[]>(() => {
    const slices = (this.entry()?.slices ?? []).filter((s) => !isUnknown(s));
    const total = slices.reduce((n, s) => n + (s.totalSpentCents ?? 0), 0);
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

  protected readonly data = computed(() => {
    const p = this.chart.palette();
    const pts = this.points();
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
          borderColor: p.accent,
          backgroundColor: p.accent,
          borderWidth: 2,
          tension: 0.25,
          pointRadius: 4,
          pointHoverRadius: 6,
          fill: false,
          yAxisID: 'y1',
          order: 1,
        },
      ],
    };
  });

  protected readonly options = computed(() => {
    const p = this.chart.palette();
    const money = (v: number) => this.chart.money(v, this.entryCurrency());
    return {
      maintainAspectRatio: false,
      animation: false as const,
      interaction: { intersect: false, mode: 'index' as const },
      plugins: {
        legend: { labels: { color: p.text } },
        tooltip: {
          callbacks: {
            label: (ctx: { dataset: { yAxisID?: string }; parsed: { y: number } }) =>
              ctx.dataset.yAxisID === 'y1' ? `${ctx.parsed.y}%` : money(ctx.parsed.y),
          },
        },
      },
      scales: {
        x: { ticks: { color: p.muted }, grid: { color: 'transparent' } },
        y: {
          position: 'left' as const,
          beginAtZero: true,
          ticks: { color: p.muted, callback: (v: unknown) => money(Number(v)) },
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

/** The bucket of purchases without a reference for the dimension. */
function isUnknown(s: { key?: string; others?: boolean }): boolean {
  return !s.others && !s.key;
}
