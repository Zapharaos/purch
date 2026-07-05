import { TranslateService } from '@ngx-translate/core';

import { ApiError } from '@core/auth';

/** Translation key for a backend error code, e.g. `email-already-exists` -> `errors.email-already-exists`. */
export function errorMessageKey(code: string): string {
  return `errors.${code}`;
}

/**
 * Maps a backend error code to a localized message. Always prefers the server
 * code; falls back to a generic message when the code is missing or has no
 * translation. Mirrors the `errorMessage(code)` helper described in the spec.
 */
export function errorMessage(
  translate: TranslateService,
  code: string | undefined,
  fallbackKey = 'errors.generic',
): string {
  if (code) {
    const key = errorMessageKey(code);
    const translated = translate.instant(key);
    if (translated !== key) {
      return translated;
    }
  }
  return translate.instant(fallbackKey);
}

/** Convenience overload that resolves the message straight from an ApiError. */
export function apiErrorMessage(
  translate: TranslateService,
  error: ApiError | undefined,
  fallbackKey = 'errors.generic',
): string {
  return errorMessage(translate, error?.code, fallbackKey);
}
