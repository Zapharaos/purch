import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';

import { WishlistsService } from '@core/api';

import { WishlistImageSource } from './wishlist-view.model';

/**
 * A wishlist image (cover, section or item). Owner images are fetched with the
 * auth header and shown through an object URL; public ones are plain
 * same-origin URLs (allowed by the CSP's img-src 'self').
 */
@Component({
  selector: 'app-wishlist-image',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-image.component.html',
})
export class WishlistImageComponent {
  private readonly api = inject(WishlistsService);

  readonly source = input.required<WishlistImageSource>();
  readonly kind = input.required<'cover' | 'section' | 'item'>();
  /** Section / item id; ignored for the cover. */
  readonly refId = input<string | undefined>();
  readonly alt = input('');
  /** Classes of the <img> (size, rounding, object-fit). */
  readonly imgClass = input('w-full h-full object-cover');

  protected readonly src = signal<string | null>(null);

  constructor() {
    effect((onCleanup) => {
      const source = this.source();
      const kind = this.kind();
      // Any uuid works for the cover: the server ignores it.
      const ref = kind === 'cover' ? '00000000-0000-0000-0000-000000000000' : this.refId();
      this.src.set(null);
      if (!ref) {
        return;
      }
      if (source.kind === 'public') {
        this.src.set(`/api/v1/public/wishlists/${encodeURIComponent(source.token)}/images/${kind}/${ref}`);
        return;
      }
      let url: string | null = null;
      // `version` busts the cache after an upload.
      void source.version;
      const sub = this.api.getWishlistImage(source.wishlistId, kind, ref).subscribe({
        next: (blob) => {
          url = URL.createObjectURL(blob);
          this.src.set(url);
        },
        error: () => this.src.set(null),
      });
      onCleanup(() => {
        sub.unsubscribe();
        if (url) {
          URL.revokeObjectURL(url);
        }
      });
    });
  }
}
