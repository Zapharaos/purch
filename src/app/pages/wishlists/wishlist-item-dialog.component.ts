import { ChangeDetectionStrategy, Component, computed, effect, inject, input, model, output, signal } from '@angular/core';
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
import { Observable, of, switchMap } from 'rxjs';

import { MoneyPipe } from '@shared/money/money.pipe';
import { WishlistsDetail, WishlistsOwnerItem, WishlistsItemInput, WishlistsSection, WishlistsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { BASE_CURRENCIES } from '@shared/money/currencies';

const MAX_TAGS = 10;

/**
 * Add / edit an item of a wishlist: link (with a server-side preview that
 * prefills title, price and image), image, section, tags, quantity.
 * Emits the refreshed wishlist detail.
 */
@Component({
  selector: 'app-wishlist-item-dialog',
  imports: [FormsModule, TranslatePipe, ButtonModule, Checkbox, Dialog, InputNumber, InputText, Select, Textarea, MoneyPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-item-dialog.component.html',
})
export class WishlistItemDialogComponent {
  private readonly api = inject(WishlistsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  readonly visible = model(false);
  readonly wishlistId = input.required<string>();
  readonly editItem = input<WishlistsOwnerItem | null>(null);
  readonly sections = input<WishlistsSection[]>([]);
  /** Tags already used in the wishlist (suggestions). */
  readonly knownTags = input<string[]>([]);
  /** Ids of the existing items, to find the one just created. */
  readonly knownItemIds = input<string[]>([]);
  /** Section preselected when adding from a section. */
  readonly defaultSectionId = input<string | null>(null);
  readonly saved = output<WishlistsDetail>();
  /** Footer actions of an existing item, handled by the page. */
  readonly remove = output<WishlistsOwnerItem>();
  readonly bought = output<WishlistsOwnerItem>();
  readonly viewPurchase = output<WishlistsOwnerItem>();

  protected readonly currencies = [...BASE_CURRENCIES];
  protected readonly priorities = [2, 1, 0].map((value) => ({ value, key: `wishlists.priority.${value}` }));
  protected readonly saving = signal(false);
  protected readonly fetching = signal(false);
  protected readonly previewImageId = signal<string | null>(null);
  protected readonly imageFile = signal<File | null>(null);
  protected readonly tags = signal<string[]>([]);
  protected readonly sectionOptions = computed(() => [
    { id: null, title: this.translate.instant('wishlists.sections.none') },
    ...this.sections().map((s) => ({ id: s.id ?? null, title: s.title ?? '' })),
  ]);
  protected readonly suggestions = computed(() => this.knownTags().filter((t) => !this.tags().includes(t)).slice(0, 12));

  protected label = '';
  protected link = '';
  protected linkTitle = '';
  protected linkSite = '';
  protected note = '';
  protected price: number | null = null;
  protected currency = 'EUR';
  protected priority = 1;
  protected quantity = 1;
  protected sectionId: string | null = null;
  protected purchased = false;
  protected removeImage = false;
  protected tagDraft = '';
  private lastPreviewed = '';

  constructor() {
    // Reset the fields each time the dialog opens.
    effect(() => {
      if (!this.visible()) {
        return;
      }
      const it = this.editItem();
      this.label = it?.label ?? '';
      this.link = it?.link ?? '';
      this.linkTitle = it?.linkTitle ?? '';
      this.linkSite = it?.linkSite ?? '';
      this.note = it?.note ?? '';
      this.price = it?.priceCents != null ? it.priceCents / 100 : null;
      this.currency = it?.currency || 'EUR';
      this.priority = it?.priority ?? 1;
      this.quantity = it?.quantity ?? 1;
      this.sectionId = it ? (it.sectionId ?? null) : this.defaultSectionId();
      this.purchased = !!it?.purchasedAt;
      this.removeImage = false;
      this.tagDraft = '';
      this.tags.set([...(it?.tags ?? [])]);
      this.previewImageId.set(null);
      this.imageFile.set(null);
      this.lastPreviewed = this.link;
    });
  }

  protected get hasImage(): boolean {
    return !!this.editItem()?.hasImage && !this.removeImage;
  }

  protected onLinkPaste(event: ClipboardEvent): void {
    const pasted = event.clipboardData?.getData('text')?.trim();
    if (pasted && /^https?:\/\//i.test(pasted)) {
      // Let the model update first.
      setTimeout(() => this.fetchPreview(), 0);
    }
  }

  protected fetchPreview(): void {
    const url = this.link.trim();
    if (!/^https?:\/\//i.test(url) || this.fetching()) {
      return;
    }
    this.fetching.set(true);
    this.lastPreviewed = url;
    this.api.previewWishlistLink({ url }).subscribe({
      next: (p) => {
        this.fetching.set(false);
        this.linkTitle = p.title ?? '';
        this.linkSite = p.siteName ?? '';
        if (!this.label.trim() && p.title) {
          this.label = p.title.slice(0, 200);
        }
        if (this.price == null && p.priceCents != null) {
          this.price = p.priceCents / 100;
          if (p.currency) {
            this.currency = p.currency;
          }
        }
        if (p.previewImageId && !this.imageFile()) {
          this.previewImageId.set(p.previewImageId);
          this.removeImage = false;
        }
        this.messages.add({ severity: 'info', summary: this.translate.instant('wishlists.link.fetched') });
      },
      error: () => {
        this.fetching.set(false);
        this.messages.add({ severity: 'warn', summary: this.translate.instant('wishlists.link.fetchFailed') });
      },
    });
  }

  protected onFile(event: Event): void {
    const file = (event.target as HTMLInputElement).files?.[0] ?? null;
    this.imageFile.set(file);
    if (file) {
      this.previewImageId.set(null);
      this.removeImage = false;
    }
  }

  protected addTag(raw: string = this.tagDraft): void {
    const parts = raw.split(',').map((t) => t.trim().toLowerCase()).filter(Boolean);
    const next = [...this.tags()];
    for (const t of parts) {
      if (!next.includes(t) && next.length < MAX_TAGS) {
        next.push(t.slice(0, 30));
      }
    }
    this.tags.set(next);
    this.tagDraft = '';
  }

  protected onTagKey(event: KeyboardEvent): void {
    if (event.key === 'Enter' || event.key === ',') {
      event.preventDefault();
      this.addTag();
    } else if (event.key === 'Backspace' && !this.tagDraft && this.tags().length) {
      this.tags.set(this.tags().slice(0, -1));
    }
  }

  protected removeTag(tag: string): void {
    this.tags.set(this.tags().filter((t) => t !== tag));
  }

  protected submit(): void {
    if (!this.label.trim() || this.saving()) {
      return;
    }
    if (this.tagDraft.trim()) {
      this.addTag();
    }
    // A link edited after its preview loses the stale page metadata.
    const linkChanged = this.link.trim() !== this.lastPreviewed;
    const body: WishlistsItemInput = {
      sectionId: this.sectionId ?? undefined,
      label: this.label.trim(),
      link: this.link.trim(),
      linkTitle: linkChanged ? '' : this.linkTitle,
      linkSite: linkChanged ? '' : this.linkSite,
      note: this.note.trim(),
      priceCents: this.price != null ? Math.round(this.price * 100) : undefined,
      currency: this.currency,
      priority: this.priority,
      quantity: this.quantity || 1,
      groupGift: false,
      tags: this.tags(),
      purchased: this.purchased,
      previewImageId: this.imageFile() ? undefined : (this.previewImageId() ?? undefined),
    };
    const editId = this.editItem()?.id;
    const id = this.wishlistId();
    this.saving.set(true);
    (editId ? this.api.updateWishlistItem(id, editId, body) : this.api.createWishlistItem(id, body))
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

  /** Uploads or removes the item's image once the item exists. */
  private afterSave(d: WishlistsDetail, editId: string | undefined): Observable<WishlistsDetail> {
    const itemId = editId ?? d.items?.find((it) => it.id && !this.knownItemIds().includes(it.id))?.id;
    const file = this.imageFile();
    if (itemId && file) {
      return this.api.uploadWishlistImage(this.wishlistId(), 'item', itemId, file);
    }
    if (itemId && editId && this.removeImage && this.editItem()?.hasImage) {
      return this.api.deleteWishlistImage(this.wishlistId(), 'item', itemId);
    }
    return of(d);
  }
}
