import { Location } from '@angular/common';
import { BackLinkDirective, InAppHistory, leaveForm } from '../../shared/utils/back-link.directive';
import { FormBlockComponent } from '@shared/components/form-block/form-block.component';
import { DateFormatService } from '@core/i18n/date-format.service';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, input, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, FormsModule, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { debounceTime, forkJoin, map, Observable, of } from 'rxjs';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { DatePicker } from 'primeng/datepicker';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Textarea } from 'primeng/textarea';
import { MultiSelect } from 'primeng/multiselect';

import {
  PurchasesReference,
  PurchasesSubscription,
  PurchasesSubscriptionInput,
  PurchasesSubscriptionPreview,
  PurchasesSharedReference,
  NotebooksService,
  ReferencesService,
  SubscriptionsService,
} from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { ComboboxComponent } from '@shared/components/combobox/combobox.component';
import { MoneyPipe } from '@shared/money/money.pipe';
import { unitToCents } from '@shared/money/money';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { PrivateReferenceKind, SharedReferenceKind } from '@shared/vocab/vocab';
import { VocabService } from '@shared/vocab/vocab.service';
import { fromCalendarDate, toCalendarDate } from '@shared/utils/calendar-date';
import { AccountLogoComponent } from '@shared/components/account-logo/account-logo.component';
import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
import {
  accountLabel,
  defaultChannel,
  PAYMENT_CHANNELS,
  PaymentAccountStore,
} from '@shared/payments/payment-account-store.service';

/** One editable line of the default payment breakdown (amount null = remaining). */
interface SplitRow {
  accountId: string | null;
  channel: string | null;
  amount: number | null;
}

/** One later price/plan change entered at creation. */
interface VersionRow {
  effectiveFrom: Date | null;
  amount: number | null;
  planLabel: string;
  replacesRenewal: boolean;
}

interface ResolvedRefs {
  categoryId?: string;
  tagIds: string[];
  brandId?: string;
  platformId?: string;
  brokerId?: string;
  paymentMethodIds: string[];
}

@Component({
  selector: 'app-subscription-form',
  imports: [
    BackLinkDirective,
    FormBlockComponent,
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
    MoneyPipe,
    AccountLogoComponent,
    MultiSelect,
    NotebookCoverComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subscription-form.component.html',
})
export class SubscriptionFormComponent implements OnInit {
  private readonly api = inject(SubscriptionsService);
  protected readonly dateFormat = inject(DateFormatService);
  private readonly refApi = inject(ReferencesService);
  private readonly router = inject(Router);
  private readonly location = inject(Location);
  private readonly inAppHistory = inject(InAppHistory);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly destroyRef = inject(DestroyRef);
  protected readonly vocab = inject(VocabService);
  protected readonly refs = inject(ReferenceStore);

  readonly id = input<string>();
  protected readonly notebookStore = inject(NotebookStore);
  private readonly notebooksApi = inject(NotebooksService);
  /** Create only: notebooks the new subscription is filed in. */
  protected notebookPick: string[] = [];

  /** Create only: later price/plan changes (the base fields are the first version). */
  protected readonly versions = signal<VersionRow[]>([]);

  protected addVersion(): void {
    const last = this.versions().at(-1);
    this.versions.update((l) => [
      ...l,
      { effectiveFrom: null, amount: last?.amount ?? this.form.controls.amountCents.value, planLabel: '', replacesRenewal: false },
    ]);
  }

  protected removeVersion(i: number): void {
    this.versions.update((l) => l.filter((_, j) => j !== i));
    this.refreshPreview();
  }

  protected updateVersion(i: number, patch: Partial<VersionRow>): void {
    this.versions.update((l) => l.map((r, j) => (j === i ? { ...r, ...patch } : r)));
    this.refreshPreview();
  }

  /** A change needs a date after startAt and an amount. */
  protected readonly versionsInvalid = computed(() => {
    const start = this.startAt();
    return this.versions().some(
      (v) => !v.effectiveFrom || v.amount == null || (!!start && v.effectiveFrom.getTime() <= start.getTime()),
    );
  });
  private readonly startAt = signal<Date | null>(new Date());
  protected readonly accountStore = inject(PaymentAccountStore);

  /** Default payment breakdown applied to each generated occurrence. */
  protected readonly splits = signal<SplitRow[]>([]);
  protected readonly accountOptions = computed(() => {
    const all = this.accountStore.accounts();
    return all
      // Archived accounts are only kept when an existing split still uses them.
      .filter((a) => a.kind !== 'bank' && (!a.archived || this.splits().some((r) => r.accountId === a.id)))
      .map((a) => ({
        label: a.archived ? `${accountLabel(a, all)} (${this.translate.instant('paymentAccounts.archivedSuffix')})` : accountLabel(a, all),
        value: a.id,
        account: a,
      }))
      .sort((x, y) => x.label.localeCompare(y.label));
  });
  protected readonly channelOptions = computed(() =>
    PAYMENT_CHANNELS.map((c) => ({ label: this.translate.instant('payments.channel.' + c), value: c })),
  );

  protected readonly saving = signal(false);
  /** Preview of the past occurrences a create with a past startAt would generate. */
  protected readonly preview = signal<PurchasesSubscriptionPreview | null>(null);
  protected readonly previewLoading = signal(false);
  protected readonly startInPast = signal(false);

  protected categoryName = '';
  protected tagNames: string[] = [];
  protected brandName = '';
  protected platformName = '';
  protected brokerName = '';

  // ── Folded form blocks: opened when they hold something ─────────────────────
  protected readonly periodOpen = signal(false);
  protected readonly shareOpen = signal(false);
  protected readonly moreOpen = signal(false);

  private syncBlocks(): void {
    const v = this.form.getRawValue();
    if (v.trialEndAt || v.endAt) {
      this.periodOpen.set(true);
    }
    if (this.brokerName || v.cashbackCents != null || (v.sharePercent ?? 100) !== 100) {
      this.shareOpen.set(true);
    }
    if (v.note || v.link || v.retailPriceCents != null) {
      this.moreOpen.set(true);
    }
  }

  private shortDate(d: Date | null | undefined): string {
    return d ? d.toLocaleDateString(this.translate.currentLang || undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '';
  }

  protected periodSummary(): string {
    const v = this.form.getRawValue();
    const parts: string[] = [];
    if (v.trialEndAt) {
      parts.push(this.translate.instant('subscriptions.form.summary.trial', { date: this.shortDate(v.trialEndAt) }));
    }
    if (v.endAt) {
      parts.push(this.translate.instant('subscriptions.form.summary.end', { date: this.shortDate(v.endAt) }));
    }
    if (v.remindDaysBefore) {
      parts.push(this.translate.instant('subscriptions.form.summary.remind', { days: v.remindDaysBefore }));
    }
    return parts.join(' · ');
  }

  protected shareSummary(): string {
    const v = this.form.getRawValue();
    const parts: string[] = [];
    if ((v.sharePercent ?? 100) !== 100) {
      parts.push(this.translate.instant('subscriptions.form.summary.share', { percent: v.sharePercent }));
    }
    if (this.brokerName) {
      parts.push(this.brokerName);
    }
    return parts.join(' · ');
  }

  protected moreSummary(): string {
    const v = this.form.getRawValue();
    return v.note ? v.note.split('\n')[0].slice(0, 60) : '';
  }
  protected paymentMethodNames: string[] = [];

  protected readonly categoryOptions = computed(() => this.privNames(this.refs.categories()));
  protected readonly tagOptions = computed(() => this.privNames(this.refs.tags()));
  protected readonly brandOptions = computed(() => this.sharedNames(this.refs.brands()));
  protected readonly platformOptions = computed(() => this.sharedNames(this.refs.platforms()));
  protected readonly brokerOptions = computed(() => this.sharedNames(this.refs.brokers()));
  protected readonly paymentMethodOptions = computed(() => this.sharedNames(this.refs.paymentMethods()));

  protected readonly form = new FormGroup({
    label: new FormControl('', { nonNullable: true }),
    amountCents: new FormControl<number | null>(null, { validators: [Validators.required] }),
    cashbackCents: new FormControl<number | null>(null),
    retailPriceCents: new FormControl<number | null>(null),
    currency: new FormControl('EUR', { nonNullable: true }),
    intervalCount: new FormControl<number>(1, { nonNullable: true, validators: [Validators.required] }),
    intervalUnit: new FormControl('month', { nonNullable: true }),
    nextOccurrenceAt: new FormControl<Date | null>(null),
    startAt: new FormControl<Date | null>(new Date()),
    trialEndAt: new FormControl<Date | null>(null),
    remindDaysBefore: new FormControl<number>(3, { nonNullable: true }),
    sharePercent: new FormControl<number>(100, {
      nonNullable: true,
      validators: [Validators.min(1), Validators.max(100)],
    }),
    planLabel: new FormControl('', { nonNullable: true }),
    generatePast: new FormControl(true, { nonNullable: true }),
    endAt: new FormControl<Date | null>(null),
    active: new FormControl(true, { nonNullable: true }),
    link: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });

  protected get isEdit(): boolean {
    return !!this.id();
  }

  /** First default account picked from the empty state: a single "rest" line. */
  protected pickDefaultAccount(accountId: string | null): void {
    if (accountId) {
      this.splits.set([{ accountId, channel: null, amount: null }]);
      this.updateSplit(0, { accountId });
    }
  }

  protected addSplit(): void {
    const hasRemaining = this.splits().some((r) => r.amount == null);
    this.splits.update((l) => [...l, { accountId: null, channel: null, amount: hasRemaining ? 0 : null }]);
  }

  protected removeSplit(i: number): void {
    this.splits.update((l) => l.filter((_, j) => j !== i));
  }

  protected updateSplit(i: number, patch: Partial<SplitRow>): void {
    if (patch.accountId !== undefined) {
      const kind = this.accountStore.accounts().find((a) => a.id === patch.accountId)?.kind;
      patch = { ...patch, channel: defaultChannel(kind) || null };
    }
    this.splits.update((l) => l.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  }

  /** At most one "remaining amount" line. */
  protected readonly splitsInvalid = computed(() => this.splits().filter((r) => r.amount == null || r.amount <= 0).length > 1);

  ngOnInit(): void {
    this.refs.load();
    this.accountStore.load();
    this.notebookStore.load();
    this.form.controls.startAt.valueChanges
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe((d) => this.startAt.set(d));
    const id = this.id();
    if (id) {
      forkJoin({
        s: this.api.getSubscription(id),
        categories: this.refApi.listReferences('category'),
        brands: this.refApi.listSharedReferences('brand'),
        platforms: this.refApi.listSharedReferences('platform'),
        brokers: this.refApi.listSharedReferences('broker'),
      }).subscribe(({ s, categories, brands, platforms, brokers }) => {
        this.patchFrom(s);
        this.categoryName = this.privById(categories, s.categoryId);
        this.tagNames = (s.tags ?? []).map((t) => t.name ?? '').filter(Boolean);
        this.brandName = this.sharedById(brands, s.brandId);
        this.platformName = this.sharedById(platforms, s.platformId);
        this.brokerName = this.sharedById(brokers, s.brokerId);
        this.paymentMethodNames = (s.paymentMethods ?? []).map((m) => m.name ?? '').filter(Boolean);
        this.syncBlocks();
      });
    } else {
      this.form.valueChanges
        .pipe(debounceTime(400), takeUntilDestroyed(this.destroyRef))
        .subscribe(() => this.refreshPreview());
      this.refreshPreview();
    }
  }

  /** Create only: when startAt is in the past, ask the API what generatePast would create. */
  private refreshPreview(): void {
    const start = this.form.controls.startAt.value;
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    const past = !!start && start.getTime() < today.getTime();
    this.startInPast.set(past);
    if (!past || this.form.controls.amountCents.value == null) {
      this.preview.set(null);
      return;
    }
    this.previewLoading.set(true);
    this.api.previewSubscription(this.buildPayload({ tagIds: [], paymentMethodIds: [] })).subscribe({
      next: (p) => {
        this.preview.set(p);
        this.previewLoading.set(false);
      },
      error: () => {
        this.preview.set(null);
        this.previewLoading.set(false);
      },
    });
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

  protected submit(): void {
    if (this.form.invalid || this.saving() || this.versionsInvalid()) {
      this.form.markAllAsTouched();
      return;
    }
    this.saving.set(true);
    forkJoin({
      categoryId: this.resolvePrivate('category', this.refs.categories(), this.categoryName),
      tagIds: this.resolveMany(this.tagNames, (n) => this.resolvePrivate('tag', this.refs.tags(), n)),
      brandId: this.resolveShared('brand', this.refs.brands(), this.brandName),
      platformId: this.resolveShared('platform', this.refs.platforms(), this.platformName),
      brokerId: this.resolveShared('broker', this.refs.brokers(), this.brokerName),
      paymentMethodIds: this.resolveMany(this.paymentMethodNames, (n) =>
        this.resolveShared('payment_method', this.refs.paymentMethods(), n),
      ),
    }).subscribe({
      next: (r) => {
        this.persist({
          categoryId: r.categoryId,
          tagIds: r.tagIds.filter((x): x is string => !!x),
          brandId: r.brandId,
          platformId: r.platformId,
          brokerId: r.brokerId,
          paymentMethodIds: r.paymentMethodIds.filter((x): x is string => !!x),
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
    const payload = this.buildPayload(ids);
    const id = this.id();
    const req = id ? this.api.updateSubscription(id, payload) : this.api.createSubscription(payload);
    req.subscribe({
      next: (s) => {
        this.saving.set(false);
        this.refs.load(true);
        this.toast(id ? 'subscriptions.updated' : 'subscriptions.created');
        if (!id && s.id) {
          this.fileInNotebooks(s.id);
        }
        leaveForm(this.inAppHistory, this.location, this.router, !!id, s.id ? ['/app/subscriptions', s.id] : ['/app/subscriptions']);
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        this.error(err);
      },
    });
  }

  /** Files a newly created subscription in the picked notebooks (best effort). */
  private fileInNotebooks(subscriptionId: string): void {
    const calls = this.notebookPick.map((nb) => this.notebooksApi.addNotebookEntries(nb, { subscriptionId }));
    if (calls.length) {
      forkJoin(calls).subscribe({ next: () => this.notebookStore.refresh(), error: (err: ApiError) => this.error(err) });
    }
  }

  private buildPayload(ids: ResolvedRefs): PurchasesSubscriptionInput {
    const v = this.form.getRawValue();
    const clean = (s: string): string | undefined => (s.trim() ? s.trim() : undefined);
    return {
      label: clean(v.label),
      amountCents: unitToCents(v.amountCents),
      cashbackCents: unitToCents(v.cashbackCents),
      retailPriceCents: unitToCents(v.retailPriceCents),
      currency: v.currency || undefined,
      intervalCount: v.intervalCount ?? 1,
      intervalUnit: v.intervalUnit || undefined,
      nextOccurrenceAt: this.isEdit ? toCalendarDate(v.nextOccurrenceAt) : undefined,
      startAt: toCalendarDate(v.startAt),
      trialEndAt: toCalendarDate(v.trialEndAt),
      remindDaysBefore: v.remindDaysBefore ?? 3,
      sharePercent: v.sharePercent ?? 100,
      planLabel: clean(v.planLabel),
      generatePast: !this.isEdit && this.startInPast() ? v.generatePast : undefined,
      endAt: toCalendarDate(v.endAt),
      active: v.active,
      categoryId: ids.categoryId,
      brandId: ids.brandId,
      platformId: ids.platformId,
      brokerId: ids.brokerId,
      tagIds: ids.tagIds,
      paymentMethodIds: ids.paymentMethodIds,
      paymentSplits: this.splits().map((r) => ({
        accountId: r.accountId ?? undefined,
        channel: r.channel ?? '',
        amountCents: r.amount != null && r.amount > 0 ? Math.round(r.amount * 100) : 0,
      })),
      link: clean(v.link),
      note: clean(v.note),
      versions: this.isEdit
        ? undefined
        : this.versions()
            .filter((r) => r.effectiveFrom && r.amount != null)
            .map((r) => ({
              effectiveFrom: toCalendarDate(r.effectiveFrom),
              amountCents: unitToCents(r.amount),
              planLabel: r.planLabel.trim() || undefined,
              replacesRenewal: r.replacesRenewal,
              intervalUnit: v.intervalUnit || undefined,
              intervalCount: v.intervalCount ?? 1,
            })),
    };
  }

  private patchFrom(s: PurchasesSubscription): void {
    this.splits.set(
      (s.paymentSplits ?? []).map((p) => ({
        accountId: p.accountId ?? null,
        channel: p.channel || null,
        amount: p.amountCents ? p.amountCents / 100 : null,
      })),
    );
    this.form.patchValue({
      label: s.label ?? '',
      amountCents: s.amountCents != null ? s.amountCents / 100 : null,
      cashbackCents: s.cashbackCents != null ? s.cashbackCents / 100 : null,
      retailPriceCents: s.retailPriceCents != null ? s.retailPriceCents / 100 : null,
      currency: s.currency ?? 'EUR',
      intervalCount: s.intervalCount ?? 1,
      intervalUnit: s.intervalUnit ?? 'month',
      nextOccurrenceAt: fromCalendarDate(s.nextOccurrenceAt),
      startAt: fromCalendarDate(s.startAt),
      trialEndAt: fromCalendarDate(s.trialEndAt),
      remindDaysBefore: s.remindDaysBefore ?? 3,
      sharePercent: s.sharePercent ?? 100,
      planLabel: s.currentPlanLabel ?? '',
      endAt: fromCalendarDate(s.endAt),
      active: s.active ?? true,
      link: s.link ?? '',
      note: s.note ?? '',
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
