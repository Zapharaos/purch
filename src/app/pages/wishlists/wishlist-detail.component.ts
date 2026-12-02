import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { CdkDrag, CdkDragDrop, CdkDropList, CdkDropListGroup } from '@angular/cdk/drag-drop';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { Observable, of, switchMap } from 'rxjs';

import { WishlistsDetail, WishlistsOwnerItem, WishlistsSection, WishlistsService } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';
import { WishlistImageComponent } from '@shared/wishlists/wishlist-image.component';
import { WishlistItemCardComponent } from '@shared/wishlists/wishlist-item-card.component';
import { wishlistShareUrl } from '@shared/wishlists/wishlist-link';
import { WishlistStore } from '@shared/wishlists/wishlist-store.service';
import { WishlistViewComponent } from '@shared/wishlists/wishlist-view.component';
import { daysUntil, fromDetail, groupBySection, WishlistImageSource } from '@shared/wishlists/wishlist-view.model';

import { WishlistFormDialogComponent } from './wishlist-form-dialog.component';
import { WishlistItemDialogComponent } from './wishlist-item-dialog.component';
import { WishlistSectionDialogComponent } from './wishlist-section-dialog.component';

/**
 * `/app/wishlists/:id`: edit a wishlist (cover, settings, sections, items,
 * share link) or preview it exactly as guests see it.
 */
@Component({
  selector: 'app-wishlist-detail',
  imports: [
    CdkDrag,
    CdkDropList,
    CdkDropListGroup,
    ListSkeletonComponent,
    LocalDatePipe,
    MoneyPipe,
    RouterLink,
    TranslatePipe,
    ButtonModule,
    InputText,
    WishlistFormDialogComponent,
    WishlistImageComponent,
    WishlistItemCardComponent,
    WishlistItemDialogComponent,
    WishlistSectionDialogComponent,
    WishlistViewComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wishlist-detail.component.html',
})
export class WishlistDetailComponent implements OnInit {
  private readonly api = inject(WishlistsService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly store = inject(WishlistStore);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  /** Route param. */
  readonly id = input.required<string>();

  protected readonly detail = signal<WishlistsDetail | null>(null);
  protected readonly notFound = signal(false);
  protected readonly mode = signal<'edit' | 'preview'>('edit');
  protected readonly activeTag = signal<string | null>(null);
  protected readonly showForm = signal(false);
  protected readonly showItem = signal(false);
  protected readonly showSection = signal(false);
  protected readonly editedItem = signal<WishlistsOwnerItem | null>(null);
  protected readonly editedSection = signal<WishlistsSection | null>(null);
  protected readonly newItemSection = signal<string | null>(null);
  /** Bumped after image changes so owner images are re-fetched. */
  private readonly imageVersion = signal(0);

  protected readonly source = computed<WishlistImageSource>(() => ({ kind: 'owner', wishlistId: this.id(), version: this.imageVersion() }));
  protected readonly isPublic = computed(() => this.detail()?.visibility === 'public');
  protected readonly shareUrl = computed(() => {
    const token = this.detail()?.shareToken;
    return token ? wishlistShareUrl(token) : '';
  });
  protected readonly items = computed(() => this.detail()?.items ?? []);
  protected readonly sections = computed(() => this.detail()?.sections ?? []);
  protected readonly days = computed(() => daysUntil(this.detail()?.eventDate));
  protected readonly groups = computed(() => {
    const tag = this.activeTag();
    const items = tag ? this.items().filter((it) => it.tags?.includes(tag)) : this.items();
    return groupBySection(this.sections(), items);
  });
  protected readonly ownerName = computed(() => {
    const u = this.auth.currentUser();
    const last = u?.lastName?.trim();
    return [u?.firstName?.trim(), last ? `${last[0]}.` : ''].filter(Boolean).join(' ');
  });
  protected readonly preview = computed(() => {
    const d = this.detail();
    return d ? fromDetail(d, this.ownerName()) : null;
  });
  /** Total still to buy, in the wishlist currency (other currencies ignored). */
  protected readonly budget = computed(() => {
    const d = this.detail();
    if (!d) {
      return null;
    }
    const currency = d.currency || 'EUR';
    const remaining = this.items()
      .filter((it) => !it.purchasedAt && it.priceCents != null && (it.currency || 'EUR') === currency)
      .reduce((sum, it) => sum + (it.priceCents ?? 0) * (it.quantity ?? 1), 0);
    const limit = d.budgetCents ?? null;
    return {
      currency,
      remaining,
      limit,
      percent: limit ? Math.min(100, Math.round((remaining / limit) * 100)) : 0,
      over: limit != null && remaining > limit,
    };
  });
  protected readonly itemIds = computed(() => this.items().map((i) => i.id!));
  protected readonly sectionIds = computed(() => this.sections().map((s) => s.id!));

  ngOnInit(): void {
    this.api.getWishlist(this.id()).subscribe({
      next: (d) => this.detail.set(d),
      error: () => this.notFound.set(true),
    });
  }

  protected onSaved(d: WishlistsDetail): void {
    this.detail.set(d);
    this.imageVersion.update((v) => v + 1);
    this.store.refresh();
  }

  protected toggleTag(tag: string): void {
    this.activeTag.set(this.activeTag() === tag ? null : tag);
  }

  // ── Cover ──────────────────────────────────────────────────────────────────

  protected onCoverFile(event: Event): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (file) {
      this.apply(this.api.uploadWishlistImage(this.id(), 'cover', this.id(), file), 'wishlists.cover.updated');
    }
  }

  protected removeCover(): void {
    this.apply(this.api.deleteWishlistImage(this.id(), 'cover', this.id()));
  }

  // ── Items ──────────────────────────────────────────────────────────────────

  protected addItem(sectionId: string | null = null): void {
    this.editedItem.set(null);
    this.newItemSection.set(sectionId);
    this.showItem.set(true);
  }

  protected editItem(item: WishlistsOwnerItem): void {
    this.editedItem.set(item);
    this.showItem.set(true);
  }

  /**
   * Drop of an item card (drag and drop), possibly into another section:
   * moves the item there, then saves the new global order.
   */
  protected onDrop(event: CdkDragDrop<string | null, string | null, WishlistsOwnerItem>, target: WishlistsOwnerItem[]): void {
    const item = event.item.data;
    const toSection = event.container.data ?? null;
    const sameSection = event.previousContainer === event.container;
    if (sameSection && event.previousIndex === event.currentIndex) {
      return;
    }
    // New order: every item except the dragged one, then insert it before
    // the item that now sits at currentIndex in the target section.
    const rest = this.items().filter((it) => it.id !== item.id);
    const targetRest = target.filter((it) => it.id !== item.id);
    const before = targetRest[event.currentIndex];
    let at = before ? rest.findIndex((it) => it.id === before.id) : -1;
    if (at < 0) {
      const last = targetRest[targetRest.length - 1];
      at = last ? rest.findIndex((it) => it.id === last.id) + 1 : rest.length;
    }
    rest.splice(at, 0, item);
    const ids = rest.map((it) => it.id!);
    // Optimistic update so the card does not jump back while saving.
    this.detail.update((d) => (d ? { ...d, items: rest.map((it) => (it.id === item.id ? { ...it, sectionId: toSection ?? undefined } : it)) } : d));

    const move: Observable<unknown> = sameSection
      ? of(null)
      : this.api.updateWishlistItem(this.id(), item.id!, {
          label: item.label,
          link: item.link,
          linkTitle: item.linkTitle,
          linkSite: item.linkSite,
          note: item.note,
          priceCents: item.priceCents,
          currency: item.currency,
          priority: item.priority,
          quantity: item.quantity,
          groupGift: item.groupGift,
          tags: item.tags,
          purchased: !!item.purchasedAt,
          sectionId: toSection ?? undefined,
        });
    this.apply(move.pipe(switchMap(() => this.api.reorderWishlistItems(this.id(), { itemIds: ids }))));
  }

  protected removeItem(item: WishlistsOwnerItem): void {
    this.confirm('wishlists.items.removeConfirm', 'wishlists.items.removeConfirmHeader', 'common.remove', () =>
      this.apply(this.api.deleteWishlistItem(this.id(), item.id!)),
    );
  }

  protected markBought(item: WishlistsOwnerItem): void {
    this.confirm('wishlists.purchase.confirm', 'wishlists.purchase.confirmHeader', 'wishlists.purchase.action', () =>
      this.api.purchaseWishlistItem(this.id(), item.id!).subscribe({
        next: (res) => {
          if (res.detail) {
            this.onSaved(res.detail);
          }
          const ref = this.messages;
          ref.add({
            severity: 'success',
            summary: this.translate.instant('toast.success'),
            detail: this.translate.instant('wishlists.purchase.done'),
          });
          if (res.purchaseId) {
            void this.router.navigate(['/app/purchases', res.purchaseId, 'edit']);
          }
        },
        error: (err: ApiError) => this.error(err),
      }),
      'p-button-primary',
    );
  }

  // ── Sections ───────────────────────────────────────────────────────────────

  protected addSection(): void {
    this.editedSection.set(null);
    this.showSection.set(true);
  }

  protected editSection(section: WishlistsSection): void {
    this.editedSection.set(section);
    this.showSection.set(true);
  }

  protected moveSection(section: WishlistsSection, delta: number): void {
    const ids = this.sectionIds();
    const a = ids.indexOf(section.id!);
    const b = a + delta;
    if (b < 0 || b >= ids.length) {
      return;
    }
    [ids[a], ids[b]] = [ids[b], ids[a]];
    this.apply(this.api.reorderWishlistSections(this.id(), { sectionIds: ids }));
  }

  protected removeSection(section: WishlistsSection): void {
    this.confirm('wishlists.sections.removeConfirm', 'wishlists.sections.removeConfirmHeader', 'common.delete', () =>
      this.apply(this.api.deleteWishlistSection(this.id(), section.id!)),
    );
  }

  // ── Share & delete ─────────────────────────────────────────────────────────

  protected copyLink(): void {
    void navigator.clipboard?.writeText(this.shareUrl()).then(() => this.toast('wishlists.share.copied'));
  }

  protected openPublic(): void {
    window.open(this.shareUrl(), '_blank', 'noopener');
  }

  protected regenerateLink(): void {
    this.confirm('wishlists.share.regenerateConfirm', 'wishlists.share.regenerateConfirmHeader', 'wishlists.share.regenerate', () =>
      this.apply(this.api.regenerateWishlistShareToken(this.id()), 'wishlists.share.regenerated'),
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

  private confirm(messageKey: string, headerKey: string, acceptKey: string, accept: () => void, acceptClass = 'p-button-danger'): void {
    this.confirmation.confirm({
      header: this.translate.instant(headerKey),
      message: this.translate.instant(messageKey),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: acceptClass,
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
