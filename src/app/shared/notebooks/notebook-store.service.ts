import { computed, inject, Injectable, signal } from '@angular/core';

import { NotebooksService, NotebooksSummary } from '@core/api';

/**
 * Session cache of the user's notebooks (cards with their totals), shared by the
 * notebook pages, the purchase-list filter and the "file in a notebook" dialog.
 * `load()` fetches once; `refresh()` re-fetches after a change.
 */
@Injectable({ providedIn: 'root' })
export class NotebookStore {
  private readonly api = inject(NotebooksService);

  private readonly _notebooks = signal<NotebooksSummary[]>([]);
  private readonly _loaded = signal(false);
  private readonly _loading = signal(false);

  readonly notebooks = this._notebooks.asReadonly();
  readonly loaded = this._loaded.asReadonly();
  readonly loading = this._loading.asReadonly();
  /** Notebooks not archived, for pickers. */
  readonly active = computed(() => this._notebooks().filter((n) => !n.archivedAt));

  load(): void {
    if (!this._loaded() && !this._loading()) {
      this.refresh();
    }
  }

  refresh(): void {
    this._loading.set(true);
    this.api.listNotebooks().subscribe({
      next: (list) => {
        this._notebooks.set(list ?? []);
        this._loaded.set(true);
        this._loading.set(false);
      },
      error: () => this._loading.set(false),
    });
  }
}
