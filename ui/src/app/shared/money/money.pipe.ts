import { inject, Pipe, PipeTransform } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { MASKED_AMOUNT, MONEY_MASK } from './amount-privacy.service';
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
  /** Mask provided by an enclosing page (e.g. a notebook with hidden amounts). */
  private readonly mask = inject(MONEY_MASK, { optional: true });

  /** `hidden` masks this one amount (e.g. a hidden notebook's card in a list). */
  transform(cents: number | undefined | null, currency: string | undefined | null, hidden = false): string {
    if (hidden || this.mask?.()) {
      return MASKED_AMOUNT;
    }
    const lang = this.translate.currentLang ?? this.translate.getDefaultLang();
    return formatMoney(cents, currency, localeForLang(lang));
  }
}
