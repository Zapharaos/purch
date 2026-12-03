import { ChangeDetectionStrategy, Component, computed, effect, inject, input, model, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { Dialog } from 'primeng/dialog';

import { HandlersExportColumn, PurchasesService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LanguageService } from '@core/i18n/language.service';
import { ExportFormat, ExportMode, PurchaseFacade, PurchaseQuery } from '@core/purchases';
import { downloadResponse } from '@shared/utils/download';

/** Server-side cap of one export (see purchases.MaxExportRows). */
const MAX_EXPORT_ROWS = 50000;
const STORAGE_KEY = 'purch.export';

interface ExportPrefs {
  format: ExportFormat;
  mode: ExportMode;
  sep: '' | ',' | ';';
  /** Unchecked column keys, per mode (new columns are included by default). */
  excluded: Record<ExportMode, string[]>;
}

const DEFAULT_PREFS: ExportPrefs = { format: 'xlsx', mode: 'purchases', sep: '', excluded: { purchases: [], items: [] } };

/**
 * Export of the purchases matching the list's current filters and sort: file
 * type, one row per purchase or per item, CSV separator and the columns to
 * include. The choices are remembered in this browser.
 */
@Component({
  selector: 'app-purchase-export-dialog',
  imports: [FormsModule, TranslatePipe, ButtonModule, Checkbox, Dialog],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './purchase-export-dialog.component.html',
})
export class PurchaseExportDialogComponent {
  private readonly api = inject(PurchasesService);
  private readonly facade = inject(PurchaseFacade);
  private readonly language = inject(LanguageService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  readonly visible = model(false);
  /** Filters + sort of the list (pagination ignored). */
  readonly query = input.required<PurchaseQuery>();
  /** Purchases matching the filters (from the list). */
  readonly total = input(0);
  /** Filters currently set, for the summary. */
  readonly activeFilters = input(0);

  protected readonly formats: { value: ExportFormat; icon: string; key: string }[] = [
    { value: 'xlsx', icon: 'pi-file-excel', key: 'purchases.export.formatXlsx' },
    { value: 'csv', icon: 'pi-file', key: 'purchases.export.formatCsv' },
    { value: 'html', icon: 'pi-globe', key: 'purchases.export.formatHtml' },
  ];
  protected readonly modes: ExportMode[] = ['purchases', 'items'];
  protected readonly seps: ExportPrefs['sep'][] = ['', ';', ','];

  protected readonly prefs = signal<ExportPrefs>(readPrefs());
  protected readonly columns = signal<Record<ExportMode, HandlersExportColumn[]>>({ purchases: [], items: [] });
  protected readonly busy = signal(false);
  private loadedLang = '';

  protected readonly modeColumns = computed(() => this.columns()[this.prefs().mode]);
  protected readonly selected = computed(() => {
    const excluded = new Set(this.prefs().excluded[this.prefs().mode]);
    return this.modeColumns().filter((c) => !excluded.has(c.key ?? ''));
  });
  protected readonly capped = computed(() => this.prefs().mode === 'purchases' && this.total() > MAX_EXPORT_ROWS);
  protected readonly maxRows = MAX_EXPORT_ROWS;

  constructor() {
    // Column labels follow the UI language; (re)load them when the dialog opens.
    effect(() => {
      const lang = this.language.current();
      if (this.visible() && lang !== this.loadedLang) {
        this.loadedLang = lang;
        this.api.listExportColumns(lang).subscribe({
          next: (c) => this.columns.set({ purchases: c.purchases ?? [], items: c.items ?? [] }),
          error: (err: ApiError) => this.error(err),
        });
      }
    });
  }

  protected patch(p: Partial<ExportPrefs>): void {
    this.prefs.update((cur) => ({ ...cur, ...p }));
    writePrefs(this.prefs());
  }

  protected isChecked(key: string | undefined): boolean {
    return !this.prefs().excluded[this.prefs().mode].includes(key ?? '');
  }

  protected toggle(key: string | undefined, on: boolean): void {
    const mode = this.prefs().mode;
    const cur = this.prefs().excluded[mode].filter((k) => k !== key);
    this.patch({ excluded: { ...this.prefs().excluded, [mode]: on ? cur : [...cur, key ?? ''] } });
  }

  protected setAll(on: boolean): void {
    const mode = this.prefs().mode;
    const all = this.modeColumns().map((c) => c.key ?? '');
    this.patch({ excluded: { ...this.prefs().excluded, [mode]: on ? [] : all } });
  }

  protected run(): void {
    const p = this.prefs();
    const selected = this.selected();
    if (!selected.length || this.busy()) {
      return;
    }
    this.busy.set(true);
    // Every column checked: let the server use its full layout (forward-compatible).
    const columns = selected.length === this.modeColumns().length ? undefined : selected.map((c) => c.key ?? '');
    this.facade
      .export(this.query(), {
        format: p.format,
        mode: p.mode,
        lang: this.language.current(),
        sep: p.format === 'csv' && p.sep ? p.sep : undefined,
        columns,
      })
      .subscribe({
        next: (res) => {
          this.busy.set(false);
          downloadResponse(res, `purchases.${p.format}`);
          this.messages.add({
            severity: 'success',
            summary: this.translate.instant('toast.success'),
            detail: this.translate.instant('purchases.export.started'),
          });
          this.visible.set(false);
        },
        error: (err: ApiError) => {
          this.busy.set(false);
          this.error(err);
        },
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

function readPrefs(): ExportPrefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) {
      return DEFAULT_PREFS;
    }
    const p = JSON.parse(raw) as Partial<ExportPrefs>;
    return {
      format: ['csv', 'xlsx', 'html'].includes(p.format ?? '') ? p.format! : DEFAULT_PREFS.format,
      mode: p.mode === 'items' ? 'items' : 'purchases',
      sep: p.sep === ',' || p.sep === ';' ? p.sep : '',
      excluded: {
        purchases: Array.isArray(p.excluded?.purchases) ? p.excluded.purchases : [],
        items: Array.isArray(p.excluded?.items) ? p.excluded.items : [],
      },
    };
  } catch {
    return DEFAULT_PREFS;
  }
}

function writePrefs(p: ExportPrefs): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(p));
  } catch {
    // Storage unavailable (private mode…): the choices just aren't remembered.
  }
}
