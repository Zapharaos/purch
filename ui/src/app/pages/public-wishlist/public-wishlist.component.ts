import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Textarea } from 'primeng/textarea';

import { PublicWishlistsService, WishlistsPublicItem } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { WishlistViewComponent } from '@shared/wishlists/wishlist-view.component';
import { fromPublic, WishlistImageSource, WishlistViewModel } from '@shared/wishlists/wishlist-view.model';

/** localStorage key holding this browser's release tokens, by item id. */
const RESERVATIONS_KEY = 'purch.wishlist.reservations';

/**
 * `/w/:token`: a public wishlist seen by anyone holding the link (no account).
 * Visitors reserve an item (or part of it, or join a group gift); the release
 * token is kept in localStorage so the same browser can cancel it.
 */
@Component({
  selector: 'app-public-wishlist',
  imports: [FormsModule, TranslatePipe, ButtonModule, Dialog, InputNumber, InputText, Textarea, WishlistViewComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './public-wishlist.component.html',
})
export class PublicWishlistComponent implements OnInit {
  private readonly api = inject(PublicWishlistsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  /** Route param. */
  readonly token = input.required<string>();

  protected readonly wishlist = signal<WishlistViewModel | null>(null);
  protected readonly notFound = signal(false);
  protected readonly mine = signal<Record<string, string>>(this.readReservations());
  protected readonly reserving = signal<WishlistsPublicItem | null>(null);
  protected readonly busy = signal(false);
  protected readonly source = computed<WishlistImageSource>(() => ({ kind: 'public', token: this.token() }));
  /** How many copies are still available for the item being reserved. */
  protected readonly maxQty = computed(() => {
    const it = this.reserving();
    if (!it || it.groupGift) {
      return 1;
    }
    return Math.max((it.quantity ?? 1) - (it.reservedQty ?? 0), 1);
  });

  protected reserverName = '';
  protected quantity = 1;
  protected message = '';

  ngOnInit(): void {
    this.load();
  }

  protected openReserve(item: WishlistsPublicItem): void {
    this.reserverName = '';
    this.quantity = 1;
    this.message = '';
    this.reserving.set(item);
  }

  protected closeReserve(visible: boolean): void {
    if (!visible) {
      this.reserving.set(null);
    }
  }

  protected confirmReserve(): void {
    const item = this.reserving();
    if (!item?.id || this.busy()) {
      return;
    }
    this.busy.set(true);
    const body = { name: this.reserverName.trim(), quantity: this.quantity || 1, message: this.message.trim() };
    this.api.reserveWishlistItem(this.token(), item.id, body).subscribe({
      next: (res) => {
        this.busy.set(false);
        this.reserving.set(null);
        this.saveReservation(item.id!, res.releaseToken ?? '');
        this.toast(item.groupGift ? 'publicWishlist.contributed' : 'publicWishlist.reserved');
        this.load();
      },
      error: (err: ApiError) => {
        this.busy.set(false);
        this.reserving.set(null);
        this.error(err);
        this.load();
      },
    });
  }

  protected release(item: WishlistsPublicItem): void {
    const releaseToken = item.id ? this.mine()[item.id] : undefined;
    if (!item.id || !releaseToken) {
      return;
    }
    this.confirmation.confirm({
      header: this.translate.instant('publicWishlist.releaseConfirmHeader'),
      message: this.translate.instant('publicWishlist.releaseConfirm', { name: item.label }),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('publicWishlist.releaseMine'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => this.doRelease(item, releaseToken),
    });
  }

  private doRelease(item: WishlistsPublicItem, releaseToken: string): void {
    this.api.releaseWishlistItem(this.token(), item.id!, { releaseToken }).subscribe({
      next: () => {
        this.saveReservation(item.id!, null);
        this.toast('publicWishlist.released');
        this.load();
      },
      error: (err: ApiError) => {
        // The reservation is gone either way: forget it locally.
        this.saveReservation(item.id!, null);
        this.error(err);
        this.load();
      },
    });
  }

  private load(): void {
    this.api.getPublicWishlist(this.token()).subscribe({
      next: (w) => this.wishlist.set(fromPublic(w)),
      error: () => this.notFound.set(true),
    });
  }

  private readReservations(): Record<string, string> {
    try {
      return JSON.parse(localStorage.getItem(RESERVATIONS_KEY) ?? '{}') as Record<string, string>;
    } catch {
      return {};
    }
  }

  private saveReservation(itemId: string, releaseToken: string | null): void {
    const next = { ...this.mine() };
    if (releaseToken) {
      next[itemId] = releaseToken;
    } else {
      delete next[itemId];
    }
    this.mine.set(next);
    localStorage.setItem(RESERVATIONS_KEY, JSON.stringify(next));
  }

  private toast(key: string): void {
    this.messages.add({
      severity: 'success',
      summary: this.translate.instant('toast.success'),
      detail: this.translate.instant(key),
    });
  }

  private error(err: ApiError): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: apiErrorMessage(this.translate, err),
    });
  }
}
