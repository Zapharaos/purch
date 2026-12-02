import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';

import { WishlistsDetail } from '@core/api';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { WishlistsWishlist } from '@core/api';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { WishlistImageComponent } from '@shared/wishlists/wishlist-image.component';
import { WishlistStore } from '@shared/wishlists/wishlist-store.service';
import { daysUntil } from '@shared/wishlists/wishlist-view.model';

import { WishlistFormDialogComponent } from './wishlist-form-dialog.component';

/** `/app/wishlists`: the user's wishlists as cards. */
@Component({
  selector: 'app-wishlists-list',
  imports: [ListSkeletonComponent, LocalDatePipe, WishlistImageComponent, WishlistFormDialogComponent, RouterLink, TranslatePipe, ButtonModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlists-list.component.html',
})
export class WishlistsListComponent implements OnInit {
  private readonly router = inject(Router);
  protected readonly store = inject(WishlistStore);

  protected readonly showForm = signal(false);
  /** Ended / archived wishlists go last. */
  protected readonly sorted = computed(() => [...this.store.wishlists()].sort((a, b) => Number(!!a.ended) - Number(!!b.ended)));

  protected daysLeft(w: WishlistsWishlist): number {
    return daysUntil(w.eventDate) ?? 0;
  }

  ngOnInit(): void {
    this.store.refresh();
  }

  protected onCreated(d: WishlistsDetail): void {
    this.store.refresh();
    if (d.id) {
      void this.router.navigate(['/app/wishlists', d.id]);
    }
  }
}
