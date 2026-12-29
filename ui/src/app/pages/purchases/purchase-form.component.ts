import { Location } from '@angular/common';
import { BackLinkDirective, InAppHistory, leaveForm } from '../../shared/utils/back-link.directive';
import { FormBlockComponent } from '@shared/components/form-block/form-block.component';
import { isImplicitItem } from '@shared/purchases/implicit-item';
import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { NotebookFileDialogComponent } from '../notebooks/notebook-file-dialog.component';
import { AccountLogoComponent } from '@shared/components/account-logo/account-logo.component';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, input, OnInit, signal, WritableSignal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { DateFormatService } from '@core/i18n/date-format.service';
import { FormArray, FormControl, FormGroup, FormsModule, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { forkJoin, map, Observable, of, switchMap } from 'rxjs';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { DatePicker } from 'primeng/datepicker';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Textarea } from 'primeng/textarea';

import {
  DocumentsDraft,
  DocumentsService,
  DocumentsSuggestion,
  HouseholdsService,
  PaymentsPaymentInput,
  PaymentsReimbursementInput,
  NotebooksService,
  PaymentsService,
  PurchasesAttachment,
  PurchasesAttachmentPatch,
  PurchasesPurchaseAdjustmentInput,
  PurchasesPurchaseInput,
  PurchasesPurchaseItem,
  PurchasesPurchaseRefundInput,
  PurchasesPurchaseResaleInput,
  PurchasesPurchaseItemInput,
  PurchasesPurchasePatch,
  PurchasesPurchaseWithRelations,
  PurchasesReference,
  PurchasesService,
  PurchasesSharedReference,
  ReferencesService,
  NotebooksDetail,
  NotebooksPurchaseEntry,
} from '@core/api';
import { MultiSelectModule } from 'primeng/multiselect';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
import { NOTEBOOK_DEFAULT_COLOR } from '@shared/notebooks/notebook-totals';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { AttachmentImageComponent } from '@shared/components/attachment-image/attachment-image.component';
import { ComboboxComponent } from '@shared/components/combobox/combobox.component';
import { unitToCents } from '@shared/money/money';
import { breakdownTotals, PriceAdjustment, PriceItem } from '@shared/purchases/adjustments';
import { MoneyPipe } from '@shared/money/money.pipe';
import { groupPayments, MoneyFormItem, paymentInputOf, usedUnitsByItem } from '@shared/purchases/money-forms/money-forms';
import { MoneyItemRefComponent } from '@shared/purchases/money-forms/money-item-ref.component';
import { PaymentFormComponent } from '@shared/purchases/money-forms/payment-form.component';
import { RefundFormComponent } from '@shared/purchases/money-forms/refund-form.component';
import { ResaleFormComponent } from '@shared/purchases/money-forms/resale-form.component';
import { DebtFormComponent } from '@shared/purchases/money-forms/debt-form.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { triggerBlobDownload } from '@shared/utils/download';
import { accountLabel, PaymentAccountStore } from '@shared/payments/payment-account-store.service';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { PrivateReferenceKind, SharedReferenceKind } from '@shared/vocab/vocab';
import { VocabService } from '@shared/vocab/vocab.service';
import { addToDate, fromCalendarDate, toCalendarDate, today } from '@shared/utils/calendar-date';

/**
 * A payment / debt / refund / resale in the purchase form. Existing ones (edit
 * mode) carry their server id; every change (add, edit, delete) is applied when
 * the purchase is saved, with the same payload as the standalone forms.
 */
interface MoneyRow<T> {
  key: number;
  /** Server id (first instalment for a plan); absent for a new row. */
  id?: string;
  value: T;
  /** An existing row edited in the form. */
  dirty?: boolean;
  /** An existing row removed in the form. */
  deleted?: boolean;
}

type MoneyKind = 'pay' | 'debt' | 'refund' | 'resale';

/** Per-item fields that override the order's value when set. */
const ITEM_DETAIL_KEYS = [
  'brandName',
  'status',
  'cashback',
  'cashbackStatus',
  'deliveryDate',
  'returnDeadline',
  'warrantyUntil',
  'expectedRefundAt',
  'link',
  'note',
] as const;

/** Resolved reference ids for a purchase payload. */
interface ResolvedRefs {
  /** Item brand name (lower-cased) -> id. */
  itemBrandIds: Map<string, string | undefined>;
  categoryId?: string;
  tagIds: string[];
  brandId?: string;
  platformId?: string;
  brokerId?: string;
  paymentMethodIds: string[];
}

/** Document types a purchase document can take (pictures are handled apart). */
const DOCUMENT_TYPES = ['invoice', 'receipt', 'delivery_note', 'payment_proof', 'cashback_proof', 'warranty', 'dispute', 'other'] as const;

/** A document staged in create mode, uploaded with its type and label on save. */
interface StagedDocument {
  file: File;
  type: string;
  label: string;
}

@Component({
  selector: 'app-purchase-form',
  imports: [
    BackLinkDirective,
    FormBlockComponent,
    NotebookCoverComponent,
    NotebookFileDialogComponent,
    MultiSelectModule,
    AccountLogoComponent,
    ReactiveFormsModule,
    FormsModule,
    RouterLink,
    TranslatePipe,
    ButtonModule,
    Checkbox,
    DatePicker,
    InputNumber,
    InputText,
    Select,
    Textarea,
    ComboboxComponent,
    AttachmentImageComponent,
    PaymentFormComponent,
    RefundFormComponent,
    ResaleFormComponent,
    DebtFormComponent,
    MoneyItemRefComponent,
    MoneyPipe,
    LocalDatePipe,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './purchase-form.component.html',
})
export class PurchaseFormComponent implements OnInit {
  protected readonly dateFormat = inject(DateFormatService);
  private readonly api = inject(PurchasesService);
  private readonly refApi = inject(ReferencesService);
  private readonly documentsApi = inject(DocumentsService);
  private readonly householdsApi = inject(HouseholdsService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly location = inject(Location);
  private readonly inAppHistory = inject(InAppHistory);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly payApi = inject(PaymentsService);
  protected readonly accountStore = inject(PaymentAccountStore);

  // ── Payments / debts / refunds / resales (applied when the purchase is saved) ──
  private moneyKey = 0;
  protected readonly payRows = signal<MoneyRow<PaymentsPaymentInput>[]>([]);
  protected readonly debtRows = signal<MoneyRow<PaymentsReimbursementInput>[]>([]);
  protected readonly refundRows = signal<MoneyRow<PurchasesPurchaseRefundInput>[]>([]);
  protected readonly resaleRows = signal<MoneyRow<PurchasesPurchaseResaleInput>[]>([]);
  /** The form open: adding (key null) or editing a row of a kind. */
  protected readonly moneyEdit = signal<{ kind: MoneyKind; key: number | null } | null>(null);
  /** Values the open form starts from (stable while it is open). */
  protected readonly moneyValue = signal<unknown>(null);
  /** Sections opened from the "Add" bar even though still empty. */
  protected readonly openedSections = signal<Set<string>>(new Set());

  private rowsOf(kind: MoneyKind): WritableSignal<MoneyRow<unknown>[]> {
    const map: Record<MoneyKind, unknown> = {
      pay: this.payRows,
      debt: this.debtRows,
      refund: this.refundRows,
      resale: this.resaleRows,
    };
    return map[kind] as WritableSignal<MoneyRow<unknown>[]>;
  }

  private newRows<T>(values: { id?: string; value: T }[]): MoneyRow<T>[] {
    return values.map((v) => ({ key: ++this.moneyKey, id: v.id, value: v.value }));
  }

  /** Rows still shown (deleted ones are hidden until save). */
  protected visible<T>(rows: MoneyRow<T>[]): MoneyRow<T>[] {
    return rows.filter((r) => !r.deleted);
  }

  protected isAdding(kind: MoneyKind): boolean {
    const e = this.moneyEdit();
    return !!e && e.kind === kind && e.key == null;
  }

  protected isEditing(kind: MoneyKind, key: number): boolean {
    const e = this.moneyEdit();
    return !!e && e.kind === kind && e.key === key;
  }

  protected toggleAdd(kind: MoneyKind): void {
    if (this.isAdding(kind)) {
      this.moneyEdit.set(null);
      return;
    }
    this.moneyValue.set(kind === 'pay' ? this.paymentPrefill() : null);
    this.moneyEdit.set({ kind, key: null });
  }

  protected editRow(kind: MoneyKind, row: MoneyRow<unknown>): void {
    this.moneyValue.set(row.value);
    this.moneyEdit.set({ kind, key: row.key });
  }

  /** Stores what a form emitted: a new row, or the edited values of a row. */
  protected saveRow(kind: MoneyKind, value: unknown): void {
    const e = this.moneyEdit();
    const rows = this.rowsOf(kind);
    if (e?.key == null) {
      rows.update((l) => [...l, { key: ++this.moneyKey, value }]);
    } else {
      rows.update((l) => l.map((r) => (r.key === e.key ? { ...r, value, dirty: !!r.id } : r)));
    }
    this.moneyEdit.set(null);
  }

  protected removeRow(kind: MoneyKind, row: MoneyRow<unknown>): void {
    const rows = this.rowsOf(kind);
    rows.update((l) => (row.id ? l.map((r) => (r.key === row.key ? { ...r, deleted: true } : r)) : l.filter((r) => r.key !== row.key)));
    if (this.moneyEdit()?.key === row.key) {
      this.moneyEdit.set(null);
    }
  }

  /** A row with unsaved changes (new or edited). */
  protected pending(row: MoneyRow<unknown>): boolean {
    return !row.id || !!row.dirty;
  }

  protected paymentValue(): PaymentsPaymentInput | null {
    return this.moneyValue() as PaymentsPaymentInput | null;
  }
  protected debtValue(): PaymentsReimbursementInput | null {
    return this.moneyValue() as PaymentsReimbursementInput | null;
  }
  protected refundValue(): PurchasesPurchaseRefundInput | null {
    return this.moneyValue() as PurchasesPurchaseRefundInput | null;
  }
  protected resaleValue(): PurchasesPurchaseResaleInput | null {
    return this.moneyValue() as PurchasesPurchaseResaleInput | null;
  }

  /** New payment: what is left to pay, on the purchase date for the first one, the only payment method. */
  private paymentPrefill(): PaymentsPaymentInput {
    const rows = this.visible(this.payRows());
    const paid = rows.reduce((sum, r) => sum + (r.value.amountCents ?? 0), 0);
    const left = this.priceCentsNow() - paid;
    const method =
      this.paymentMethodNames.length === 1
        ? this.refs.paymentMethods().find((m) => (m.name ?? '').toLowerCase() === this.paymentMethodNames[0].toLowerCase())
        : undefined;
    return {
      amountCents: left > 0 ? left : undefined,
      dueDate: rows.length ? undefined : toCalendarDate(this.form.controls.purchasedAt.value),
      methodId: method?.id,
    };
  }

  /** Key of an article of the form for refunds / resales / debts (its id, or a temporary key). */
  private readonly itemKeys = new WeakMap<FormGroup, string>();
  private itemKeySeq = 0;
  private itemKey(g: FormGroup): string {
    const id = g.controls['id'].value as string | null;
    if (id) {
      return id;
    }
    let k = this.itemKeys.get(g);
    if (!k) {
      k = `new:${++this.itemKeySeq}`;
      this.itemKeys.set(g, k);
    }
    return k;
  }

  /** Articles a refund / resale / debt can target (several, or one of several units). */
  protected readonly moneyItems = computed<MoneyFormItem[]>(() => {
    this.formTick();
    this.attachments();
    const rows = this.items.controls.filter((g) => (g.controls['label'].value as string)?.trim());
    if (!rows.length || (rows.length === 1 && (Number(rows[0].controls['quantity'].value) || 1) <= 1)) {
      return [];
    }
    const used = usedUnitsByItem(
      [...this.refundRows(), ...this.resaleRows()].filter((r) => !r.deleted).map((r) => r.value),
    );
    return rows.map((g) => ({
      value: this.itemKey(g),
      label: (g.controls['label'].value as string).trim(),
      quantity: Number(g.controls['quantity'].value) || 1,
      usedUnits: used.get(this.itemKey(g)) ?? 0,
      purchaseId: this.id(),
      imageId: this.itemImages(g)[0]?.id,
    }));
  });

  protected moneyItem(key?: string): MoneyFormItem | undefined {
    return key ? this.moneyItems().find((i) => i.value === key) : undefined;
  }

  /** Real id of an article key once the purchase is saved (new articles by position). */
  private resolveItem(key: string | undefined, saved: PurchasesPurchaseWithRelations): string | undefined {
    if (!key) {
      return undefined;
    }
    const savedItems = saved.items ?? [];
    if (!key.startsWith('new:')) {
      return savedItems.some((it) => it.id === key) ? key : undefined;
    }
    const rows = this.items.controls.filter((g) => (g.controls['label'].value as string)?.trim());
    const idx = rows.findIndex((g) => this.itemKeys.get(g) === key);
    return idx >= 0 ? savedItems[idx]?.id : undefined;
  }

  /** Owed / refunds / resales are mostly empty: only shown when used or opened. */
  protected showSection(s: 'owed' | 'refunds' | 'resales'): boolean {
    if (this.openedSections().has(s)) {
      return true;
    }
    switch (s) {
      case 'owed':
        return this.visible(this.debtRows()).length > 0;
      case 'refunds':
        return this.visible(this.refundRows()).length > 0 || !!this.form.controls.expectedRefundAt.value;
      case 'resales':
        return this.visible(this.resaleRows()).length > 0;
    }
  }

  protected hiddenSections(): ('owed' | 'refunds' | 'resales')[] {
    return (['owed', 'refunds', 'resales'] as const).filter((s) => !this.showSection(s));
  }

  protected sectionLabel(s: 'owed' | 'refunds' | 'resales'): string {
    return 'purchases.detail.section.' + { owed: 'reimb', refunds: 'refund', resales: 'resale' }[s];
  }

  protected openSection(s: 'owed' | 'refunds' | 'resales'): void {
    this.openedSections.update((set) => new Set(set).add(s));
    this.toggleAdd(({ owed: 'debt', refunds: 'refund', resales: 'resale' } as const)[s]);
  }

  // ── Notebooks to file the purchase in on save ───────────────────────────────
  protected readonly notebookStore = inject(NotebookStore);
  private readonly notebooksApi = inject(NotebooksService);
  /** Notebooks the purchase is already in (edit mode). */
  protected readonly currentNotebooks = signal<{ id?: string; name?: string; color?: string }[]>([]);
  /** Notebooks picked in the form (added on save). */
  protected notebookPick: string[] = [];
  protected readonly notebookOptions = computed(() => {
    const already = new Set(this.currentNotebooks().map((n) => n.id));
    return this.notebookStore.active().filter((n) => !already.has(n.id));
  });
  protected readonly notebookDefaultColor = NOTEBOOK_DEFAULT_COLOR;

  // ── Folded form blocks: opened when they hold something ─────────────────────
  protected readonly cashbackOpen = signal(false);
  protected readonly afterOpen = signal(false);
  protected readonly moreOpen = signal(false);
  /** The loaded purchase had real articles (removing them all sends []). */
  private hadItems = false;

  /** Opens the folded blocks that already hold values (after load / prefill). */
  private syncBlocks(): void {
    const v = this.form.getRawValue();
    if (this.brokerName || v.cashbackCents != null || (v.cashbackStatus && v.cashbackStatus !== 'none')) {
      this.cashbackOpen.set(true);
    }
    if (v.returnDeadline || v.warrantyUntil) {
      this.afterOpen.set(true);
    }
    if (v.note || (v.retailPriceCents != null && !this.hasItems())) {
      this.moreOpen.set(true);
    }
  }

  private shortDate(d: Date | null): string {
    return d ? d.toLocaleDateString(this.translate.currentLang || undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '';
  }

  protected cashbackSummary(): string {
    const v = this.form.getRawValue();
    const parts = [this.brokerName];
    if (v.cashbackCents != null) {
      parts.push(`${v.cashbackCents.toFixed(2)} ${v.currency}`);
    }
    return parts.filter(Boolean).join(' · ');
  }

  protected afterSummary(): string {
    const v = this.form.getRawValue();
    const parts: string[] = [];
    if (v.returnDeadline) {
      parts.push(this.translate.instant('purchases.form.summary.return', { date: this.shortDate(v.returnDeadline) }));
    }
    if (v.warrantyUntil) {
      parts.push(this.translate.instant('purchases.form.summary.warranty', { date: this.shortDate(v.warrantyUntil) }));
    }
    return parts.join(' · ');
  }

  protected moreSummary(): string {
    const v = this.form.getRawValue();
    return v.note ? v.note.split('\n')[0].slice(0, 60) : '';
  }

  /** File one saved item in a notebook (same dialog as the detail page). */
  protected showItemFileDialog = false;
  protected readonly fileItemId = signal<string | null>(null);

  protected fileItemInNotebook(itemId: string): void {
    this.fileItemId.set(itemId);
    this.showItemFileDialog = true;
  }

  /** Notebook entries of the purchase (edit mode), shown under their item. */
  protected readonly notebookEntries = signal<NotebooksPurchaseEntry[]>([]);

  protected itemNotebooks(itemId: string | null): NotebooksPurchaseEntry[] {
    return itemId ? this.notebookEntries().filter((e) => e.itemId === itemId) : [];
  }

  private loadNotebookEntries(id: string): void {
    this.notebooksApi.getPurchaseNotebooks(id).subscribe({ next: (l) => this.notebookEntries.set(l ?? []), error: () => {} });
  }

  protected onItemFiled(nb: NotebooksDetail): void {
    const pid = this.id();
    if (pid) {
      this.loadNotebookEntries(pid);
    }
    if (!this.currentNotebooks().some((n) => n.id === nb.id)) {
      this.currentNotebooks.update((l) => [...l, { id: nb.id, name: nb.name, color: nb.color }]);
    }
  }

  private fileInNotebooks(purchaseId: string): Observable<unknown> {
    const calls = this.notebookPick.map((nb) => this.notebooksApi.addNotebookEntries(nb, { purchaseId }));
    if (!calls.length) {
      return of(null);
    }
    return forkJoin(calls).pipe(map(() => this.notebookStore.refresh()));
  }

  protected accountOf(id?: string) {
    return this.accountStore.accounts().find((a) => a.id === id);
  }

  protected accountName(id?: string): string {
    const all = this.accountStore.accounts();
    const acc = all.find((a) => a.id === id);
    const label = accountLabel(acc, all);
    return acc?.archived ? `${label} (${this.translate.instant('paymentAccounts.archivedSuffix')})` : label;
  }

  /**
   * Applies the payments / debts / refunds / resales typed in the form to the
   * saved purchase (create, update, delete), then files it in notebooks.
   */
  private savePaymentDetails(saved: PurchasesPurchaseWithRelations, ids: ResolvedRefs): Observable<unknown> {
    const purchaseId = saved.id!;
    const calls: Observable<unknown>[] = [];
    const apply = <T>(
      rows: MoneyRow<T>[],
      ops: { add: (v: T) => Observable<unknown>; update: (id: string, v: T) => Observable<unknown>; remove: (r: MoneyRow<T>) => Observable<unknown> },
    ) => {
      for (const r of rows) {
        if (r.id && r.deleted) {
          calls.push(ops.remove(r));
        } else if (r.id && r.dirty) {
          calls.push(ops.update(r.id, r.value));
        } else if (!r.id && !r.deleted) {
          calls.push(ops.add(r.value));
        }
      }
    };
    const withMethod = (v: PaymentsPaymentInput): PaymentsPaymentInput =>
      v.methodId || ids.paymentMethodIds.length !== 1 ? v : { ...v, methodId: ids.paymentMethodIds[0] };
    apply(this.payRows(), {
      add: (v) => this.payApi.addPurchasePayment(purchaseId, withMethod(v)),
      update: (id, v) => this.payApi.replacePurchasePayment(purchaseId, id, v),
      remove: (r) => this.payApi.deletePurchasePayment(purchaseId, r.id!, (r.value.installments ?? 1) > 1),
    });
    apply(this.debtRows(), {
      add: (v) => this.payApi.addPurchaseReimbursement(purchaseId, { ...v, itemId: this.resolveItem(v.itemId, saved) }),
      update: (id, v) => this.payApi.updatePurchaseReimbursement(purchaseId, id, { ...v, itemId: this.resolveItem(v.itemId, saved) }),
      remove: (r) => this.payApi.deletePurchaseReimbursement(purchaseId, r.id!),
    });
    apply(this.refundRows(), {
      add: (v) => this.api.addRefund(purchaseId, { ...v, itemId: this.resolveItem(v.itemId, saved) }),
      update: (id, v) => this.api.updateRefund(purchaseId, id, { ...v, itemId: this.resolveItem(v.itemId, saved) }),
      remove: (r) => this.api.deleteRefund(purchaseId, r.id!),
    });
    const resaleItems = (v: PurchasesPurchaseResaleInput) =>
      (v.itemIds ?? []).map((k) => this.resolveItem(k, saved)).filter((x): x is string => !!x);
    apply(this.resaleRows(), {
      add: (v) => this.api.addResale(purchaseId, { ...v, itemIds: resaleItems(v) }),
      update: (id, v) => this.api.updateResale(purchaseId, id, { ...v, itemIds: resaleItems(v) }),
      remove: (r) => this.api.deleteResale(purchaseId, r.id!),
    });
    calls.push(this.fileInNotebooks(purchaseId));
    return forkJoin(calls);
  }
  protected readonly vocab = inject(VocabService);
  protected readonly refs = inject(ReferenceStore);

  /** Present in edit mode (`/app/purchases/:id/edit`), absent when creating. */
  readonly id = input<string>();
  /** `?draft=` (create mode): pre-fill from a document-inbox draft, attach its file on save. */
  readonly draft = input<string>();

  /** The draft this purchase is being created from, if any. */
  protected readonly fromDraft = signal<DocumentsDraft | null>(null);

  protected readonly saving = signal(false);

  /** The user's households and whether this purchase is shared with each (hidden when none). */
  protected readonly households = signal<{ id: string; name: string; shared: boolean }[]>([]);

  // Attachments: existing ones in edit mode; staged (uploaded after save) in create mode.
  protected readonly attachments = signal<PurchasesAttachment[]>([]);
  /** Documents picked before the purchase exists, with the type / label to upload them with. */
  protected readonly stagedFiles = signal<StagedDocument[]>([]);
  /** Document types offered (invoice first: the default). */
  protected readonly attachmentTypeOptions = computed(() =>
    DOCUMENT_TYPES.map((v) => ({ value: v, label: this.translate.instant('purchases.attachments.type.' + v) })),
  );

  // Every reference field is chosen by name (type-to-create); resolved to ids on save.
  protected categoryName = '';
  protected tagNames: string[] = [];
  protected brandName = '';
  protected platformName = '';
  protected brokerName = '';
  protected paymentMethodNames: string[] = [];

  protected readonly categoryOptions = computed(() => this.privNames(this.refs.categories()));
  protected readonly tagOptions = computed(() => this.privNames(this.refs.tags()));
  protected readonly brandOptions = computed(() => this.sharedNames(this.refs.brands()));
  protected readonly platformOptions = computed(() => this.sharedNames(this.refs.platforms()));
  protected readonly brokerOptions = computed(() => this.sharedNames(this.refs.brokers()));
  protected readonly paymentMethodOptions = computed(() => this.sharedNames(this.refs.paymentMethods()));

  protected readonly form = new FormGroup({
    label: new FormControl('', { nonNullable: true }),
    orderNumber: new FormControl('', { nonNullable: true }),
    status: new FormControl('ordered', { nonNullable: true }),
    cashbackStatus: new FormControl('none', { nonNullable: true }),
    priceCents: new FormControl<number | null>(null, { validators: [Validators.required] }),
    cashbackCents: new FormControl<number | null>(null),
    retailPriceCents: new FormControl<number | null>(null),
    currency: new FormControl('EUR', { nonNullable: true }),
    purchasedAt: new FormControl<Date | null>(new Date(), { validators: [Validators.required] }),
    expectedRefundAt: new FormControl<Date | null>(null),
    returnDeadline: new FormControl<Date | null>(null),
    warrantyUntil: new FormControl<Date | null>(null),
    refundedAt: new FormControl<Date | null>(null),
    /** Real amount in the base currency (bank statement); empty = day-rate estimate. */
    baseAmount: new FormControl<number | null>(null),
    link: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
    items: new FormArray<FormGroup>([]),
    adjustments: new FormArray<FormGroup>([]),
  });

  // ── Foreign currency: real amount in the base currency / exchange rate ─────
  /** Base currency of the purchase (the user's, for a new one). */
  private readonly loadedBase = signal<string | null>(null);
  /** Day-rate estimate of the base amount of the loaded purchase (cents). */
  protected readonly baseEstimateCents = signal<number | null>(null);
  /** The loaded purchase had a manual base amount. */
  private baseWasManual = false;
  protected readonly baseCurrency = computed(
    () => this.loadedBase() || this.auth.currentUser()?.baseCurrency || 'EUR',
  );
  /** Paid in another currency than the base one. */
  protected readonly isForeign = computed(() => {
    this.formTick();
    const cur = (this.form.controls.currency.value || '').trim().toUpperCase();
    return !!cur && cur !== this.baseCurrency().toUpperCase();
  });
  /** Price in the purchase currency (cents): from the items when there are some. */
  private priceCentsNow(): number {
    return this.hasItems() ? this.derivedTotals().price : (unitToCents(this.form.controls.priceCents.value) ?? 0);
  }
  /** Effective rate (base per unit of purchase currency) of the real amount, if set. */
  protected readonly fxRate = computed(() => {
    this.formTick();
    const base = this.form.controls.baseAmount.value;
    const price = this.priceCentsNow();
    return base != null && price > 0 ? Math.round((base * 100 * 10000) / price) / 10000 : null;
  });
  /** Sets the real amount from an exchange rate typed by the user. */
  protected setRate(rate: number | null): void {
    const price = this.priceCentsNow();
    this.form.controls.baseAmount.setValue(rate != null && rate > 0 && price > 0 ? Math.round(price * rate) / 100 : null);
  }
  /** Value to send for the base amount: cents, null to revert to the estimate, undefined = untouched. */
  private basePriceToSend(): number | null | undefined {
    const v = this.form.controls.baseAmount.value;
    if (this.isForeign() && v != null) {
      return unitToCents(v) ?? 0;
    }
    return this.baseWasManual ? null : undefined;
  }

  get adjustments(): FormArray<FormGroup> {
    return this.form.controls.adjustments;
  }

  // ── Breakdown: price & retail are derived from the items + adjustments ─────
  /** Bumped on every form change so the computed views below refresh. */
  private readonly formTick = signal(0);
  private readonly destroyRef = inject(DestroyRef);

  /** Item rows that will be saved (a label is required). */
  private savedRows(): FormGroup[] {
    return this.items.controls.filter((g) => (g.controls['label'].value as string)?.trim());
  }

  /** True when the price comes from the items (the header amounts are read-only). */
  protected readonly hasItems = computed(() => {
    this.formTick();
    return this.savedRows().length > 0;
  });

  /** Live price / retail, as the backend will compute them on save. */
  protected readonly derivedTotals = computed(() => {
    this.formTick();
    const rows = this.savedRows();
    const items: PriceItem[] = rows.map((g, i) => ({
      id: String(i),
      quantity: (g.controls['quantity'].value as number | null) ?? 1,
      unitPriceCents: unitToCents(g.controls['unitPrice'].value as number | null) ?? 0,
      retailUnitPriceCents: unitToCents(g.controls['retailUnitPrice'].value as number | null) ?? 0,
    }));
    const adjustments: PriceAdjustment[] = [];
    for (const a of this.adjustments.controls) {
      const target = a.controls['item'].value as FormGroup | null;
      const idx = target ? rows.indexOf(target) : -1;
      if (target && idx < 0) {
        continue;
      }
      const percent = a.controls['percent'].value as number | null;
      adjustments.push({
        itemId: target ? String(idx) : null,
        type: a.controls['type'].value as string,
        amountCents: percent != null ? null : (unitToCents(a.controls['amount'].value as number | null) ?? 0),
        percent,
        taxIncluded: a.controls['taxIncluded'].value as boolean,
      });
    }
    return {
      ...breakdownTotals(items, adjustments),
      missingRetail: rows.some((g) => g.controls['retailUnitPrice'].value == null),
    };
  });

  /** "Whole order" + the item rows, for an adjustment's target. */
  protected readonly targetOptions = computed(() => {
    this.formTick();
    return [
      { label: this.translate.instant('purchases.adjustments.wholeOrder'), value: null as FormGroup | null },
      ...this.items.controls.map((g, i) => ({
        label:
          (g.controls['label'].value as string)?.trim() ||
          this.translate.instant('purchases.adjustments.itemN', { n: i + 1 }),
        value: g as FormGroup | null,
      })),
    ];
  });

  protected readonly adjustmentTypeOptions = computed(() =>
    ['shipping', 'discount', 'tax', 'gift_card'].map((t) => ({
      value: t,
      label: this.translate.instant('vocab.adjustmentType.' + t),
    })),
  );

  private newAdjustment(a: Partial<PurchasesPurchaseAdjustmentInput> = {}, item: FormGroup | null = null): FormGroup {
    return new FormGroup({
      type: new FormControl(a.type ?? 'shipping', { nonNullable: true }),
      label: new FormControl(a.label ?? '', { nonNullable: true }),
      amount: new FormControl<number | null>(a.amountCents != null ? a.amountCents / 100 : null),
      // Percent adjustments (imports, API) are kept as such.
      percent: new FormControl<number | null>(a.amountCents == null && a.percent != null ? a.percent : null),
      taxIncluded: new FormControl(a.taxIncluded ?? false, { nonNullable: true }),
      item: new FormControl<FormGroup | null>(item),
    });
  }

  /** Adds a shipping (or other) line, for the whole order or one item. */
  protected addAdjustment(type = 'shipping', item: FormGroup | null = null): void {
    this.adjustments.push(this.newAdjustment({ type }, item));
  }

  protected removeAdjustment(i: number): void {
    this.adjustments.removeAt(i);
  }

  /** Adjustments attached to one item row (shown on the row). */
  protected itemAdjustmentCount(g: FormGroup): number {
    this.formTick();
    return this.adjustments.controls.filter((a) => a.controls['item'].value === g).length;
  }

  /** Adjustment payloads; itemIndex points into the saved item rows. */
  private adjustmentInputs(): PurchasesPurchaseAdjustmentInput[] {
    const rows = this.savedRows();
    const out: PurchasesPurchaseAdjustmentInput[] = [];
    for (const a of this.adjustments.controls) {
      const target = a.controls['item'].value as FormGroup | null;
      const idx = target ? rows.indexOf(target) : -1;
      if (target && idx < 0) {
        continue; // its item is not saved
      }
      const percent = a.controls['percent'].value as number | null;
      out.push({
        type: a.controls['type'].value as string,
        label: this.clean(a.controls['label'].value as string),
        amountCents: percent != null ? undefined : (unitToCents(a.controls['amount'].value as number | null) ?? 0),
        percent: percent ?? undefined,
        taxIncluded: (a.controls['taxIncluded'].value as boolean) || undefined,
        itemIndex: idx >= 0 ? idx : undefined,
      });
    }
    return out;
  }

  /** Sum of the items' own cashbacks (in units), or null when no item has one. */
  protected itemCashbackSum(): number | null {
    this.formTick(); // re-evaluated in the template on every form change
    if (!this.hasItems()) {
      return null;
    }
    const set = this.items.controls
      .map((g) => g.get('cashback')?.value as number | null | undefined)
      .filter((v): v is number => v != null);
    return set.length ? Math.round(set.reduce((a, b) => a + b, 0) * 100) / 100 : null;
  }

  get items(): FormArray<FormGroup> {
    return this.form.controls.items;
  }

  protected get isEdit(): boolean {
    return !!this.id();
  }

  ngOnInit(): void {
    this.notebookStore.load();
    // Keep the header price / retail in sync with the breakdown when there are items.
    this.form.valueChanges.pipe(takeUntilDestroyed(this.destroyRef)).subscribe(() => {
      this.formTick.update((n) => n + 1);
      if (this.hasItems()) {
        const t = this.derivedTotals();
        const c = this.form.controls;
        if (c.priceCents.value !== t.price / 100) {
          c.priceCents.setValue(t.price / 100, { emitEvent: false });
        }
        if (c.retailPriceCents.value !== t.retail / 100) {
          c.retailPriceCents.setValue(t.retail / 100, { emitEvent: false });
        }
      }
      // Per-item cashbacks define the purchase cashback (as the API does).
      const cb = this.itemCashbackSum();
      if (cb != null && this.form.controls.cashbackCents.value !== cb) {
        this.form.controls.cashbackCents.setValue(cb, { emitEvent: false });
      }
    });
    this.refs.load();
    this.accountStore.load();
    const id = this.id();
    this.loadHouseholds(id);
    const draftId = this.draft();
    if (!id && draftId) {
      this.documentsApi.getDraft(draftId).subscribe({
        next: (d) => {
          this.fromDraft.set(d);
          if (d.suggestion) {
            this.applySuggestion(d.suggestion);
          }
        },
        error: (err: ApiError) => this.error(err),
      });
    }
    if (id) {
      forkJoin({
        p: this.api.getPurchase(id),
        categories: this.refApi.listReferences('category'),
        brands: this.refApi.listSharedReferences('brand'),
        platforms: this.refApi.listSharedReferences('platform'),
        brokers: this.refApi.listSharedReferences('broker'),
        attachments: this.api.listAttachments(id),
      }).subscribe(({ p, categories, brands, platforms, brokers, attachments }) => {
        this.refs.brands.set(brands);
        this.patchFrom(p);
        this.categoryName = this.privById(categories, p.categoryId);
        this.tagNames = (p.tags ?? []).map((t) => t.name ?? '').filter(Boolean);
        this.brandName = this.sharedById(brands, p.brandId);
        this.platformName = this.sharedById(platforms, p.platformId);
        this.brokerName = this.sharedById(brokers, p.brokerId);
        this.paymentMethodNames = (p.paymentMethods ?? []).map((m) => m.name ?? '').filter(Boolean);
        this.attachments.set(attachments);
        this.refundRows.set(
          this.newRows(
            (p.refunds ?? []).map((r) => ({
              id: r.id,
              value: { amountCents: r.amountCents, refundedAt: r.refundedAt, itemId: r.itemId, quantity: r.quantity, note: r.note },
            })),
          ),
        );
        this.resaleRows.set(
          this.newRows(
            (p.resales ?? []).map((r) => ({
              id: r.id,
              value: {
                amountCents: r.amountCents, commissionCents: r.commissionCents, feesCents: r.feesCents, soldAt: r.soldAt,
                buyer: r.buyer, itemIds: r.itemIds, quantity: r.quantity, note: r.note,
              },
            })),
          ),
        );
        this.syncBlocks();
      });
      this.payApi.listPurchasePayments(id).subscribe({
        next: (l) => this.payRows.set(this.newRows(groupPayments(l ?? []).map((e) => ({ id: e.id, value: paymentInputOf(e.rows) })))),
        error: () => {},
      });
      this.loadNotebookEntries(id);
      this.payApi.listPurchaseReimbursements(id).subscribe({
        next: (l) =>
          this.debtRows.set(
            this.newRows(
              (l ?? []).map((r) => ({
                id: r.id,
                value: {
                  debtor: r.debtor, amountCents: r.amountCents, expectedAt: r.expectedAt, receivedAt: r.receivedAt,
                  itemId: r.itemId, quantity: r.quantity, note: r.note,
                },
              })),
            ),
          ),
        error: () => {},
      });
    }
  }

  private privNames(list: PurchasesReference[]): string[] {
    return list.map((r) => r.name ?? '').filter(Boolean);
  }
  private sharedNames(list: PurchasesSharedReference[]): string[] {
    return list.map((r) => r.name ?? '').filter(Boolean);
  }
  private privById(list: PurchasesReference[], id?: string): string {
    return id ? (list.find((r) => r.id === id)?.name ?? '') : '';
  }
  private sharedById(list: PurchasesSharedReference[], id?: string): string {
    return id ? (list.find((r) => r.id === id)?.name ?? '') : '';
  }

  /**
   * Pre-fill the form from what was read in the document. Only fields the reader
   * found are set; everything stays editable and nothing is saved until submit.
   */
  private applySuggestion(s: DocumentsSuggestion): void {
    const validStatus = (v?: string) => (v && this.vocab.statusOptions().some((o) => o.value === v) ? v : undefined);
    const patch: Record<string, unknown> = {
      label: s.label || undefined,
      orderNumber: s.orderNumber || undefined,
      status: validStatus(s.status),
      currency: s.currency || undefined,
      priceCents: s.priceCents != null ? s.priceCents / 100 : undefined,
      purchasedAt: fromCalendarDate(s.purchasedAt) ?? undefined,
      returnDeadline: fromCalendarDate(s.returnDeadline) ?? undefined,
      warrantyUntil: fromCalendarDate(s.warrantyUntil) ?? undefined,
      link: s.link || undefined,
      note: s.note || undefined,
    };
    this.form.patchValue(Object.fromEntries(Object.entries(patch).filter(([, v]) => v !== undefined)));
    if (s.items?.length) {
      this.items.clear();
      for (const it of s.items) {
        this.items.push(this.newItem({ label: it.label, quantity: it.quantity, unitPriceCents: it.unitPriceCents }));
      }
    }
    this.platformName = s.platform ?? '';
    this.brandName = s.brand ?? '';
    // Only short, name-like payment methods (never something resembling card details).
    if (s.paymentMethod && s.paymentMethod.length <= 30 && !/d{4}/.test(s.paymentMethod)) {
      this.paymentMethodNames = [s.paymentMethod];
    }
    this.syncBlocks();
    this.form.markAsDirty();
  }

  /** Open the draft's document in a new tab (blob fetched with the auth header). */
  protected viewDraftFile(): void {
    const d = this.fromDraft();
    if (!d?.id) {
      return;
    }
    this.documentsApi.downloadDraftFile(d.id).subscribe((blob) => {
      const url = URL.createObjectURL(blob);
      window.open(url, '_blank', 'noopener');
      setTimeout(() => URL.revokeObjectURL(url), 60_000);
    });
  }

  /** One article row; per-item details are empty (= same as the order) unless set. */
  private newItem(it: Partial<PurchasesPurchaseItem> = {}): FormGroup {
    const cents = (v?: number) => (v != null ? v / 100 : null);
    return new FormGroup({
      id: new FormControl<string | null>(it.id ?? null),
      label: new FormControl(it.label ?? '', { nonNullable: true }),
      quantity: new FormControl<number | null>(it.quantity ?? 1),
      unitPrice: new FormControl<number | null>(cents(it.unitPriceCents)),
      retailUnitPrice: new FormControl<number | null>(cents(it.retailUnitPriceCents)),
      brandName: new FormControl(this.sharedById(this.refs.brands(), it.brandId), { nonNullable: true }),
      status: new FormControl(it.status ?? '', { nonNullable: true }),
      cashback: new FormControl<number | null>(cents(it.cashbackCents)),
      cashbackStatus: new FormControl(it.cashbackStatus ?? '', { nonNullable: true }),
      deliveryDate: new FormControl<Date | null>(fromCalendarDate(it.deliveryDate)),
      returnDeadline: new FormControl<Date | null>(fromCalendarDate(it.returnDeadline)),
      warrantyUntil: new FormControl<Date | null>(fromCalendarDate(it.warrantyUntil)),
      expectedRefundAt: new FormControl<Date | null>(fromCalendarDate(it.expectedRefundAt)),
      link: new FormControl(it.link ?? '', { nonNullable: true }),
      note: new FormControl(it.note ?? '', { nonNullable: true }),
    });
  }

  protected addItem(): void {
    this.items.push(this.newItem());
  }

  protected removeItem(i: number): void {
    const g = this.items.at(i);
    this.openItems.update((set) => {
      const n = new Set(set);
      n.delete(g);
      return n;
    });
    this.stagedImages.update((m) => {
      const n = new Map(m);
      n.delete(g);
      return n;
    });
    this.items.removeAt(i);
    // Its own adjustments (e.g. its shipping) go with it.
    for (let k = this.adjustments.length - 1; k >= 0; k--) {
      if (this.adjustments.at(k).controls['item'].value === g) {
        this.adjustments.removeAt(k);
      }
    }
  }

  // ── Per-item details & pictures ─────────────────────────────────────────────
  /** Item rows whose details panel is expanded. */
  protected readonly openItems = signal<Set<FormGroup>>(new Set());
  /** Pictures picked for an item, uploaded once the purchase (and item) exist. */
  protected readonly stagedImages = signal<Map<FormGroup, File[]>>(new Map());

  protected readonly inheritStatusOptions = computed(() => [
    { label: this.translate.instant('purchases.items.inherit'), value: '' },
    ...this.vocab.statusOptions(),
  ]);
  protected readonly inheritCashbackStatusOptions = computed(() => [
    { label: this.translate.instant('purchases.items.inherit'), value: '' },
    ...this.vocab.cashbackStatusOptions(),
  ]);

  protected toggleItem(g: FormGroup): void {
    this.openItems.update((set) => {
      const n = new Set(set);
      if (n.has(g)) {
        n.delete(g);
      } else {
        n.add(g);
      }
      return n;
    });
  }

  /** How many per-item details differ from the order (shown on the collapsed row). */
  protected overrideCount(g: FormGroup): number {
    const v = g.getRawValue();
    return ITEM_DETAIL_KEYS.filter((k) => v[k] != null && v[k] !== '').length;
  }

  protected itemImages(g: FormGroup): PurchasesAttachment[] {
    const id = g.controls['id'].value as string | null;
    return id ? this.attachments().filter((a) => a.itemId === id) : [];
  }

  protected itemStaged(g: FormGroup): File[] {
    return this.stagedImages().get(g) ?? [];
  }

  /** Pictures of the purchase itself (an image attachment tied to no item). */
  protected readonly purchaseImages = computed(() => this.attachments().filter((a) => isPurchaseImage(a)));
  /** Purchase pictures picked before the purchase exists (uploaded on save). */
  protected readonly stagedPurchaseImages = signal<File[]>([]);
  /** Purchase-level documents (pictures are shown on their item or in the photo strip). */
  protected readonly documents = computed(() => this.attachments().filter((a) => !a.itemId && !isPurchaseImage(a)));

  protected onPurchaseImagesSelected(event: Event): void {
    const input = event.target as HTMLInputElement;
    const files = input.files ? Array.from(input.files) : [];
    input.value = '';
    if (!files.length) {
      return;
    }
    const purchaseId = this.id();
    if (purchaseId) {
      forkJoin(files.map((f) => this.api.uploadAttachment(purchaseId, f, 'image'))).subscribe({
        next: (added) => this.attachments.update((l) => [...l, ...added]),
        error: (err: ApiError) => this.error(err),
      });
      return;
    }
    this.stagedPurchaseImages.update((l) => [...l, ...files]);
  }

  protected removeStagedPurchaseImage(i: number): void {
    this.stagedPurchaseImages.update((l) => l.filter((_, j) => j !== i));
  }

  protected onItemImagesSelected(g: FormGroup, event: Event): void {
    const input = event.target as HTMLInputElement;
    const files = input.files ? Array.from(input.files) : [];
    input.value = '';
    if (!files.length) {
      return;
    }
    const purchaseId = this.id();
    const itemId = g.controls['id'].value as string | null;
    if (purchaseId && itemId) {
      forkJoin(files.map((f) => this.api.uploadAttachment(purchaseId, f, 'image', undefined, itemId))).subscribe({
        next: (added) => this.attachments.update((l) => [...l, ...added]),
        error: (err: ApiError) => this.error(err),
      });
      return;
    }
    this.stagedImages.update((m) => new Map(m).set(g, [...(m.get(g) ?? []), ...files]));
  }

  protected removeStagedImage(g: FormGroup, i: number): void {
    this.stagedImages.update((m) => new Map(m).set(g, (m.get(g) ?? []).filter((_, j) => j !== i)));
  }

  /** Uploads staged purchase pictures and item pictures (rows matched to the saved items by position). */
  private uploadItemImages(p: PurchasesPurchaseWithRelations): Observable<unknown> {
    const saved = p.items ?? [];
    const rows = this.items.controls.filter((g) => (g.controls['label'].value as string)?.trim());
    const calls: Observable<unknown>[] = [];
    if (p.id) {
      for (const f of this.stagedPurchaseImages()) {
        calls.push(this.api.uploadAttachment(p.id, f, 'image'));
      }
    }
    rows.forEach((g, i) => {
      const itemId = saved[i]?.id;
      if (p.id && itemId) {
        for (const f of this.itemStaged(g)) {
          calls.push(this.api.uploadAttachment(p.id, f, 'image', undefined, itemId));
        }
      }
    });
    return calls.length ? forkJoin(calls) : of(null);
  }

  // ── Documents / attachments ─────────────────────────────────────────────────
  protected onFilesSelected(event: Event): void {
    const input = event.target as HTMLInputElement;
    const files = input.files ? Array.from(input.files) : [];
    if (!files.length) {
      return;
    }
    const id = this.id();
    if (id) {
      // Edit mode: upload immediately to the existing purchase.
      forkJoin(files.map((f) => this.api.uploadAttachment(id, f, 'invoice'))).subscribe({
        next: () => {
          input.value = '';
          this.toast('purchases.attachments.uploaded');
          this.api.listAttachments(id).subscribe((a) => this.attachments.set(a));
        },
        error: (err: ApiError) => this.error(err),
      });
    } else {
      // Create mode: stage until the purchase exists (uploaded on save).
      this.stagedFiles.set([...this.stagedFiles(), ...files.map((file) => ({ file, type: 'invoice', label: '' }))]);
      input.value = '';
    }
  }

  protected setStaged(index: number, patch: Partial<StagedDocument>): void {
    this.stagedFiles.update((l) => l.map((d, i) => (i === index ? { ...d, ...patch } : d)));
  }

  protected setAttachmentType(a: PurchasesAttachment, type: string): void {
    if (a.type !== type) {
      this.patchAttachment(a, { type: type as PurchasesAttachmentPatch['type'] });
    }
  }

  protected setAttachmentLabel(a: PurchasesAttachment, label: string): void {
    if ((a.label ?? '') !== label.trim()) {
      this.patchAttachment(a, { label: label.trim() });
    }
  }

  private patchAttachment(a: PurchasesAttachment, body: PurchasesAttachmentPatch): void {
    const id = this.id();
    if (!id || !a.id) {
      return;
    }
    this.api.patchAttachment(id, a.id, body).subscribe({
      next: (upd) => this.attachments.update((l) => l.map((x) => (x.id === upd.id ? upd : x))),
      error: (err: ApiError) => this.error(err),
    });
  }

  protected removeStaged(index: number): void {
    this.stagedFiles.set(this.stagedFiles().filter((_, i) => i !== index));
  }

  protected downloadAttachment(a: PurchasesAttachment): void {
    const id = this.id();
    if (!id || !a.id) {
      return;
    }
    this.api
      .downloadAttachment(id, a.id)
      .subscribe({ next: (blob) => triggerBlobDownload(blob, a.fileName || 'attachment') });
  }

  protected deleteAttachment(a: PurchasesAttachment): void {
    const id = this.id();
    if (!id || !a.id) {
      return;
    }
    this.api.deleteAttachment(id, a.id).subscribe({
      next: () => {
        this.toast('purchases.attachments.deleted');
        this.attachments.set(this.attachments().filter((x) => x.id !== a.id));
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected submit(): void {
    if (this.form.invalid || this.saving()) {
      this.form.markAllAsTouched();
      return;
    }
    this.saving.set(true);
    const itemBrandNames = [
      ...new Set(this.items.controls.map((g) => (g.controls['brandName'].value as string).trim()).filter(Boolean)),
    ];
    // Resolve reference names to ids (find-or-create) before persisting.
    forkJoin({
      categoryId: this.resolvePrivate('category', this.refs.categories(), this.categoryName),
      tagIds: this.resolveMany(this.tagNames, (n) =>
        this.resolvePrivate('tag', this.refs.tags(), n),
      ),
      brandId: this.resolveShared('brand', this.refs.brands(), this.brandName),
      platformId: this.resolveShared('platform', this.refs.platforms(), this.platformName),
      brokerId: this.resolveShared('broker', this.refs.brokers(), this.brokerName),
      paymentMethodIds: this.resolveMany(this.paymentMethodNames, (n) =>
        this.resolveShared('payment_method', this.refs.paymentMethods(), n),
      ),
      itemBrandIds: this.resolveMany(itemBrandNames, (n) => this.resolveShared('brand', this.refs.brands(), n)),
    }).subscribe({
      next: (r) => {
        this.persist({
          categoryId: r.categoryId,
          tagIds: r.tagIds.filter((x): x is string => !!x),
          brandId: r.brandId,
          platformId: r.platformId,
          brokerId: r.brokerId,
          paymentMethodIds: r.paymentMethodIds.filter((x): x is string => !!x),
          itemBrandIds: new Map(itemBrandNames.map((n, i) => [n.toLowerCase(), r.itemBrandIds[i]])),
        });
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        this.error(err);
      },
    });
  }

  private resolveMany(
    names: string[],
    resolver: (name: string) => Observable<string | undefined>,
  ): Observable<(string | undefined)[]> {
    return names.length ? forkJoin(names.map(resolver)) : of<(string | undefined)[]>([]);
  }

  /** Existing private ref → its id (no request); a new name → create it. */
  private resolvePrivate(
    kind: PrivateReferenceKind,
    list: PurchasesReference[],
    rawName: string,
  ): Observable<string | undefined> {
    const name = rawName.trim();
    if (!name) {
      return of(undefined);
    }
    const existing = list.find((r) => (r.name ?? '').toLowerCase() === name.toLowerCase());
    if (existing?.id) {
      return of(existing.id);
    }
    return this.refApi.createReference(kind, { name }).pipe(map((r) => r.id));
  }

  /** Existing shared ref → its id (no request); a new name → find-or-create. */
  private resolveShared(
    kind: SharedReferenceKind,
    list: PurchasesSharedReference[],
    rawName: string,
  ): Observable<string | undefined> {
    const name = rawName.trim();
    if (!name) {
      return of(undefined);
    }
    const existing = list.find((r) => (r.name ?? '').toLowerCase() === name.toLowerCase());
    if (existing?.id) {
      return of(existing.id);
    }
    return this.refApi.resolveSharedReference(kind, { name }).pipe(map((r) => r.id));
  }

  private persist(ids: ResolvedRefs): void {
    const id = this.id();
    const req = id
      ? this.api.patchPurchase(id, this.buildPatch(ids))
      : this.api.createPurchase(this.buildInput(ids)).pipe(
          // The real base amount can only be set once the purchase exists.
          switchMap((created) => {
            const base = this.basePriceToSend();
            return base != null && created.id
              ? this.api.patchPurchase(created.id, { priceBaseCents: base })
              : of(created);
          }),
        );
    req.subscribe({
      next: (p) => {
        this.refs.load(true); // any newly-created refs are now in the catalogue
        const staged = id ? [] : this.stagedFiles();
        const draft = id ? null : this.fromDraft();
        const done = (): void => {
          this.saving.set(false);
          this.toast(id ? 'purchases.updated' : 'purchases.created');
          leaveForm(this.inAppHistory, this.location, this.router, !!id, ['/app/purchases', p.id]);
        };
        // Created from a draft: attach its document to the purchase and close the draft.
        const finish = (): void => {
          if (!draft?.id || !p.id) {
            done();
            return;
          }
          this.documentsApi.completeDraft(draft.id, { purchaseId: p.id }).subscribe({
            next: done,
            error: (err: ApiError) => {
              this.error(err);
              done();
            },
          });
        };
        // Apply the household sharing choice (create: overrides the auto-share default).
        const share = (): void => {
          if (!this.households().length || !p.id) {
            finish();
            return;
          }
          const householdIds = this.households().filter((h) => h.shared).map((h) => h.id);
          this.householdsApi.setPurchaseHouseholds(p.id, { householdIds }).subscribe({
            next: finish,
            error: (err: ApiError) => {
              this.error(err);
              finish();
            },
          });
        };
        // Payment details (card, instalments, people who owe money) need the purchase id.
        const payDetails = (): void => {
          if (!p.id) {
            share();
            return;
          }
          this.savePaymentDetails(p, ids).subscribe({
            next: share,
            error: (err: ApiError) => {
              this.error(err);
              share();
            },
          });
        };
        // On create, upload any staged documents to the freshly created purchase first.
        // Pictures picked for new items need the saved item ids.
        const images = (): void => {
          this.uploadItemImages(p).subscribe({
            next: payDetails,
            error: (err: ApiError) => {
              this.error(err);
              payDetails();
            },
          });
        };
        if (staged.length && p.id) {
          const purchaseId = p.id;
          forkJoin(
            staged.map((d) => this.api.uploadAttachment(purchaseId, d.file, d.type, d.label.trim() || undefined)),
          ).subscribe({
            next: images,
            error: images,
          });
        } else {
          images();
        }
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        this.error(err);
      },
    });
  }

  protected toggleHousehold(id: string, shared: boolean): void {
    this.households.update((list) => list.map((h) => (h.id === id ? { ...h, shared } : h)));
  }

  /**
   * Edit: the households the purchase is currently shared with. Create: each
   * household's "share my new purchases" preference, i.e. what saving will do.
   */
  private loadHouseholds(purchaseId: string | undefined): void {
    this.householdsApi.listHouseholds().subscribe({
      next: (list) => {
        const me = this.auth.currentUser()?.id;
        const rows = list.map((h) => ({
          id: h.id ?? '',
          name: h.name ?? '',
          shared: !purchaseId && !!h.members?.find((m) => m.userId === me)?.shareNewPurchases,
        }));
        this.households.set(rows);
        if (purchaseId && rows.length) {
          this.householdsApi.getPurchaseHouseholds(purchaseId).subscribe({
            next: (shared) => {
              const ids = new Set(shared.map((s) => s.id));
              this.households.update((l) => l.map((h) => ({ ...h, shared: ids.has(h.id) })));
            },
            error: () => undefined,
          });
        }
      },
      error: () => undefined,
    });
  }

  private clean(s: string): string | undefined {
    return s.trim() ? s.trim() : undefined;
  }

  private itemInputs(brandIds: Map<string, string | undefined>): PurchasesPurchaseItemInput[] {
    return this.items
      .getRawValue()
      .filter((it) => (it['label'] as string)?.trim())
      .map((it) => {
        const brand = (it['brandName'] as string).trim();
        return {
          id: (it['id'] as string | null) ?? undefined,
          label: (it['label'] as string).trim(),
          quantity: (it['quantity'] as number | null) ?? undefined,
          unitPriceCents: unitToCents(it['unitPrice'] as number | null),
          retailUnitPriceCents: unitToCents(it['retailUnitPrice'] as number | null),
          brandId: brand ? brandIds.get(brand.toLowerCase()) : undefined,
          status: (it['status'] as string) || undefined,
          cashbackCents: unitToCents(it['cashback'] as number | null),
          cashbackStatus: (it['cashbackStatus'] as string) || undefined,
          deliveryDate: toCalendarDate(it['deliveryDate'] as Date | null),
          returnDeadline: toCalendarDate(it['returnDeadline'] as Date | null),
          warrantyUntil: toCalendarDate(it['warrantyUntil'] as Date | null),
          expectedRefundAt: toCalendarDate(it['expectedRefundAt'] as Date | null),
          link: this.clean(it['link'] as string),
          note: this.clean(it['note'] as string),
        };
      });
  }

  /** Fields shared by create (input) and edit (patch) payloads. */
  private commonFields(ids: ResolvedRefs) {
    const v = this.form.getRawValue();
    return {
      label: this.clean(v.label),
      orderNumber: this.clean(v.orderNumber),
      status: v.status || undefined,
      cashbackStatus: v.cashbackStatus || undefined,
      cashbackCents: unitToCents(v.cashbackCents),
      currency: v.currency || undefined,
      purchasedAt: toCalendarDate(v.purchasedAt),
      expectedRefundAt: toCalendarDate(v.expectedRefundAt),
      returnDeadline: toCalendarDate(v.returnDeadline),
      warrantyUntil: toCalendarDate(v.warrantyUntil),
      categoryId: ids.categoryId,
      brandId: ids.brandId,
      platformId: ids.platformId,
      brokerId: ids.brokerId,
      tagIds: ids.tagIds,
      paymentMethodIds: ids.paymentMethodIds,
      link: this.clean(v.link),
      note: this.clean(v.note),
    };
  }

  private buildInput(ids: ResolvedRefs): PurchasesPurchaseInput {
    const v = this.form.getRawValue();
    const items = this.itemInputs(ids.itemBrandIds);
    return {
      ...this.commonFields(ids),
      priceCents: unitToCents(v.priceCents),
      retailPriceCents: unitToCents(v.retailPriceCents),
      items: items.length ? items : undefined,
      // Without items the shorthand single item is created: item-scoped lines are dropped.
      adjustments: this.adjustments.length ? this.adjustmentInputs() : undefined,
    };
  }

  /**
   * Without articles, the price / retail fields and the order-level fees are
   * sent as the implicit item's shorthand (the API reprices that item in place).
   */
  private buildPatch(ids: ResolvedRefs): PurchasesPurchasePatch {
    const items = this.itemInputs(ids.itemBrandIds);
    const v = this.form.getRawValue();
    // An omitted field is left untouched by PATCH: send an explicit null for an
    // emptied optional date so clearing it in the form clears it server-side.
    const clearable = (d: Date | null) => (toCalendarDate(d) ?? null) as string | undefined;
    return {
      ...this.commonFields(ids),
      // Same for references emptied in a combobox (null clears, omitted keeps).
      categoryId: (ids.categoryId ?? null) as string | undefined,
      brandId: (ids.brandId ?? null) as string | undefined,
      platformId: (ids.platformId ?? null) as string | undefined,
      brokerId: (ids.brokerId ?? null) as string | undefined,
      expectedRefundAt: clearable(v.expectedRefundAt),
      returnDeadline: clearable(v.returnDeadline),
      warrantyUntil: clearable(v.warrantyUntil),
      refundedAt: clearable(v.refundedAt),
      // An explicit null reverts to the estimate (the generated type has no null).
      priceBaseCents: this.basePriceToSend() as number | undefined,
      // [] removes every article (back to the implicit item); omitted = unchanged.
      items: items.length ? items : this.hadItems ? [] : undefined,
      priceCents: items.length ? undefined : (unitToCents(v.priceCents) ?? 0),
      retailPriceCents: items.length ? undefined : (unitToCents(v.retailPriceCents) ?? 0),
      // The breakdown is replaced as a unit (all adjustments are loaded in the form).
      adjustments: this.adjustmentInputs(),
    };
  }

  protected readonly returnPresets = [
    { labelKey: 'purchases.form.preset.days14', offset: { days: 14 } },
    { labelKey: 'purchases.form.preset.days30', offset: { days: 30 } },
  ];
  protected readonly warrantyPresets = [
    { labelKey: 'purchases.form.preset.year1', offset: { years: 1 } },
    { labelKey: 'purchases.form.preset.year2', offset: { years: 2 } },
    { labelKey: 'purchases.form.preset.year3', offset: { years: 3 } },
  ];

  /**
   * Quick fill for the after-sales deadlines, counted from the purchase date (or
   * today): e.g. +14 days for the EU withdrawal period, +2 years for the legal
   * warranty.
   */
  protected setDeadline(
    control: 'returnDeadline' | 'warrantyUntil',
    offset: { days?: number; months?: number; years?: number },
  ): void {
    const base = this.form.controls.purchasedAt.value ?? today();
    this.form.controls[control].setValue(addToDate(base, offset));
    this.form.controls[control].markAsDirty();
  }

  private patchFrom(p: PurchasesPurchaseWithRelations): void {
    this.loadedBase.set(p.baseCurrency ?? null);
    this.currentNotebooks.set(p.notebooks ?? []);
    this.baseWasManual = !!p.priceBaseManual;
    this.baseEstimateCents.set(p.priceBaseManual ? null : (p.priceBaseCents ?? null));
    this.form.patchValue({
      label: p.label ?? '',
      orderNumber: p.orderNumber ?? '',
      status: p.status ?? 'ordered',
      cashbackStatus: p.cashbackStatus ?? 'none',
      priceCents: p.priceCents != null ? p.priceCents / 100 : null,
      cashbackCents: p.cashbackCents != null ? p.cashbackCents / 100 : null,
      retailPriceCents: p.retailPriceCents != null ? p.retailPriceCents / 100 : null,
      currency: p.currency ?? 'EUR',
      purchasedAt: fromCalendarDate(p.purchasedAt),
      expectedRefundAt: fromCalendarDate(p.expectedRefundAt),
      returnDeadline: fromCalendarDate(p.returnDeadline),
      warrantyUntil: fromCalendarDate(p.warrantyUntil),
      refundedAt: fromCalendarDate(p.refundedAt),
      baseAmount: p.priceBaseManual && p.priceBaseCents != null ? p.priceBaseCents / 100 : null,
      link: p.link ?? '',
      note: p.note ?? '',
    });
    this.items.clear();
    // A purchase "without articles" only has its implicit item: show no rows.
    const real = (p.items ?? []).filter((it) => !isImplicitItem(p, it));
    for (const it of real) {
      this.items.push(this.newItem(it));
    }
    this.hadItems = real.length > 0;
    if (!real.length && p.items?.length) {
      // Without articles the header fields hold the goods amount, before fees.
      const goods = (f: (it: PurchasesPurchaseItem) => number | undefined) =>
        p.items!.reduce((sum, it) => sum + (it.quantity ?? 1) * (f(it) ?? 0), 0) / 100;
      this.form.patchValue({
        priceCents: goods((it) => it.unitPriceCents),
        retailPriceCents: goods((it) => it.retailUnitPriceCents),
      });
    }
    this.adjustments.clear();
    for (const a of p.adjustments ?? []) {
      const idx = (p.items ?? []).findIndex((it) => it.id === a.itemId);
      this.adjustments.push(this.newAdjustment(a, a.itemId && idx >= 0 ? this.items.at(idx) : null));
    }
    this.formTick.update((n) => n + 1);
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
