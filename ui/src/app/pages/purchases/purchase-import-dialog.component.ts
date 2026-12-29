import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, inject, model, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { Dialog } from 'primeng/dialog';
import { Tag } from 'primeng/tag';

import { PurchaseimportResult, PurchaseimportRow, PurchaseimportRowError, PurchasesService } from '@core/api';
import { LanguageService } from '@core/i18n/language.service';
import { MoneyPipe } from '@shared/money/money.pipe';
import { downloadResponse } from '@shared/utils/download';
import { VocabService } from '@shared/vocab/vocab.service';

type Step = 'pick' | 'preview' | 'done';

/** Rows shown in the preview table (the summary always covers the whole file). */
const PREVIEW_ROWS = 300;

/** Reference kinds in display order, with the i18n key of their label. */
const REF_KINDS = [
  ['brand', 'vocab.field.brand'],
  ['platform', 'vocab.field.platform'],
  ['broker', 'vocab.field.broker'],
  ['payment_method', 'purchases.form.paymentMethods'],
  ['category', 'purchases.form.category'],
  ['tag', 'purchases.form.tags'],
] as const;

/**
 * Import purchases from a CSV / XLSX file in three steps: pick a file (or download
 * the template), review the dry-run preview (column mapping, errors, duplicates,
 * references to be created), then import. Rows with errors and duplicates are
 * never imported; the backend does the parsing so preview and import agree.
 */
@Component({
  selector: 'app-purchase-import-dialog',
  imports: [FormsModule, TranslatePipe, ButtonModule, Checkbox, Dialog, Tag, MoneyPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './purchase-import-dialog.component.html',
})
export class PurchaseImportDialogComponent {
  private readonly api = inject(PurchasesService);
  private readonly translate = inject(TranslateService);
  private readonly lang = inject(LanguageService).current;
  protected readonly vocab = inject(VocabService);

  readonly visible = model(false);
  /** Emitted after a successful import (at least one purchase created). */
  readonly imported = output<number>();

  protected readonly step = signal<Step>('pick');
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly dragOver = signal(false);
  protected readonly file = signal<File | null>(null);
  protected readonly result = signal<PurchaseimportResult | null>(null);
  protected skipDuplicates = true;

  protected readonly previewRows = computed(() => (this.result()?.rows ?? []).slice(0, PREVIEW_ROWS));
  protected readonly hiddenRows = computed(() => Math.max(0, (this.result()?.rows?.length ?? 0) - PREVIEW_ROWS));
  protected readonly missing = computed(() => this.result()?.mapping?.missing ?? []);
  protected readonly missingLabels = computed(() => this.missing().map((f) => this.fieldLabel(f)).join(', '));
  protected readonly mappedColumns = computed(() => this.result()?.mapping?.columns ?? []);
  protected readonly importable = computed(() => {
    const r = this.result();
    return r && this.missing().length === 0 ? (r.validRows ?? 0) : 0;
  });
  protected readonly newReferences = computed(() => {
    const refs = this.result()?.newReferences ?? {};
    return REF_KINDS.filter(([kind]) => refs[kind]?.length).map(([kind, labelKey]) => ({
      kind,
      labelKey,
      names: refs[kind] ?? [],
    }));
  });
  /** Rows the import could not create (only meaningful once done). */
  protected readonly failedRows = computed(() => (this.result()?.rows ?? []).filter((r) => (r.errors ?? []).length > 0));

  protected close(): void {
    this.visible.set(false);
    this.reset();
  }

  protected reset(): void {
    this.step.set('pick');
    this.file.set(null);
    this.result.set(null);
    this.error.set(null);
    this.busy.set(false);
  }

  protected downloadTemplate(format: 'csv' | 'xlsx'): void {
    this.api.getPurchaseImportTemplate(format, this.lang(), 'response').subscribe({
      next: (res) => downloadResponse(res, `purchases_import_template.${format}`),
      error: () => this.error.set(this.translate.instant('import.errors.template')),
    });
  }

  protected onFileInput(event: Event): void {
    const input = event.target as HTMLInputElement;
    const f = input.files?.[0];
    input.value = ''; // allow picking the same file again
    if (f) {
      this.preview(f);
    }
  }

  protected onDrop(event: DragEvent): void {
    event.preventDefault();
    this.dragOver.set(false);
    const f = event.dataTransfer?.files?.[0];
    if (f) {
      this.preview(f);
    }
  }

  protected onDragOver(event: DragEvent, over: boolean): void {
    event.preventDefault();
    this.dragOver.set(over);
  }

  /** Re-run the preview when the duplicate policy changes. */
  protected onSkipDuplicatesChange(): void {
    const f = this.file();
    if (f) {
      this.preview(f);
    }
  }

  protected confirm(): void {
    const f = this.file();
    if (!f || this.busy()) {
      return;
    }
    this.run(f, false);
  }

  private preview(f: File): void {
    this.file.set(f);
    this.run(f, true);
  }

  private run(f: File, dryRun: boolean): void {
    this.busy.set(true);
    this.error.set(null);
    this.api.importPurchases(f, dryRun, this.skipDuplicates).subscribe({
      next: (res) => {
        this.result.set(res);
        this.busy.set(false);
        this.step.set(dryRun ? 'preview' : 'done');
        if (!dryRun && (res.created ?? 0) > 0) {
          this.imported.emit(res.created ?? 0);
        }
      },
      error: (err: HttpErrorResponse) => {
        this.busy.set(false);
        this.error.set(this.uploadError(err));
      },
    });
  }

  private uploadError(err: HttpErrorResponse): string {
    const message: string | undefined = err.error?.message;
    if (err.status === 413) {
      return this.translate.instant('import.errors.tooLarge');
    }
    if (err.status === 415) {
      return this.translate.instant('import.errors.format');
    }
    if (message) {
      const key = `import.errors.${message}`;
      const t = this.translate.instant(key);
      if (t !== key) {
        return t;
      }
    }
    return this.translate.instant('errors.generic');
  }

  // ── Row helpers ─────────────────────────────────────────────────────────────
  protected fieldLabel(field: string | undefined): string {
    if (!field) {
      return '';
    }
    const key = `import.field.${field}`;
    const t = this.translate.instant(key);
    return t !== key ? t : field;
  }

  /** Whether a header already reads as its field label (ignoring case, accents, punctuation). */
  protected sameLabel(a: string, b: string | undefined): boolean {
    const norm = (s: string) => s.normalize('NFD').replace(/[^p{L}p{N}]/gu, '').toLowerCase();
    return norm(a) === norm(b ?? '');
  }

  /** "Prix : montant invalide", or a whole-row domain error ("errors.purchase-…"). */
  protected errorLabel(e: PurchaseimportRowError): string {
    const code = e.code ?? '';
    for (const key of [`import.cell.${code}`, `errors.${code}`]) {
      const t = this.translate.instant(key);
      if (t !== key) {
        return e.field ? `${this.fieldLabel(e.field)} : ${t}` : t;
      }
    }
    return e.field ? `${this.fieldLabel(e.field)} : ${code}` : code;
  }

  protected rowState(r: PurchaseimportRow): 'error' | 'duplicate' | 'created' | 'ok' {
    if ((r.errors ?? []).length) {
      return 'error';
    }
    if (r.created) {
      return 'created';
    }
    return r.duplicate ? 'duplicate' : 'ok';
  }
}
