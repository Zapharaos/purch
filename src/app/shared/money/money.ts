/**
 * Money helpers. All monetary amounts are integer **cents** on the API
 * (`priceCents`, `cashbackCents`, `finalCostCents`, …) paired with an ISO
 * `currency` (e.g. "EUR"). Form inputs are in the main unit (€) and must be
 * converted back to cents before sending.
 */

const DEFAULT_CURRENCY = 'EUR';

/** Map an ngx-translate language code to a BCP-47 locale for Intl formatting. */
export function localeForLang(lang: string | undefined): string {
  switch (lang) {
    case 'fr':
      return 'fr-FR';
    case 'en':
      return 'en-US';
    default:
      return lang || 'en-US';
  }
}

/** Format integer cents as a localized currency string, e.g. 1990 -> "19,90 €". */
export function formatMoney(
  cents: number | undefined | null,
  currency: string | undefined | null,
  locale: string,
): string {
  const value = (cents ?? 0) / 100;
  try {
    return new Intl.NumberFormat(locale, {
      style: 'currency',
      currency: currency || DEFAULT_CURRENCY,
    }).format(value);
  } catch {
    // Unknown currency code — fall back to a plain number with the raw code.
    return `${value.toFixed(2)} ${currency ?? ''}`.trim();
  }
}

/** Convert integer cents to a main-unit number (e.g. 1990 -> 19.9). */
export function centsToUnit(cents: number | undefined | null): number | null {
  return cents == null ? null : cents / 100;
}

/** Convert a main-unit number to integer cents (e.g. 19.9 -> 1990). */
export function unitToCents(unit: number | undefined | null): number | undefined {
  return unit == null ? undefined : Math.round(unit * 100);
}
