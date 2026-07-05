import { HttpErrorResponse } from '@angular/common/http';

/**
 * Normalized representation of a backend failure. The interceptor converts every
 * HttpErrorResponse into this shape so components never have to poke at raw
 * error bodies or headers.
 */
export interface ApiError {
  /** HTTP status code (0 for network/CORS failures). */
  status: number;
  /** kebab-case error code taken from the `message` field of the error body. */
  code?: string;
  /** Seconds to wait before retrying, parsed from the `Retry-After` header (429). */
  retryAfter?: number;
}

/** Type guard usable in component `catchError` blocks. */
export function isApiError(value: unknown): value is ApiError {
  return typeof value === 'object' && value !== null && 'status' in value;
}

/** Extracts the kebab-case error code from a standard `{ title, message }` body. */
function extractCode(body: unknown): string | undefined {
  if (typeof body === 'string') {
    const trimmed = body.trim();
    return trimmed.length ? trimmed : undefined;
  }
  if (body && typeof body === 'object') {
    // Auth endpoints use `message` (kebab-case code); admin endpoints use `error`.
    for (const key of ['message', 'error'] as const) {
      const value = (body as Record<string, unknown>)[key];
      if (typeof value === 'string' && value.trim().length) {
        return value.trim();
      }
    }
  }
  return undefined;
}

export function toApiError(err: HttpErrorResponse): ApiError {
  const rawRetryAfter = err.headers?.get('Retry-After');
  const retryAfter = rawRetryAfter != null ? Number(rawRetryAfter) : undefined;

  return {
    status: err.status,
    code: extractCode(err.error),
    retryAfter: retryAfter != null && Number.isFinite(retryAfter) ? retryAfter : undefined,
  };
}
