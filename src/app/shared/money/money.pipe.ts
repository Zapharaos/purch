import { inject, Pipe, PipeTransform } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { formatMoney, localeForLang } from './money';

/**
 * Formats integer cents as a localized currency string. Impure (like ngx-translate's
 * own pipe) so amounts re-render when the active language — and therefore the
 * locale/number formatting — changes.
 *
 * Usage: `{{ purchase.priceCents | money: purchase.currency }}`.
 */
@Pipe({ name: 'money', pure: false })
export class MoneyPipe implements PipeTransform {
  private readonly translate = inject(TranslateService);

  transform(cents: number | undefined | null, currency: string | undefined | null): string {
    const lang = this.translate.currentLang ?? this.translate.getDefaultLang();
    return formatMoney(cents, currency, localeForLang(lang));
  }
}
