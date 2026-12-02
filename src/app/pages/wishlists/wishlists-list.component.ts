import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';

import { WishlistsDetail } from '@core/api';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { WishlistStore } from '@shared/wishlists/wishlist-store.service';

import { WishlistFormDialogComponent } from './wishlist-form-dialog.component';

/** `/app/wishlists`: the user's wishlists as cards. */
@Component({
  selector: 'app-wishlists-list',
  imports: [ListSkeletonComponent, WishlistFormDialogComponent, RouterLink, TranslatePipe, ButtonModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlists-list.component.html',
})
export class WishlistsListComponent implements OnInit {
  private readonly router = inject(Router);
  protected readonly store = inject(WishlistStore);

  protected readonly showForm = signal(false);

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
