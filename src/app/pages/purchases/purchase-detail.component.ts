import { BackLinkDirective } from '../../shared/utils/back-link.directive';
import { NgTemplateOutlet } from '@angular/common';
import { visibleItems } from '@shared/purchases/implicit-item';
import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { PurchaseLogoComponent } from '@shared/components/purchase-logo/purchase-logo.component';
import { AttachmentImageComponent } from '@shared/components/attachment-image/attachment-image.component';
import { MoneyPipe } from '@shared/money/money.pipe';
import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { DateFormatService } from '@core/i18n/date-format.service';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { DatePicker } from 'primeng/datepicker';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { forkJoin } from 'rxjs';
import { MultiSelect } from 'primeng/multiselect';
import { Tag } from 'primeng/tag';

import {
  NotebooksPurchaseEntry,
  NotebooksService,
  PurchasesAttachment,
  PurchasesAttachmentPatch,
  PurchasesPurchaseRefund,
  PurchasesPurchaseResale,
  PurchasesPurchaseWithRelations,
  PaymentsPayment,
  PaymentsReimbursement,
  PaymentsService,
  PurchasesService,
} from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { FormDetailSkeletonComponent } from '@shared/components/form-detail-skeleton/form-detail-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { centsToUnit, formatPercent, localeForLang, unitToCents } from '@shared/money/money';
import { FxMoneyComponent } from '@shared/money/fx-money.component';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { AccountLogoComponent } from '@shared/components/account-logo/account-logo.component';
import { accountLabel, defaultChannel, PAYMENT_CHANNELS, PaymentAccountStore } from '@shared/payments/payment-account-store.service';
import { triggerBlobDownload } from '@shared/utils/download';
import { DocumentViewerComponent, ViewerSource } from '@shared/components/document-viewer/document-viewer.component';
import { VocabService } from '@shared/vocab/vocab.service';
import { daysUntil, fromCalendarDate, toCalendarDate } from '@shared/utils/calendar-date';
import { NotebookFileDialogComponent } from '@pages/notebooks/notebook-file-dialog.component';
import { NOTEBOOK_DEFAULT_COLOR } from '@shared/notebooks/notebook-totals';
import { AddToWishlistButtonComponent } from '@shared/wishlists/add-to-wishlist-button.component';
import { adjustmentCents, itemSubtotal, shippingCents } from '@shared/purchases/adjustments';

/** Document types, in the order offered. */
const ATTACHMENT_TYPES = ['invoice', 'receipt', 'delivery_note', 'payment_proof', 'cashback_proof', 'warranty', 'dispute', 'other'] as const;
const ATTACHMENT_ICONS: Record<string, string> = {
  invoice: 'pi-file-pdf',
  receipt: 'pi-receipt',
  delivery_note: 'pi-truck',
  payment_proof: 'pi-credit-card',
  cashback_proof: 'pi-percentage',
  warranty: 'pi-shield',
  dispute: 'pi-exclamation-triangle',
  image: 'pi-image',
};

@Component({
  selector: 'app-purchase-detail',
  imports: [
    BackLinkDirective,
    AddToWishlistButtonComponent,
    NotebookCoverComponent,
    PurchaseLogoComponent,
    DocumentViewerComponent,
    AttachmentImageComponent,
    ReferenceLogoComponent,
    MoneyPipe,
    FormDetailSkeletonComponent,
    LocalDatePipe,
    FormsModule,
    RouterLink,
    TranslatePipe,
    FxMoneyComponent,
    ButtonModule,
    DatePicker,
    InputNumber,
    InputText,
    MultiSelect,
    NotebookFileDialogComponent,
    Select,
    Tag,
    AccountLogoComponent,
    NgTemplateOutlet,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './purchase-detail.component.html',
})
export class PurchaseDetailComponent implements OnInit {
  protected readonly dateFormat = inject(DateFormatService);
  private readonly api = inject(PurchasesService);
  private readonly notebooksApi = inject(NotebooksService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);
  protected readonly vocab = inject(VocabService);
  protected readonly refs = inject(ReferenceStore);

  readonly id = input.required<string>();

  protected readonly purchase = signal<PurchasesPurchaseWithRelations | null>(null);

  /**
   * Return deadline and warranty end with their state relative to today (badge
   * label key + tone). The return state only matters while the purchase is open.
   */
  /** Subscription charges have no delivery workflow: "received" is not offered. */
  protected readonly statusOptions = computed(() =>
    this.purchase()?.subscriptionId
      ? this.vocab.statusOptions().filter((o) => o.value !== 'received' || this.purchase()?.status === 'received')
      : this.vocab.statusOptions(),
  );

  protected readonly deadlines = computed(() => {
    const p = this.purchase();
    if (!p) {
      return [];
    }
    const TONE = {
      danger: 'bg-red-500/10 text-red-600 dark:text-red-400',
      warn: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
      ok: 'bg-green-500/10 text-green-600 dark:text-green-400',
      muted: 'bg-surface-200/60 dark:bg-surface-700/60 text-surface-500',
    };
    const settled = ['refunded', 'closed', 'cancelled'].includes(p.status ?? '');

    const ret = daysUntil(p.returnDeadline);
    let retState = { stateKey: '', tone: '' };
    if (ret !== null) {
      if (ret < 0 || settled) {
        retState = { stateKey: ret < 0 ? 'purchases.deadline.returnPassed' : 'purchases.deadline.returnNotNeeded', tone: TONE.muted };
      } else if (ret === 0) {
        retState = { stateKey: 'purchases.deadline.lastDay', tone: TONE.danger };
      } else {
        retState = { stateKey: 'purchases.deadline.daysLeft', tone: ret <= 3 ? TONE.danger : TONE.warn };
      }
    }

    const war = daysUntil(p.warrantyUntil);
    let warState = { stateKey: '', tone: '' };
    if (war !== null) {
      if (war < 0) {
        warState = { stateKey: 'purchases.deadline.warrantyExpired', tone: TONE.muted };
      } else if (war <= 30) {
        warState = { stateKey: 'purchases.deadline.warrantyEndsIn', tone: TONE.warn };
      } else {
        warState = { stateKey: 'purchases.deadline.warrantyActive', tone: TONE.ok };
      }
    }

    return [
      { key: 'returnDeadline', date: p.returnDeadline, days: ret ?? 0, ...retState },
      { key: 'warrantyUntil', date: p.warrantyUntil, days: war ?? 0, ...warState },
    ];
  });
  protected readonly viewer = signal<ViewerSource | null>(null);
  protected readonly attachments = signal<PurchasesAttachment[]>([]);
  /** Where this purchase (or one of its items) is filed. */
  protected readonly notebookEntries = signal<NotebooksPurchaseEntry[]>([]);
  protected readonly showFileDialog = signal(false);
  /** Item preselected in the notebook dialog (per-item "file" action). */
  protected readonly fileItemId = signal<string | null>(null);
  protected fileInNotebook(itemId: string | null = null): void {
    this.fileItemId.set(itemId);
    this.showFileDialog.set(true);
  }
  /** Σ(qty × unit) of the items. */
  protected readonly itemsSubtotal = computed(() => (this.purchase()?.items ?? []).reduce((n, it) => n + itemSubtotal(it), 0));
  /** Total shipping (purchase-level + per item). */
  protected readonly shippingTotal = computed(() => {
    const p = this.purchase();
    return p ? shippingCents(p.items ?? [], p.adjustments ?? []) : 0;
  });
  /** Shipping attached to one item. */
  protected itemShipping(itemId?: string): number {
    const p = this.purchase();
    return p && itemId ? shippingCents(p.items ?? [], p.adjustments ?? [], itemId) : 0;
  }
  /** Resolved cents value of an adjustment (fixed or percent). */
  protected adjCents(adj: { itemId?: string; amountCents?: number; percent?: number }): number {
    return adjustmentCents(adj, this.purchase()?.items ?? []);
  }
  protected readonly notebookDefaultColor = NOTEBOOK_DEFAULT_COLOR;
  protected readonly loading = signal(true);
  protected statusModel = '';

  // New refund form
  protected refundAmount: number | null = null;
  protected refundDate: Date | null = null;
  protected refundNote = '';
  /** Article the refund is for (null = the whole order). */
  protected refundItem: string | null = null;
  protected readonly refundItemOptions = computed(() =>
    (this.purchase()?.items ?? []).map((it) => ({ label: it.label || '—', value: it.id })),
  );
  protected itemLabel(id?: string): string {
    return (this.purchase()?.items ?? []).find((it) => it.id === id)?.label ?? '';
  }

  // New resale form
  protected resaleAmount: number | null = null;
  protected resaleCommission: number | null = null;
  protected resaleFees: number | null = null;
  protected resaleDate: Date | null = null;
  protected resaleNote = '';
  /** Who bought (or received) the item, or the platform it was sold on. */
  protected resaleBuyer = '';
  /** Articles sold together (empty = the whole order). */
  protected resaleItems: string[] = [];
  protected itemLabels(ids?: string[]): string[] {
    return (ids ?? []).map((id) => this.itemLabel(id)).filter((l) => !!l);
  }

  // ── Payment details ──────────────────────────────────────────────────────
  private readonly payApi = inject(PaymentsService);
  protected readonly accountStore = inject(PaymentAccountStore);
  protected readonly payments = signal<PaymentsPayment[]>([]);
  protected readonly reimbursements = signal<PaymentsReimbursement[]>([]);

  protected readonly accountOptions = computed(() => {
    const all = this.accountStore.accounts();
    return all
      .filter((a) => !a.archived)
      .map((a) => ({ label: accountLabel(a, all), value: a.id, account: a }))
      .sort((x, y) => x.label.localeCompare(y.label));
  });
  protected readonly methodOptions = computed(() =>
    this.refs.paymentMethods().map((m) => ({ label: m.name ?? '', value: m.id, ref: m })),
  );
  protected readonly channelOptions = computed(() =>
    PAYMENT_CHANNELS.map((c) => ({ label: this.translate.instant('payments.channel.' + c), value: c })),
  );
  protected readonly intervalOptions = computed(() =>
    [0, 14, 30].map((d) => ({ label: this.translate.instant('purchases.payments.interval.' + d), value: d })),
  );

  /** Paid / scheduled totals and what remains uncovered by recorded payments. */
  protected readonly paymentSummary = computed(() => {
    const list = this.payments();
    const paid = list.filter((x) => x.paid).reduce((s, x) => s + (x.amountCents ?? 0), 0);
    const scheduled = list.filter((x) => !x.paid).reduce((s, x) => s + (x.amountCents ?? 0), 0);
    const price = this.purchase()?.priceCents ?? 0;
    return { paid, scheduled, total: paid + scheduled, uncovered: list.length ? price - paid - scheduled : 0 };
  });

  protected readonly reimbursementSummary = computed(() => {
    const list = this.reimbursements();
    return {
      pending: list.filter((r) => !r.receivedAt).reduce((s, r) => s + (r.amountCents ?? 0), 0),
      received: list.filter((r) => r.receivedAt).reduce((s, r) => s + (r.amountCents ?? 0), 0),
    };
  });

  // New payment form
  protected payAmount: number | null = null;
  protected payDate: Date | null = null;
  protected payAccount: string | null = null;
  protected payMethod: string | null = null;
  protected payChannel: string | null = null;
  protected payInstallments = 1;
  protected payInterval = 0;
  protected payNote = '';
  /** Real amount debited in the base currency (foreign purchase, single payment). */
  protected payBase: number | null = null;

  // New reimbursement form
  protected reimbDebtor = '';
  protected reimbAmount: number | null = null;
  protected reimbExpected: Date | null = null;
  protected reimbNote = '';

  ngOnInit(): void {
    this.refs.load();
    this.accountStore.load();
    this.reload();
  }

  private reload(): void {
    this.loading.set(true);
    this.api.getPurchase(this.id()).subscribe({
      next: (p) => {
        this.purchase.set(p);
        this.statusModel = p.status ?? '';
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
    this.reloadPayments();
    this.api.listAttachments(this.id()).subscribe({
      next: (a) => this.attachments.set(a),
      error: () => {},
    });
    this.loadNotebookEntries();
  }

  // ── Notebooks ─────────────────────────────────────────────────────────────
  /** Articles worth showing (the implicit item of a purchase without articles is hidden, unless it has photos). */
  protected readonly shownItems = computed(() => {
    const p = this.purchase();
    const items = visibleItems(p);
    if (!items.length && p?.items?.length === 1 && this.itemImages(p.items[0].id).length) {
      return p.items;
    }
    return items;
  });

  protected itemNotebooks(itemId?: string): NotebooksPurchaseEntry[] {
    return itemId ? this.notebookEntries().filter((e) => e.itemId === itemId) : [];
  }

  protected loadNotebookEntries(): void {
    this.notebooksApi.getPurchaseNotebooks(this.id()).subscribe({
      next: (list) => this.notebookEntries.set(list ?? []),
      error: () => {},
    });
  }

  protected removeFromNotebook(e: NotebooksPurchaseEntry): void {
    if (!e.id || !e.notebookId) {
      return;
    }
    this.confirm('notebooks.entries.removeConfirm', 'notebooks.entries.removeConfirmHeader', () =>
      this.notebooksApi.deleteNotebookEntry(e.notebookId!, e.id!).subscribe({
        next: () => {
          this.toast('notebooks.entries.removed');
          this.loadNotebookEntries();
        },
        error: (err: ApiError) => this.error(err),
      }),
    );
  }

  protected currency(): string | undefined {
    return this.purchase()?.currency;
  }

  /** The API sends roi / realizedRoi already in percent (e.g. 42.14). */
  protected percent(value: number | undefined): string {
    return formatPercent(value, localeForLang(this.translate.currentLang));
  }

  protected paymentMethodsLabel(p: PurchasesPurchaseWithRelations): string {
    return (p.paymentMethods ?? []).map((m) => m.name).filter(Boolean).join(', ');
  }

  /** Pictures of one item. */
  protected itemImages(itemId?: string): PurchasesAttachment[] {
    return itemId ? this.attachments().filter((a) => a.itemId === itemId) : [];
  }
  /** Pictures of the purchase itself (not tied to an item). */
  protected readonly purchaseImages = computed(() => this.attachments().filter((a) => isPurchaseImage(a)));
  /** Purchase-level documents (pictures are shown on their item or in the photo strip). */
  protected readonly documents = computed(() => this.attachments().filter((a) => !a.itemId && !isPurchaseImage(a)));

  /** Deadlines + expected refund shown in the "follow-up" group of the overview. */
  protected readonly followUps = computed(() => {
    const p = this.purchase();
    if (!p || p.subscriptionId) {
      return [];
    }
    return this.deadlines().filter((d) => !!d.date);
  });

  // ── Owed / refunds / resales: only shown when used ─────────────────────────
  protected showSection(s: 'reimb' | 'refund' | 'resale'): boolean {
    const p = this.purchase();
    if (this.openForm() === s) {
      return true;
    }
    switch (s) {
      case 'reimb':
        return this.reimbursements().length > 0;
      case 'refund':
        return !!p?.refunds?.length || !!p?.expectedRefundAt;
      case 'resale':
        return !!p?.resales?.length;
    }
  }
  protected readonly hiddenSections = computed(() => {
    this.openForm();
    this.purchase();
    this.reimbursements();
    return (['reimb', 'refund', 'resale'] as const).filter((s) => !this.showSection(s));
  });
  /** Payments + the visible optional sections (to place the add bar in the grid). */
  protected readonly visibleSectionCount = computed(() => 1 + 3 - this.hiddenSections().length);

  protected scrollToFiles(ev: Event): void {
    ev.preventDefault();
    document.getElementById('files')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }

  // ── Document types ─────────────────────────────────────────────────────────
  protected readonly attachmentTypeOptions = computed(() =>
    ATTACHMENT_TYPES.map((v) => ({ value: v, label: this.translate.instant('purchases.attachments.type.' + v) })),
  );
  protected attachmentIcon(type?: string): string {
    return ATTACHMENT_ICONS[type ?? ''] ?? 'pi-file';
  }
  /** The label, else the type for typed documents, else the file name. */
  protected attachmentTitle(a: PurchasesAttachment): string {
    if (a.label) {
      return a.label;
    }
    return a.type && a.type !== 'other' ? this.translate.instant('purchases.attachments.type.' + a.type) : (a.fileName ?? '');
  }
  protected setAttachmentType(a: PurchasesAttachment, type: string): void {
    this.patchAttachment(a, { type: type as PurchasesAttachmentPatch['type'] });
  }
  protected setAttachmentLabel(a: PurchasesAttachment, label: string): void {
    if ((a.label ?? '') !== label.trim()) {
      this.patchAttachment(a, { label: label.trim() });
    }
  }
  private patchAttachment(a: PurchasesAttachment, body: PurchasesAttachmentPatch): void {
    this.api.patchAttachment(this.id(), a.id!, body).subscribe({
      next: (upd) => this.attachments.update((l) => l.map((x) => (x.id === upd.id ? upd : x))),
      error: (err: ApiError) => this.error(err),
    });
  }
  /** Total refunded on one item. */
  protected itemRefunded(itemId?: string): number {
    return (this.purchase()?.refunds ?? []).filter((r) => r.itemId === itemId).reduce((n, r) => n + (r.amountCents ?? 0), 0);
  }
  protected brandRef(id?: string) {
    return this.refs.brands().find((b) => b.id === id);
  }

  protected refName(kind: 'brand' | 'platform' | 'broker' | 'category', id?: string): string {
    if (!id) {
      return '';
    }
    const list =
      kind === 'brand'
        ? this.refs.brands()
        : kind === 'platform'
          ? this.refs.platforms()
          : kind === 'broker'
            ? this.refs.brokers()
            : this.refs.categories();
    return list.find((r) => r.id === id)?.name ?? '';
  }

  /** Shared references shown with their logo in the overview (brand, platform, broker). */
  protected logoRefs(p: PurchasesPurchaseWithRelations) {
    const out: { key: string; kind: 'brand' | 'platform' | 'broker'; ref: { id?: string; name?: string; hasLogo?: boolean; updatedAt?: string } }[] = [];
    const add = (kind: 'brand' | 'platform' | 'broker', id: string | undefined, list: { id?: string; name?: string; hasLogo?: boolean; updatedAt?: string }[]) => {
      const ref = id ? list.find((r) => r.id === id) : undefined;
      if (ref) {
        out.push({ key: 'purchases.detail.' + kind, kind, ref });
      }
    };
    add('brand', p.brandId, this.refs.brands());
    add('platform', p.platformId, this.refs.platforms());
    add('broker', p.brokerId, this.refs.brokers());
    return out;
  }

  /** Payment methods of the purchase, with their catalogue entry (logo). */
  protected methodRefs(p: PurchasesPurchaseWithRelations) {
    const all = this.refs.paymentMethods();
    return (p.paymentMethods ?? []).map((m) => all.find((r) => r.id === m.id) ?? m);
  }

  // ── Status ────────────────────────────────────────────────────────────────
  protected changeStatus(status: string): void {
    if (!status || status === this.purchase()?.status) {
      return;
    }
    this.api.patchPurchase(this.id(), { status }).subscribe({
      next: (p) => {
        this.purchase.set(p);
        this.toast('purchases.detail.statusUpdated');
      },
      error: (err: ApiError) => {
        this.statusModel = this.purchase()?.status ?? '';
        this.error(err);
      },
    });
  }

  // ── Base-currency price (FX) ──────────────────────────────────────────────
  // The base price is estimated server-side from the day's rate; the user can
  // replace it with the amount actually debited (never overwritten afterwards).
  protected readonly baseEditing = signal(false);
  protected baseAmount: number | null = null;

  /**
   * Converts an amount of this purchase into the base currency at the purchase's
   * own rate (fx_rate: the market rate, or the rate implied by a manual base price).
   * Null when there is nothing to convert (same currency, FX off, no rate).
   */
  /** The purchase is in another currency than the base one. */
  protected readonly isForeign = computed(() => {
    const p = this.purchase();
    return !!p?.baseCurrency && !!p.currency && p.baseCurrency !== p.currency;
  });

  /** Base-currency cost of a payment: the real debited amount, else the estimate. */
  protected payBaseCents(pm: PaymentsPayment): number | null {
    return pm.baseAmountCents ?? this.fxBase(pm.amountCents);
  }

  /**
   * Base-currency view of the payments (foreign purchases): paid / remaining
   * against the purchase's base price, and the gap between what the payments
   * really cost and that price once everything is covered (FX / bank fees).
   */
  protected readonly baseSummary = computed(() => {
    const p = this.purchase();
    const list = this.payments();
    if (!this.isForeign() || !list.length || p?.priceBaseCents == null) {
      return null;
    }
    let paid = 0;
    let total = 0;
    let known = true;
    for (const pm of list) {
      const b = this.payBaseCents(pm);
      if (b == null) {
        known = false;
        continue;
      }
      total += b;
      if (pm.paid) {
        paid += b;
      }
    }
    if (!known) {
      return null;
    }
    const covered = this.paymentSummary().uncovered <= 0;
    const remaining = Math.max(0, p.priceBaseCents - paid);
    const gap = covered ? total - p.priceBaseCents : 0;
    return { currency: p.baseCurrency!, paid, total, remaining, gap, actual: list.every((x) => x.baseAmountCents != null) };
  });

  protected fxBase(cents: number | null | undefined): number | null {
    const p = this.purchase();
    if (cents == null || !p?.fxRate || !p.baseCurrency || p.baseCurrency === p.currency) {
      return null;
    }
    return Math.round(cents * p.fxRate);
  }

  protected editBasePrice(): void {
    this.baseAmount = centsToUnit(this.purchase()?.priceBaseCents) ?? null;
    this.baseEditing.set(true);
  }

  protected saveBasePrice(): void {
    if (this.baseAmount == null) {
      this.baseEditing.set(false);
      return;
    }
    this.patchBasePrice(unitToCents(this.baseAmount) ?? 0);
  }

  protected resetBasePrice(): void {
    this.patchBasePrice(null);
  }

  private patchBasePrice(cents: number | null): void {
    // An explicit null reverts to the estimate (the generated type has no null).
    this.api.patchPurchase(this.id(), { priceBaseCents: cents as unknown as number }).subscribe({
      next: (p) => {
        this.purchase.set(p);
        this.baseEditing.set(false);
        this.toast('purchases.fx.saved');
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  // ── Refunded-at (inline date edit; empty clears) ──────────────────────────
  protected readonly refundedAtEditing = signal(false);
  protected refundedAtModel: Date | null = null;

  protected editRefundedAt(): void {
    this.refundedAtModel = fromCalendarDate(this.purchase()?.refundedAt);
    this.refundedAtEditing.set(true);
  }

  protected saveRefundedAt(): void {
    const day = toCalendarDate(this.refundedAtModel);
    // An explicit null clears the date (the generated type has no null).
    const refundedAt = (day ? `${day}T00:00:00Z` : null) as unknown as string;
    this.api.patchPurchase(this.id(), { refundedAt }).subscribe({
      next: (p) => {
        this.purchase.set(p);
        this.refundedAtEditing.set(false);
        this.toast('purchases.detail.refundedAtSaved');
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  /** Hostname of a URL without "www." (empty when unparsable). */
  protected linkHost(url: string | null | undefined): string {
    try {
      return url ? new URL(url).hostname.replace(/^www\./, '') : '';
    } catch {
      return '';
    }
  }

  // ── Refunds ─────────────────────────────────────────────────────────────
  protected addRefund(): void {
    if (this.refundAmount == null) {
      return;
    }
    this.api
      .addRefund(this.id(), {
        amountCents: Math.round(this.refundAmount * 100),
        refundedAt: toCalendarDate(this.refundDate),
        note: this.refundNote.trim() || undefined,
        itemId: this.refundItem ?? undefined,
      })
      .subscribe({
        next: () => {
          this.refundAmount = null;
          this.refundDate = null;
          this.refundNote = '';
          this.refundItem = null;
          this.toast('purchases.refunds.added');
          this.openForm.set(null);
          this.reload();
        },
        error: (err: ApiError) => this.error(err),
      });
  }

  protected deleteRefund(r: PurchasesPurchaseRefund): void {
    if (!r.id) {
      return;
    }
    this.confirm('purchases.refunds.deleteConfirm', 'purchases.refunds.deleteConfirmHeader', () =>
      this.api.deleteRefund(this.id(), r.id!).subscribe({
        next: () => {
          this.toast('purchases.refunds.deleted');
          this.reload();
        },
        error: (err: ApiError) => this.error(err),
      }),
    );
  }

  // ── Resales ─────────────────────────────────────────────────────────────
  protected addResale(): void {
    if (this.resaleAmount == null) {
      return;
    }
    this.api
      .addResale(this.id(), {
        amountCents: Math.round(this.resaleAmount * 100),
        commissionCents: this.resaleCommission != null ? Math.round(this.resaleCommission * 100) : undefined,
        feesCents: this.resaleFees != null ? Math.round(this.resaleFees * 100) : undefined,
        soldAt: toCalendarDate(this.resaleDate),
        buyer: this.resaleBuyer.trim() || undefined,
        note: this.resaleNote.trim() || undefined,
        itemIds: this.resaleItems.length ? this.resaleItems : undefined,
      })
      .subscribe({
        next: () => {
          this.resaleAmount = null;
          this.resaleCommission = null;
          this.resaleFees = null;
          this.resaleDate = null;
          this.resaleNote = '';
          this.resaleBuyer = '';
          this.resaleItems = [];
          this.toast('purchases.resales.added');
          this.openForm.set(null);
          this.reload();
        },
        error: (err: ApiError) => this.error(err),
      });
  }

  protected deleteResale(r: PurchasesPurchaseResale): void {
    if (!r.id) {
      return;
    }
    this.confirm('purchases.resales.deleteConfirm', 'purchases.resales.deleteConfirmHeader', () =>
      this.api.deleteResale(this.id(), r.id!).subscribe({
        next: () => {
          this.toast('purchases.resales.deleted');
          this.reload();
        },
        error: (err: ApiError) => this.error(err),
      }),
    );
  }

  // ── Payments ────────────────────────────────────────────────────────────
  private reloadPayments(): void {
    this.payApi.listPurchasePayments(this.id()).subscribe({ next: (l) => this.payments.set(l ?? []), error: () => {} });
    this.payApi.listPurchaseReimbursements(this.id()).subscribe({ next: (l) => this.reimbursements.set(l ?? []), error: () => {} });
  }

  protected accountOf(id?: string) {
    return this.accountStore.accounts().find((a) => a.id === id);
  }

  protected accountName(id?: string): string {
    const all = this.accountStore.accounts();
    return accountLabel(all.find((a) => a.id === id), all);
  }

  /** Translated channel of a payment ('' when unspecified). */
  protected channelName(c?: string): string {
    return c ? this.translate.instant('payments.channel.' + c) : '';
  }

  /** Picking an account pre-selects its usual channel (card, direct debit, wallet…). */
  protected onPayAccountChange(id: string | null): void {
    this.payChannel = defaultChannel(this.accountOf(id ?? undefined)?.kind) || null;
  }

  protected onEditAccountChange(id: string | null): void {
    this.editChannel = defaultChannel(this.accountOf(id ?? undefined)?.kind) || null;
  }

  protected methodName(id?: string): string {
    return id ? (this.refs.paymentMethods().find((m) => m.id === id)?.name ?? '') : '';
  }

  /** Which inline "add" form is open (one at a time). */
  protected readonly openForm = signal<'pay' | 'reimb' | 'refund' | 'resale' | null>(null);
  protected toggleForm(f: 'pay' | 'reimb' | 'refund' | 'resale'): void {
    const next = this.openForm() === f ? null : f;
    this.openForm.set(next);
    if (next === 'pay') {
      this.prefillPayment();
    }
  }

  /**
   * Pre-fills the amount with what is not yet covered (the full price for the
   * first payment) and, for the first payment, the purchase date.
   */
  protected prefillPayment(): void {
    const first = !this.payments().length;
    if (this.payAmount == null) {
      const left = first ? (this.purchase()?.priceCents ?? 0) : this.paymentSummary().uncovered;
      if (left > 0) {
        this.payAmount = left / 100;
      }
    }
    if (first && !this.payDate) {
      this.payDate = fromCalendarDate(this.purchase()?.purchasedAt);
    }
  }

  protected installmentPreview(): number | null {
    if (this.payAmount == null || this.payInstallments < 2) {
      return null;
    }
    return Math.floor(Math.round(this.payAmount * 100) / this.payInstallments);
  }

  protected addPayment(): void {
    if (this.payAmount == null) {
      return;
    }
    const plan = this.payInstallments > 1;
    this.payApi
      .addPurchasePayment(this.id(), {
        amountCents: Math.round(this.payAmount * 100),
        dueDate: toCalendarDate(this.payDate),
        accountId: this.payAccount ?? undefined,
        methodId: this.payMethod ?? undefined,
        channel: this.payChannel ?? undefined,
        installments: plan ? this.payInstallments : undefined,
        intervalDays: plan ? this.payInterval : undefined,
        note: this.payNote.trim() || undefined,
        baseAmountCents: !plan && this.isForeign() && this.payBase != null ? Math.round(this.payBase * 100) : undefined,
      })
      .subscribe({
        next: () => {
          this.payAmount = null;
          this.payDate = null;
          this.payInstallments = 1;
          this.payInterval = 0;
          this.payNote = '';
          this.payBase = null;
          this.toast('purchases.payments.added');
          this.openForm.set(null);
          this.reloadPayments();
        },
        error: (err: ApiError) => this.error(err),
      });
  }

  // Inline edit of one payment / instalment (amount + due date). Each instalment
  // is independent: the plan total becomes the sum of its rows (fees allowed),
  // the purchase price is unchanged and the difference shows as uncovered.
  protected readonly editingPaymentId = signal<string | null>(null);
  protected editAmount: number | null = null;
  protected editDate: Date | null = null;
  protected editAccount: string | null = null;
  protected editChannel: string | null = null;
  protected editBase: number | null = null;

  protected startEditPayment(p: PaymentsPayment): void {
    this.editAmount = (p.amountCents ?? 0) / 100;
    this.editAccount = p.accountId ?? null;
    this.editChannel = p.channel || null;
    this.editDate = fromCalendarDate(p.dueDate);
    this.editBase = p.baseAmountCents != null ? p.baseAmountCents / 100 : null;
    this.editingPaymentId.set(p.id ?? null);
  }

  protected cancelEditPayment(): void {
    this.editingPaymentId.set(null);
  }

  protected saveEditPayment(p: PaymentsPayment): void {
    if (this.editAmount == null || this.editAmount <= 0 || !this.editDate) {
      return;
    }
    this.payApi
      .patchPurchasePayment(this.id(), p.id!, {
        amountCents: Math.round(this.editAmount * 100),
        dueDate: toCalendarDate(this.editDate),
        accountId: this.editAccount ?? undefined,
        clearAccount: !this.editAccount && !!p.accountId,
        channel: this.editChannel ?? '',
        baseAmountCents: this.isForeign() && this.editBase != null ? Math.round(this.editBase * 100) : undefined,
        clearBaseAmount: this.isForeign() && this.editBase == null && p.baseAmountCents != null,
      })
      .subscribe({
        next: () => {
          this.editingPaymentId.set(null);
          this.toast('purchases.payments.updated');
          this.reloadPayments();
        },
        error: (err: ApiError) => this.error(err),
      });
  }

  protected togglePaid(p: PaymentsPayment): void {
    this.payApi.patchPurchasePayment(this.id(), p.id!, { paid: !p.paid }).subscribe({
      next: () => this.reloadPayments(),
      error: (err: ApiError) => this.error(err),
    });
  }

  protected deletePayment(p: PaymentsPayment): void {
    const plan = !!p.planId && (p.installmentCount ?? 1) > 1;
    this.confirm(
      plan ? 'purchases.payments.deletePlanConfirm' : 'purchases.payments.deleteConfirm',
      'purchases.payments.deleteConfirmHeader',
      () =>
        this.payApi.deletePurchasePayment(this.id(), p.id!, plan).subscribe({
          next: () => {
            this.toast('purchases.payments.deleted');
            this.reloadPayments();
          },
          error: (err: ApiError) => this.error(err),
        }),
    );
  }

  // ── Reimbursements (owed by a person) ───────────────────────────────────
  protected addReimbursement(): void {
    if (this.reimbAmount == null || !this.reimbDebtor.trim()) {
      return;
    }
    this.payApi
      .addPurchaseReimbursement(this.id(), {
        debtor: this.reimbDebtor.trim(),
        amountCents: Math.round(this.reimbAmount * 100),
        expectedAt: toCalendarDate(this.reimbExpected),
        note: this.reimbNote.trim() || undefined,
      })
      .subscribe({
        next: () => {
          this.reimbDebtor = '';
          this.reimbAmount = null;
          this.reimbExpected = null;
          this.reimbNote = '';
          this.toast('purchases.reimbursements.added');
          this.openForm.set(null);
          this.reloadPayments();
        },
        error: (err: ApiError) => this.error(err),
      });
  }

  protected toggleReceived(r: PaymentsReimbursement): void {
    this.payApi.patchPurchaseReimbursement(this.id(), r.id!, { received: !r.receivedAt }).subscribe({
      next: () => {
        this.toast(r.receivedAt ? 'purchases.reimbursements.markedPending' : 'purchases.reimbursements.markedReceived');
        this.reloadPayments();
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected deleteReimbursement(r: PaymentsReimbursement): void {
    this.confirm('purchases.reimbursements.deleteConfirm', 'purchases.reimbursements.deleteConfirmHeader', () =>
      this.payApi.deletePurchaseReimbursement(this.id(), r.id!).subscribe({
        next: () => {
          this.toast('purchases.reimbursements.deleted');
          this.reloadPayments();
        },
        error: (err: ApiError) => this.error(err),
      }),
    );
  }

  // ── Attachments ─────────────────────────────────────────────────────────
  protected onFileSelected(event: Event): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) {
      return;
    }
    this.api.uploadAttachment(this.id(), file).subscribe({
      next: () => {
        input.value = '';
        this.toast('purchases.attachments.uploaded');
        this.reload();
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected onImagesSelected(event: Event): void {
    const input = event.target as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    if (!files.length) {
      return;
    }
    forkJoin(files.map((f) => this.api.uploadAttachment(this.id(), f, 'image'))).subscribe({
      next: () => {
        input.value = '';
        this.toast('purchases.images.uploaded');
        this.reload();
      },
      error: (err: ApiError) => {
        input.value = '';
        this.error(err);
        this.reload();
      },
    });
  }

  protected download(a: PurchasesAttachment): void {
    if (!a.id) {
      return;
    }
    this.api.downloadAttachment(this.id(), a.id).subscribe({
      next: (blob) => triggerBlobDownload(blob, a.fileName || 'attachment'),
      error: (err: ApiError) => this.error(err),
    });
  }

  protected view(a: PurchasesAttachment): void {
    if (!a.id) {
      return;
    }
    const [pid, id] = [this.id(), a.id];
    this.viewer.set({ fileName: a.fileName || 'attachment', mimeType: a.mimeType, load: () => this.api.downloadAttachment(pid, id) });
  }

  protected deleteAttachment(a: PurchasesAttachment): void {
    if (!a.id) {
      return;
    }
    this.confirm(
      'purchases.attachments.deleteConfirm',
      'purchases.attachments.deleteConfirmHeader',
      () =>
        this.api.deleteAttachment(this.id(), a.id!).subscribe({
          next: () => {
            this.toast('purchases.attachments.deleted');
            this.reload();
          },
          error: (err: ApiError) => this.error(err),
        }),
    );
  }

  // ── Delete purchase ────────────────────────────────────────────────────────
  protected deletePurchase(): void {
    this.confirm('purchases.deleteConfirm', 'purchases.deleteConfirmHeader', () =>
      this.api.deletePurchase(this.id()).subscribe({
        next: () => {
          this.toast('purchases.deleted');
          void this.router.navigate(['/app/purchases']);
        },
        error: (err: ApiError) => this.error(err),
      }),
    );
  }

  // ── Helpers ─────────────────────────────────────────────────────────────
  private confirm(messageKey: string, headerKey: string, accept: () => void): void {
    this.confirmation.confirm({
      header: this.translate.instant(headerKey),
      message: this.translate.instant(messageKey),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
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

/** A picture of the purchase itself: an image attachment tied to no item. */
function isPurchaseImage(a: PurchasesAttachment): boolean {
  return !a.itemId && a.type === 'image' && !!a.mimeType?.startsWith('image/');
}
