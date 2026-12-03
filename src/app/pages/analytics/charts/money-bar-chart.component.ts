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

  protected readonly empty = computed(() => !this.bars().some((b) => b.value > 0));

  protected readonly data = computed(() => {
    const bars = this.bars();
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
    const labelTick = { color: p.muted, autoSkip: false as const };
    return {
      indexAxis: horizontal ? ('y' as const) : ('x' as const),
      maintainAspectRatio: false,
      animation: false as const,
      plugins: {
        legend: { display: false },
        tooltip: {
          callbacks: {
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
