import { Injectable, InjectionToken, Signal, signal } from '@angular/core';

const HIDE_ALL_KEY = 'purch_hide_amounts';
const HIDDEN_NOTEBOOKS_KEY = 'purch_hidden_notebook_amounts';

/** Replacement shown instead of a masked amount. */
export const MASKED_AMOUNT = '••••';

/**
 * Global "hide amounts" switch, read by `formatMoney` so every amount in the app
 * (pipes, charts, KPI tiles) is masked at once. Module-level so the plain
 * `formatMoney` function can read it without DI; reading it inside a template or a
 * `computed` makes the view re-render when it flips.
 */
export const amountsHidden = signal<boolean>(readBool(HIDE_ALL_KEY));

/**
 * Per-device privacy preferences for amounts: hide everything, or only the
 * amounts of specific notebooks (on their card and inside the notebook).
 */
@Injectable({ providedIn: 'root' })
export class AmountPrivacyService {
  readonly hideAll = amountsHidden.asReadonly();

  private readonly _hiddenNotebooks = signal<ReadonlySet<string>>(new Set(readList(HIDDEN_NOTEBOOKS_KEY)));
  readonly hiddenNotebooks = this._hiddenNotebooks.asReadonly();

  setHideAll(value: boolean): void {
    amountsHidden.set(value);
    write(HIDE_ALL_KEY, JSON.stringify(value));
  }

  toggleHideAll(): void {
    this.setHideAll(!amountsHidden());
  }

  isNotebookHidden(id: string | null | undefined): boolean {
    return !!id && this._hiddenNotebooks().has(id);
  }

  toggleNotebook(id: string | null | undefined): void {
    if (!id) {
      return;
    }
    const next = new Set(this._hiddenNotebooks());
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }
    this._hiddenNotebooks.set(next);
    write(HIDDEN_NOTEBOOKS_KEY, JSON.stringify([...next]));
  }
}

/**
 * Scoped mask for the `money` pipe: a page provides it to hide every amount it
 * (and its child components) renders, e.g. a notebook whose amounts are hidden.
 */
export const MONEY_MASK = new InjectionToken<Signal<boolean>>('MONEY_MASK');

/**
 * Component-level provider of a writable scoped mask; the component injects it
 * back with `inject(MONEY_MASK, { self: true }) as WritableSignal<boolean>` and
 * sets it (e.g. from its notebook id).
 */
export function provideMoneyMask() {
  return { provide: MONEY_MASK, useFactory: () => signal(false) };
}

function readBool(key: string): boolean {
  try {
    return typeof localStorage !== 'undefined' && localStorage.getItem(key) === 'true';
  } catch {
    return false;
  }
}

function readList(key: string): string[] {
  try {
    const parsed = JSON.parse((typeof localStorage !== 'undefined' && localStorage.getItem(key)) || '[]');
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

function write(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    /* storage unavailable: preference lasts for the session only */
  }
}
