import { ChangeDetectionStrategy, Component, inject, input, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputText } from 'primeng/inputtext';

import { PublicWishlistsService, WishlistsPublicItem, WishlistsPublicWishlist } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { MoneyPipe } from '@shared/money/money.pipe';

/** localStorage key holding this browser's release tokens, by item id. */
const RESERVATIONS_KEY = 'purch.wishlist.reservations';

/**
 * `/w/:token`: a public wishlist seen by anyone holding the link (no account).
 * Visitors may reserve an item; the release token is kept in localStorage so
 * the same browser can cancel its own reservation.
 */
@Component({
  selector: 'app-public-wishlist',
  imports: [FormsModule, MoneyPipe, TranslatePipe, ButtonModule, Dialog, InputText],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './public-wishlist.component.html',
})
export class PublicWishlistComponent implements OnInit {
  private readonly api = inject(PublicWishlistsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  /** Route param. */
  readonly token = input.required<string>();

  protected readonly wishlist = signal<WishlistsPublicWishlist | null>(null);
  protected readonly notFound = signal(false);
  protected readonly mine = signal<Record<string, string>>(this.readReservations());
  protected readonly reserving = signal<WishlistsPublicItem | null>(null);
  protected readonly busy = signal(false);
  protected reserverName = '';

  ngOnInit(): void {
    this.load();
  }

  protected isMine(item: WishlistsPublicItem): boolean {
    return !!item.id && !!this.mine()[item.id];
  }

  protected openReserve(item: WishlistsPublicItem): void {
    this.reserverName = '';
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
    this.api.reserveWishlistItem(this.token(), item.id, { name: this.reserverName.trim() }).subscribe({
      next: (res) => {
        this.busy.set(false);
        this.reserving.set(null);
        this.saveReservation(item.id!, res.releaseToken ?? '');
        this.toast('publicWishlist.reserved');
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
    this.api.releaseWishlistItem(this.token(), item.id, { releaseToken }).subscribe({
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
      next: (w) => this.wishlist.set(w),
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
