import { ChangeDetectionStrategy, Component, effect, inject, input, model, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputText } from 'primeng/inputtext';
import { Textarea } from 'primeng/textarea';
import { ToggleSwitch } from 'primeng/toggleswitch';

import { WishlistsDetail, WishlistsInput, WishlistsService, WishlistsWishlist } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';

/**
 * Create / edit a wishlist (name, description, public or private). Pass
 * `wishlist` to edit; leave it empty to create. Emits the saved detail.
 */
@Component({
  selector: 'app-wishlist-form-dialog',
  imports: [FormsModule, TranslatePipe, ButtonModule, Dialog, InputText, Textarea, ToggleSwitch],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-form-dialog.component.html',
})
export class WishlistFormDialogComponent {
  private readonly api = inject(WishlistsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  readonly visible = model(false);
  readonly wishlist = input<WishlistsWishlist | WishlistsDetail | null>(null);
  readonly saved = output<WishlistsDetail>();

  protected readonly saving = signal(false);

  protected name = '';
  protected description = '';
  protected isPublic = false;

  constructor() {
    // Reset the fields each time the dialog opens.
    effect(() => {
      if (!this.visible()) {
        return;
      }
      const w = this.wishlist();
      this.name = w?.name ?? '';
      this.description = w?.description ?? '';
      this.isPublic = w?.visibility === WishlistsInput.VisibilityEnum.Public;
    });
  }

  protected submit(): void {
    if (!this.name.trim() || this.saving()) {
      return;
    }
    const body: WishlistsInput = {
      name: this.name.trim(),
      description: this.description.trim(),
      visibility: this.isPublic ? WishlistsInput.VisibilityEnum.Public : WishlistsInput.VisibilityEnum.Private,
    };
    const id = this.wishlist()?.id;
    this.saving.set(true);
    (id ? this.api.updateWishlist(id, body) : this.api.createWishlist(body)).subscribe({
      next: (d) => {
        this.saving.set(false);
        this.visible.set(false);
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant(id ? 'wishlists.updated' : 'wishlists.created'),
        });
        this.saved.emit(d);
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
