import { computed, inject, Injectable, signal } from '@angular/core';

import { LanguageService } from './language.service';

export type DateFormatPreference = 'auto' | 'dmy' | 'mdy' | 'iso' | 'dMonY';

export const DATE_FORMAT_OPTIONS: readonly { value: DateFormatPreference; labelKey: string }[] = [
  { value: 'auto', labelKey: 'settings.dateFormatAuto' },
  { value: 'dmy', labelKey: 'settings.dateFormatDmy' },
  { value: 'mdy', labelKey: 'settings.dateFormatMdy' },
  { value: 'iso', labelKey: 'settings.dateFormatIso' },
  { value: 'dMonY', labelKey: 'settings.dateFormatDMonY' },
];

const STORAGE_KEY = 'purch_date_format';

/** Angular `formatDate` date-part pattern per preference (`null` = locale default). */
const ANGULAR_PATTERNS: Record<DateFormatPreference, string | null> = {
  auto: null,
  dmy: 'dd/MM/yyyy',
  mdy: 'MM/dd/yyyy',
  iso: 'yyyy-MM-dd',
  dMonY: 'd MMM yyyy',
};

/** PrimeNG datepicker `dateFormat` per preference (`yy` = 4-digit year there). */
const PRIMENG_PATTERNS: Record<Exclude<DateFormatPreference, 'auto'>, string> = {
  dmy: 'dd/mm/yy',
  mdy: 'mm/dd/yy',
  iso: 'yy-mm-dd',
  dMonY: 'd M yy',
};

/** Persistent (localStorage), signal-backed date display format preference. */
@Injectable({ providedIn: 'root' })
export class DateFormatService {
  private readonly lang = inject(LanguageService).current;

  private readonly _preference = signal<DateFormatPreference>(this.read());
  readonly preference = this._preference.asReadonly();

  /** Datepicker `dateFormat` matching the preference (locale-based for `auto`). */
  readonly pickerFormat = computed(() => {
    const p = this._preference();
    if (p === 'auto') {
      return this.lang() === 'en' ? PRIMENG_PATTERNS.mdy : PRIMENG_PATTERNS.dmy;
    }
    return PRIMENG_PATTERNS[p];
  });

  set(pref: DateFormatPreference): void {
    this._preference.set(pref);
    try {
      localStorage.setItem(STORAGE_KEY, pref);
    } catch {
      /* storage unavailable */
    }
  }

  /**
   * Resolve an Angular date format (`mediumDate`, `short`, `medium`…) through the
   * preference: date-only formats become the chosen pattern; formats with a time
   * part keep a time suffix. `auto` returns the format untouched.
   */
  resolve(format: string): string {
    const pattern = ANGULAR_PATTERNS[this._preference()];
    if (!pattern) {
      return format;
    }
    switch (format) {
      case 'short':
        return `${pattern} HH:mm`;
      case 'medium':
        return `${pattern} HH:mm:ss`;
      case 'mediumDate':
      case 'shortDate':
      case 'longDate':
        return pattern;
      default:
        return format;
    }
  }

  private read(): DateFormatPreference {
    try {
      const v = localStorage.getItem(STORAGE_KEY);
      if (v && DATE_FORMAT_OPTIONS.some((o) => o.value === v)) {
        return v as DateFormatPreference;
      }
    } catch {
      /* storage unavailable */
    }
    return 'auto';
  }
}
