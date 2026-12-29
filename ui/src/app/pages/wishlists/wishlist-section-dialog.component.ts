import { ChangeDetectionStrategy, Component, effect, inject, input, model, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputText } from 'primeng/inputtext';
import { Textarea } from 'primeng/textarea';
import { Observable, of, switchMap } from 'rxjs';

import { WishlistsDetail, WishlistsSection, WishlistsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';

/** Add / edit a wishlist section (title, description, image). */
@Component({
  selector: 'app-wishlist-section-dialog',
  imports: [FormsModule, TranslatePipe, ButtonModule, Dialog, InputText, Textarea],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-section-dialog.component.html',
})
export class WishlistSectionDialogComponent {
  private readonly api = inject(WishlistsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  readonly visible = model(false);
  readonly wishlistId = input.required<string>();
  readonly section = input<WishlistsSection | null>(null);
  /** Ids of the existing sections, to find the one just created. */
  readonly knownSectionIds = input<string[]>([]);
  readonly saved = output<WishlistsDetail>();

  protected readonly saving = signal(false);
  protected readonly imageFile = signal<File | null>(null);
  protected title = '';
  protected description = '';
  protected removeImage = false;

  constructor() {
    effect(() => {
      if (!this.visible()) {
        return;
      }
      const s = this.section();
      this.title = s?.title ?? '';
      this.description = s?.description ?? '';
      this.removeImage = false;
      this.imageFile.set(null);
    });
  }

  protected onFile(event: Event): void {
    this.imageFile.set((event.target as HTMLInputElement).files?.[0] ?? null);
    this.removeImage = false;
  }

  protected submit(): void {
    if (!this.title.trim() || this.saving()) {
      return;
    }
    const body = { title: this.title.trim(), description: this.description.trim() };
    const editId = this.section()?.id;
    const id = this.wishlistId();
    this.saving.set(true);
    (editId ? this.api.updateWishlistSection(id, editId, body) : this.api.createWishlistSection(id, body))
      .pipe(switchMap((d) => this.afterSave(d, editId)))
      .subscribe({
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

  private afterSave(d: WishlistsDetail, editId: string | undefined): Observable<WishlistsDetail> {
    const sectionId = editId ?? d.sections?.find((s) => s.id && !this.knownSectionIds().includes(s.id))?.id;
    const file = this.imageFile();
    if (sectionId && file) {
      return this.api.uploadWishlistImage(this.wishlistId(), 'section', sectionId, file);
    }
    if (sectionId && editId && this.removeImage && this.section()?.hasImage) {
      return this.api.deleteWishlistImage(this.wishlistId(), 'section', sectionId);
    }
    return of(d);
  }
}
