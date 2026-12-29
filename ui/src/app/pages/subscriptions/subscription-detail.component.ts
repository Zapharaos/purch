import { BackLinkDirective } from '../../shared/utils/back-link.directive';
import { PurchaseLogoComponent } from '@shared/components/purchase-logo/purchase-logo.component';
import { DateFormatService } from '@core/i18n/date-format.service';
import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, FormsModule, ReactiveFormsModule, Validators } from '@angular/forms';
import { NgTemplateOutlet } from '@angular/common';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { forkJoin } from 'rxjs';
import { ConfirmationService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { ConfirmDialog } from 'primeng/confirmdialog';
import { RadioButton } from 'primeng/radiobutton';
import { UIChart } from 'primeng/chart';
import { Checkbox } from 'primeng/checkbox';
import { DatePicker } from 'primeng/datepicker';
import { Dialog } from 'primeng/dialog';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Tag } from 'primeng/tag';
import { Textarea } from 'primeng/textarea';

import {
  NotebooksPurchaseEntry,
  NotebooksService,
  PurchasesService,
  PurchasesSubscription,
  PurchasesPurchaseWithRelations,
  PurchasesSubscriptionStatPurchase,
  PurchasesSubscriptionStats,
  PurchasesSubscriptionVersion,
  PurchasesSubscriptionVersionInput,
  PurchasesSubscriptionVersionPreview,
  SubscriptionsService,
} from '@core/api';
import { ApiError } from '@core/auth';
import { ThemeService } from '@core/theme/theme.service';
import { NotebookFileDialogComponent } from '@pages/notebooks/notebook-file-dialog.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { NOTEBOOK_DEFAULT_COLOR } from '@shared/notebooks/notebook-totals';
import { centsToUnit as toUnit, formatMoney, localeForLang, unitToCents } from '@shared/money/money';
import { MoneyPipe } from '@shared/money/money.pipe';
import { FxMoneyComponent } from '@shared/money/fx-money.component';
import { fromCalendarDate, toCalendarDate } from '@shared/utils/calendar-date';
import { VocabService } from '@shared/vocab/vocab.service';

import {
  intervalKey,
  statusSeverity,
  SubscriptionActionsService,
  subscriptionStatus,
} from './subscription-actions.service';
import { CHART_HOST_STYLES, readChartPalette } from './subscription-chart';

@Component({
  selector: 'app-subscription-detail',
  imports: [
    BackLinkDirective,
    PurchaseLogoComponent,
    RouterLink,
    NgTemplateOutlet,
    FormsModule,
    ReactiveFormsModule,
    TranslatePipe,
    LocalDatePipe,
    MoneyPipe,
    FxMoneyComponent,
    NotebookFileDialogComponent,
    ButtonModule,
    UIChart,
    Checkbox,
    ConfirmDialog,
    DatePicker,
    RadioButton,
    Dialog,
    InputNumber,
    InputText,
    Select,
    Tag,
    Textarea,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subscription-detail.component.html',
  styles: [CHART_HOST_STYLES],
})
export class SubscriptionDetailComponent implements OnInit {
  private readonly api = inject(SubscriptionsService);
  private readonly notebooksApi = inject(NotebooksService);
  private readonly purchasesApi = inject(PurchasesService);
  protected readonly dateFormat = inject(DateFormatService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly theme = inject(ThemeService);
  private readonly confirmation = inject(ConfirmationService);
  protected readonly actions = inject(SubscriptionActionsService);
  protected readonly vocab = inject(VocabService);

  readonly id = input.required<string>();

  protected readonly notebookEntries = signal<NotebooksPurchaseEntry[]>([]);
  protected readonly showFileDialog = signal(false);
  protected readonly notebookDefaultColor = NOTEBOOK_DEFAULT_COLOR;

  protected readonly sub = signal<PurchasesSubscription | null>(null);
  protected readonly stats = signal<PurchasesSubscriptionStats | null>(null);

  // Linked purchases: newest first, filtered by year, revealed page by page.
  private static readonly PURCHASES_PAGE = 12;
  protected readonly purchaseYear = signal<number | null>(null);
  protected readonly purchaseLimit = signal(SubscriptionDetailComponent.PURCHASES_PAGE);
  private readonly sortedPurchases = computed(() =>
    [...(this.stats()?.purchases ?? [])].sort((a, b) => (b.date ?? '').localeCompare(a.date ?? '')),
  );
  protected readonly purchaseYears = computed(() => [
    ...new Set(this.sortedPurchases().map((p) => Number((p.date ?? '').slice(0, 4))).filter((y) => y > 0)),
  ]);
  /** 0 stands for "All years" (a null value would read as no selection). */
  protected readonly purchaseYearOptions = computed(() => [0, ...this.purchaseYears()]);
  private readonly yearPurchases = computed(() => {
    const y = this.purchaseYear();
    return y == null ? this.sortedPurchases() : this.sortedPurchases().filter((p) => (p.date ?? '').startsWith(String(y)));
  });
  protected readonly visiblePurchases = computed(() => this.yearPurchases().slice(0, this.purchaseLimit()));
  protected readonly hiddenPurchaseCount = computed(() => this.yearPurchases().length - this.visiblePurchases().length);

  protected selectPurchaseYear(y: number | null): void {
    this.purchaseYear.set(y);
    this.purchaseLimit.set(SubscriptionDetailComponent.PURCHASES_PAGE);
  }

  protected showMorePurchases(): void {
    this.purchaseLimit.update((n) => n + SubscriptionDetailComponent.PURCHASES_PAGE);
  }
  protected readonly loading = signal(true);

  protected readonly status = computed(() => subscriptionStatus(this.sub()));
  protected readonly severity = statusSeverity;
  protected readonly intervalKey = intervalKey;
  protected readonly currency = computed(() => this.stats()?.currency || this.sub()?.currency || 'EUR');
  protected readonly versions = computed(() =>
    [...(this.sub()?.versions ?? [])].sort((a, b) => (a.effectiveFrom ?? '').localeCompare(b.effectiveFrom ?? '')),
  );

  // Cancel dialog
  protected readonly cancelOpen = signal(false);

  // Single occurrence edit (out-of-plan charge, shifted date): the purchase gets
  // locked server-side so later version changes never overwrite it.
  protected readonly occurrenceEditing = signal<PurchasesSubscriptionStatPurchase | null>(null);
  protected readonly occurrenceSaving = signal(false);
  protected readonly occurrenceForm = new FormGroup({
    date: new FormControl<Date | null>(null, Validators.required),
    amount: new FormControl<number | null>(null, Validators.required),
    // Optional actual amount in the user's base currency (empty = keep the FX estimate).
    baseAmount: new FormControl<number | null>(null),
  });
  /** The occurrence's purchase, loaded on open (base-currency projection). */
  protected readonly occurrencePurchase = signal<PurchasesPurchaseWithRelations | null>(null);
  protected cancelReason = '';

  // Version dialog
  protected readonly versionOpen = signal(false);
  protected readonly editingVersion = signal<PurchasesSubscriptionVersion | null>(null);
  protected readonly versionPreview = signal<PurchasesSubscriptionVersionPreview | null>(null);
  protected readonly previewing = signal(false);
  protected readonly savingVersion = signal(false);
  protected applyToExisting = true;
  /** Delete dialog choice: also soft-delete the generated purchases. */
  protected deletePurchases = false;
  protected readonly versionForm = new FormGroup({
    effectiveFrom: new FormControl<Date | null>(new Date(), { validators: [Validators.required] }),
    planLabel: new FormControl('', { nonNullable: true }),
    amountCents: new FormControl<number | null>(null, { validators: [Validators.required] }),
    retailPriceCents: new FormControl<number | null>(null),
    cashbackCents: new FormControl<number | null>(null),
    intervalCount: new FormControl(1, { nonNullable: true }),
    intervalUnit: new FormControl('month', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
    replacesRenewal: new FormControl(false, { nonNullable: true }),
  });

  // Delete-version preview (reuses the affected table)
  protected readonly deletingVersion = signal<PurchasesSubscriptionVersion | null>(null);

  private readonly palette = computed(() => {
    this.theme.isDark();
    return readChartPalette();
  });

  /** Base currency the charts are drawn in (foreign-currency subscription), else ''. */
  protected readonly chartBase = computed(() => this.stats()?.baseCurrency ?? '');

  protected readonly cumulativeData = computed(() => {
    const pts = this.stats()?.cumulative ?? [];
    const p = this.palette();
    return {
      labels: pts.map((x) => x.date ?? ''),
      datasets: [
        {
          label: this.translate.instant('subscriptions.detail.cumulative'),
          data: pts.map((x) => ((this.chartBase() ? x.baseCents : x.cents) ?? 0) / 100),
          borderColor: p.primary,
          backgroundColor: p.fill,
          fill: true,
          tension: 0.2,
          pointRadius: 2,
        },
      ],
    };
  });

  protected readonly priceData = computed(() => {
    const pts = [...(this.stats()?.priceHistory ?? [])];
    // Extend the last step to today so the current price is visible as a plateau.
    const today = toCalendarDate(new Date()) ?? '';
    if (pts.length && (pts[pts.length - 1].date ?? '') < today) {
      pts.push({ ...pts[pts.length - 1], date: today });
    }
    const p = this.palette();
    return {
      labels: pts.map((x) => x.date ?? ''),
      datasets: [
        {
          label: this.translate.instant('subscriptions.detail.priceHistory'),
          data: pts.map((x) => ((this.chartBase() ? x.amountBaseCents : x.amountCents) ?? 0) / 100),
          planLabels: pts.map((x) => x.planLabel ?? ''),
          borderColor: p.primary,
          backgroundColor: p.primary,
          stepped: 'before' as const,
          pointRadius: 3,
        },
      ],
    };
  });

  protected readonly lineOptions = computed(() => {
    const p = this.palette();
    const cur = this.chartBase() || this.currency();
    return {
      maintainAspectRatio: false,
      animation: false as const,
      plugins: {
        legend: { display: false },
        tooltip: {
          callbacks: {
            label: (ctx: { parsed: { y: number }; dataIndex: number; dataset: { planLabels?: string[] } }) => {
              const plan = ctx.dataset.planLabels?.[ctx.dataIndex];
              const m = this.money(ctx.parsed.y * 100, cur);
              return plan ? `${m} · ${plan}` : m;
            },
          },
        },
      },
      scales: {
        x: { ticks: { color: p.muted, maxTicksLimit: 8 }, grid: { color: 'transparent' } },
        y: {
          beginAtZero: true,
          ticks: { color: p.muted, callback: (v: unknown) => this.money(Number(v) * 100, cur) },
          grid: { color: p.grid },
        },
      },
    };
  });

  ngOnInit(): void {
    this.reload();
    this.loadNotebookEntries();
  }

  // ── Notebooks ─────────────────────────────────────────────────────────────
  protected loadNotebookEntries(): void {
    this.notebooksApi.getSubscriptionNotebooks(this.id()).subscribe({
      next: (list) => this.notebookEntries.set(list ?? []),
      error: () => {},
    });
  }

  protected removeFromNotebook(e: NotebooksPurchaseEntry): void {
    if (!e.id || !e.notebookId) {
      return;
    }
    this.confirmation.confirm({
      header: this.translate.instant('notebooks.entries.removeConfirmHeader'),
      message: this.translate.instant('notebooks.subscriptionPage.removeConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptLabel: this.translate.instant('common.remove'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () =>
        this.notebooksApi.deleteNotebookEntry(e.notebookId!, e.id!).subscribe({
          next: () => {
            this.actions.ok('notebooks.entries.removed');
            this.loadNotebookEntries();
          },
          error: (err: ApiError) => this.actions.error(err),
        }),
    });
  }

  protected reload(): void {
    const id = this.id();
    forkJoin({ s: this.api.getSubscription(id), st: this.api.getSubscriptionStats(id) }).subscribe({
      next: ({ s, st }) => {
        this.sub.set(s);
        this.stats.set(st);
        this.loading.set(false);
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.actions.error(err);
      },
    });
  }

  // ── Lifecycle actions ────────────────────────────────────────────────────
  protected generate(): void {
    this.actions.generate(this.id(), () => this.reload());
  }
  protected catchUp(): void {
    this.actions.catchUp(this.id(), () => this.reload());
  }
  protected pause(): void {
    this.actions.pause(this.id()).subscribe({ next: () => this.reload(), error: () => {} });
  }
  protected resume(): void {
    this.actions.resume(this.id()).subscribe({ next: () => this.reload(), error: () => {} });
  }
  protected askCancel(): void {
    this.cancelReason = '';
    this.cancelOpen.set(true);
  }
  protected remove(): void {
    const id = this.sub()?.id;
    if (!id) {
      return;
    }
    this.deletePurchases = false;
    this.confirmation.confirm({
      key: 'subscriptionDelete',
      header: this.translate.instant('subscriptions.deleteConfirmHeader'),
      message: this.translate.instant('subscriptions.deleteConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () =>
        this.api.deleteSubscription(id, this.deletePurchases).subscribe({
          next: () => {
            this.actions.ok(this.deletePurchases ? 'subscriptions.deletedWithPurchases' : 'subscriptions.deleted');
            void this.router.navigate(['/app/subscriptions']);
          },
          error: (err: ApiError) => this.actions.error(err),
        }),
    });
  }

  protected confirmCancel(): void {
    this.actions.cancel(this.id(), this.cancelReason.trim()).subscribe({
      next: () => {
        this.cancelOpen.set(false);
        this.reload();
      },
      error: () => {},
    });
  }
  protected edit(): void {
    void this.router.navigate(['/app/subscriptions', this.id(), 'edit']);
  }

  // ── Occurrences ──────────────────────────────────────────────────────────
  protected openOccurrence(p: PurchasesSubscriptionStatPurchase): void {
    this.occurrenceForm.reset({ date: fromCalendarDate(p.date), amount: toUnit(p.amountCents), baseAmount: null });
    this.occurrencePurchase.set(null);
    this.occurrenceEditing.set(p);
    if (p.id) {
      this.purchasesApi.getPurchase(p.id).subscribe({
        next: (purchase) => {
          this.occurrencePurchase.set(purchase);
          if (purchase.priceBaseManual) {
            this.occurrenceForm.controls.baseAmount.setValue(toUnit(purchase.priceBaseCents) ?? null);
          }
        },
        error: () => this.occurrencePurchase.set(null),
      });
    }
  }

  /** priceBaseCents patch for the occurrence: a value sets it, clearing a manual value reverts to the estimate. */
  private occurrenceBasePatch(purchase: PurchasesPurchaseWithRelations, baseAmount: number | null): { priceBaseCents?: number } {
    if (baseAmount != null) {
      return { priceBaseCents: unitToCents(baseAmount) ?? 0 };
    }
    // The generated type has no null; an explicit null reverts to the estimate.
    return purchase.priceBaseManual ? { priceBaseCents: null as unknown as number } : {};
  }

  protected saveOccurrence(): void {
    const occ = this.occurrenceEditing();
    if (!occ?.id || this.occurrenceForm.invalid) {
      this.occurrenceForm.markAllAsTouched();
      return;
    }
    const v = this.occurrenceForm.getRawValue();
    const id = occ.id;
    this.occurrenceSaving.set(true);
    this.purchasesApi.getPurchase(id).subscribe({
      next: (purchase) => {
        const first = purchase.items?.[0];
        this.purchasesApi
          .patchPurchase(id, {
            ...this.occurrenceBasePatch(purchase, v.baseAmount),
            purchasedAt: toCalendarDate(v.date),
            items: [
              {
                id: first?.id,
                label: first?.label || purchase.label || this.sub()?.label || '',
                quantity: 1,
                unitPriceCents: unitToCents(v.amount) ?? 0,
                retailUnitPriceCents: first?.retailUnitPriceCents,
              },
            ],
          })
          .subscribe({
            next: () => {
              this.occurrenceSaving.set(false);
              this.occurrenceEditing.set(null);
              this.actions.ok('subscriptions.occurrence.saved');
              this.reload();
            },
            error: (err: ApiError) => {
              this.occurrenceSaving.set(false);
              this.actions.error(err);
            },
          });
      },
      error: (err: ApiError) => {
        this.occurrenceSaving.set(false);
        this.actions.error(err);
      },
    });
  }

  // ── Versions ─────────────────────────────────────────────────────────────
  protected openVersion(v?: PurchasesSubscriptionVersion): void {
    const s = this.sub();
    this.editingVersion.set(v ?? null);
    this.versionPreview.set(null);
    this.applyToExisting = true;
    this.versionForm.reset({
      effectiveFrom: v ? fromCalendarDate(v.effectiveFrom) : new Date(),
      planLabel: v?.planLabel ?? s?.currentPlanLabel ?? '',
      amountCents: toUnit(v ? v.amountCents : s?.amountCents),
      retailPriceCents: toUnit(v ? v.retailPriceCents : s?.retailPriceCents),
      cashbackCents: toUnit(v ? v.cashbackCents : s?.cashbackCents),
      intervalCount: v?.intervalCount ?? s?.intervalCount ?? 1,
      intervalUnit: v?.intervalUnit ?? s?.intervalUnit ?? 'month',
      note: v?.note ?? '',
      replacesRenewal: v?.replacesRenewal ?? false,
    });
    this.versionOpen.set(true);
  }

  private versionPayload(): Omit<PurchasesSubscriptionVersionInput, 'apply'> {
    const v = this.versionForm.getRawValue();
    return {
      effectiveFrom: toCalendarDate(v.effectiveFrom),
      planLabel: v.planLabel.trim(),
      amountCents: unitToCents(v.amountCents) ?? 0,
      retailPriceCents: unitToCents(v.retailPriceCents),
      cashbackCents: unitToCents(v.cashbackCents),
      intervalCount: v.intervalCount,
      intervalUnit: v.intervalUnit,
      note: v.note.trim(),
      replacesRenewal: v.replacesRenewal,
    };
  }

  /** Step 1: compute affected purchases. The save button is only enabled afterwards. */
  protected previewVersion(): void {
    if (this.versionForm.invalid) {
      this.versionForm.markAllAsTouched();
      return;
    }
    this.previewing.set(true);
    this.api
      .previewSubscriptionVersion(this.id(), { ...this.versionPayload(), id: this.editingVersion()?.id })
      .subscribe({
        next: (p) => {
          this.versionPreview.set(p);
          this.previewing.set(false);
        },
        error: (err: ApiError) => {
          this.previewing.set(false);
          this.actions.error(err);
        },
      });
  }

  protected saveVersion(): void {
    const body: PurchasesSubscriptionVersionInput = { ...this.versionPayload(), apply: this.applyToExisting };
    const editing = this.editingVersion();
    const req = editing?.id
      ? this.api.updateSubscriptionVersion(this.id(), editing.id, body)
      : this.api.createSubscriptionVersion(this.id(), body);
    this.savingVersion.set(true);
    req.subscribe({
      next: () => {
        this.savingVersion.set(false);
        this.versionOpen.set(false);
        this.actions.ok('subscriptions.version.saved');
        this.reload();
      },
      error: (err: ApiError) => {
        this.savingVersion.set(false);
        this.actions.error(err);
      },
    });
  }

  protected askDeleteVersion(v: PurchasesSubscriptionVersion): void {
    if (!v.id) {
      return;
    }
    this.deletingVersion.set(v);
    this.versionPreview.set(null);
    this.applyToExisting = true;
    this.previewing.set(true);
    this.api.previewSubscriptionVersion(this.id(), { deleteId: v.id }).subscribe({
      next: (p) => {
        this.versionPreview.set(p);
        this.previewing.set(false);
      },
      error: (err: ApiError) => {
        this.previewing.set(false);
        this.deletingVersion.set(null);
        this.actions.error(err);
      },
    });
  }

  protected confirmDeleteVersion(): void {
    const v = this.deletingVersion();
    if (!v?.id) {
      return;
    }
    this.api.deleteSubscriptionVersion(this.id(), v.id, this.applyToExisting).subscribe({
      next: () => {
        this.deletingVersion.set(null);
        this.actions.ok('subscriptions.version.deleted');
        this.reload();
      },
      error: (err: ApiError) => this.actions.error(err),
    });
  }

  private money(cents: number, currency: string): string {
    const lang = this.translate.currentLang ?? this.translate.getDefaultLang();
    return formatMoney(cents, currency, localeForLang(lang));
  }
}
