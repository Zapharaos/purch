import { inject, Injectable, signal } from '@angular/core';

import { WishlistsService, WishlistsWishlist } from '@core/api';

/**
 * Session cache of the user's wishlists. `load()` fetches once; `refresh()`
 * re-fetches after a change.
 */
@Injectable({ providedIn: 'root' })
export class WishlistStore {
  private readonly api = inject(WishlistsService);

  private readonly _wishlists = signal<WishlistsWishlist[]>([]);
  private readonly _loaded = signal(false);
  private readonly _loading = signal(false);

  readonly wishlists = this._wishlists.asReadonly();
  readonly loaded = this._loaded.asReadonly();
  readonly loading = this._loading.asReadonly();

  load(): void {
    if (!this._loaded() && !this._loading()) {
      this.refresh();
    }
  }

  refresh(): void {
    this._loading.set(true);
    this.api.listWishlists().subscribe({
      next: (list) => {
        this._wishlists.set(list ?? []);
        this._loaded.set(true);
        this._loading.set(false);
      },
      error: () => this._loading.set(false),
    });
  }
}
