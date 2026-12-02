import { ChangeDetectionStrategy, Component, computed, input, signal } from '@angular/core';
import { TranslatePipe } from '@ngx-translate/core';

import { WishlistsPublicItem } from '@core/api';
import { MoneyPipe } from '@shared/money/money.pipe';

import { HeartIconComponent } from './heart-icon.component';
import { WishlistImageComponent } from './wishlist-image.component';
import { WishlistImageSource } from './wishlist-view.model';

/**
 * One wished item as a card: image, title, price, tags, availability and a
 * link card to the shop. Actions (reserve, edit…) are projected.
 */
@Component({
  selector: 'app-wishlist-item-card',
  imports: [HeartIconComponent, MoneyPipe, TranslatePipe, WishlistImageComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-item-card.component.html',
  host: { class: 'block' },
})
export class WishlistItemCardComponent {
  readonly item = input.required<WishlistsPublicItem>();
  readonly source = input.required<WishlistImageSource>();
  /** Hide reservation state (owner in surprise mode). */
  readonly hideAvailability = input(false);

  protected readonly faviconFailed = signal(false);
  /** Stored favicon of the shop (served same-origin, see GetLinkFavicon). */
  protected readonly faviconUrl = computed(() => {
    const d = this.item().linkDomain;
    return d ? `/api/v1/public/favicons/${encodeURIComponent(d)}` : '';
  });

  /** Names of who reserved (public page, surprise mode off). */
  protected readonly reservedBy = computed(() => this.item().reservedBy ?? []);
  protected readonly quantity = computed(() => this.item().quantity ?? 1);
  protected readonly reserved = computed(() => this.item().reservedQty ?? 0);
  protected readonly left = computed(() => Math.max(this.quantity() - this.reserved(), 0));
  protected readonly percent = computed(() =>
    this.quantity() > 0 ? Math.min(100, Math.round((this.reserved() / this.quantity()) * 100)) : 0,
  );
  protected readonly unavailable = computed(() => !!this.item().purchasedAt || (!this.hideAvailability() && !!this.item().full));
}
