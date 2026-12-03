import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { PurchaseLogoComponent } from '@shared/components/purchase-logo/purchase-logo.component';
import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Menu } from 'primeng/menu';
import { MenuItem } from 'primeng/api';
import { Paginator, PaginatorState } from 'primeng/paginator';
import { Select } from 'primeng/select';
import { TableModule } from 'primeng/table';
import { Tag } from 'primeng/tag';

import { PurchasesCurrencyStats, PurchasesPurchaseWithRelations, PurchasesStats } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LanguageService } from '@core/i18n/language.service';
import { ExportFormat, PurchaseFacade, PurchaseQuery } from '@core/purchases';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';
import { FxMoneyComponent } from '@shared/money/fx-money.component';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
import { NOTEBOOK_DEFAULT_COLOR } from '@shared/notebooks/notebook-totals';
import { VocabService } from '@shared/vocab/vocab.service';
import { downloadResponse } from '@shared/utils/download';
import { PurchaseFiltersComponent } from '@shared/purchases/purchase-filters/purchase-filters.component';
import { emptyFilterState, filterStateToQuery, PurchaseFilterState } from '@shared/purchases/purchase-filters/purchase-filter-state';

const PAGE_SIZE = 20;
const PAGE_SIZE_OPTIONS = [10, 20, 50, 100];
const PAGE_SIZE_KEY = 'purch.purchases.pageSize';

function readPageSize(): number {
  try {
    const v = Number(localStorage.getItem(PAGE_SIZE_KEY));
    return PAGE_SIZE_OPTIONS.includes(v) ? v : PAGE_SIZE;
  } catch {
    return PAGE_SIZE;
  }
}

import { PurchaseImportDialogComponent } from './purchase-import-dialog.component';

@Component({
  selector: 'app-purchases-list',
  imports: [
    NotebookCoverComponent,
    PurchaseLogoComponent,
    ReferenceLogoComponent,
    ListSkeletonComponent,
    PurchaseImportDialogComponent,
    PurchaseFiltersComponent,
    LocalDatePipe,
    FormsModule,
    RouterLink,
    TranslatePipe,
    MoneyPipe, FxMoneyComponent,
    ButtonModule,
    Menu,
    Paginator,
    Select,
    TableModule,
    Tag,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './purchases-list.component.html',
})
export class PurchasesListComponent implements OnInit {
  private readonly facade = inject(PurchaseFacade);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly language = inject(LanguageService);
  protected readonly vocab = inject(VocabService);
  protected readonly refs = inject(ReferenceStore);
  protected readonly notebookStore = inject(NotebookStore);
  protected readonly notebookDefaultColor = NOTEBOOK_DEFAULT_COLOR;

  protected readonly pageSizeOptions = PAGE_SIZE_OPTIONS;
  protected readonly pageSize = signal(readPageSize());
  protected readonly purchases = signal<PurchasesPurchaseWithRelations[]>([]);
  protected readonly stats = signal<PurchasesStats | null>(null);
  protected readonly total = signal(0);
  protected readonly offset = signal(0);
  protected readonly loading = signal(false);
  protected readonly showImport = signal(false);

  protected readonly filters = signal<PurchaseFilterState>(emptyFilterState());
  protected sort = 'purchasedAt:desc';

  protected readonly sortOptions = computed(() =>
    (
      [
        ['purchasedAt:desc', 'purchases.sort.newest'],
        ['purchasedAt:asc', 'purchases.sort.oldest'],
        ['priceCents:desc', 'purchases.sort.priceDesc'],
        ['priceCents:asc', 'purchases.sort.priceAsc'],
        ['cashbackCents:desc', 'purchases.sort.cashbackDesc'],
        ['returnDeadline:asc', 'purchases.sort.returnDeadline'],
        ['warrantyUntil:asc', 'purchases.sort.warrantyUntil'],
      ] as const
    ).map(([value, key]) => ({ value, label: this.vocab.label('', key) || this.translate.instant(key) })),
  );

  protected readonly exportItems = computed<MenuItem[]>(() => [
    { label: this.translate.instant('purchases.export.csv'), icon: 'pi pi-file', command: () => this.export('csv') },
    { label: this.translate.instant('purchases.export.xlsx'), icon: 'pi pi-file-excel', command: () => this.export('xlsx') },
  ]);

  /** Deep-link filters (`?status=ordered,paid`, `?cashbackStatus=…`, `?refundOverdue=true`, `?warrantyActive=true`, `?returnOpen=true`), read once on init. */
  readonly status = input<string>();
  readonly cashbackStatus = input<string>();
  readonly refundOverdueParam = input<string>(undefined, { alias: 'refundOverdue' });
  readonly warrantyActiveParam = input<string>(undefined, { alias: 'warrantyActive' });
  readonly returnOpenParam = input<string>(undefined, { alias: 'returnOpen' });
  /** `?notebook=<id>`: purchases filed in that notebook. */
  readonly notebookParam = input<string>(undefined, { alias: 'notebook' });
  /** `?sort=field:dir`, one of the sortOptions values. */
  readonly sortParam = input<string>(undefined, { alias: 'sort' });

  ngOnInit(): void {
    this.refs.load();
    this.notebookStore.load();
    const split = (v?: string) => (v ? v.split(',').filter(Boolean) : []);
    this.filters.set({
      ...emptyFilterState(),
      status: split(this.status()),
      cashbackStatus: split(this.cashbackStatus()),
      notebookIds: split(this.notebookParam()),
      refundOverdue: this.refundOverdueParam() === 'true',
      warrantyActive: this.warrantyActiveParam() === 'true',
      returnOpen: this.returnOpenParam() === 'true',
    });
    const sort = this.sortParam();
    if (sort && this.sortOptions().some((o) => o.value === sort)) {
      this.sort = sort;
    }
    this.load();
  }

  protected applyFilters(): void {
    this.offset.set(0);
    this.load();
  }

  protected onPage(e: PaginatorState): void {
    if (e.rows && e.rows !== this.pageSize()) {
      this.pageSize.set(e.rows);
      try {
        localStorage.setItem(PAGE_SIZE_KEY, String(e.rows));
      } catch {
        /* storage unavailable */
      }
      this.offset.set(0);
    } else {
      this.offset.set(e.first ?? 0);
    }
    this.load();
  }

  protected open(p: PurchasesPurchaseWithRelations): void {
    if (p.id) {
      void this.router.navigate(['/app/purchases', p.id]);
    }
  }

  protected brandOf(id?: string) {
    return id ? this.refs.brands().find((b) => b.id === id) : undefined;
  }
  protected brandName(id?: string): string {
    return this.refs.brands().find((b) => b.id === id)?.name ?? '';
  }
  protected platformName(id?: string): string {
    return this.refs.platforms().find((b) => b.id === id)?.name ?? '';
  }

  /**
   * Summary blocks. With several currencies and the FX projection available, a
   * single block in the base currency (`converted: true`); otherwise one block
   * per currency, in its own amounts.
   */
  protected currencyStats(): (PurchasesCurrencyStats & { converted?: boolean })[] {
    const s = this.stats();
    const byCurrency = s?.byCurrency ?? [];
    // Base currency as soon as one currency differs from it (even a single foreign one).
    const base = s?.base;
    if (base && !base.missingCount && byCurrency.some((c) => c.currency !== base.currency)) {
      const { convertedCount, missingCount: _missing, ...totals } = base;
      return [{ ...totals, count: convertedCount, converted: true }];
    }
    return byCurrency;
  }

  private query(paginated = true): PurchaseQuery {
    const [sortBy, sortDir] = this.sort.split(':');
    return {
      ...filterStateToQuery(this.filters()),
      sortBy,
      sortDir,
      limit: paginated ? this.pageSize() : undefined,
      offset: paginated ? this.offset() : undefined,
    };
  }

  private load(): void {
    this.loading.set(true);
    const q = this.query();
    this.facade.list(q).subscribe({
      next: (res) => {
        this.purchases.set(res.items ?? []);
        this.total.set(res.total ?? 0);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
    this.facade.stats(q).subscribe({ next: (s) => this.stats.set(s), error: () => {} });
  }

  private export(format: ExportFormat): void {
    this.facade.export(this.query(false), format, 'purchases', this.language.current()).subscribe({
      next: (res) => {
        downloadResponse(res, `purchases.${format}`);
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('purchases.export.started'),
        });
      },
      error: (err: ApiError) =>
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail: apiErrorMessage(this.translate, err),
        }),
    });
  }
}
