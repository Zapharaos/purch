import { Injectable, signal } from '@angular/core';

export type ThemePreference = 'light' | 'dark' | 'system';

const STORAGE_KEY = 'purch_theme';

/**
 * Manages the light/dark/system theme by toggling the `.dark` class on
 * <html> (which drives both Tailwind and the PrimeNG Aura dark selector).
 * The initial class is set by an inline script in index.html to avoid a flash.
 */
@Injectable({ providedIn: 'root' })
export class ThemeService {
  private readonly _preference = signal<ThemePreference>('system');
  private readonly _isDark = signal(false);

  readonly preference = this._preference.asReadonly();
  readonly isDark = this._isDark.asReadonly();

  private media?: MediaQueryList;

  /** Resolve the persisted preference and start reacting to system changes. */
  init(): void {
    this._preference.set(this.read() ?? 'system');
    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
      this.media = window.matchMedia('(prefers-color-scheme: dark)');
      this.media.addEventListener('change', () => {
        if (this._preference() === 'system') {
          this.apply();
        }
      });
    }
    this.apply();
  }

  set(preference: ThemePreference): void {
    this._preference.set(preference);
    this.persist(preference);
    this.apply();
  }

  private apply(): void {
    const systemDark = this.media?.matches ?? false;
    const pref = this._preference();
    const dark = pref === 'dark' || (pref === 'system' && systemDark);
    this._isDark.set(dark);
    if (typeof document !== 'undefined') {
      document.documentElement.classList.toggle('dark', dark);
    }
  }

  private read(): ThemePreference | null {
    if (typeof localStorage === 'undefined') {
      return null;
    }
    const value = localStorage.getItem(STORAGE_KEY);
    return value === 'light' || value === 'dark' || value === 'system' ? value : null;
  }

  private persist(preference: ThemePreference): void {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(STORAGE_KEY, preference);
    }
  }
}
