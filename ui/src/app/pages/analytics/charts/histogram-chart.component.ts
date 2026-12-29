import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { UIChart } from 'primeng/chart';

import { Bar, ChartThemeService } from './chart-theme.service';

/** Distribution of purchase amounts: number of purchases per price tier. */
@Component({
  selector: 'app-histogram-chart',
  imports: [TranslatePipe, UIChart],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './histogram-chart.component.html',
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
export class HistogramChartComponent {
  private readonly chart = inject(ChartThemeService);
  private readonly translate = inject(TranslateService);

  /** One bar per price tier; values are purchase counts. */
  readonly bars = input.required<Bar[]>();

  protected readonly data = computed(() => {
    const bars = this.bars();
    return {
      labels: bars.map((b) => b.label),
      datasets: [
        {
          label: this.translate.instant('analytics.chart.count'),
          data: bars.map((b) => b.value),
          backgroundColor: this.chart.palette().barSoft,
          borderRadius: 6,
        },
      ],
    };
  });

  protected readonly options = computed(() => {
    const p = this.chart.palette();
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
}
