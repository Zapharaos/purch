import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { DatePicker } from 'primeng/datepicker';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Tag } from 'primeng/tag';

import {
  NotebooksPurchaseEntry,
  NotebooksService,
  PurchasesAttachment,
  PurchasesPurchaseRefund,
  PurchasesPurchaseResale,
  PurchasesPurchaseWithRelations,
  PurchasesService,
} from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { FormDetailSkeletonComponent } from '@shared/components/form-detail-skeleton/form-detail-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { formatPercent, localeForLang } from '@shared/money/money';
import { MoneyPipe } from '@shared/money/money.pipe';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { triggerBlobDownload } from '@shared/utils/download';
import { VocabService } from '@shared/vocab/vocab.service';
import { daysUntil, toCalendarDate } from '@shared/utils/calendar-date';
import { NotebookFileDialogComponent } from '@pages/notebooks/notebook-file-dialog.component';
import { NOTEBOOK_DEFAULT_COLOR } from '@shared/notebooks/notebook-totals';

@Component({
  selector: 'app-purchase-detail',
  imports: [
    FormDetailSkeletonComponent,
    LocalDatePipe,
    FormsModule,
    RouterLink,
    TranslatePipe,
    MoneyPipe,
    ButtonModule,
    DatePicker,
    InputNumber,
    InputText,
    NotebookFileDialogComponent,
    Select,
    Tag,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './purchase-detail.component.html',
})
export class PurchaseDetailComponent implements OnInit {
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
  protected readonly attachments = signal<PurchasesAttachment[]>([]);
  /** Where this purchase (or one of its items) is filed. */
  protected readonly notebookEntries = signal<NotebooksPurchaseEntry[]>([]);
  protected readonly showFileDialog = signal(false);
  protected readonly notebookDefaultColor = NOTEBOOK_DEFAULT_COLOR;
  protected readonly loading = signal(true);
  protected statusModel = '';

  // New refund form
  protected refundAmount: number | null = null;
  protected refundDate: Date | null = null;
  protected refundNote = '';

  // New resale form
  protected resaleAmount: number | null = null;
  protected resaleCommission: number | null = null;
  protected resaleFees: number | null = null;
  protected resaleDate: Date | null = null;
  protected resaleNote = '';
  /** Who bought (or received) the item, or the platform it was sold on. */
  protected resaleBuyer = '';

  ngOnInit(): void {
    this.refs.load();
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
    this.api.listAttachments(this.id()).subscribe({
      next: (a) => this.attachments.set(a),
      error: () => {},
    });
    this.loadNotebookEntries();
  }

  // ── Notebooks ─────────────────────────────────────────────────────────────
  protected loadNotebookEntries(): void {
    this.notebooksApi.getPurchaseNotebooks(this.id()).subscribe({
      next: (list) => this.notebookEntries.set(list ?? []),
      error: () => {},
    });
  }

  protected itemLabel(itemId?: string): string {
    return this.purchase()?.items?.find((it) => it.id === itemId)?.label ?? '';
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
      })
      .subscribe({
        next: () => {
          this.refundAmount = null;
          this.refundDate = null;
          this.refundNote = '';
          this.toast('purchases.refunds.added');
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
      })
      .subscribe({
        next: () => {
          this.resaleAmount = null;
          this.resaleCommission = null;
          this.resaleFees = null;
          this.resaleDate = null;
          this.resaleNote = '';
          this.resaleBuyer = '';
          this.toast('purchases.resales.added');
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

  protected download(a: PurchasesAttachment): void {
    if (!a.id) {
      return;
    }
    this.api.downloadAttachment(this.id(), a.id).subscribe({
      next: (blob) => triggerBlobDownload(blob, a.fileName || 'attachment'),
      error: (err: ApiError) => this.error(err),
    });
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
