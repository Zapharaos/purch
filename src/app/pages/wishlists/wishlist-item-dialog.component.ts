import { ChangeDetectionStrategy, Component, effect, inject, input, model, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { Dialog } from 'primeng/dialog';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Textarea } from 'primeng/textarea';

import { WishlistsDetail, WishlistsItem, WishlistsItemInput, WishlistsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { BASE_CURRENCIES } from '@shared/money/currencies';

/** Add / edit an item of a wishlist. Emits the refreshed wishlist detail. */
@Component({
  selector: 'app-wishlist-item-dialog',
  imports: [FormsModule, TranslatePipe, ButtonModule, Checkbox, Dialog, InputNumber, InputText, Select, Textarea],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-item-dialog.component.html',
})
export class WishlistItemDialogComponent {
  private readonly api = inject(WishlistsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  readonly visible = model(false);
  readonly wishlistId = input.required<string>();
  readonly editItem = input<WishlistsItem | null>(null);
  readonly saved = output<WishlistsDetail>();

  protected readonly currencies = [...BASE_CURRENCIES];
  protected readonly priorities = [2, 1, 0].map((value) => ({ value, key: `wishlists.priority.${value}` }));
  protected readonly saving = signal(false);

  protected label = '';
  protected link = '';
  protected note = '';
  protected price: number | null = null;
  protected currency = 'EUR';
  protected priority = 1;
  protected purchased = false;

  constructor() {
    // Reset the fields each time the dialog opens.
    effect(() => {
      if (!this.visible()) {
        return;
      }
      const it = this.editItem();
      this.label = it?.label ?? '';
      this.link = it?.link ?? '';
      this.note = it?.note ?? '';
      this.price = it?.priceCents != null ? it.priceCents / 100 : null;
      this.currency = it?.currency || 'EUR';
      this.priority = it?.priority ?? 1;
      this.purchased = !!it?.purchasedAt;
    });
  }

  protected submit(): void {
    if (!this.label.trim() || this.saving()) {
      return;
    }
    const body: WishlistsItemInput = {
      label: this.label.trim(),
      link: this.link.trim(),
      note: this.note.trim(),
      priceCents: this.price != null ? Math.round(this.price * 100) : undefined,
      currency: this.currency,
      priority: this.priority,
      purchased: this.purchased,
    };
    const itemId = this.editItem()?.id;
    const id = this.wishlistId();
    this.saving.set(true);
    (itemId ? this.api.updateWishlistItem(id, itemId, body) : this.api.createWishlistItem(id, body)).subscribe({
      next: (d) => {
        this.saving.set(false);
        this.visible.set(false);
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
