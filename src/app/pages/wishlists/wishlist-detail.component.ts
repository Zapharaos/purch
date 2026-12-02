import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { Observable } from 'rxjs';

import { WishlistsDetail, WishlistsItem, WishlistsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { MoneyPipe } from '@shared/money/money.pipe';
import { wishlistShareUrl } from '@shared/wishlists/wishlist-link';
import { WishlistStore } from '@shared/wishlists/wishlist-store.service';

import { WishlistFormDialogComponent } from './wishlist-form-dialog.component';
import { WishlistItemDialogComponent } from './wishlist-item-dialog.component';

/**
 * `/app/wishlists/:id`: a wishlist's items, its share link when public. The
 * owner never sees which items visitors reserved.
 */
@Component({
  selector: 'app-wishlist-detail',
  imports: [
    ListSkeletonComponent,
    MoneyPipe,
    RouterLink,
    TranslatePipe,
    ButtonModule,
    InputText,
    WishlistFormDialogComponent,
    WishlistItemDialogComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-detail.component.html',
})
export class WishlistDetailComponent implements OnInit {
  private readonly api = inject(WishlistsService);
  private readonly router = inject(Router);
  private readonly store = inject(WishlistStore);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  /** Route param. */
  readonly id = input.required<string>();

  protected readonly detail = signal<WishlistsDetail | null>(null);
  protected readonly notFound = signal(false);
  protected readonly showForm = signal(false);
  protected readonly showItem = signal(false);
  protected readonly editedItem = signal<WishlistsItem | null>(null);

  protected readonly isPublic = computed(() => this.detail()?.visibility === 'public');
  protected readonly shareUrl = computed(() => {
    const token = this.detail()?.shareToken;
    return token ? wishlistShareUrl(token) : '';
  });
  protected readonly items = computed(() => this.detail()?.items ?? []);

  ngOnInit(): void {
    this.api.getWishlist(this.id()).subscribe({
      next: (d) => this.detail.set(d),
      error: () => this.notFound.set(true),
    });
  }

  protected onSaved(d: WishlistsDetail): void {
    this.detail.set(d);
    this.store.refresh();
  }

  protected addItem(): void {
    this.editedItem.set(null);
    this.showItem.set(true);
  }

  protected editItem(item: WishlistsItem): void {
    this.editedItem.set(item);
    this.showItem.set(true);
  }

  protected copyLink(): void {
    void navigator.clipboard?.writeText(this.shareUrl()).then(() => this.toast('wishlists.share.copied'));
  }

  protected regenerateLink(): void {
    this.confirm('wishlists.share.regenerateConfirm', 'wishlists.share.regenerateConfirmHeader', 'wishlists.share.regenerate', () =>
      this.apply(this.api.regenerateWishlistShareToken(this.id()), 'wishlists.share.regenerated'),
    );
  }

  protected move(index: number, delta: number): void {
    const ids = this.items().map((i) => i.id!);
    const target = index + delta;
    if (target < 0 || target >= ids.length) {
      return;
    }
    [ids[index], ids[target]] = [ids[target], ids[index]];
    this.apply(this.api.reorderWishlistItems(this.id(), { itemIds: ids }));
  }

  protected removeItem(item: WishlistsItem): void {
    this.confirm('wishlists.items.removeConfirm', 'wishlists.items.removeConfirmHeader', 'common.remove', () =>
      this.apply(this.api.deleteWishlistItem(this.id(), item.id!)),
    );
  }

  protected deleteWishlist(): void {
    this.confirm('wishlists.deleteConfirm', 'wishlists.deleteConfirmHeader', 'common.delete', () =>
      this.api.deleteWishlist(this.id()).subscribe({
        next: () => {
          this.store.refresh();
          this.toast('wishlists.deleted');
          void this.router.navigate(['/app/wishlists']);
        },
        error: (err: ApiError) => this.error(err),
      }),
    );
  }

  private apply(call: Observable<WishlistsDetail>, toastKey?: string): void {
    call.subscribe({
      next: (d) => {
        this.onSaved(d);
        if (toastKey) {
          this.toast(toastKey);
        }
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  private confirm(messageKey: string, headerKey: string, acceptKey: string, accept: () => void): void {
    this.confirmation.confirm({
      header: this.translate.instant(headerKey),
      message: this.translate.instant(messageKey),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant(acceptKey),
      rejectLabel: this.translate.instant('common.cancel'),
      accept,
    });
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
