import { ChangeDetectionStrategy, Component, effect, inject, input, model, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { DatePicker } from 'primeng/datepicker';
import { Dialog } from 'primeng/dialog';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Textarea } from 'primeng/textarea';
import { ToggleSwitch } from 'primeng/toggleswitch';

import { WishlistsDetail, WishlistsInput, WishlistsService, WishlistsWishlist } from '@core/api';
import { ApiError } from '@core/auth';
import { DateFormatService } from '@core/i18n/date-format.service';
import { apiErrorMessage } from '@core/i18n/error-message';
import { BASE_CURRENCIES } from '@shared/money/currencies';
import { fromCalendarDate, toCalendarDate } from '@shared/utils/calendar-date';

/** Theme colours offered for a wishlist ('' = app primary). */
export const WISHLIST_COLORS = ['', '#e11d48', '#f97316', '#eab308', '#16a34a', '#0891b2', '#2563eb', '#7c3aed', '#db2777', '#475569'];

/**
 * Create / edit a wishlist: name, description, visibility, theme, budget,
 * event date, surprise mode, archiving. Pass `wishlist` to edit. Emits the
 * saved detail.
 */
@Component({
  selector: 'app-wishlist-form-dialog',
  imports: [FormsModule, TranslatePipe, ButtonModule, Checkbox, DatePicker, Dialog, InputNumber, InputText, Select, Textarea, ToggleSwitch],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-form-dialog.component.html',
})
export class WishlistFormDialogComponent {
  private readonly api = inject(WishlistsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  protected readonly dateFormat = inject(DateFormatService);

  readonly visible = model(false);
  readonly wishlist = input<WishlistsWishlist | WishlistsDetail | null>(null);
  readonly saved = output<WishlistsDetail>();

  protected readonly colors = WISHLIST_COLORS;
  protected readonly currencies = [...BASE_CURRENCIES];
  protected readonly saving = signal(false);

  protected name = '';
  protected description = '';
  protected isPublic = false;
  protected themeColor = '';
  protected budget: number | null = null;
  protected currency = 'EUR';
  protected eventDate: Date | null = null;
  protected showReservations = false;
  protected archived = false;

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
      this.themeColor = w?.themeColor ?? '';
      this.budget = w?.budgetCents != null ? w.budgetCents / 100 : null;
      this.currency = w?.currency || 'EUR';
      this.eventDate = fromCalendarDate(w?.eventDate);
      this.showReservations = !!w?.showReservations;
      this.archived = !!w?.archivedAt;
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
      themeColor: this.themeColor,
      budgetCents: this.budget != null ? Math.round(this.budget * 100) : undefined,
      currency: this.currency,
      eventDate: toCalendarDate(this.eventDate),
      showReservations: this.showReservations,
      archived: this.archived,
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
