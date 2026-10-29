/**
 * Calendar-date helpers. The API's date fields (purchasedAt, expectedRefundAt,
 * returnDeadline, warrantyUntil, refundedAt, soldAt, nextOccurrenceAt, endAt…) are
 * plain days ("YYYY-MM-DD"), while the date pickers work with local `Date`s at
 * local midnight. `Date.toISOString()` would shift them to UTC — e.g. 28 Oct at
 * 00:00 in Paris becomes "2026-10-27T23:00Z", stored as the 27th — so always go
 * through these helpers.
 */

const pad = (n: number) => String(n).padStart(2, '0');

/** Local `Date` → "YYYY-MM-DD" (undefined when empty). */
export function toCalendarDate(d: Date | null | undefined): string | undefined {
  if (!d || isNaN(d.getTime())) {
    return undefined;
  }
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** "YYYY-MM-DD" (or an RFC 3339 timestamp) → local `Date` at local midnight of that day. */
export function fromCalendarDate(s: string | null | undefined): Date | null {
  const m = s ? /^(\d{4})-(\d{2})-(\d{2})/.exec(s) : null;
  return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])) : null;
}

/** Today at local midnight. */
export function today(): Date {
  const now = new Date();
  return new Date(now.getFullYear(), now.getMonth(), now.getDate());
}

/** A copy of `d` shifted by whole days / months / years (calendar arithmetic). */
export function addToDate(d: Date, { days = 0, months = 0, years = 0 }: { days?: number; months?: number; years?: number }): Date {
  return new Date(d.getFullYear() + years, d.getMonth() + months, d.getDate() + days);
}

/** Whole days from today to `s` (negative when past), or null when empty. */
export function daysUntil(s: string | null | undefined): number | null {
  const d = fromCalendarDate(s);
  return d ? Math.round((d.getTime() - today().getTime()) / 86_400_000) : null;
}
