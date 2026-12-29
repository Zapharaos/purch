/**
 * Soft-lock helpers. `lockedUntil` is not part of the generated UsersUser model
 * yet, so it is read defensively — present it when the backend exposes it.
 */
export function lockedUntil(user: unknown): string | null {
  const value = (user as { lockedUntil?: string | null } | null)?.lockedUntil;
  return value ?? null;
}

/** True when the account is currently soft-locked (lockedUntil is in the future). */
export function isLocked(user: unknown): boolean {
  const until = lockedUntil(user);
  return !!until && new Date(until).getTime() > Date.now();
}
