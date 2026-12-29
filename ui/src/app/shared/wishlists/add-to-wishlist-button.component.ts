import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { Select } from 'primeng/select';

import { WishlistsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';

import { WishlistStore } from './wishlist-store.service';

/** Button + dialog copying a purchase into one of the user's wishlists. */
@Component({
  selector: 'app-add-to-wishlist-button',
  imports: [FormsModule, TranslatePipe, ButtonModule, Dialog, Select],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './add-to-wishlist-button.component.html',
})
export class AddToWishlistButtonComponent {
  private readonly api = inject(WishlistsService);
  private readonly store = inject(WishlistStore);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  readonly purchaseId = input.required<string>();

  protected readonly visible = signal(false);
  protected readonly saving = signal(false);
  protected readonly options = computed(() => this.store.wishlists().filter((w) => !w.ended));
  protected wishlistId: string | null = null;

  protected open(): void {
    this.store.load();
    this.wishlistId = null;
    this.visible.set(true);
  }

  protected submit(): void {
    const id = this.wishlistId;
    if (!id || this.saving()) {
      return;
    }
    this.saving.set(true);
    this.api.addWishlistItemFromPurchase(id, { purchaseId: this.purchaseId() }).subscribe({
      next: () => {
        this.saving.set(false);
        this.visible.set(false);
        this.store.refresh();
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('wishlists.fromPurchase.done'),
        });
        void this.router.navigate(['/app/wishlists', id]);
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail: apiErrorMessage(this.translate, err),
        });
      },
    });
  }
}
