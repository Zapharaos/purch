/**
 * Currencies the backend can convert into (ECB reference rates served by
 * Frankfurter — see fx.provider in the backend config). Used for the analytics
 * base-currency setting; purchases themselves accept any ISO code.
 */
export const BASE_CURRENCIES: readonly string[] = [
  'EUR', 'USD', 'GBP', 'CHF', 'CAD', 'AUD', 'JPY', 'CNY', 'SEK', 'NOK', 'DKK',
  'PLN', 'CZK', 'HUF', 'RON', 'BGN', 'ISK', 'TRY', 'BRL', 'MXN', 'INR', 'KRW',
  'SGD', 'HKD', 'NZD', 'ZAR', 'ILS', 'THB', 'IDR', 'MYR', 'PHP',
];

/** "EUR — Euro" (localized currency name when the runtime supports it). */
export function currencyLabel(code: string, locale: string): string {
  try {
    const name = new Intl.DisplayNames([locale], { type: 'currency' }).of(code);
    return name && name !== code ? `${code} — ${name}` : code;
  } catch {
    return code;
  }
}
