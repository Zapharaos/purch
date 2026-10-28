/** Where an authenticated user lands by default (after login, SSO, or a denied route). */
export const HOME_URL = '/app/dashboard';

/**
 * Returns `raw` when it is a safe in-app path (single leading slash, not an
 * auth page), otherwise HOME_URL. Guards against open redirects such as
 * `//evil.example` or absolute URLs smuggled through `?returnUrl=`.
 */
export function safeReturnUrl(raw: string | null | undefined): string {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//') || raw.startsWith('/\\')) {
    return HOME_URL;
  }
  if (/^\/(login|register|auth)(\/|\?|$)/.test(raw)) {
    return HOME_URL;
  }
  return raw;
}
