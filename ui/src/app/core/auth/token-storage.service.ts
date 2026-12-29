import { Injectable } from '@angular/core';

/**
 * Abstraction over JWT persistence so the storage strategy can be swapped
 * (e.g. in-memory only) without touching the rest of the auth stack.
 */
export abstract class TokenStorage {
  abstract get(): string | null;
  abstract set(token: string): void;
  abstract clear(): void;
}

const TOKEN_KEY = 'purch_token';

/**
 * Default strategy: persists the JWT in localStorage.
 *
 * XSS trade-off: localStorage survives reloads and is simple, but it is
 * readable by any script running on the page, so a successful XSS injection
 * can exfiltrate the token. The mitigation here is a strict CSP + no untrusted
 * third-party scripts. For a stronger posture, swap this provider for
 * {@link InMemoryTokenStorage} (token lost on reload) or move to httpOnly
 * cookies (requires a cookie-based backend, which this API does not use).
 */
@Injectable()
export class LocalStorageTokenStorage extends TokenStorage {
  private get available(): boolean {
    return typeof localStorage !== 'undefined';
  }

  override get(): string | null {
    return this.available ? localStorage.getItem(TOKEN_KEY) : null;
  }

  override set(token: string): void {
    if (this.available) {
      localStorage.setItem(TOKEN_KEY, token);
    }
  }

  override clear(): void {
    if (this.available) {
      localStorage.removeItem(TOKEN_KEY);
    }
  }
}

/**
 * Alternative strategy: keeps the JWT in memory only. Immune to persistent
 * XSS token theft but the session does not survive a page reload.
 */
@Injectable()
export class InMemoryTokenStorage extends TokenStorage {
  private token: string | null = null;

  override get(): string | null {
    return this.token;
  }

  override set(token: string): void {
    this.token = token;
  }

  override clear(): void {
    this.token = null;
  }
}
