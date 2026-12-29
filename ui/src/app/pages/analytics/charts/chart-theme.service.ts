import { computed, inject, Injectable } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { ThemeService } from '@core/theme/theme.service';
import { formatMoney, localeForLang } from '@shared/money/money';

/** One bar of a chart: a label and its value (cents for money charts). */
export interface Bar {
  label: string;
  value: number;
  /** Full label for tooltips when `label` is shortened (e.g. "août 2024"). */
  title?: string;
  /** The "not set" bucket (no brand, no platform…): kept out of the ranking. */
  unknown?: boolean;
}

/** Append an alpha byte to a `#rrggbb` colour; leaves other formats untouched. */
function withAlpha(color: string, alphaHex: string): string {
  return /^#[0-9a-fA-F]{6}$/.test(color) ? color + alphaHex : color;
}

/**
 * Chart colours read from the Aura CSS variables (so charts follow the light/dark
 * toggle) and money formatting for axes and tooltips.
 */
@Injectable({ providedIn: 'root' })
export class ChartThemeService {
  private readonly theme = inject(ThemeService);
  private readonly translate = inject(TranslateService);

  readonly palette = computed(() => {
    this.theme.isDark(); // re-read the CSS variables on theme toggle
    const cs = getComputedStyle(document.documentElement);
    const read = (name: string, fallback: string) => cs.getPropertyValue(name).trim() || fallback;
    const primary = read('--p-primary-color', '#10b981');
    return {
      primary,
      bar: withAlpha(primary, 'cc'),
      barSoft: withAlpha(primary, 'b3'),
      /** Contrasting colour for a second series (amber), distinct from the bars. */
      accent: read('--p-amber-500', '#f59e0b'),
      text: read('--p-text-color', '#334155'),
      muted: read('--p-text-muted-color', '#94a3b8'),
      grid: read('--p-content-border-color', 'rgba(148,163,184,0.25)'),
    };
  });

  money(cents: number, currency: string | undefined): string {
    const lang = this.translate.currentLang ?? this.translate.getDefaultLang();
    return formatMoney(cents, currency, localeForLang(lang));
  }
}
