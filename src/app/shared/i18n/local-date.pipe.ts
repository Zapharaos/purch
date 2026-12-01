import { formatDate } from '@angular/common';
import { inject, Pipe, PipeTransform } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { DateFormatService } from '@core/i18n/date-format.service';
import { localeForLang } from '@shared/money/money';

/**
 * Locale-aware replacement for Angular's `date` pipe: formats with the *active*
 * UI language (fr/en, registered in app.config) instead of the static LOCALE_ID,
 * so dates read "27 oct. 2026" in French. Impure, like the `money` pipe, so
 * dates re-render when the language changes.
 *
 * Usage: `{{ purchase.purchasedAt | localDate: 'mediumDate' }}`.
 */
@Pipe({ name: 'localDate', pure: false })
export class LocalDatePipe implements PipeTransform {
  private readonly translate = inject(TranslateService);
  private readonly dateFormat = inject(DateFormatService);

  transform(value: string | number | Date | null | undefined, format = 'mediumDate'): string | null {
    if (value === null || value === undefined || value === '') {
      return null;
    }
    const lang = this.translate.currentLang ?? this.translate.getDefaultLang();
    try {
      return formatDate(value, this.dateFormat.resolve(format), localeForLang(lang));
    } catch {
      return null;
    }
  }
}
