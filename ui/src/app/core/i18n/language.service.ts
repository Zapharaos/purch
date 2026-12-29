import { inject, Injectable, signal } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { PrimeNG } from 'primeng/config';

export interface LanguageOption {
  /** ngx-translate language code (also the translation file name). */
  code: string;
  /** Human label shown in the language selector. */
  label: string;
}

export const LANGUAGES: readonly LanguageOption[] = [
  { code: 'fr', label: 'Français' },
  { code: 'en', label: 'English' },
] as const;

export const DEFAULT_LANGUAGE = 'fr';
const STORAGE_KEY = 'purch_lang';

/**
 * Localized strings for PrimeNG's built-in overlay messages (empty states,
 * search feedback…). PrimeNG doesn't read ngx-translate, so we push these into
 * its config whenever the language changes.
 */
const PRIMENG_MESSAGES: Record<string, Record<string, string>> = {
  fr: {
    emptyMessage: 'Aucun résultat',
    emptySearchMessage: 'Aucun résultat',
    emptyFilterMessage: 'Aucun résultat',
    emptySelectionMessage: 'Aucun élément sélectionné',
    searchMessage: '{0} résultats disponibles',
    selectionMessage: '{0} éléments sélectionnés',
  },
  en: {
    emptyMessage: 'No results found',
    emptySearchMessage: 'No results found',
    emptyFilterMessage: 'No results found',
    emptySelectionMessage: 'No selected item',
    searchMessage: '{0} results are available',
    selectionMessage: '{0} items selected',
  },
};

/** Persistent, signal-backed language selection. */
@Injectable({ providedIn: 'root' })
export class LanguageService {
  private readonly translate = inject(TranslateService);
  private readonly primeng = inject(PrimeNG);

  readonly languages: LanguageOption[] = [...LANGUAGES];
  private readonly _current = signal<string>(DEFAULT_LANGUAGE);
  readonly current = this._current.asReadonly();

  /** Resolve the persisted language (or default) and apply it. Call once at startup. */
  init(): void {
    const stored = this.read();
    this.use(this.isSupported(stored) ? stored! : DEFAULT_LANGUAGE);
  }

  /** Switch the active language and persist the choice. */
  use(code: string): void {
    if (!this.isSupported(code)) {
      return;
    }
    this.translate.use(code);
    this._current.set(code);
    this.persist(code);
    const messages = PRIMENG_MESSAGES[code];
    if (messages) {
      this.primeng.setTranslation(messages);
    }
    if (typeof document !== 'undefined') {
      document.documentElement.lang = code;
    }
  }

  private isSupported(code: string | null): boolean {
    return !!code && this.languages.some((l) => l.code === code);
  }

  private read(): string | null {
    return typeof localStorage !== 'undefined' ? localStorage.getItem(STORAGE_KEY) : null;
  }

  private persist(code: string): void {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(STORAGE_KEY, code);
    }
  }
}
