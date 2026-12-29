import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { UIChart } from 'primeng/chart';

import { Bar, ChartThemeService } from './chart-theme.service';

/** A titled card with a bar chart of amounts (vertical or horizontal), or an empty message. */
@Component({
  selector: 'app-money-bar-chart',
  imports: [TranslatePipe, UIChart],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './money-bar-chart.component.html',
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
export class MoneyBarChartComponent {
  private readonly chart = inject(ChartThemeService);
  private readonly translate = inject(TranslateService);

  /** Translation key of the card title. */
  readonly title = input.required<string>();
  readonly bars = input.required<Bar[]>();
  readonly currency = input<string>();
  readonly horizontal = input(false);
  readonly heightClass = input('h-56');
  /**
   * Horizontal rankings: keep the N biggest bars and fold the rest into
   * "Others", sorted by amount. 0 keeps every bar in its given order.
   */
  readonly topN = input(0);

  /** Amount of the "not set" bucket, shown as a note instead of a bar. */
  protected readonly unknownCents = computed(() =>
    this.bars().filter((b) => b.unknown).reduce((n, b) => n + b.value, 0),
  );
  protected readonly unknownLabel = computed(() => this.chart.money(this.unknownCents(), this.currency()));

  /** The bars actually drawn. */
  protected readonly shown = computed<Bar[]>(() => {
    const known = this.bars().filter((b) => !b.unknown);
    const n = this.topN();
    if (!n) {
      return known;
    }
    const sorted = known.filter((b) => b.value > 0).sort((a, b) => b.value - a.value);
    if (sorted.length <= n + 1) {
      return sorted;
    }
    const rest = sorted.slice(n);
    return [
      ...sorted.slice(0, n),
      {
        label: this.translate.instant('analytics.chart.othersCount', { count: rest.length }),
        value: rest.reduce((t, b) => t + b.value, 0),
      },
    ];
  });

  protected readonly empty = computed(() => !this.shown().some((b) => b.value > 0));

  /** Horizontal charts grow with their bar count so labels never overlap. */
  protected readonly heightPx = computed(() => (this.horizontal() ? Math.max(160, this.shown().length * 30 + 48) : null));

  protected readonly data = computed(() => {
    const bars = this.shown();
    return {
      labels: bars.map((b) => b.label),
      datasets: [
        {
          label: this.translate.instant('analytics.chart.spend'),
          data: bars.map((b) => b.value),
          backgroundColor: this.chart.palette().bar,
          borderRadius: 6,
          maxBarThickness: 44,
        },
      ],
    };
  });

  protected readonly options = computed(() => {
    const p = this.chart.palette();
    const horizontal = this.horizontal();
    const money = (v: number) => this.chart.money(v, this.currency());
    const valueTick = { color: p.muted, callback: (v: unknown) => money(Number(v)) };
    const shown = this.shown();
    // Vertical (time) axis: horizontal labels, thinned out to what fits.
    const labelTick = horizontal
      ? { color: p.muted, autoSkip: false as const, callback: (_: unknown, i: number) => truncate(shown[i]?.label ?? '', 22) }
      : { color: p.muted, autoSkip: true as const, maxRotation: 0, minRotation: 0, autoSkipPadding: 12 };
    return {
      indexAxis: horizontal ? ('y' as const) : ('x' as const),
      maintainAspectRatio: false,
      animation: false as const,
      plugins: {
        legend: { display: false },
        tooltip: {
          callbacks: {
            title: (items: { dataIndex: number }[]) => {
              const b = shown[items[0]?.dataIndex ?? -1];
              return b ? (b.title ?? b.label) : '';
            },
            label: (ctx: { parsed: { x: number; y: number } }) => money(horizontal ? ctx.parsed.x : ctx.parsed.y),
          },
        },
      },
      scales: {
        x: { ticks: horizontal ? valueTick : labelTick, grid: { color: horizontal ? p.grid : 'transparent' } },
        y: { ticks: horizontal ? labelTick : valueTick, grid: { color: horizontal ? 'transparent' : p.grid } },
      },
    };
  });
}

function truncate(s: string, max: number): string {
  return s.length > max ? s.slice(0, max - 1) + '…' : s;
}
