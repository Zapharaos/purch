import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';

import { WishlistsPublicItem } from '@core/api';

import { WishlistImageComponent } from './wishlist-image.component';
import { WishlistItemCardComponent } from './wishlist-item-card.component';
import { daysUntil, groupBySection, WishlistImageSource, WishlistViewModel } from './wishlist-view.model';

/**
 * A wishlist as its guests see it: cover, header, countdown, tag filter and
 * the items grouped by section. Used by the public page (`mode = 'public'`)
 * and by the owner's "public view" preview (`mode = 'preview'`, where actions
 * are disabled).
 */
@Component({
  selector: 'app-wishlist-view',
  imports: [TranslatePipe, ButtonModule, WishlistImageComponent, WishlistItemCardComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-view.component.html',
})
export class WishlistViewComponent {
  readonly wishlist = input.required<WishlistViewModel>();
  readonly source = input.required<WishlistImageSource>();
  readonly mode = input<'public' | 'preview'>('public');
  /** Items this browser reserved (item id → release token). */
  readonly mine = input<Record<string, string>>({});

  readonly reserve = output<WishlistsPublicItem>();
  readonly release = output<WishlistsPublicItem>();

  protected readonly activeTag = signal<string | null>(null);

  protected readonly accent = computed(() => this.wishlist().themeColor || '');
  protected readonly days = computed(() => daysUntil(this.wishlist().eventDate));
  protected readonly groups = computed(() => {
    const tag = this.activeTag();
    const w = this.wishlist();
    const items = tag ? w.items.filter((it) => it.tags?.includes(tag)) : w.items;
    return groupBySection(w.sections, items).filter((g) => g.items.length);
  });

  protected toggleTag(tag: string): void {
    this.activeTag.set(this.activeTag() === tag ? null : tag);
  }

  protected isMine(item: WishlistsPublicItem): boolean {
    return !!item.id && !!this.mine()[item.id];
  }

  protected canReserve(item: WishlistsPublicItem): boolean {
    return !this.wishlist().ended && !item.purchasedAt && !item.full;
  }
}
